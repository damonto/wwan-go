package mbim

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"testing/synctest"

	mbimproto "github.com/damonto/wwan-go/mbim"
)

type staleSessionClient struct {
	states        map[uint32]mbimproto.ActivationState
	contexts      map[uint32]mbimproto.ContextType
	maximum       uint32
	queryErrors   map[uint32]error
	disconnectErr error
	disconnected  []uint32
}

func (c *staleSessionClient) DeviceCaps(context.Context) (mbimproto.DeviceCapsInfo, error) {
	return mbimproto.DeviceCapsInfo{MaxSessions: c.maximum}, nil
}

func (c *staleSessionClient) QueryConnect(_ context.Context, sessionID mbimproto.SessionID) (mbimproto.ConnectInfo, error) {
	id := uint32(sessionID)
	contextType := mbimproto.ContextTypeInternet
	if value, ok := c.contexts[id]; ok {
		contextType = value
	}
	return mbimproto.ConnectInfo{ActivationState: c.states[id], ContextType: contextType}, c.queryErrors[id]
}

func (c *staleSessionClient) SetConnect(_ context.Context, cfg mbimproto.ConnectConfig) (mbimproto.ConnectInfo, error) {
	id := uint32(cfg.SessionID)
	c.disconnected = append(c.disconnected, id)
	if c.disconnectErr != nil {
		return mbimproto.ConnectInfo{}, c.disconnectErr
	}
	delete(c.states, id)
	return mbimproto.ConnectInfo{ActivationState: mbimproto.ActivationStateDeactivated}, nil
}

func TestSessionAllocation(t *testing.T) {
	backend := New(nil, "/dev/test")
	client := &staleSessionClient{maximum: 3}
	first, err := backend.reserveSession(t.Context(), client, nil, internetSession)
	if err != nil || first != 0 {
		t.Fatalf("first reserve = (%d, %v), want (0, nil)", first, err)
	}
	second, err := backend.reserveSession(t.Context(), client, nil, internetSession)
	if err != nil || second != 1 {
		t.Fatalf("second reserve = (%d, %v), want (1, nil)", second, err)
	}
	requested := uint32(1)
	if _, err := backend.reserveSession(t.Context(), client, &requested, internetSession); err == nil {
		t.Fatal("reserving used ID error = nil, want non-nil")
	}
	backend.releaseSession(first)
	reused, err := backend.reserveSession(t.Context(), client, nil, internetSession)
	if err != nil || reused != 0 {
		t.Fatalf("reused reserve = (%d, %v), want (0, nil)", reused, err)
	}
}

func TestSessionAllocationDisconnectError(t *testing.T) {
	b := New(nil, "/dev/test")
	client := &staleSessionClient{
		maximum:       4,
		states:        map[uint32]mbimproto.ActivationState{3: mbimproto.ActivationStateActivated},
		disconnectErr: context.DeadlineExceeded,
	}
	_, err := b.reserveSession(t.Context(), client, nil, internetSession)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("reserveSession() error = %v, want deadline exceeded", err)
	}
	if want := "disconnecting Internet session 3: context deadline exceeded"; err.Error() != want {
		t.Errorf("reserveSession() error = %q, want %q", err, want)
	}
}

func TestExplicitInternetIDLimitsFirstConnectionCleanup(t *testing.T) {
	backend := New(nil, "/dev/test")
	client := &staleSessionClient{
		maximum: 3,
		states: map[uint32]mbimproto.ActivationState{
			0: mbimproto.ActivationStateActivated,
			2: mbimproto.ActivationStateActivated,
		},
	}
	requested := uint32(0)
	id, err := backend.reserveSession(t.Context(), client, &requested, internetSession)
	if err != nil || id != 0 {
		t.Fatalf("reserve = (%d, %v), want (0, nil)", id, err)
	}
	if !reflect.DeepEqual(client.disconnected, []uint32{0}) {
		t.Fatalf("disconnected sessions = %v, want only ID 0", client.disconnected)
	}
}

func TestCleanupStaleSessions(t *testing.T) {
	tests := []struct {
		name             string
		client           *staleSessionClient
		wantDisconnected []uint32
		wantErr          bool
	}{
		{
			name: "disconnects only confirmed active sessions",
			client: &staleSessionClient{states: map[uint32]mbimproto.ActivationState{
				0: mbimproto.ActivationStateActivated,
				1: mbimproto.ActivationStateDeactivated,
				2: mbimproto.ActivationStateActivating,
				3: mbimproto.ActivationStateDeactivating,
			}},
			wantDisconnected: []uint32{0, 2, 3},
		},
		{
			name: "preserves IMS and other active contexts",
			client: &staleSessionClient{
				states: map[uint32]mbimproto.ActivationState{
					0: mbimproto.ActivationStateActivated,
					1: mbimproto.ActivationStateActivated,
					2: mbimproto.ActivationStateActivating,
				},
				contexts: map[uint32]mbimproto.ContextType{
					1: mbimproto.ContextTypeIMS,
					2: mbimproto.ContextTypeNone,
				},
			},
			wantDisconnected: []uint32{0},
		},
		{
			name: "ignores context not activated",
			client: &staleSessionClient{
				states:      map[uint32]mbimproto.ActivationState{},
				queryErrors: map[uint32]error{0: mbimproto.StatusContextNotActivated},
			},
		},
		{
			name: "returns query error",
			client: &staleSessionClient{
				states:      map[uint32]mbimproto.ActivationState{},
				queryErrors: map[uint32]error{0: errors.New("transport stopped")},
			},
			wantErr: true,
		},
		{
			name: "returns disconnect error",
			client: &staleSessionClient{
				states:        map[uint32]mbimproto.ActivationState{0: mbimproto.ActivationStateActivated},
				disconnectErr: errors.New("disconnect rejected"),
			},
			wantDisconnected: []uint32{0},
			wantErr:          true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := cleanupStaleInternetSessions(t.Context(), tt.client, 0, 4, nil)
			if (err != nil) != tt.wantErr {
				t.Fatalf("cleanupStaleInternetSessions() error = %v, wantErr %t", err, tt.wantErr)
			}
			if !reflect.DeepEqual(tt.client.disconnected, tt.wantDisconnected) {
				t.Fatalf("disconnected sessions = %v, want %v", tt.client.disconnected, tt.wantDisconnected)
			}
		})
	}
}

type blockedSessionClient struct {
	staleSessionClient
	started chan struct{}
}

func (c *blockedSessionClient) DeviceCaps(ctx context.Context) (mbimproto.DeviceCapsInfo, error) {
	close(c.started)
	<-ctx.Done()
	return mbimproto.DeviceCapsInfo{}, ctx.Err()
}

func TestSessionReservationDoesNotBlockRelease(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := New(nil, "/dev/test")
		client := &blockedSessionClient{started: make(chan struct{})}
		b.slots = map[uint32]sessionSlot{0: sessionReserved}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		pending := make(chan error, 1)
		go func() {
			_, err := b.reserveSession(ctx, client, nil, imsSession)
			pending <- err
		}()
		<-client.started
		b.releaseSession(0)
		if len(b.slots) != 0 {
			t.Fatal("release retained the slot")
		}

		queued, stop := context.WithCancel(t.Context())
		result := make(chan error, 1)
		go func() {
			_, err := b.reserveSession(queued, client, nil, internetSession)
			result <- err
		}()
		synctest.Wait()
		stop()
		if err := <-result; !errors.Is(err, context.Canceled) {
			t.Fatalf("queued reservation: %v", err)
		}
		cancel()
		if err := <-pending; !errors.Is(err, context.Canceled) {
			t.Fatalf("in-flight reservation: %v", err)
		}
	})
}
