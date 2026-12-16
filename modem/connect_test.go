package modem

import (
	"context"
	"errors"
	"testing"
	"time"
)

type lateActivationBackend struct {
	connectBackend
	started chan struct{}
}

func (b *lateActivationBackend) Connect(ctx context.Context, _ ConnectConfig) (sessionBackend, error) {
	close(b.started)
	// The modem accepted activation just as the caller canceled the request.
	<-ctx.Done()
	return b.session, nil
}

func (b *lateActivationBackend) Close() error {
	if b.session.Info().Connected {
		return errors.New("backend closed before session rollback")
	}
	return nil
}

func TestConnectRollsBackLateActivation(t *testing.T) {
	for _, tt := range []struct {
		name       string
		closeModem bool
		wantErr    error
	}{
		{name: "caller cancellation", wantErr: context.Canceled},
		{name: "modem shutdown", closeModem: true, wantErr: ErrClosed},
	} {
		t.Run(tt.name, func(t *testing.T) {
			b := &lateActivationBackend{
				connectBackend: connectBackend{
					power:   PowerStateOn,
					network: NetworkStatus{Registration: RegistrationHome, PacketService: PacketServiceAttached},
					session: &lifecycleSession{value: BearerInfo{Connected: true}},
				},
				started: make(chan struct{}),
			}
			m := newModem(Port{Type: PortQMI, Path: "/dev/test"}, AccessDirect, b)
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			result := make(chan error, 1)
			go func() {
				_, err := m.Connect(ctx, ConnectConfig{Interface: "wwan0"})
				result <- err
			}()
			select {
			case <-b.started:
			case err := <-result:
				t.Fatalf("Connect returned before activation: %v", err)
			}
			if tt.closeModem {
				if err := m.Close(); err != nil {
					t.Fatal(err)
				}
				if ctx.Err() != nil {
					t.Fatal("modem shutdown waited for caller timeout")
				}
			} else {
				cancel()
			}
			if err := <-result; !errors.Is(err, tt.wantErr) {
				t.Fatalf("Connect error = %v, want %v", err, tt.wantErr)
			}
			if len(m.Bearers()) != 0 || b.session.closeCount != 1 {
				t.Fatalf("bearer count = %d, session close count = %d, want 0 and 1", len(m.Bearers()), b.session.closeCount)
			}
			if err := m.Close(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
