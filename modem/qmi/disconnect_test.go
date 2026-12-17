package qmi

import (
	"context"
	"errors"
	"testing"

	"github.com/damonto/wwan-go/qcom"
	"github.com/damonto/wwan-go/qcom/idl/wds"
)

type cancelBearerTransport struct {
	ipaBearerTransport
	cancel context.CancelFunc
	stops  int
}

func (t *cancelBearerTransport) Do(ctx context.Context, req qcom.Request) (qcom.Response, error) {
	if err := ctx.Err(); err != nil {
		return qcom.Response{}, err
	}
	if req.Service == wds.Service && req.MessageID == wds.MessageStopNetworkInterface {
		t.stops++
		if t.stops == 1 {
			t.cancel()
			return qcom.Response{}, ctx.Err()
		}
	}
	return t.ipaBearerTransport.Do(ctx, req)
}

func TestDualStackDisconnectCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	transport := &cancelBearerTransport{cancel: cancel, ipaBearerTransport: ipaBearerTransport{events: &ipaEventLog{}}}
	client, err := qcom.NewClient(transport)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := client.Close(); err != nil {
			t.Error(err)
		}
	}()
	s, err := New(client, "").Connect(t.Context(), ConnectConfig{APN: "internet", IPFamily: IPFamilyIPv4v6})
	if err != nil {
		t.Fatal(err)
	}
	canceled, stop := context.WithCancel(t.Context())
	stop()
	if err := s.Disconnect(canceled); !errors.Is(err, context.Canceled) || !s.Info().Connected || transport.stops != 0 {
		t.Fatalf("pre-canceled disconnect = %v, connected %v, stops %d", err, s.Info().Connected, transport.stops)
	}
	if err := s.Disconnect(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Disconnect() = %v, want cancellation", err)
	}
	if err := s.Close(); !errors.Is(err, context.Canceled) || s.Info().Connected || transport.stops != 2 {
		t.Fatalf("Close() = %v, connected %v, stops %d", err, s.Info().Connected, transport.stops)
	}
}
