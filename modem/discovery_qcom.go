package modem

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const bamDMUXSIOPort0 = 0x0e04

func hasQCOMSoCDriver(entryPath string) bool {
	// udev DRIVERS matching walks the full parent chain. RPMSG endpoints often
	// have their own nearer driver, while qcom-q6v5-mss owns an ancestor.
	return driverDevicePath(filepath.Join(entryPath, "device"), driverQCOMSoC) != ""
}

func discoverQCOMSoC(ctx context.Context, cfg discoveryConfig) (Device, bool, error) {
	ports, physicalPath, err := qcomSoCControlPorts(ctx, cfg)
	if err != nil {
		return Device{}, false, err
	}
	if !hasQMIControlPort(ports) {
		return Device{}, false, nil
	}

	device := normalizeDevice(Device{
		PhysicalPath: physicalPath,
		Bus:          BusPlatform,
		Ports:        ports,
	})
	controlPath := firstQMIControlPath(device.Ports)
	networkPorts, err := qcomSoCNetworkPorts(ctx, cfg, controlPath)
	if err != nil {
		return Device{}, false, err
	}
	device.Ports = append(device.Ports, networkPorts...)
	return normalizeDevice(device), true, nil
}

func qcomSoCControlPorts(ctx context.Context, cfg discoveryConfig) ([]Port, string, error) {
	var ports []Port
	physicalPath := ""
	for _, subsystem := range [...]kernelSubsystem{subsystemWWAN, subsystemRPMsg} {
		classPath := filepath.Join(cfg.sysRoot, "class", string(subsystem))
		entries, err := os.ReadDir(classPath)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, "", fmt.Errorf("discovering Qualcomm SoC class %s: %w", subsystem, err)
		}
		for _, entry := range entries {
			if err := ctx.Err(); err != nil {
				return nil, "", err
			}
			entryPath := filepath.Join(classPath, entry.Name())
			parent := driverDevicePath(filepath.Join(entryPath, "device"), driverQCOMSoC)
			if parent == "" {
				continue
			}
			port, ok := qcomSoCPort(cfg, subsystem, entry.Name(), entryPath)
			if !ok {
				continue
			}
			if valid, err := validCharacterDevice(port.Path, cfg.requireNode); err != nil {
				return nil, "", err
			} else if !valid {
				continue
			}
			ports = append(ports, port)
			if physicalPath == "" && port.Type == PortQMI {
				physicalPath = parent
			}
		}
	}
	return ports, physicalPath, nil
}

func qcomSoCPort(cfg discoveryConfig, subsystem kernelSubsystem, name, entryPath string) (Port, bool) {
	port := Port{
		Name:      name,
		Path:      filepath.Join(cfg.devRoot, name),
		SysPath:   entryPath,
		Subsystem: string(subsystem),
		Driver:    string(deviceDriver(filepath.Join(entryPath, "device"))),
	}
	switch subsystem {
	case subsystemWWAN:
		if kernelProtocol(entryPath) != ProtocolQMI {
			return Port{}, false
		}
		port.Type = PortQMI
		return port, true
	case subsystemRPMsg:
		port.Type = qcomRPMsgPortType(entryPath)
		if port.Type == PortAT {
			port.Role = PortRoleSecondary
		}
		return port, port.Type != PortUnknown
	default:
		return Port{}, false
	}
}

func qcomRPMsgService(entryPath string) string {
	for _, path := range []string{
		filepath.Join(entryPath, "name"),
		filepath.Join(entryPath, "device", "name"),
	} {
		data, err := os.ReadFile(path)
		if err == nil {
			return strings.TrimSpace(string(data))
		}
	}
	return ""
}

func qcomRPMsgProtocol(entryPath string) Protocol {
	subsystem := kernelSubsystem(filepath.Base(filepath.Dir(entryPath)))
	if subsystem == subsystemRPMsg && hasQCOMSoCDriver(entryPath) && qcomRPMsgPortType(entryPath) == PortQMI {
		return ProtocolQMI
	}
	return ProtocolUnknown
}

func qcomRPMsgPortType(entryPath string) PortType {
	service := qcomRPMsgService(entryPath)
	if !strings.HasPrefix(service, "DATA") || strings.HasPrefix(service, "DATA40") {
		return PortUnknown
	}
	if strings.HasSuffix(service, "_CNTL") {
		return PortQMI
	}
	return PortAT
}

func qcomSoCNetworkPorts(ctx context.Context, cfg discoveryConfig, controlPath string) ([]Port, error) {
	classPath := filepath.Join(cfg.sysRoot, "class", string(subsystemNet))
	entries, err := os.ReadDir(classPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("discovering Qualcomm SoC network ports: %w", err)
	}
	var ports []Port
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		sysPath := filepath.Join(classPath, entry.Name())
		driver := deviceDriver(filepath.Join(sysPath, "device"))
		if !isQCOMSoCNetworkDriver(driver) {
			continue
		}
		endpoint, err := qcomSoCEndpoint(sysPath, driver)
		if err != nil {
			// One malformed BAM-DMUX endpoint must not hide the modem or other
			// valid data ports. Without a mapping this port is not connectable.
			continue
		}
		ports = append(ports, Port{
			Type:        PortNetwork,
			Name:        entry.Name(),
			SysPath:     sysPath,
			Subsystem:   string(subsystemNet),
			Driver:      string(driver),
			QMIEndpoint: endpoint,
			ControlPath: controlPath,
		})
	}
	return ports, nil
}

func isQCOMSoCNetworkDriver(driver kernelDriver) bool {
	return driver == driverBAMDMUX || driver == driverIPA
}

func qcomSoCEndpoint(sysPath string, driver kernelDriver) (QMIEndpoint, error) {
	switch driver {
	case driverIPA:
		return QMIEndpoint{Type: QMIEndpointEmbedded, InterfaceNumber: 1}, nil
	case driverBAMDMUX:
		portNumber, ok := qcomSoCDevPort(sysPath)
		if !ok {
			return QMIEndpoint{}, errors.New("BAM-DMUX dev_port is missing or invalid")
		}
		if portNumber < 0 || portNumber >= 8 {
			return QMIEndpoint{}, fmt.Errorf("BAM-DMUX dev_port %d is outside 0..7", portNumber)
		}
		return QMIEndpoint{
			Type:            QMIEndpointBAMDMUX,
			InterfaceNumber: uint32(portNumber),
			SIOPort:         uint16(bamDMUXSIOPort0 + portNumber),
		}, nil
	default:
		return QMIEndpoint{}, fmt.Errorf("driver %q is unsupported", driver)
	}
}

func qcomSoCDevPort(sysPath string) (int, bool) {
	for _, path := range []string{
		filepath.Join(sysPath, "dev_port"),
		filepath.Join(sysPath, "device", "dev_port"),
	} {
		if value, ok := readDecimalInt(path); ok {
			return value, true
		}
	}
	return 0, false
}

func driverDevicePath(deviceLink string, driver kernelDriver) string {
	path, err := filepath.EvalSymlinks(deviceLink)
	if err != nil {
		return ""
	}
	for {
		if linkedDriver(path) == driver {
			return path
		}
		parent := filepath.Dir(path)
		if parent == path {
			return ""
		}
		path = parent
	}
}

func hasQMIControlPort(ports []Port) bool {
	for _, port := range ports {
		if port.Type == PortQMI {
			return true
		}
	}
	return false
}

func firstQMIControlPath(ports []Port) string {
	for _, port := range ports {
		if port.Type == PortQMI {
			return port.Path
		}
	}
	return ""
}
