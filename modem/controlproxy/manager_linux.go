// Package controlproxy shares discovered modem control ports with local clients.
package controlproxy

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/damonto/wwan-go/cdcwdm"
	"github.com/damonto/wwan-go/modem/contract"
	"golang.org/x/sys/unix"
)

type backend interface {
	Close() error
	Done() <-chan struct{}
}

type portEntry struct {
	path    string
	device  uint64
	backend backend
}

// portEntries maps discovered paths (including aliases) to physical devices.
type portEntries map[string]*portEntry

func (ports portEntries) byDevice(id uint64) *portEntry {
	for _, entry := range ports {
		if entry.device == id {
			return entry
		}
	}
	return nil
}

func (entries portEntries) remove(path string) {
	entry := entries[path]
	delete(entries, path)
	if entry == nil {
		return
	}
	for alias, other := range entries {
		if entry == other {
			entry.path = alias
			return
		}
	}
	if entry.backend != nil {
		if err := entry.backend.Close(); err != nil {
			slog.Debug("close modem control port", "device", entry.path, "error", err)
		}
	}
}

// Manager owns the listeners and device connections used by one modem registry.
// Its zero value is ready to use.
type Manager struct {
	mu          sync.Mutex
	closed      bool
	wg          sync.WaitGroup
	listeners   map[contract.PortType]*net.UnixListener
	ports       map[contract.PortType]portEntries
	connections map[*net.UnixConn]contract.PortType
	// Tests use private socket names and simulated control devices.
	socketPrefix string
	openDevice   func(string) (io.ReadWriteCloser, error)
}

func (m *Manager) address(kind contract.PortType) string {
	name := "qmi-proxy"
	if kind == contract.PortMBIM {
		name = "mbim-proxy"
	}
	return "@" + m.socketPrefix + name
}

// Prepare makes the protocol's proxy available for a discovered control port.
// If another process owns the socket, clients use that proxy instead.
func (m *Manager) Prepare(ctx context.Context, port contract.Port) error {
	if port.Type != contract.PortQMI && port.Type != contract.PortMBIM {
		return fmt.Errorf("unsupported control port type %v", port.Type)
	}
	device, err := characterDeviceID(port.Path)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return net.ErrClosed
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if m.ports == nil {
		m.ports = make(map[contract.PortType]portEntries)
		m.listeners = make(map[contract.PortType]*net.UnixListener)
		m.connections = make(map[*net.UnixConn]contract.PortType)
	}
	if m.ports[port.Type] == nil {
		m.ports[port.Type] = make(portEntries)
	}
	entries := m.ports[port.Type]
	if prev := entries[port.Path]; prev != nil && prev.device != device {
		entries.remove(port.Path)
	}
	if entries[port.Path] == nil {
		entry := entries.byDevice(device)
		if entry == nil {
			entry = &portEntry{path: port.Path, device: device}
		}
		entries[port.Path] = entry
	}
	return m.ensureListenerLocked(port.Type)
}

// Refresh starts serving registered ports when an external proxy exits, including on
// secondary ports that have no open client to report a disconnection.
func (m *Manager) Refresh() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil
	}
	var err error
	for kind, ports := range m.ports {
		if len(ports) != 0 {
			err = errors.Join(err, m.ensureListenerLocked(kind))
		}
	}
	return err
}

func (m *Manager) ensureListenerLocked(kind contract.PortType) error {
	if m.listeners[kind] != nil {
		return nil
	}
	// Binding elects one owner, even if a system proxy starts concurrently.
	// Keep all registrations so a later provider change also serves older ports.
	addr := m.address(kind)
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: addr, Net: "unix"})
	if errors.Is(err, unix.EADDRINUSE) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("listen on %s: %w", addr, err)
	}
	m.listeners[kind] = ln
	m.wg.Add(1)
	go m.accept(kind, ln)
	slog.Info("serving modem control proxy", "socket", addr)
	return nil
}

func (m *Manager) accept(kind contract.PortType, ln *net.UnixListener) {
	defer m.wg.Done()
	for {
		c, err := ln.AcceptUnix()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			// Keep ownership of the address while devices are open. Closing the
			// listener on a transient failure lets another proxy claim them.
			slog.Warn("accept modem proxy client", "socket", ln.Addr(), "error", err)
			time.Sleep(time.Second)
			continue
		}
		if !allowedPeer(c) {
			_ = c.Close()
			continue
		}
		m.mu.Lock()
		if m.closed || m.listeners[kind] != ln {
			m.mu.Unlock()
			_ = c.Close()
			return
		}
		m.connections[c] = kind
		m.wg.Add(1)
		m.mu.Unlock()
		go m.serve(kind, c)
	}
}

func (m *Manager) serve(kind contract.PortType, c *net.UnixConn) {
	defer m.wg.Done()
	defer func() {
		_ = c.Close()
		m.mu.Lock()
		delete(m.connections, c)
		m.mu.Unlock()
	}()
	lookup := func(path string) (backend, error) { return m.lookup(kind, path) }
	var err error
	if kind == contract.PortQMI {
		err = serveQMI(c, lookup)
	} else {
		err = serveMBIM(c, lookup)
	}
	if err != nil {
		slog.Debug("modem proxy client disconnected", "socket", c.LocalAddr(), "error", err)
	}
}

// A client may close between requests, and shutdown closes its socket locally.
func clientReadError(err error) error {
	if err == io.EOF || errors.Is(err, net.ErrClosed) {
		return nil
	}
	return err
}

func allowedPeer(c *net.UnixConn) bool {
	raw, err := c.SyscallConn()
	if err != nil {
		return false
	}
	var cred *unix.Ucred
	err = raw.Control(func(fd uintptr) { cred, _ = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED) })
	return err == nil && cred != nil && (cred.Uid == 0 || cred.Uid == uint32(os.Geteuid()))
}

func (m *Manager) lookup(kind contract.PortType, path string) (backend, error) {
	if !filepath.IsAbs(path) {
		return nil, os.ErrNotExist
	}
	device, err := characterDeviceID(path)
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, net.ErrClosed
	}
	entry := m.ports[kind].byDevice(device)
	if entry == nil || m.listeners[kind] == nil {
		return nil, os.ErrNotExist
	}
	if entry.backend != nil {
		select {
		case <-entry.backend.Done():
			_ = entry.backend.Close() // Join the disconnected device before reopening.
			entry.backend = nil
		default:
			return entry.backend, nil
		}
	}

	// Only open the registered node, even if a client supplied another alias.
	registered, err := characterDeviceID(entry.path)
	if err != nil {
		return nil, err
	}
	if registered != device {
		return nil, os.ErrNotExist
	}
	var dev io.ReadWriteCloser
	if m.openDevice != nil {
		dev, err = m.openDevice(entry.path)
	} else {
		dev, err = cdcwdm.Open(entry.path)
	}
	if err != nil {
		return nil, err
	}
	if kind == contract.PortQMI {
		entry.backend = newQMI(dev)
	} else {
		entry.backend = newMBIM(dev)
	}
	return entry.backend, nil
}

func characterDeviceID(path string) (uint64, error) {
	var st unix.Stat_t
	if err := unix.Stat(path, &st); err != nil {
		return 0, &os.PathError{Op: "stat", Path: path, Err: err}
	}
	if st.Mode&unix.S_IFMT != unix.S_IFCHR {
		return 0, fmt.Errorf("control port %s is not a character device", path)
	}
	return uint64(st.Rdev), nil
}

// Remove revokes a discovered path and closes its backend after its last alias disappears.
func (m *Manager) Remove(port contract.Port) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.removeLocked(port)
}

func (m *Manager) removeLocked(port contract.Port) {
	entries := m.ports[port.Type]
	entries.remove(port.Path)
	if len(entries) == 0 && m.listeners[port.Type] != nil {
		_ = m.listeners[port.Type].Close()
		delete(m.listeners, port.Type)
		for client, kind := range m.connections {
			if kind == port.Type {
				_ = client.Close()
			}
		}
	}
}

// Close stops accepting clients, interrupts active I/O, and waits for the proxy to exit.
func (m *Manager) Close() error {
	m.mu.Lock()
	m.closed = true
	var err error
	for c := range m.connections {
		_ = c.Close()
	}
	// Release the devices before making their well-known socket names available.
	for _, entries := range m.ports {
		for _, entry := range entries {
			if entry.backend != nil {
				err = errors.Join(err, entry.backend.Close())
				entry.backend = nil // Other aliases share this entry.
			}
		}
	}
	clear(m.ports)
	for _, ln := range m.listeners {
		err = errors.Join(err, ln.Close())
	}
	clear(m.listeners)
	m.mu.Unlock()
	m.wg.Wait()
	return err
}
