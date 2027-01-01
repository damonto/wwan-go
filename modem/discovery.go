package modem

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	defaultSysRoot = "/sys"
	defaultDevRoot = "/dev"
)

type kernelSubsystem string

const (
	subsystemWWAN    kernelSubsystem = "wwan"
	subsystemUSBMisc kernelSubsystem = "usbmisc"
	subsystemNet     kernelSubsystem = "net"
	subsystemTTY     kernelSubsystem = "tty"
	subsystemRPMsg   kernelSubsystem = "rpmsg"
)

var modemSubsystems = []kernelSubsystem{subsystemWWAN, subsystemUSBMisc, subsystemNet, subsystemTTY, subsystemRPMsg}

var errUnknownModemSubsystem = errors.New("unknown modem subsystem")

func (subsystem kernelSubsystem) MarshalText() ([]byte, error) {
	if !slices.Contains(modemSubsystems, subsystem) {
		return nil, errUnknownModemSubsystem
	}
	return []byte(subsystem), nil
}

func (subsystem *kernelSubsystem) UnmarshalText(text []byte) error {
	name := kernelSubsystem(text)
	if !slices.Contains(modemSubsystems, name) {
		return errUnknownModemSubsystem
	}
	*subsystem = name
	return nil
}

type kernelDriver string

const (
	driverQMIWWAN kernelDriver = "qmi_wwan"
	driverCDCMBIM kernelDriver = "cdc_mbim"
	driverQCOMSoC kernelDriver = "qcom-q6v5-mss"
	driverBAMDMUX kernelDriver = "bam-dmux"
	driverIPA     kernelDriver = "ipa"
)

func (driver kernelDriver) MarshalText() ([]byte, error) {
	return marshalKernelName(string(driver))
}

func (driver *kernelDriver) UnmarshalText(text []byte) error {
	return unmarshalKernelName(text, driver)
}

var errInvalidKernelName = errors.New("kernel name contains invalid UTF-8")

// Linux paths and uevents carry raw bytes. The text interfaces use UTF-8.
func marshalKernelName(name string) ([]byte, error) {
	if !utf8.ValidString(name) {
		return nil, errInvalidKernelName
	}
	return []byte(name), nil
}

func unmarshalKernelName[Name ~string](text []byte, dst *Name) error {
	if !utf8.Valid(text) {
		return errInvalidKernelName
	}
	*dst = Name(text)
	return nil
}

type discoveryConfig struct {
	sysRoot     string
	devRoot     string
	requireNode bool
}

func discover(ctx context.Context, cfg discoveryConfig) ([]Device, error) {
	classes := [...]kernelSubsystem{subsystemWWAN, subsystemUSBMisc}
	devices := make(map[string]Device)
	for _, class := range classes {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		classPath := filepath.Join(cfg.sysRoot, "class", string(class))
		entries, err := os.ReadDir(classPath)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("discovering modem class %s: %w", class, err)
		}
		for _, entry := range entries {
			entryPath := filepath.Join(classPath, entry.Name())
			if hasQCOMSoCDriver(entryPath) && kernelProtocol(entryPath) == ProtocolQMI {
				continue
			}
			device, ok, err := inspectDevice(cfg, class, entry.Name())
			if err != nil {
				return nil, err
			}
			if ok {
				key := physicalDeviceKey(device)
				devices[key] = mergeDevice(devices[key], device)
			}
		}
	}
	if err := attachTTYPorts(ctx, cfg, devices); err != nil {
		return nil, err
	}
	qcomDevice, ok, err := discoverQCOMSoC(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if ok {
		devices[physicalDeviceKey(qcomDevice)] = qcomDevice
	}

	result := make([]Device, 0, len(devices))
	for _, device := range devices {
		device = applyStaticCompatibility(device)
		result = append(result, cloneDevice(device))
	}
	sort.Slice(result, func(i, j int) bool {
		return physicalDeviceKey(result[i]) < physicalDeviceKey(result[j])
	})
	return result, nil
}

func inspectDevice(cfg discoveryConfig, subsystem kernelSubsystem, name string) (Device, bool, error) {
	classPath := filepath.Join(cfg.sysRoot, "class", string(subsystem))
	entryPath := filepath.Join(classPath, name)
	protocol := kernelProtocol(entryPath)
	if protocol == ProtocolUnknown {
		return Device{}, false, nil
	}

	devicePath := filepath.Join(cfg.devRoot, name)
	if ok, err := validCharacterDevice(devicePath, cfg.requireNode); err != nil {
		return Device{}, false, err
	} else if !ok {
		return Device{}, false, nil
	}

	physicalPath := physicalDevicePath(filepath.Join(entryPath, "device"))
	driver := deviceDriver(filepath.Join(entryPath, "device"))
	identity := usbIdentity(physicalPath)
	bus := BusUnknown
	if identity != (USBIdentity{}) {
		bus = BusUSB
	}
	interfaces, err := networkInterfaces(entryPath)
	if err != nil {
		return Device{}, false, fmt.Errorf("inspecting modem %s network interfaces: %w", name, err)
	}
	return Device{
		PhysicalPath: physicalPath,
		Bus:          bus,
		USB:          identity,
		Ports: devicePorts(controlPortConfig{
			sysRoot:    cfg.sysRoot,
			name:       name,
			path:       devicePath,
			sysPath:    entryPath,
			subsystem:  subsystem,
			driver:     driver,
			protocol:   protocol,
			interfaces: interfaces,
		}),
	}, true, nil
}

type controlPortConfig struct {
	sysRoot    string
	name       string
	path       string
	sysPath    string
	subsystem  kernelSubsystem
	driver     kernelDriver
	protocol   Protocol
	interfaces []string
}

func devicePorts(cfg controlPortConfig) []Port {
	portType := PortUnknown
	switch cfg.protocol {
	case ProtocolQMI:
		portType = PortQMI
	case ProtocolMBIM:
		portType = PortMBIM
	}
	controlUSB := usbInterface(filepath.Join(cfg.sysPath, "device"))
	ports := []Port{{
		Type:      portType,
		Name:      cfg.name,
		Path:      cfg.path,
		SysPath:   cfg.sysPath,
		Subsystem: string(cfg.subsystem),
		Driver:    string(cfg.driver),
		USB:       controlUSB,
	}}
	for _, interfaceName := range cfg.interfaces {
		port := networkPort(cfg.sysRoot, interfaceName, cfg.driver, cfg.path, controlUSB)
		if cfg.protocol == ProtocolQMI && cfg.driver == driverQMIWWAN && controlUSB.Valid {
			port.QMIEndpoint = QMIEndpoint{Type: QMIEndpointHSUSB, InterfaceNumber: uint32(controlUSB.Number)}
		}
		ports = append(ports, port)
	}
	return ports
}

func attachTTYPorts(ctx context.Context, cfg discoveryConfig, devices map[string]Device) error {
	classPath := filepath.Join(cfg.sysRoot, "class", string(subsystemTTY))
	entries, err := os.ReadDir(classPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("discovering modem class tty: %w", err)
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := entry.Name()
		path := filepath.Join(cfg.devRoot, name)
		if ok, err := validCharacterDevice(path, cfg.requireNode); err != nil {
			return err
		} else if !ok {
			continue
		}
		entryPath := filepath.Join(classPath, name)
		physicalPath := physicalDevicePath(filepath.Join(entryPath, "device"))
		if physicalPath == "" {
			continue
		}
		key := physicalPath
		device, ok := devices[key]
		if !ok {
			continue
		}
		port := Port{
			Type:      genericTTYPortType(name),
			Name:      name,
			Path:      path,
			SysPath:   entryPath,
			Subsystem: string(subsystemTTY),
			Driver:    string(deviceDriver(filepath.Join(entryPath, "device"))),
			USB:       usbInterface(filepath.Join(entryPath, "device")),
		}
		device.Ports = append(device.Ports, port)
		devices[key] = normalizeDevice(device)
	}
	return nil
}

func genericTTYPortType(name string) PortType {
	lower := strings.ToLower(name)
	if strings.HasPrefix(lower, "ttyusb") || strings.HasPrefix(lower, "ttyacm") || strings.Contains(lower, "at") {
		return PortAT
	}
	return PortUnknown
}

func physicalDeviceKey(device Device) string {
	if device.PhysicalPath != "" {
		return device.PhysicalPath
	}
	for _, port := range device.Ports {
		if port.SysPath != "" {
			return port.SysPath
		}
		if port.Path != "" {
			return port.Path
		}
	}
	return ""
}

// physicalDevicePath folds the separate USB interfaces of one modem into the
// USB device which owns them. Platform devices without USB identity retain
// their resolved control-port topology.
func physicalDevicePath(deviceLink string) string {
	path, err := filepath.EvalSymlinks(deviceLink)
	if err != nil {
		return ""
	}
	fallback := path
	for {
		if regularFile(filepath.Join(path, "idVendor")) && regularFile(filepath.Join(path, "idProduct")) {
			return path
		}
		parent := filepath.Dir(path)
		if parent == path {
			return fallback
		}
		path = parent
	}
}

func regularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func validCharacterDevice(path string, required bool) (bool, error) {
	if !required {
		return true, nil
	}
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return info.Mode()&os.ModeDevice != 0 && info.Mode()&os.ModeCharDevice != 0, nil
}

func usbIdentity(physicalPath string) USBIdentity {
	if physicalPath == "" {
		return USBIdentity{}
	}
	vendorID, vendorOK := readHexUint16(filepath.Join(physicalPath, "idVendor"))
	productID, productOK := readHexUint16(filepath.Join(physicalPath, "idProduct"))
	if !vendorOK || !productOK {
		return USBIdentity{}
	}
	return USBIdentity{VendorID: vendorID, ProductID: productID}
}

func usbInterface(deviceLink string) USBInterface {
	path, err := filepath.EvalSymlinks(deviceLink)
	if err != nil {
		return USBInterface{}
	}
	for {
		number, ok := readHexUint8(filepath.Join(path, "bInterfaceNumber"))
		if ok {
			class, _ := readHexUint8(filepath.Join(path, "bInterfaceClass"))
			subclass, _ := readHexUint8(filepath.Join(path, "bInterfaceSubClass"))
			protocol, _ := readHexUint8(filepath.Join(path, "bInterfaceProtocol"))
			return USBInterface{
				Valid:    true,
				Number:   number,
				Class:    class,
				Subclass: subclass,
				Protocol: protocol,
			}
		}
		parent := filepath.Dir(path)
		if parent == path {
			return USBInterface{}
		}
		path = parent
	}
}

func readHexUint8(path string) (uint8, bool) {
	value, ok := readUint(path, 16, 8)
	return uint8(value), ok
}

func readHexUint16(path string) (uint16, bool) {
	value, ok := readUint(path, 16, 16)
	return uint16(value), ok
}

func readDecimalInt(path string) (int, bool) {
	value, ok := readUint(path, 10, 31)
	return int(value), ok
}

func readUint(path string, base, bits int) (uint64, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	value, err := strconv.ParseUint(strings.TrimSpace(string(data)), base, bits)
	return value, err == nil
}

func deviceDriver(deviceLink string) kernelDriver {
	path, err := filepath.EvalSymlinks(deviceLink)
	if err != nil {
		return ""
	}
	for {
		if driver := linkedDriver(path); driver != "" {
			return driver
		}
		parent := filepath.Dir(path)
		if parent == path {
			return ""
		}
		path = parent
	}
}

func linkedDriver(devicePath string) kernelDriver {
	target, err := filepath.EvalSymlinks(filepath.Join(devicePath, "driver"))
	if err != nil {
		return ""
	}
	return kernelDriver(filepath.Base(target))
}

func networkPort(sysRoot, name string, fallbackDriver kernelDriver, controlPath string, fallbackUSB USBInterface) Port {
	port := Port{
		Type:        PortNetwork,
		Name:        name,
		Subsystem:   string(subsystemNet),
		Driver:      string(fallbackDriver),
		USB:         fallbackUSB,
		ControlPath: controlPath,
	}
	sysPath := filepath.Join(sysRoot, "class", string(subsystemNet), name)
	if _, err := os.Lstat(sysPath); err != nil {
		return port
	}
	port.SysPath = sysPath
	if driver := deviceDriver(filepath.Join(sysPath, "device")); driver != "" {
		port.Driver = string(driver)
	}
	if usb := usbInterface(filepath.Join(sysPath, "device")); usb.Valid {
		port.USB = usb
	}
	return port
}

func mergeDevice(current, next Device) Device {
	if len(current.Ports) == 0 {
		return normalizeDevice(next)
	}
	if current.PhysicalPath == "" {
		current.PhysicalPath = next.PhysicalPath
	}
	if current.Bus == BusUnknown {
		current.Bus = next.Bus
	}
	if current.USB == (USBIdentity{}) {
		current.USB = next.USB
	}
	current.Ports = append(current.Ports, next.Ports...)
	return normalizeDevice(current)
}

func normalizeDevice(device Device) Device {
	sort.Slice(device.Ports, func(i, j int) bool {
		if device.Ports[i].Type != device.Ports[j].Type {
			return device.Ports[i].Type < device.Ports[j].Type
		}
		if device.Ports[i].Role != device.Ports[j].Role {
			return device.Ports[i].Role < device.Ports[j].Role
		}
		if device.Ports[i].Path != device.Ports[j].Path {
			return device.Ports[i].Path < device.Ports[j].Path
		}
		if device.Ports[i].Name != device.Ports[j].Name {
			return device.Ports[i].Name < device.Ports[j].Name
		}
		if device.Ports[i].ControlPath != device.Ports[j].ControlPath {
			return device.Ports[i].ControlPath < device.Ports[j].ControlPath
		}
		if device.Ports[i].Driver != device.Ports[j].Driver {
			return device.Ports[i].Driver < device.Ports[j].Driver
		}
		return device.Ports[i].SysPath < device.Ports[j].SysPath
	})
	device.Ports = slices.CompactFunc(device.Ports, func(a, b Port) bool {
		return a == b
	})
	return device
}

func kernelProtocol(entryPath string) Protocol {
	if data, err := os.ReadFile(filepath.Join(entryPath, "type")); err == nil {
		var protocol Protocol
		if err := protocol.UnmarshalText(data); err == nil && protocol != ProtocolUnknown {
			return protocol
		}
	}
	if protocol := qcomRPMsgProtocol(entryPath); protocol != ProtocolUnknown {
		return protocol
	}
	switch deviceDriver(filepath.Join(entryPath, "device")) {
	case driverQMIWWAN:
		return ProtocolQMI
	case driverCDCMBIM:
		return ProtocolMBIM
	}
	return ProtocolUnknown
}

func networkInterfaces(entryPath string) ([]string, error) {
	paths := []string{
		filepath.Join(entryPath, "device", "net"),
		filepath.Join(entryPath, "device", "device", "net"),
	}
	seen := make(map[string]struct{})
	for _, path := range paths {
		entries, err := os.ReadDir(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			seen[entry.Name()] = struct{}{}
		}
	}
	result := make([]string, 0, len(seen))
	for name := range seen {
		result = append(result, name)
	}
	sort.Strings(result)
	return result, nil
}

func cloneDevice(device Device) Device {
	device.Ports = slices.Clone(device.Ports)
	return device
}

func devicesByKey(devices []Device) map[string]Device {
	result := make(map[string]Device, len(devices))
	for _, device := range devices {
		result[physicalDeviceKey(device)] = cloneDevice(device)
	}
	return result
}

func sameDevice(a, b Device) bool {
	return a.PhysicalPath == b.PhysicalPath && a.Bus == b.Bus && a.USB == b.USB && slices.Equal(a.Ports, b.Ports)
}
