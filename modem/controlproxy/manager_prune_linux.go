package controlproxy

import "github.com/damonto/wwan-go/modem/contract"

// RemoveAbsent revokes ports missing from a complete discovery snapshot,
// including ports prepared for a modem that never finished initialization.
func (m *Manager) RemoveAbsent(devices []contract.Device) {
	type portKey struct {
		kind contract.PortType
		path string
	}
	present := make(map[portKey]bool)
	for _, device := range devices {
		for _, port := range device.Ports {
			present[portKey{port.Type, port.Path}] = true
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for kind, entries := range m.ports {
		for path := range entries {
			if !present[portKey{kind, path}] {
				m.removeLocked(contract.Port{Type: kind, Path: path})
			}
		}
	}
}
