package controlproxy

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/damonto/wwan-go/mbim"
	"github.com/damonto/wwan-go/modem/contract"
	"golang.org/x/sys/unix"
)

func TestSystemProxyHandoff(t *testing.T) {
	physical, simulation := net.Pipe()
	defer simulation.Close()
	var opens int
	m := Manager{
		socketPrefix: fmt.Sprintf("wwan-go-test-%d-", os.Getpid()),
		openDevice: func(path string) (io.ReadWriteCloser, error) {
			if path != "/dev/null" {
				t.Fatalf("opened %s", path)
			}
			opens++
			return physical, nil
		},
	}
	defer m.Close()
	addr := &net.UnixAddr{Net: "unix", Name: m.address(contract.PortQMI)}
	external, err := net.ListenUnix("unix", addr)
	if errors.Is(err, unix.EPERM) || errors.Is(err, unix.EACCES) {
		t.Skipf("private Unix listener unavailable: %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer external.Close()
	port := contract.Port{Type: contract.PortQMI, Path: "/dev/null"}
	if err = m.Prepare(t.Context(), port); err != nil {
		t.Fatal(err)
	}
	if m.listeners[contract.PortQMI] != nil || opens != 0 {
		t.Fatal("expected existing proxy to retain ownership")
	}
	alias := filepath.Join(t.TempDir(), "qmi")
	if err = os.Symlink(port.Path, alias); err != nil {
		t.Fatal(err)
	}
	aliasPort := contract.Port{Type: contract.PortQMI, Path: alias}
	if err = m.Prepare(t.Context(), aliasPort); err != nil {
		t.Fatal(err)
	}
	if err = external.Close(); err != nil {
		t.Fatal(err)
	}
	if err = m.Refresh(); err != nil {
		t.Fatal(err)
	}
	if m.listeners[contract.PortQMI] == nil || m.listeners[contract.PortMBIM] != nil {
		t.Fatal("expected only a QMI listener")
	}
	if _, err = m.lookup(contract.PortQMI, "/dev/zero"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unregistered node: %v", err)
	}
	first, err := m.lookup(contract.PortQMI, alias)
	if err != nil {
		t.Fatal(err)
	}
	second, err := m.lookup(contract.PortQMI, port.Path)
	if err != nil || second != first || opens != 1 {
		t.Fatalf("alias backend mismatch, opens=%d, err=%v", opens, err)
	}
	m.Remove(port)
	select {
	case <-first.Done():
		t.Fatal("closed device with remaining alias")
	default:
	}
	m.Remove(aliasPort)
	<-first.Done()
	if m.listeners[contract.PortQMI] != nil {
		t.Fatal("listener outlived its last device")
	}
}

type closingBackend struct{ close func() error }

func (b closingBackend) Done() <-chan struct{} { return nil }
func (b closingBackend) Close() error          { return b.close() }

func TestCloseReleasesSocketAfterDevice(t *testing.T) {
	m := Manager{socketPrefix: fmt.Sprintf("wwan-go-close-%d-", os.Getpid())}
	port := contract.Port{Type: contract.PortMBIM, Path: "/dev/null"}
	if err := m.Prepare(t.Context(), port); err != nil {
		if errors.Is(err, unix.EPERM) || errors.Is(err, unix.EACCES) {
			t.Skipf("private Unix listener unavailable: %v", err)
		}
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	ln := m.listeners[port.Type]
	if ln == nil {
		t.Fatal("test proxy did not acquire its private address")
	}
	addr := ln.Addr().(*net.UnixAddr)
	closeErr := errors.New("simulated device close error")
	m.ports[port.Type][port.Path].backend = closingBackend{func() error {
		replacement, err := net.ListenUnix("unix", addr)
		if err == nil {
			_ = replacement.Close()
		}
		if !errors.Is(err, unix.EADDRINUSE) {
			t.Errorf("binding during device shutdown: got %v, want EADDRINUSE", err)
		}
		return closeErr
	}}
	if err := m.Close(); !errors.Is(err, closeErr) {
		t.Fatalf("closing manager: got %v, want %v", err, closeErr)
	}
	replacement, err := net.ListenUnix("unix", addr)
	if err != nil {
		t.Fatalf("binding after shutdown: %v", err)
	}
	_ = replacement.Close()
}

func TestReplacementKeepsProtocolListener(t *testing.T) {
	dir := t.TempDir()
	port := contract.Port{Type: contract.PortQMI, Path: filepath.Join(dir, "control")}
	if err := os.Symlink("/dev/null", port.Path); err != nil {
		t.Fatal(err)
	}
	m := Manager{socketPrefix: fmt.Sprintf("wwan-go-replace-%d-", os.Getpid())}
	defer m.Close()
	if err := m.Prepare(t.Context(), port); err != nil {
		if errors.Is(err, unix.EPERM) || errors.Is(err, unix.EACCES) {
			t.Skip(err)
		}
		t.Fatal(err)
	}
	first := m.listeners[port.Type]
	if first == nil {
		t.Fatal("test proxy did not acquire its private address")
	}
	next := filepath.Join(dir, "new-control")
	if err := os.Symlink("/dev/zero", next); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(next, port.Path); err != nil {
		t.Fatal(err)
	}
	if err := m.Prepare(t.Context(), port); err != nil {
		t.Fatal(err)
	}
	if m.listeners[port.Type] != first {
		t.Fatal("replacing one device relinquished the protocol socket")
	}
	if _, err := m.lookup(port.Type, "/dev/null"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("old device still registered: %v", err)
	}
}

func TestClientDisconnect(t *testing.T) {
	header := mbimHeader(mbim.MessageTypeCommand, 1, 21)
	little.PutUint32(header[12:], 2)
	for _, tt := range []struct {
		name  string
		serve func(net.Conn, func(string) (backend, error)) error
		input []byte
		want  error
	}{
		{"QMI close", serveQMI, nil, nil},
		{"QMI truncated body", serveQMI, []byte{1, 11, 0}, io.ErrUnexpectedEOF},
		{"MBIM close", serveMBIM, nil, nil},
		{"MBIM truncated body", serveMBIM, header[:12], io.ErrUnexpectedEOF},
		{"MBIM missing fragment", serveMBIM, header, io.ErrUnexpectedEOF},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client, server := net.Pipe()
			defer server.Close()
			go func() {
				defer client.Close()
				if len(tt.input) != 0 {
					_, _ = client.Write(tt.input)
				}
			}()
			if err := tt.serve(server, nil); !errors.Is(err, tt.want) {
				t.Fatalf("serve() error = %v, want %v", err, tt.want)
			}
		})
	}
}
