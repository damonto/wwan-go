package modem

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
)

type blockingSession struct {
	lifecycleSession
	started chan struct{}
}

func (s *blockingSession) wait(ctx context.Context) error {
	close(s.started)
	<-ctx.Done()
	return ctx.Err()
}

func (s *blockingSession) Stats(ctx context.Context) (BearerStats, error) {
	return BearerStats{}, s.wait(ctx)
}

func (s *blockingSession) Watch(ctx context.Context) (<-chan Result[BearerEvent], error) {
	return nil, s.wait(ctx)
}

func (s *blockingSession) Disconnect(ctx context.Context) error {
	return s.wait(ctx)
}

func TestBearerCloseCancelsCommands(t *testing.T) {
	for _, tt := range []struct {
		name string
		run  func(context.Context, *Bearer) error
	}{
		{name: "statistics", run: func(ctx context.Context, b *Bearer) error {
			_, err := b.Stats(ctx)
			return err
		}},
		{name: "watch setup", run: func(ctx context.Context, b *Bearer) error {
			_, err := b.Watch(ctx)
			return err
		}},
		{name: "disconnect", run: func(ctx context.Context, b *Bearer) error {
			return b.Disconnect(ctx)
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				session := &blockingSession{started: make(chan struct{})}
				session.value.Connected = true
				m := newModem(Port{Type: PortQMI}, AccessDirect, &lifecycleBackend{})
				b, err := m.registerBearer(t.Context(), session)
				if err != nil {
					t.Fatal(err)
				}
				result := make(chan error, 1)
				go func() { result <- tt.run(t.Context(), b) }()
				<-session.started
				if info := b.Info(); info.ID != 1 || !info.Connected {
					t.Fatalf("Info during command = %+v", info)
				}
				// A second command can abandon its wait independently.
				ctx, cancel := context.WithCancel(t.Context())
				queued := make(chan error, 1)
				go func() { queued <- b.Disconnect(ctx) }()
				synctest.Wait()
				cancel()
				if err := <-queued; !errors.Is(err, context.Canceled) {
					t.Fatalf("queued Disconnect error = %v, want cancellation", err)
				}

				closed := make(chan error, 3)
				go func() { closed <- b.Close() }()
				go func() { closed <- b.Close() }()
				go func() { closed <- m.Close() }()
				if err := <-result; !errors.Is(err, context.Canceled) {
					t.Fatalf("command error = %v, want cancellation", err)
				}
				for range cap(closed) {
					if err := <-closed; err != nil {
						t.Fatal(err)
					}
				}
				if session.closeCount != 1 || len(m.Bearers()) != 0 {
					t.Fatalf("session closed %d times, %d remaining bearers", session.closeCount, len(m.Bearers()))
				}
				if _, err := b.Stats(t.Context()); !errors.Is(err, ErrClosed) {
					t.Fatalf("Stats after Close error = %v, want ErrClosed", err)
				}
			})
		})
	}
}

type errorCloseSession struct {
	lifecycleSession
	err error
}

func (s *errorCloseSession) Close() error {
	return errors.Join(s.err, s.lifecycleSession.Close())
}

func TestBearerCloseRetiresSessionAfterError(t *testing.T) {
	m := newModem(Port{Type: PortMBIM}, AccessDirect, &lifecycleBackend{})
	session := &errorCloseSession{err: errors.New("remote cleanup failed")}
	b, err := m.registerBearer(t.Context(), session)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := b.Close(); !errors.Is(err, session.err) {
			t.Fatalf("Close error = %v, want %v", err, session.err)
		}
	}
	if session.closeCount != 1 || len(m.Bearers()) != 0 {
		t.Fatalf("session closed %d times, %d remaining bearers", session.closeCount, len(m.Bearers()))
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestBearerDisconnectRetry(t *testing.T) {
	m := newModem(Port{Type: PortMBIM}, AccessDirect, &lifecycleBackend{})
	rejected := errors.New("disconnect rejected")
	session := &lifecycleSession{
		value:                    BearerInfo{Connected: true},
		disconnectErr:            rejected,
		disconnectKeepsConnected: true,
	}
	b, err := m.registerBearer(t.Context(), session)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Disconnect(canceledContext()); !errors.Is(err, context.Canceled) || session.closeCount != 0 {
		t.Fatalf("canceled Disconnect error = %v, backend calls = %d, want cancellation without a call", err, session.closeCount)
	}
	if err := b.Disconnect(t.Context()); !errors.Is(err, rejected) {
		t.Fatalf("Disconnect error = %v, want %v", err, rejected)
	}
	if _, err := b.Stats(t.Context()); err != nil {
		t.Fatalf("Stats after retryable error: %v", err)
	}
	session.disconnectErr = nil
	if err := b.Disconnect(t.Context()); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	if session.closeCount != 2 || len(m.Bearers()) != 0 {
		t.Fatalf("got %d session calls and %d remaining bearers, want 2 and 0", session.closeCount, len(m.Bearers()))
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
}

type retainedSession struct{ lifecycleSession }

func (*retainedSession) Closed() bool { return false }

func TestBearerDisconnectKeepsOwnedInactiveSession(t *testing.T) {
	m := newModem(Port{Type: PortMBIM}, AccessDirect, &lifecycleBackend{})
	s := &retainedSession{}
	s.disconnectErr = errors.New("disconnect rejected")
	b, err := m.registerBearer(t.Context(), s)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Disconnect(t.Context()); !errors.Is(err, s.disconnectErr) {
		t.Fatal(err)
	}
	if _, ok := m.Bearer(b.id); !ok {
		t.Fatal("lost the session before local cleanup")
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	if s.closeCount != 2 {
		t.Fatalf("got %d calls, want Disconnect and Close", s.closeCount)
	}
}
