package qcom

import (
	"context"
	"testing"
	"time"

	"github.com/damonto/wwan-go/qcom/idl/oma"
	"github.com/damonto/wwan-go/qcom/tlv"
)

func TestOMAWatchEvents(t *testing.T) {
	tests := []struct {
		name string
	}{
		{name: "forward event and release registration"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			transport := &omaIndicationTransport{fakeTransport: fakeTransport{t: t, calls: []transportCall{
				{check: func(req Request) { assertOMAEventRegistration(t, req, 1) }, resp: successResponse(oma.MessageSetEventReport)},
				{check: func(req Request) { assertOMAEventRegistration(t, req, 0) }, resp: successResponse(oma.MessageSetEventReport)},
			}}}
			client := &Client{transport: transport, slot: 1, clientIDs: map[ServiceType]uint8{oma.Service: 7}}

			out, err := client.OMAWatchEvents(ctx)
			if err != nil {
				t.Fatalf("OMAWatchEvents() error = %v", err)
			}
			if transport.service != oma.Service || transport.clientID != 7 || transport.messageID != oma.MessageSetEventReport {
				t.Fatalf("Indications() = service 0x%X client %d message 0x%04X", transport.service, transport.clientID, transport.messageID)
			}

			transport.emit(Indication{
				Service:   oma.Service,
				ClientID:  7,
				MessageID: oma.MessageSetEventReport,
				TLVs: tlv.TLVs{
					tlv.Bytes(0x10, []byte{byte(oma.SessionTypeNetworkInitiatedPRLUpdate), 0x34, 0x12}),
					tlv.Uint(0x11, uint8(oma.SessionStateConnecting)),
				},
			})

			select {
			case got := <-out:
				if got.NetworkInitiatedAlert == nil || got.NetworkInitiatedAlert.SessionType != oma.SessionTypeNetworkInitiatedPRLUpdate || got.NetworkInitiatedAlert.SessionID != 0x1234 || got.SessionState == nil || *got.SessionState != oma.SessionStateConnecting {
					t.Fatalf("event = %+v", got)
				}
			case <-time.After(time.Second):
				t.Fatal("timed out waiting for OMA event")
			}
			cancel()
			transport.waitCalls(t, 2)
		})
	}
}

func assertOMAEventRegistration(t *testing.T, req Request, want byte) {
	t.Helper()
	if req.Service != oma.Service || req.MessageID != oma.MessageSetEventReport {
		t.Fatalf("request = service 0x%X message 0x%04X", req.Service, req.MessageID)
	}
	if len(req.TLVs) != 2 {
		t.Fatalf("TLVs len = %d, want 2", len(req.TLVs))
	}
	assertTLV(t, req.TLVs, 0x10, []byte{want})
	assertTLV(t, req.TLVs, 0x11, []byte{want})
}

type omaIndicationTransport struct {
	fakeTransport
	indications chan Indication
	service     ServiceType
	clientID    uint8
	messageID   MessageID
}

func (t *omaIndicationTransport) emit(indication Indication) {
	t.indications <- indication
}

func (t *omaIndicationTransport) waitCalls(tb testing.TB, want int) {
	tb.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if t.callCount() >= want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	tb.Fatalf("Do() calls = %d, want at least %d", t.callCount(), want)
}

func (t *omaIndicationTransport) Indications(
	ctx context.Context,
	service ServiceType,
	clientID uint8,
	messageID MessageID,
) (<-chan Indication, error) {
	t.service = service
	t.clientID = clientID
	t.messageID = messageID
	t.indications = make(chan Indication, 4)
	go func() {
		<-ctx.Done()
		close(t.indications)
	}()
	return t.indications, nil
}
