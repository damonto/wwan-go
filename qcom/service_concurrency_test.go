package qcom

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/damonto/wwan-go/qcom/idl/nas"
	"github.com/damonto/wwan-go/qcom/idl/uim"
)

type delayedServiceTransport struct {
	sent    chan pendingServiceRequest
	pending atomic.Int32
}

type pendingServiceRequest struct {
	service ServiceType
	reply   chan struct{}
}

func (*delayedServiceTransport) ClientID(context.Context, ServiceType) (uint8, error) { return 0, nil }

func (tr *delayedServiceTransport) Close() error {
	if tr.pending.Load() != 0 {
		return errors.New("transport closed with pending requests")
	}
	return nil
}

func (tr *delayedServiceTransport) Dispatch(ctx context.Context, req Request) (func() (Response, error), error) {
	reply := make(chan struct{})
	select {
	case tr.sent <- pendingServiceRequest{req.Service, reply}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	tr.pending.Add(1)
	return func() (Response, error) {
		defer tr.pending.Add(-1)
		select {
		case <-ctx.Done():
			return Response{}, ctx.Err()
		case <-reply:
			return successResponse(req.MessageID), nil
		}
	}, nil
}

func (tr *delayedServiceTransport) Do(ctx context.Context, req Request) (Response, error) {
	wait, err := tr.Dispatch(ctx, req)
	if err != nil {
		return Response{}, err
	}
	return wait()
}

func TestIndependentServiceResponseWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tr := &delayedServiceTransport{sent: make(chan pendingServiceRequest, 4)}
		client, err := NewClient(tr)
		if err != nil {
			t.Fatal(err)
		}
		defer client.Close()
		exchange := func(ctx context.Context, service ServiceType, id MessageID) <-chan error {
			done := make(chan error, 1)
			go func() {
				_, err := client.Exchange(ctx, service, id, nil)
				done <- err
			}()
			return done
		}
		nasDone := exchange(t.Context(), nas.Service, nas.MessageGetServingSystem)
		<-tr.sent
		queuedCtx, cancel := context.WithCancel(t.Context())
		defer cancel()
		queued := exchange(queuedCtx, nas.Service, nas.MessageGetServingSystem)
		uimDone := exchange(t.Context(), uim.Service, uim.MessageGetCardStatus)
		synctest.Wait()
		select {
		case request := <-tr.sent:
			if request.service != uim.Service || len(tr.sent) != 0 {
				t.Fatal("a second NAS request passed the pending request")
			}
			close(request.reply)
		default:
			t.Fatal("UIM waited for the NAS response")
		}
		if err := <-uimDone; err != nil {
			t.Fatal(err)
		}
		cancel()
		if err := <-queued; !errors.Is(err, context.Canceled) {
			t.Fatalf("queued request = %v", err)
		}
		uimDone = exchange(t.Context(), uim.Service, uim.MessageGetCardStatus)
		<-tr.sent
		if err := client.Close(); err != nil {
			t.Fatal(err)
		}
		for _, done := range []<-chan error{nasDone, uimDone} {
			if err := <-done; !errors.Is(err, context.Canceled) {
				t.Fatalf("pending request after close = %v", err)
			}
		}
	})
}

type blockedSubscriptionTransport struct {
	delayedServiceTransport
	started chan struct{}
}

func (tr *blockedSubscriptionTransport) Indications(ctx context.Context, _ ServiceType, _ uint8, _ MessageID) (<-chan Indication, error) {
	tr.pending.Add(1)
	defer tr.pending.Add(-1)
	close(tr.started)
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestClientCloseDuringSubscription(t *testing.T) {
	for _, test := range []struct {
		name     string
		exchange bool
	}{
		{name: "service indications"},
		{name: "exchange with indications", exchange: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				tr := &blockedSubscriptionTransport{started: make(chan struct{})}
				client, err := NewClient(tr)
				if err != nil {
					t.Fatal(err)
				}
				done := make(chan error, 1)
				go func() {
					var err error
					if test.exchange {
						_, _, err = client.ExchangeWithIndications(t.Context(), nas.Service, nas.MessageGetServingSystem, nil, nas.MessageGetServingSystem)
					} else {
						_, err = client.ServiceIndications(t.Context(), nas.Service, nas.MessageGetServingSystem)
					}
					done <- err
				}()
				<-tr.started
				if err := client.Close(); err != nil {
					t.Fatal(err)
				}
				if err := <-done; !errors.Is(err, context.Canceled) {
					t.Fatalf("subscription = %v, want context.Canceled", err)
				}
			})
		})
	}
}

func TestSubscriptionSetupLeavesOtherServicesAvailable(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tr := &blockedSubscriptionTransport{
			delayedServiceTransport: delayedServiceTransport{sent: make(chan pendingServiceRequest, 1)},
			started:                 make(chan struct{}),
		}
		client, err := NewClient(tr)
		if err != nil {
			t.Fatal(err)
		}
		defer client.Close()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		subscription := make(chan error, 1)
		go func() {
			_, err := client.ServiceIndications(ctx, nas.Service, nas.MessageGetServingSystem)
			subscription <- err
		}()
		<-tr.started
		exchanged := make(chan error, 1)
		go func() {
			_, err := client.Exchange(t.Context(), uim.Service, uim.MessageGetCardStatus, nil)
			exchanged <- err
		}()
		synctest.Wait()
		select {
		case request := <-tr.sent:
			close(request.reply)
		default:
			t.Fatal("UIM blocked on NAS subscription setup")
		}
		if err := <-exchanged; err != nil {
			t.Fatal(err)
		}
		cancel()
		if err := <-subscription; !errors.Is(err, context.Canceled) {
			t.Fatalf("NAS subscription = %v, want context.Canceled", err)
		}
	})
}

func TestServiceIndicationLifetime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tr := &uimChunkTransport{fakeTransport: fakeTransport{t: t}, want: uim.MessageStatusChange}
		client, err := NewClient(tr)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		first, err := client.ServiceIndications(ctx, uim.Service, tr.want)
		if err != nil {
			t.Fatal(err)
		}
		second, err := client.ServiceIndications(t.Context(), uim.Service, tr.want)
		if err != nil {
			t.Fatal(err)
		}
		cancel()
		if _, ok := <-first; ok {
			t.Fatal("canceled subscription still open")
		}
		tr.stream <- Indication{MessageID: tr.want}
		if event, ok := <-second; !ok || event.MessageID != tr.want {
			t.Fatal("canceling the first subscription interrupted the second")
		}
		if err := client.Close(); err != nil {
			t.Fatal(err)
		}
		if _, ok := <-second; ok {
			t.Fatal("subscription still open after client close")
		}
	})
}
