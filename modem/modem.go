package modem

import (
	"context"
	"errors"
	"sync"
)

// Modem is one opened QMI or MBIM control node.
type Modem struct {
	mu             sync.RWMutex
	backend        backend
	clients        clientOpeners
	port           Port
	access         Access
	closed         bool
	lifetime       context.Context
	cancel         context.CancelFunc
	bearers        map[uint64]*Bearer
	bearersChanged chan struct{}
	nextID         uint64
	connects       sync.WaitGroup
	closeOnce      sync.Once
	closeErr       error
}

func newModem(port Port, access Access, b backend) *Modem {
	lifetime, cancel := context.WithCancel(context.Background())
	return &Modem{
		backend: b,
		clients: clientOpeners{
			openQMI:  openQMIClient,
			openMBIM: openMBIMClient,
		},
		port:           port,
		access:         access,
		lifetime:       lifetime,
		cancel:         cancel,
		bearers:        make(map[uint64]*Bearer),
		bearersChanged: make(chan struct{}),
	}
}

// Port returns the control port opened by the modem.
func (m *Modem) Port() Port { return m.port }

// Protocol returns the control protocol carried by the opened port.
func (m *Modem) Protocol() Protocol { return m.port.Protocol() }

// Access returns the resolved direct or proxy access method.
func (m *Modem) Access() Access { return m.access }

// Close cancels pending connections and watches, then releases owned sessions
// and the backend. Independently opened protocol clients remain caller-owned.
func (m *Modem) Close() error {
	m.closeOnce.Do(func() {
		m.mu.Lock()
		m.closed = true
		m.cancel()
		bearers := make([]*Bearer, 0, len(m.bearers))
		for _, bearer := range m.bearers {
			bearers = append(bearers, bearer)
		}
		m.bearers = nil
		b := m.backend
		m.backend = nil
		m.mu.Unlock()

		var errs []error
		for _, bearer := range bearers {
			errs = append(errs, bearer.Close())
		}
		// Keep the backend available to roll back late session activations.
		m.connects.Wait()
		if b != nil {
			errs = append(errs, b.Close())
		}
		m.closeErr = errors.Join(errs...)
	})
	return m.closeErr
}

func (m *Modem) currentBackend() (backend, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.closed || m.backend == nil {
		return nil, ErrClosed
	}
	return m.backend, nil
}

func (m *Modem) Info(ctx context.Context) (Info, error) {
	b, err := m.currentBackend()
	if err != nil {
		return Info{}, err
	}
	return b.Info(ctx)
}

// withLifetime cancels a caller's operation when its owner closes, including
// during synchronous watch setup. The caller must release the registration.
func withLifetime(ctx, lifetime context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(lifetime, cancel)
	if lifetime.Err() != nil {
		cancel()
	}
	return ctx, func() {
		stop()
		cancel()
	}
}
