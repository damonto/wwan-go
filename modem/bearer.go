package modem

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"sync"
)

// DisconnectAll disconnects each bearer owned at the start of the call.
func (m *Modem) DisconnectAll(ctx context.Context) error {
	var errs []error
	for _, bearer := range m.Bearers() {
		errs = append(errs, bearer.Disconnect(ctx))
	}
	return errors.Join(errs...)
}

// Bearers returns the current bearers ordered by ID.
func (m *Modem) Bearers() []*Bearer {
	m.mu.RLock()
	bearers := make([]*Bearer, 0, len(m.bearers))
	for _, bearer := range m.bearers {
		bearers = append(bearers, bearer)
	}
	m.mu.RUnlock()
	slices.SortFunc(bearers, func(a, b *Bearer) int {
		return cmp.Compare(a.id, b.id)
	})
	return bearers
}

// Bearer looks up a currently owned session by its local ID.
func (m *Modem) Bearer(id uint64) (*Bearer, bool) {
	m.mu.RLock()
	bearer, ok := m.bearers[id]
	m.mu.RUnlock()
	return bearer, ok
}

func (m *Modem) removeBearer(id uint64) {
	m.mu.Lock()
	if _, exists := m.bearers[id]; exists {
		delete(m.bearers, id)
		m.notifyBearersChangedLocked()
	}
	m.mu.Unlock()
}

// Bearer owns one modem-side packet data session.
type Bearer struct {
	id       uint64
	modem    *Modem
	session  sessionBackend
	lifetime context.Context
	cancel   context.CancelFunc

	// Serialize commands that use or release the session ID. Close cancels
	// the lifetime before waiting for a command to relinquish the ID.
	command   chan struct{}
	closed    bool // protected by command
	closeOnce sync.Once
	closeErr  error
}

func newBearer(m *Modem, id uint64, session sessionBackend) *Bearer {
	lifetime, cancel := context.WithCancel(m.lifetime)
	return &Bearer{
		id:       id,
		modem:    m,
		session:  session,
		lifetime: lifetime,
		cancel:   cancel,
		command:  make(chan struct{}, 1),
	}
}

// Info returns a snapshot with the local bearer ID.
func (b *Bearer) Info() BearerInfo {
	if b.session == nil {
		return BearerInfo{ID: b.id}
	}
	info := b.session.Info()
	info.ID = b.id
	return info
}

func (b *Bearer) acquire(ctx context.Context) error {
	if b.session == nil || b.lifetime.Err() != nil {
		return ErrClosed
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-b.lifetime.Done():
		return ErrClosed
	case b.command <- struct{}{}:
		if b.lifetime.Err() != nil {
			b.release()
			return ErrClosed
		}
		// Cancellation and admission can become ready simultaneously.
		if err := ctx.Err(); err != nil {
			b.release()
			return err
		}
		return nil
	}
}

func (b *Bearer) release() { <-b.command }

// Stats reads packet counters for the active session.
func (b *Bearer) Stats(ctx context.Context) (BearerStats, error) {
	if err := b.acquire(ctx); err != nil {
		return BearerStats{}, err
	}
	defer b.release()
	ctx, cancel := withLifetime(ctx, b.lifetime)
	defer cancel()
	return b.session.Stats(ctx)
}

// Watch forwards session updates until the caller cancels or the bearer closes.
func (b *Bearer) Watch(ctx context.Context) (<-chan Result[BearerEvent], error) {
	if err := b.acquire(ctx); err != nil {
		return nil, err
	}
	defer b.release()
	return startStream(ctx, b.lifetime, b.session.Watch, func(event *BearerEvent) {
		event.Info.ID = b.id
	})
}

// Disconnect leaves a still-connected session available for retry on error.
func (b *Bearer) Disconnect(ctx context.Context) error {
	if err := b.acquire(ctx); err != nil {
		if errors.Is(err, ErrClosed) {
			return nil
		}
		return err
	}
	defer b.release()
	ctx, cancel := withLifetime(ctx, b.lifetime)
	defer cancel()
	err := b.session.Disconnect(ctx)
	if err == nil || b.sessionClosed() {
		b.retire()
	}
	return err
}

// A network indication may change Connected between Disconnect and Info.
// Prefer the backend's final ownership state when it is available.
func (b *Bearer) sessionClosed() bool {
	if s, ok := b.session.(interface{ Closed() bool }); ok {
		return s.Closed()
	}
	return !b.session.Info().Connected
}

// Close cancels pending commands and releases the bearer even if the
// underlying session cannot be disconnected cleanly. Repeated calls
// return the same result.
func (b *Bearer) Close() error {
	if b.session == nil {
		return nil
	}
	b.closeOnce.Do(func() {
		b.cancel()
		b.command <- struct{}{}
		defer b.release()
		if !b.closed {
			b.closeErr = b.session.Close()
			b.retire()
		}
	})
	return b.closeErr
}

// retire is called while holding command after terminal session cleanup.
func (b *Bearer) retire() {
	b.closed = true
	b.cancel()
	b.modem.removeBearer(b.id)
}
