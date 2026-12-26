package controlproxy

import (
	"testing"

	"github.com/damonto/wwan-go/modem/contract"
)

type countedBackend struct{ closes int }

func (b *countedBackend) Done() <-chan struct{} { return nil }

func (b *countedBackend) Close() error {
	b.closes++
	return nil
}

func TestRemoveAbsentRetainsRegisteredAliases(t *testing.T) {
	first, second := new(countedBackend), new(countedBackend)
	shared := &portEntry{path: "/dev/qmi-a", backend: first}
	manager := Manager{
		ports: map[contract.PortType]portEntries{
			contract.PortQMI:  {"/dev/qmi-a": shared, "/dev/qmi-b": shared},
			contract.PortMBIM: {"/dev/mbim": {path: "/dev/mbim", backend: second}},
		},
	}
	manager.RemoveAbsent([]contract.Device{{Ports: []contract.Port{{Type: contract.PortQMI, Path: "/dev/qmi-b"}}}})
	if first.closes != 0 || second.closes != 1 || shared.path != "/dev/qmi-b" {
		t.Fatalf("QMI closes=%d, remaining path=%q, MBIM closes=%d", first.closes, shared.path, second.closes)
	}
	manager.RemoveAbsent(nil)
	if err := manager.Close(); err != nil {
		t.Fatal(err)
	}
	if first.closes != 1 || second.closes != 1 {
		t.Fatalf("closed QMI backend %d times and MBIM backend %d times", first.closes, second.closes)
	}
}
