package mbim

import (
	"context"
	"errors"
	"os"
	"path/filepath"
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
	return mbimproto.ConnectInfo{SessionID: sessionID, ActivationState: c.states[id], ContextType: contextType}, c.queryErrors[id]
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
	backend := New(nil, "")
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

func TestRecoveryDisconnectError(t *testing.T) {
	b := New(nil, "")
	client := &staleSessionClient{
		maximum:       4,
		states:        map[uint32]mbimproto.ActivationState{3: mbimproto.ActivationStateActivated},
		disconnectErr: context.DeadlineExceeded,
	}
	err := b.recoverInternetSession(t.Context(), client, 3)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("recoverInternetSession() error = %v, want deadline exceeded", err)
	}
	if want := "disconnecting Internet session 3: context deadline exceeded"; err.Error() != want {
		t.Errorf("recoverInternetSession() error = %q, want %q", err, want)
	}
}

func TestExplicitInternetSessionRecovery(t *testing.T) {
	backend := New(nil, "")
	client := &staleSessionClient{
		maximum: 3,
		states: map[uint32]mbimproto.ActivationState{
			0: mbimproto.ActivationStateActivated,
			2: mbimproto.ActivationStateActivated,
		},
	}
	requested := uint32(0)
	if _, err := backend.reserveSession(t.Context(), client, &requested, internetSession); err == nil {
		t.Fatal("reserved an active session")
	}
	if err := backend.recoverInternetSession(t.Context(), client, requested); err != nil {
		t.Fatal(err)
	}
	id, err := backend.reserveSession(t.Context(), client, &requested, internetSession)
	if err != nil || id != 0 {
		t.Fatalf("reserve = (%d, %v), want (0, nil)", id, err)
	}
	if !reflect.DeepEqual(client.disconnected, []uint32{0}) {
		t.Fatalf("disconnected sessions = %v, want only ID 0", client.disconnected)
	}
}

func TestSharedSessionOwnership(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	device := filepath.Join(root, "control")
	if err := os.WriteFile(device, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("control", "alias"); err != nil {
		t.Fatal(err)
	}
	first, second := New(nil, device), New(nil, "alias")
	t.Cleanup(func() {
		first.Close()
		second.Close()
	})
	client := &staleSessionClient{maximum: 2, states: make(map[uint32]mbimproto.ActivationState)}
	ctx := t.Context()
	id, err := first.reserveSession(ctx, client, nil, internetSession)
	if err != nil || id != 0 {
		t.Fatalf("first reservation = %d, %v", id, err)
	}
	second.releaseSession(id)
	if err := second.recoverInternetSession(ctx, client, id); err == nil {
		t.Fatal("recovery accepted a locally reserved ID")
	}
	next, err := second.reserveSession(ctx, client, nil, internetSession)
	if err != nil || next != 1 {
		t.Fatalf("second reservation before activation = %d, %v", next, err)
	}
	second.releaseSession(next)
	client.states[id] = mbimproto.ActivationStateActivated
	next, err = second.reserveSession(ctx, client, nil, internetSession)
	if err != nil || next != 1 || len(client.disconnected) != 0 {
		t.Fatalf("second reservation after activation = %d, %v, disconnected %v", next, err, client.disconnected)
	}
	first.releaseSession(id)
	client.contexts = map[uint32]mbimproto.ContextType{id: mbimproto.ContextTypeIMS}
	if err := second.recoverInternetSession(ctx, client, id); err == nil || len(client.disconnected) != 0 {
		t.Fatalf("recovering IMS returned %v, disconnected %v", err, client.disconnected)
	}
	second.releaseSession(next)
}

func TestRecoveryPreservesFormerIMS(t *testing.T) {
	device := t.TempDir()
	owner, other := New(nil, device), New(nil, device)
	defer owner.Close()
	defer other.Close()
	client := &staleSessionClient{maximum: 2, states: make(map[uint32]mbimproto.ActivationState)}
	ims, err := owner.openIMSPDN(t.Context(), client, func(_ context.Context, cfg mbimproto.IMSPDNConfig) (imsPDN, error) {
		client.states[uint32(cfg.SessionID)] = mbimproto.ActivationStateActivated
		return &testIMSPDN{id: cfg.SessionID, close: func() error { return context.DeadlineExceeded }}, nil
	}, mbimproto.IMSPDNConfig{})
	if err != nil {
		t.Fatal(err)
	}
	if err := owner.Close(); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("closing IMS owner = %v", err)
	}
	if err := ims.Close(); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("closing already released IMS = %v", err)
	}
	if err := other.recoverInternetSession(t.Context(), client, uint32(ims.Info().SessionID)); err == nil || len(client.disconnected) != 0 {
		t.Fatalf("recovering active former IMS = %v, disconnected %v", err, client.disconnected)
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
		b := New(nil, "")
		client := &blockedSessionClient{started: make(chan struct{})}
		b.allocation.slots[0] = sessionSlot{owner: b, kind: internetSession}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		pending := make(chan error, 1)
		go func() {
			_, err := b.reserveSession(ctx, client, nil, imsSession)
			pending <- err
		}()
		<-client.started
		b.releaseSession(0)
		if len(b.allocation.slots) != 0 {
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
