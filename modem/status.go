package modem

import (
	"context"

	"github.com/damonto/wwan-go/modem/contract"
)

// Status returns the modem state and the number of locally owned bearers.
func (m *Modem) Status(ctx context.Context) (Status, error) {
	b, err := m.currentBackend()
	if err != nil {
		return Status{}, err
	}
	status, err := b.Status(ctx)
	if err != nil {
		return Status{}, err
	}
	status.OwnBearers, _ = m.bearerSnapshot()
	return status, nil
}

func (m *Modem) bearerSnapshot() (int, <-chan struct{}) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.bearers), m.bearersChanged
}

func (m *Modem) notifyBearersChangedLocked() {
	// Closing broadcasts to every watcher; replacing the channel arms the next change.
	close(m.bearersChanged)
	m.bearersChanged = make(chan struct{})
}

// WatchStatus includes changes to locally owned bearers between modem reports.
func (m *Modem) WatchStatus(ctx context.Context) (<-chan Result[Status], error) {
	b, err := m.currentBackend()
	if err != nil {
		return nil, err
	}
	ctx, cancel := withLifetime(ctx, m.lifetime)
	stream, err := b.WatchStatus(ctx)
	if err != nil {
		cancel()
		return nil, err
	}
	out := make(chan Result[Status], 16)
	go func() {
		defer close(out)
		defer cancel()
		var current Status
		// Arm the change notification only after the first modem report.
		var changed <-chan struct{}
		for {
			select {
			case <-ctx.Done():
				return
			case <-changed:
				count, next := m.bearerSnapshot()
				changed = next
				if current.OwnBearers == count {
					continue
				}
				current.OwnBearers = count
				if !contract.SendStreamResult(ctx, out, Result[Status]{Value: current}) {
					return
				}
			case result, ok := <-stream:
				if !ok {
					return
				}
				result.Value.OwnBearers, changed = m.bearerSnapshot()
				if !contract.SendStreamResult(ctx, out, result) || result.Err != nil {
					return
				}
				current = result.Value
			}
		}
	}()
	return out, nil
}
