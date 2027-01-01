package mbim

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	mbimproto "github.com/damonto/wwan-go/mbim"
	"github.com/damonto/wwan-go/modem/contract"
)

type testIMSPDN struct {
	id    mbimproto.SessionID
	close func() error
}

func (s *testIMSPDN) Info() mbimproto.IMSPDNInfo {
	return mbimproto.IMSPDNInfo{SessionID: s.id}
}

func (s *testIMSPDN) Close() error { return s.close() }

func TestInternetAndIMSShareSessionIDs(t *testing.T) {
	for _, tt := range []struct {
		name     string
		imsFirst bool
	}{{"IMS first", true}, {"Internet first", false}} {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			backend := New(nil, "")
			client := &staleSessionClient{
				maximum: 3,
				states: map[uint32]mbimproto.ActivationState{
					0: mbimproto.ActivationStateActivated,
				},
			}
			// Some modems report the IMS ID with no context type, and others
			// report the wrong type. In both cases the reservation is authoritative.
			openIMS := func(_ context.Context, cfg mbimproto.IMSPDNConfig) (imsPDN, error) {
				id := uint32(cfg.SessionID)
				client.states[id] = mbimproto.ActivationStateActivated
				return &testIMSPDN{id: cfg.SessionID, close: func() error {
					delete(client.states, id)
					return nil
				}}, nil
			}
			connectInternet := func() {
				t.Helper()
				requested := uint32(0)
				if err := backend.recoverInternetSession(ctx, client, requested); err != nil {
					t.Fatal(err)
				}
				id, err := backend.reserveSession(ctx, client, &requested, internetSession)
				if err != nil || id != 0 {
					t.Fatalf("Internet acquired (%d, %v), want (0, nil)", id, err)
				}
			}
			if !tt.imsFirst {
				connectInternet()
			}
			ims, err := backend.openIMSPDN(ctx, client, openIMS, mbimproto.IMSPDNConfig{})
			if err != nil || ims.Info().SessionID != 1 {
				t.Fatalf("open IMS session = (%v, %v), want ID 1", ims, err)
			}
			if tt.imsFirst {
				if len(client.disconnected) != 0 {
					t.Fatalf("IMS startup disconnected Internet sessions %v", client.disconnected)
				}
				connectInternet()
			}
			if !slices.Equal(client.disconnected, []uint32{0}) {
				t.Fatalf("startup disconnected %v, want only stale Internet ID 0", client.disconnected)
			}
			id, err := backend.reserveSession(ctx, client, nil, internetSession)
			if err != nil || id != 2 {
				t.Fatalf("second Internet session acquired (%d, %v), want (2, nil)", id, err)
			}
			if err := ims.Close(); err != nil {
				t.Fatal(err)
			}
			if err := ims.Close(); err != nil {
				t.Fatal(err)
			}
			id, err = backend.reserveSession(ctx, client, nil, internetSession)
			if err != nil || id != 1 {
				t.Fatalf("Internet after IMS close acquired (%d, %v), want (1, nil)", id, err)
			}
		})
	}
}

func TestIMSReservationAfterFailedActivation(t *testing.T) {
	ctx := t.Context()
	backend := New(nil, "")
	client := &staleSessionClient{maximum: 2, states: make(map[uint32]mbimproto.ActivationState)}
	activationErr := errors.New("activation failed")
	openIMS := func(_ context.Context, cfg mbimproto.IMSPDNConfig) (imsPDN, error) {
		// Activation can reach the modem before the host observes a failure.
		client.states[uint32(cfg.SessionID)] = mbimproto.ActivationStateActivated
		return nil, activationErr
	}
	cfg := mbimproto.IMSPDNConfig{}
	if _, err := backend.openIMSPDN(ctx, client, openIMS, cfg); !errors.Is(err, activationErr) {
		t.Fatalf("open IMS error = %v, want %v", err, activationErr)
	}
	// This ID remains busy at the modem. IMS must wait for it to go idle.
	if _, err := backend.openIMSPDN(ctx, client, openIMS, cfg); err == nil || errors.Is(err, activationErr) {
		t.Fatalf("retry with active ID error = %v, want no free session IDs", err)
	}
	delete(client.states, 1)
	if _, err := backend.openIMSPDN(ctx, client, openIMS, cfg); !errors.Is(err, activationErr) {
		t.Fatalf("retry with inactive ID error = %v, want another activation attempt", err)
	}
}

func TestIMSReservationCancellationClosesActivatedSession(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	backend := New(nil, "")
	client := &staleSessionClient{maximum: 2, states: make(map[uint32]mbimproto.ActivationState)}
	closeErr := errors.New("close failed")
	closes := 0
	openIMS := func(_ context.Context, cfg mbimproto.IMSPDNConfig) (imsPDN, error) {
		client.states[uint32(cfg.SessionID)] = mbimproto.ActivationStateActivated
		cancel()
		return &testIMSPDN{id: cfg.SessionID, close: func() error {
			closes++
			return closeErr
		}}, nil
	}
	_, err := backend.openIMSPDN(ctx, client, openIMS, mbimproto.IMSPDNConfig{})
	if !errors.Is(err, context.Canceled) || !errors.Is(err, closeErr) || closes != 1 {
		t.Fatalf("canceled open error = %v with %d close calls", err, closes)
	}
	requested := uint32(1)
	if _, err := backend.reserveSession(t.Context(), client, &requested, internetSession); err == nil {
		t.Fatal("Internet reused an IMS ID that remained active after a failed close")
	}
	if len(client.disconnected) != 0 {
		t.Fatalf("Internet cleanup disconnected sessions %v", client.disconnected)
	}
	delete(client.states, requested)
	id, err := backend.reserveSession(t.Context(), client, &requested, internetSession)
	if err != nil || id != requested {
		t.Fatalf("Internet after canceled IMS acquired (%d, %v), want (1, nil)", id, err)
	}
}

func TestBackendCloseCancelsIMSOpen(t *testing.T) {
	backend, _ := newMessagingTestBackend(t, nil, mbimproto.StatusNone)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	client := &staleSessionClient{maximum: 2}
	started := make(chan mbimproto.SessionID, 1)
	closed := make(chan struct{})
	open := func(ctx context.Context, cfg mbimproto.IMSPDNConfig) (imsPDN, error) {
		started <- cfg.SessionID
		<-ctx.Done()
		return &testIMSPDN{id: cfg.SessionID, close: func() error {
			close(closed)
			return nil
		}}, nil
	}
	result := make(chan error, 1)
	go func() {
		_, err := backend.openIMSPDN(ctx, client, open, mbimproto.IMSPDNConfig{})
		result <- err
	}()
	select {
	case id := <-started:
		if id != 1 {
			t.Fatalf("IMS reserved %d, want 1", id)
		}
	case <-ctx.Done():
		t.Fatal("IMS activation did not start")
	}

	requested := uint32(1)
	if _, err := backend.reserveSession(ctx, client, &requested, internetSession); err == nil {
		t.Fatal("Internet reused the ID of an IMS session still activating")
	}
	if err := backend.Close(); err != nil {
		t.Fatalf("close backend: %v", err)
	}
	select {
	case <-closed:
	default:
		t.Fatal("backend closed before the canceled IMS activation was cleaned up")
	}
	if err := <-result; !errors.Is(err, context.Canceled) {
		t.Fatalf("IMS activation error = %v, want context canceled", err)
	}
	if _, err := backend.openIMSPDN(ctx, client, open, mbimproto.IMSPDNConfig{}); !errors.Is(err, contract.ErrClosed) {
		t.Fatalf("IMS open after backend close = %v, want closed", err)
	}
}
