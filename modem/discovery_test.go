//go:build linux

package modem

import (
	"context"
	"encoding"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

var (
	_ encoding.BinaryUnmarshaler = (*kernelUevent)(nil)
	_ encoding.TextMarshaler     = subsystemWWAN
	_ encoding.TextMarshaler     = driverQMIWWAN
	_ encoding.TextMarshaler     = ueventRemove
)

func TestDiscoveryText(t *testing.T) {
	type textCodec interface {
		encoding.TextMarshaler
		encoding.TextUnmarshaler
	}
	for _, tt := range []struct {
		name  string
		codec textCodec
		input string
		want  string
	}{
		{"subsystem", new(kernelSubsystem), "usbmisc", "usbmisc"},
		{"known driver", new(kernelDriver), "cdc_mbim", "cdc_mbim"},
		{"other driver", new(kernelDriver), "rpmsg_chrdev", "rpmsg_chrdev"},
		{"missing driver", new(kernelDriver), "", ""},
		{"remove action", new(ueventAction), "remove", "remove"},
		{"other action", new(ueventAction), "future-action", "future-action"},
		{"empty action", new(ueventAction), "", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			input := []byte(tt.input)
			if err := tt.codec.UnmarshalText(input); err != nil {
				t.Fatalf("UnmarshalText(%q): %v", input, err)
			}
			clear(input)
			if text, err := tt.codec.MarshalText(); err != nil || string(text) != tt.want {
				t.Errorf("MarshalText() = %q, %v, want %q", text, err, tt.want)
			}
		})
	}
}

func TestKernelSubsystemRejectsUnknownText(t *testing.T) {
	for _, input := range []string{"", "block", "WWAN", "net\n"} {
		subsystem := subsystemNet
		if err := subsystem.UnmarshalText([]byte(input)); err == nil || subsystem != subsystemNet {
			t.Errorf("UnmarshalText(%q) = %q, %v, want an error and the previous subsystem", input, subsystem, err)
		}
		if text, err := kernelSubsystem(input).MarshalText(); err == nil {
			t.Errorf("MarshalText(%q) = %q, want an error", input, text)
		}
	}
}

func TestNonUTF8KernelNames(t *testing.T) {
	const raw = "vendor\xff"
	sysRoot := t.TempDir()
	addDriverLink(t, sysRoot, sysRoot, raw)
	driver := deviceDriver(sysRoot)
	if driver != raw {
		t.Fatalf("deviceDriver() = %q, want %q", driver, raw)
	}
	var event kernelUevent
	if err := event.UnmarshalBinary([]byte(raw + "@/path\x00SUBSYSTEM=net")); err != nil || event.action != raw {
		t.Fatalf("action = %q, %v, want raw kernel action", event.action, err)
	}
	for _, value := range []encoding.TextMarshaler{driver, event.action} {
		if text, err := value.MarshalText(); !errors.Is(err, errInvalidKernelName) {
			t.Errorf("MarshalText(%T) = %q, want a UTF-8 error", value, text)
		}
	}
	driver = driverQMIWWAN
	if err := driver.UnmarshalText([]byte(raw)); !errors.Is(err, errInvalidKernelName) || driver != driverQMIWWAN {
		t.Errorf("driver.UnmarshalText() = %q, %v, want original driver and UTF-8 error", driver, err)
	}
	action := ueventRemove
	if err := action.UnmarshalText([]byte(raw)); !errors.Is(err, errInvalidKernelName) || action != ueventRemove {
		t.Errorf("action.UnmarshalText() = %q, %v, want original action and UTF-8 error", action, err)
	}
}

func TestDiscoverFixture(t *testing.T) {
	root := t.TempDir()
	sysRoot := filepath.Join(root, "sys")
	devRoot := filepath.Join(root, "dev")
	if err := os.MkdirAll(devRoot, 0o755); err != nil {
		t.Fatalf("os.MkdirAll(%q) error = %v", devRoot, err)
	}
	addDiscoveryFixture(t, sysRoot, "wwan", "wwan0qmi", "QMI", "qmi_wwan", []string{"wwan0"})
	addDiscoveryFixture(t, sysRoot, "usbmisc", "cdc-wdm1", "MBIM", "cdc_mbim", []string{"wwan1", "wwan1.1"})
	missingDevice := filepath.Join(sysRoot, "class", "usbmisc", "cdc-wdm9", "device")
	if err := os.MkdirAll(missingDevice, 0o755); err != nil {
		t.Fatalf("os.MkdirAll(%q) error = %v", missingDevice, err)
	}

	devices, err := discover(context.Background(), discoveryConfig{sysRoot: sysRoot, devRoot: devRoot})
	if err != nil {
		t.Fatalf("discover() error = %v", err)
	}
	if len(devices) != 2 {
		t.Fatalf("len(devices) = %d, want 2", len(devices))
	}
	tests := []struct {
		name  string
		index int
		ports []Port
	}{
		{
			name:  "MBIM",
			index: 0,
			ports: []Port{
				{Type: PortMBIM, Name: "cdc-wdm1", Path: filepath.Join(devRoot, "cdc-wdm1"), SysPath: filepath.Join(sysRoot, "class", "usbmisc", "cdc-wdm1"), Subsystem: "usbmisc", Driver: "cdc_mbim"},
				{Type: PortNetwork, Name: "wwan1", Subsystem: "net", Driver: "cdc_mbim", ControlPath: filepath.Join(devRoot, "cdc-wdm1")},
				{Type: PortNetwork, Name: "wwan1.1", Subsystem: "net", Driver: "cdc_mbim", ControlPath: filepath.Join(devRoot, "cdc-wdm1")},
			},
		},
		{
			name:  "QMI",
			index: 1,
			ports: []Port{
				{Type: PortQMI, Name: "wwan0qmi", Path: filepath.Join(devRoot, "wwan0qmi"), SysPath: filepath.Join(sysRoot, "class", "wwan", "wwan0qmi"), Subsystem: "wwan", Driver: "qmi_wwan"},
				{Type: PortNetwork, Name: "wwan0", Subsystem: "net", Driver: "qmi_wwan", ControlPath: filepath.Join(devRoot, "wwan0qmi")},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			device := devices[tt.index]
			if !reflect.DeepEqual(device.Ports, tt.ports) {
				t.Errorf("device ports = %#v, want %#v", device.Ports, tt.ports)
			}
		})
	}
}

func TestDiscoverAggregatesUSBPortsWithoutSelectingOne(t *testing.T) {
	root := t.TempDir()
	sysRoot := filepath.Join(root, "sys")
	devRoot := filepath.Join(root, "dev")
	usbDevice := filepath.Join(sysRoot, "devices", "pci0000:00", "usb1", "1-2")
	qmiInterface := filepath.Join(usbDevice, "1-2:1.4")
	mbimInterface := filepath.Join(usbDevice, "1-2:1.5")
	atInterface := filepath.Join(usbDevice, "1-2:1.2")
	for _, path := range []string{
		filepath.Join(qmiInterface, "net", "wwan0"),
		filepath.Join(mbimInterface, "net", "wwan1"),
		atInterface,
		filepath.Join(sysRoot, "class", "wwan"),
		filepath.Join(sysRoot, "class", "usbmisc"),
		filepath.Join(sysRoot, "class", "tty"),
	} {
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatalf("os.MkdirAll(%q) error = %v", path, err)
		}
	}
	for name, value := range map[string]string{"idVendor": "2c7c\n", "idProduct": "0306\n"} {
		path := filepath.Join(usbDevice, name)
		if err := os.WriteFile(path, []byte(value), 0o644); err != nil {
			t.Fatalf("os.WriteFile(%q) error = %v", path, err)
		}
	}
	addUSBInterfaceMetadata(t, qmiInterface, 4, 0xff, 0xff, 0xff)
	addUSBInterfaceMetadata(t, mbimInterface, 5, 0x02, 0x0e, 0x00)
	addUSBInterfaceMetadata(t, atInterface, 2, 0xff, 0xff, 0xff)
	addDriverLink(t, sysRoot, qmiInterface, "qmi_wwan")
	addDriverLink(t, sysRoot, mbimInterface, "cdc_mbim")
	addDriverLink(t, sysRoot, atInterface, "option")
	qmiEntry := filepath.Join(sysRoot, "class", "usbmisc", "cdc-wdm0")
	if err := os.MkdirAll(qmiEntry, 0o755); err != nil {
		t.Fatalf("os.MkdirAll(%q) error = %v", qmiEntry, err)
	}
	if err := os.WriteFile(filepath.Join(qmiEntry, "type"), []byte("QMI\n"), 0o644); err != nil {
		t.Fatalf("writing QMI type metadata: %v", err)
	}
	if err := os.Symlink(qmiInterface, filepath.Join(qmiEntry, "device")); err != nil {
		t.Fatalf("linking QMI device %q: %v", qmiInterface, err)
	}
	mbimEntry := filepath.Join(sysRoot, "class", "wwan", "wwan0mbim0")
	if err := os.MkdirAll(mbimEntry, 0o755); err != nil {
		t.Fatalf("os.MkdirAll(%q) error = %v", mbimEntry, err)
	}
	if err := os.WriteFile(filepath.Join(mbimEntry, "type"), []byte("MBIM\n"), 0o644); err != nil {
		t.Fatalf("writing MBIM type metadata: %v", err)
	}
	if err := os.Symlink(mbimInterface, filepath.Join(mbimEntry, "device")); err != nil {
		t.Fatalf("linking MBIM device %q: %v", mbimInterface, err)
	}
	atEntry := filepath.Join(sysRoot, "class", "tty", "ttyUSB2")
	if err := os.MkdirAll(atEntry, 0o755); err != nil {
		t.Fatalf("os.MkdirAll(%q) error = %v", atEntry, err)
	}
	if err := os.Symlink(atInterface, filepath.Join(atEntry, "device")); err != nil {
		t.Fatalf("linking AT device %q: %v", atInterface, err)
	}

	devices, err := discover(context.Background(), discoveryConfig{sysRoot: sysRoot, devRoot: devRoot})
	if err != nil {
		t.Fatalf("discover() error = %v", err)
	}
	if len(devices) != 1 {
		t.Fatalf("len(devices) = %d, want 1", len(devices))
	}
	device := devices[0]
	if device.PhysicalPath != usbDevice {
		t.Fatalf("PhysicalPath = %q, want %q", device.PhysicalPath, usbDevice)
	}
	if device.Bus != BusUSB || device.USB != (USBIdentity{VendorID: 0x2c7c, ProductID: 0x0306}) {
		t.Fatalf("device identity = %d/%#v, want USB 2c7c:0306", device.Bus, device.USB)
	}
	qmiUSB := USBInterface{Valid: true, Number: 4, Class: 0xff, Subclass: 0xff, Protocol: 0xff}
	mbimUSB := USBInterface{Valid: true, Number: 5, Class: 0x02, Subclass: 0x0e}
	atUSB := USBInterface{Valid: true, Number: 2, Class: 0xff, Subclass: 0xff, Protocol: 0xff}
	wantPorts := []Port{
		{Type: PortQMI, Name: "cdc-wdm0", Path: filepath.Join(devRoot, "cdc-wdm0"), SysPath: qmiEntry, Subsystem: "usbmisc", Driver: "qmi_wwan", USB: qmiUSB},
		{Type: PortMBIM, Name: "wwan0mbim0", Path: filepath.Join(devRoot, "wwan0mbim0"), SysPath: mbimEntry, Subsystem: "wwan", Driver: "cdc_mbim", USB: mbimUSB},
		{Type: PortAT, Role: PortRolePrimary, Name: "ttyUSB2", Path: filepath.Join(devRoot, "ttyUSB2"), SysPath: atEntry, Subsystem: "tty", Driver: "option", USB: atUSB},
		{Type: PortNetwork, Name: "wwan0", Subsystem: "net", Driver: "qmi_wwan", USB: qmiUSB, QMIEndpoint: QMIEndpoint{Type: QMIEndpointHSUSB, InterfaceNumber: 4}, ControlPath: filepath.Join(devRoot, "cdc-wdm0")},
		{Type: PortNetwork, Name: "wwan1", Subsystem: "net", Driver: "cdc_mbim", USB: mbimUSB, ControlPath: filepath.Join(devRoot, "wwan0mbim0")},
	}
	if !reflect.DeepEqual(device.Ports, wantPorts) {
		t.Fatalf("Ports = %#v, want %#v", device.Ports, wantPorts)
	}
}

func TestDiscoverPreservesKernelProtocolOnQCOMAncestor(t *testing.T) {
	tests := []struct {
		name     string
		protocol string
		portName string
		want     PortType
	}{
		{name: "QMI uses SoC branch", protocol: "QMI", portName: "wwan0qmi0", want: PortQMI},
		{name: "MBIM stays generic", protocol: "MBIM", portName: "wwan0mbim0", want: PortMBIM},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			sysRoot := filepath.Join(root, "sys")
			devRoot := filepath.Join(root, "dev")
			modemPath := filepath.Join(sysRoot, "devices", "platform", "soc", "modem")
			portPath := filepath.Join(modemPath, "wwan", tt.portName)
			entryPath := filepath.Join(sysRoot, "class", "wwan", tt.portName)
			for _, path := range []string{portPath, entryPath} {
				if err := os.MkdirAll(path, 0o755); err != nil {
					t.Fatalf("os.MkdirAll(%q) error = %v", path, err)
				}
			}
			addPlatformDriverLink(t, sysRoot, modemPath, "qcom-q6v5-mss")
			typePath := filepath.Join(entryPath, "type")
			if err := os.WriteFile(typePath, []byte(tt.protocol+"\n"), 0o644); err != nil {
				t.Fatalf("os.WriteFile(%q) error = %v", typePath, err)
			}
			if err := os.Symlink(portPath, filepath.Join(entryPath, "device")); err != nil {
				t.Fatalf("linking port %q: %v", portPath, err)
			}

			devices, err := discover(context.Background(), discoveryConfig{sysRoot: sysRoot, devRoot: devRoot})
			if err != nil {
				t.Fatalf("discover() error = %v", err)
			}
			if len(devices) != 1 || len(devices[0].Ports) != 1 || devices[0].Ports[0].Type != tt.want {
				t.Fatalf("devices = %#v, want one kernel-confirmed port type %d", devices, tt.want)
			}
		})
	}
}

func TestKernelProtocolUsesMetadataOnly(t *testing.T) {
	tests := []struct {
		name      string
		typeValue string
		driver    string
		entryName string
		want      Protocol
	}{
		{name: "WWAN QMI type", typeValue: "QMI\n", entryName: "port0", want: ProtocolQMI},
		{name: "WWAN MBIM type", typeValue: "MBIM\n", entryName: "port0", want: ProtocolMBIM},
		{name: "mixed case WWAN type", typeValue: "  mBiM\n", entryName: "port0", want: ProtocolMBIM},
		{name: "WWAN type takes priority", typeValue: "QMI\n", driver: "cdc_mbim", entryName: "port0", want: ProtocolQMI},
		{name: "unknown protocol falls back to driver", typeValue: "unknown\n", driver: "qmi_wwan", entryName: "port0", want: ProtocolQMI},
		{name: "unrecognized type falls back to driver", typeValue: "AT\n", driver: "cdc_mbim", entryName: "port0", want: ProtocolMBIM},
		{name: "QMI driver", driver: "qmi_wwan", entryName: "cdc-wdm0", want: ProtocolQMI},
		{name: "MBIM driver", driver: "cdc_mbim", entryName: "cdc-wdm0", want: ProtocolMBIM},
		{name: "misleading QMI name", entryName: "definitely-qmi", want: ProtocolUnknown},
		{name: "misleading MBIM name", entryName: "definitely-mbim", want: ProtocolUnknown},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			entry := filepath.Join(root, tt.entryName)
			if err := os.MkdirAll(filepath.Join(entry, "device"), 0o755); err != nil {
				t.Fatalf("creating device metadata for %q: %v", entry, err)
			}
			if tt.typeValue != "" {
				if err := os.WriteFile(filepath.Join(entry, "type"), []byte(tt.typeValue), 0o644); err != nil {
					t.Fatalf("writing protocol metadata for %q: %v", entry, err)
				}
			}
			if tt.driver != "" {
				driverTarget := filepath.Join(root, "drivers", tt.driver)
				if err := os.MkdirAll(driverTarget, 0o755); err != nil {
					t.Fatalf("os.MkdirAll(%q) error = %v", driverTarget, err)
				}
				if err := os.Symlink(driverTarget, filepath.Join(entry, "device", "driver")); err != nil {
					t.Fatalf("linking driver %q: %v", driverTarget, err)
				}
			}

			if got := kernelProtocol(entry); got != tt.want {
				t.Errorf("kernelProtocol() = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestGenericTTYPortType(t *testing.T) {
	tests := []struct {
		name string
		port string
		want PortType
	}{
		{name: "USB serial", port: "ttyUSB0", want: PortAT},
		{name: "CDC ACM", port: "ttyACM0", want: PortAT},
		{name: "explicit AT name", port: "modem-at", want: PortAT},
		{name: "unrecognized platform tty", port: "ttyHS0", want: PortUnknown},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := genericTTYPortType(tt.port); got != tt.want {
				t.Errorf("genericTTYPortType(%q) = %d, want %d", tt.port, got, tt.want)
			}
		})
	}
}

func TestDiffDevices(t *testing.T) {
	current := devicesByKey([]Device{
		{PhysicalPath: "/sys/a", Ports: []Port{{Type: PortQMI, Path: "/dev/a"}}},
		{PhysicalPath: "/sys/b", Ports: []Port{{Type: PortMBIM, Path: "/dev/b"}}},
	})
	next := devicesByKey([]Device{
		{PhysicalPath: "/sys/b", Ports: []Port{{Type: PortMBIM, Path: "/dev/b"}, {Type: PortNetwork, Name: "wwan0"}}},
		{PhysicalPath: "/sys/c", Ports: []Port{{Type: PortQMI, Path: "/dev/c"}}},
	})
	want := []DeviceEvent{
		{Type: DeviceRemoved, Device: Device{PhysicalPath: "/sys/a", Ports: []Port{{Type: PortQMI, Path: "/dev/a"}}}},
		{Type: DeviceChanged, Device: Device{PhysicalPath: "/sys/b", Ports: []Port{{Type: PortMBIM, Path: "/dev/b"}, {Type: PortNetwork, Name: "wwan0"}}}},
		{Type: DeviceAdded, Device: Device{PhysicalPath: "/sys/c", Ports: []Port{{Type: PortQMI, Path: "/dev/c"}}}},
	}
	if got := diffDevices(current, next, nil); !reflect.DeepEqual(got, want) {
		t.Errorf("diffDevices() = %#v, want %#v", got, want)
	}
}

func TestReconcileDeviceEventsUsesPhysicalDeviceSemantics(t *testing.T) {
	qmiPort := Port{Type: PortQMI, Name: "cdc-wdm0", Path: "/dev/cdc-wdm0", SysPath: "/sys/class/usbmisc/cdc-wdm0"}
	mbimPort := Port{Type: PortMBIM, Name: "wwan0mbim0", Path: "/dev/wwan0mbim0", SysPath: "/sys/class/wwan/wwan0mbim0"}
	tests := []struct {
		name     string
		current  Device
		removals []kernelUevent
		next     []Device
		want     []DeviceEvent
	}{
		{
			name:     "same control port reconnects",
			current:  Device{PhysicalPath: "/sys/devices/modem-1", Ports: []Port{qmiPort}},
			removals: []kernelUevent{{action: "remove", subsystem: "usbmisc", devName: "cdc-wdm0"}},
			next:     []Device{{PhysicalPath: "/sys/devices/modem-1", Ports: []Port{qmiPort}}},
			want: []DeviceEvent{
				{Type: DeviceRemoved, Device: Device{PhysicalPath: "/sys/devices/modem-1", Ports: []Port{qmiPort}}},
				{Type: DeviceAdded, Device: Device{PhysicalPath: "/sys/devices/modem-1", Ports: []Port{qmiPort}}},
			},
		},
		{
			name:     "one of multiple control ports disappears",
			current:  Device{PhysicalPath: "/sys/devices/modem-1", Ports: []Port{qmiPort, mbimPort}},
			removals: []kernelUevent{{action: "remove", subsystem: "usbmisc", devName: "cdc-wdm0"}},
			next:     []Device{{PhysicalPath: "/sys/devices/modem-1", Ports: []Port{mbimPort}}},
			want:     []DeviceEvent{{Type: DeviceChanged, Device: Device{PhysicalPath: "/sys/devices/modem-1", Ports: []Port{mbimPort}}}},
		},
		{
			name:     "last control port disappears",
			current:  Device{PhysicalPath: "/sys/devices/modem-1", Ports: []Port{qmiPort}},
			removals: []kernelUevent{{action: "remove", subsystem: "usbmisc", devName: "cdc-wdm0"}},
			want:     []DeviceEvent{{Type: DeviceRemoved, Device: Device{PhysicalPath: "/sys/devices/modem-1", Ports: []Port{qmiPort}}}},
		},
		{
			name:    "multiple control ports reconnect once",
			current: Device{PhysicalPath: "/sys/devices/modem-1", Ports: []Port{qmiPort, mbimPort}},
			removals: []kernelUevent{
				{action: "remove", subsystem: "usbmisc", devName: "cdc-wdm0"},
				{action: "remove", subsystem: "wwan", devName: "wwan0mbim0"},
			},
			next: []Device{{PhysicalPath: "/sys/devices/modem-1", Ports: []Port{qmiPort, mbimPort}}},
			want: []DeviceEvent{
				{Type: DeviceRemoved, Device: Device{PhysicalPath: "/sys/devices/modem-1", Ports: []Port{qmiPort, mbimPort}}},
				{Type: DeviceAdded, Device: Device{PhysicalPath: "/sys/devices/modem-1", Ports: []Port{qmiPort, mbimPort}}},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			current := devicesByKey([]Device{tt.current})
			next, got := reconcileDeviceEvents(current, tt.removals, tt.next)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("reconcileDeviceEvents() events = %#v, want %#v", got, tt.want)
			}
			if !reflect.DeepEqual(next, devicesByKey(tt.next)) {
				t.Fatalf("reconcileDeviceEvents() current = %#v, want final device", next)
			}
		})
	}
}

func TestDeviceUeventQueueCoalescesNoiseAndRetainsRemoval(t *testing.T) {
	tests := []struct {
		name         string
		noiseCount   int
		removalCount int
	}{
		{name: "slow consumer during event storm", noiseCount: 10_000, removalCount: 10_000},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			queue := newDeviceUeventQueue()
			done := make(chan struct{})
			go func() {
				defer close(done)
				for range tt.noiseCount {
					queue.push(kernelUevent{action: "change", subsystem: "net", devName: "wwan0"})
				}
				for range tt.removalCount {
					queue.push(kernelUevent{action: "remove", subsystem: "usbmisc", devName: "cdc-wdm1"})
				}
			}()

			select {
			case <-done:
			case <-time.After(time.Second):
				t.Fatal("uevent producer blocked behind a slow consumer")
			}
			batch := queue.take()
			if !batch.rescan {
				t.Fatal("rescan = false, want true")
			}
			want := []kernelUevent{{action: "remove", subsystem: "usbmisc", devName: "cdc-wdm1"}}
			if !reflect.DeepEqual(batch.removals, want) {
				t.Fatalf("removals = %#v, want %#v", batch.removals, want)
			}
		})
	}
}

func TestKernelUeventUnmarshalBinary(t *testing.T) {
	tests := []struct {
		name    string
		data    string
		want    kernelUevent
		wantErr error
	}{
		{name: "wwan", data: "add@/devices/x\x00SUBSYSTEM=wwan\x00", want: kernelUevent{action: "add", subsystem: "wwan", devPath: "/devices/x"}},
		{name: "usbmisc", data: "change@/devices/x\x00SUBSYSTEM=usbmisc\x00", want: kernelUevent{action: "change", subsystem: "usbmisc", devPath: "/devices/x"}},
		{name: "net", data: "add@/devices/x\x00SUBSYSTEM=net\x00DEVNAME=wwan0\x00", want: kernelUevent{action: "add", subsystem: "net", devName: "wwan0", devPath: "/devices/x"}},
		{name: "tty", data: "add@/devices/x\x00SUBSYSTEM=tty\x00", want: kernelUevent{action: "add", subsystem: "tty", devPath: "/devices/x"}},
		{name: "rpmsg", data: "add@/devices/x\x00SUBSYSTEM=rpmsg\x00", want: kernelUevent{action: "add", subsystem: "rpmsg", devPath: "/devices/x"}},
		{name: "last values win", data: "add@/first\x00SUBSYSTEM=block\x00SUBSYSTEM=wwan\x00ACTION=remove\x00ACTION=bind\x00DEVNAME=wwan0\x00DEVPATH=/last", want: kernelUevent{action: "bind", subsystem: "wwan", devName: "wwan0", devPath: "/last"}},
		{name: "empty action overrides header", data: "remove@/path\x00ACTION=\x00SUBSYSTEM=net", want: kernelUevent{subsystem: "net", devPath: "/path"}},
		{name: "unrelated subsystem", data: "add@/devices/x\x00SUBSYSTEM=block\x00", wantErr: errNotModemUevent},
		{name: "last subsystem is unrelated", data: "add@/path\x00SUBSYSTEM=net\x00SUBSYSTEM=block", wantErr: errNotModemUevent},
		{name: "missing subsystem", data: "add@/path", wantErr: errNotModemUevent},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := kernelUevent{action: "unchanged"}
			want := tt.want
			if tt.wantErr != nil {
				want = got
			}
			data := []byte(tt.data)
			err := got.UnmarshalBinary(data)
			clear(data)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("UnmarshalBinary() error = %v, want %v", err, tt.wantErr)
			}
			if got != want {
				t.Errorf("UnmarshalBinary() = %#v, want %#v", got, want)
			}
		})
	}
}

func addDiscoveryFixture(t *testing.T, sysRoot, class, name, protocol, driver string, interfaces []string) {
	t.Helper()
	entry := filepath.Join(sysRoot, "class", class, name)
	if err := os.MkdirAll(filepath.Join(entry, "device", "net"), 0o755); err != nil {
		t.Fatalf("creating discovery fixture network directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(entry, "type"), []byte(protocol+"\n"), 0o644); err != nil {
		t.Fatalf("writing discovery fixture protocol: %v", err)
	}
	driverTarget := filepath.Join(sysRoot, "bus", "usb", "drivers", driver)
	if err := os.MkdirAll(driverTarget, 0o755); err != nil {
		t.Fatalf("creating discovery fixture driver directory: %v", err)
	}
	if err := os.Symlink(driverTarget, filepath.Join(entry, "device", "driver")); err != nil {
		t.Fatalf("linking discovery fixture driver: %v", err)
	}
	for _, interfaceName := range interfaces {
		if err := os.Mkdir(filepath.Join(entry, "device", "net", interfaceName), 0o755); err != nil {
			t.Fatalf("creating discovery fixture interface %q: %v", interfaceName, err)
		}
	}
}

func addUSBInterfaceMetadata(t *testing.T, path string, number, class, subclass, protocol uint8) {
	t.Helper()
	values := map[string]uint8{
		"bInterfaceNumber":   number,
		"bInterfaceClass":    class,
		"bInterfaceSubClass": subclass,
		"bInterfaceProtocol": protocol,
	}
	for name, value := range values {
		metadataPath := filepath.Join(path, name)
		if err := os.WriteFile(metadataPath, fmt.Appendf(nil, "%02x\n", value), 0o644); err != nil {
			t.Fatalf("os.WriteFile(%q) error = %v", metadataPath, err)
		}
	}
}

func addDriverLink(t *testing.T, sysRoot, devicePath, driver string) {
	t.Helper()
	driverTarget := filepath.Join(sysRoot, "bus", "usb", "drivers", driver)
	if err := os.MkdirAll(driverTarget, 0o755); err != nil {
		t.Fatalf("os.MkdirAll(%q) error = %v", driverTarget, err)
	}
	if err := os.Symlink(driverTarget, filepath.Join(devicePath, "driver")); err != nil {
		t.Fatalf("linking driver %q to %q: %v", driverTarget, devicePath, err)
	}
}
