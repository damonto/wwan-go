package qcom

import (
	"context"
	"encoding/binary"
	"testing"
	"time"

	"github.com/damonto/wwan-go/qcom/idl/pds"
	"github.com/damonto/wwan-go/qcom/tlv"
)

func TestPDSEventReferences(t *testing.T) {
	tests := []struct {
		name string
	}{
		{name: "shared event registration"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &watchTransport{}
			transport.fakeTransport = fakeTransport{t: t, calls: []transportCall{
				{check: func(req Request) { assertPDSEventRegistration(t, req, 1) }, resp: successResponse(pds.MessageSetEventReport)},
				{check: func(req Request) { assertPDSEventRegistration(t, req, 0) }, resp: successResponse(pds.MessageSetEventReport)},
			}}

			client := &Client{transport: transport, slot: 1, clientIDs: map[ServiceType]uint8{pds.Service: 7}}

			checkSharedWatch(t, client, transport, testWatch((*Client).PDSWatchEvents))
		})
	}
}

func TestPDSWatchEvents(t *testing.T) {
	tests := []struct {
		name string
	}{
		{name: "forward extended NMEA and status"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			transport := &pdsIndicationTransport{fakeTransport: fakeTransport{t: t, calls: []transportCall{
				{check: func(req Request) { assertPDSEventRegistration(t, req, 1) }, resp: successResponse(pds.MessageSetEventReport)},
				{check: func(req Request) { assertPDSEventRegistration(t, req, 0) }, resp: successResponse(pds.MessageSetEventReport)},
			}}}
			client := &Client{transport: transport, slot: 1, clientIDs: map[ServiceType]uint8{pds.Service: 7}}

			out, err := client.PDSWatchEvents(ctx)
			if err != nil {
				t.Fatalf("PDSWatchEvents() error = %v", err)
			}
			if transport.service != pds.Service || transport.clientID != 7 || transport.messageID != pds.MessageSetEventReport {
				t.Fatalf("Indications() = service 0x%X client %d message 0x%04X", transport.service, transport.clientID, transport.messageID)
			}

			sentence := "$GPGGA,watch"
			value := []byte{byte(pds.OperationModeStandalone)}
			value = binary.LittleEndian.AppendUint16(value, uint16(len(sentence)))
			value = append(value, sentence...)
			transport.emit(Indication{
				Service:   pds.Service,
				ClientID:  7,
				MessageID: pds.MessageSetEventReport,
				TLVs: tlv.TLVs{
					tlv.Bytes(0x11, value),
					tlv.Bytes(0x12, []byte{byte(pds.PositionSessionStatusSuccess)}),
				},
			})

			select {
			case got := <-out:
				if got.ExtendedNMEAPosition == nil || got.ExtendedNMEAPosition.NMEA != sentence ||
					got.ExtendedNMEAPosition.OperationMode != pds.OperationModeStandalone ||
					got.PositionSessionStatus == nil || *got.PositionSessionStatus != pds.PositionSessionStatusSuccess {
					t.Fatalf("event = %+v", got)
				}
			case <-time.After(time.Second):
				t.Fatal("timed out waiting for PDS event")
			}
			cancel()
			transport.waitCalls(t, 2)
		})
	}
}

func TestPDSWatchGPSReady(t *testing.T) {
	tests := []struct {
		name string
	}{
		{name: "forward empty indication"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			transport := &pdsIndicationTransport{fakeTransport: fakeTransport{t: t}}
			client := &Client{transport: transport, clientIDs: map[ServiceType]uint8{pds.Service: 7}}
			ready, err := client.PDSWatchGPSReady(ctx)
			if err != nil {
				t.Fatalf("PDSWatchGPSReady() error = %v", err)
			}
			if transport.service != pds.Service || transport.clientID != 7 || transport.messageID != pds.MessageGPSReady {
				t.Fatalf("Indications() = service 0x%X client %d message 0x%04X", transport.service, transport.clientID, transport.messageID)
			}
			transport.emit(Indication{Service: pds.Service, ClientID: 7, MessageID: pds.MessageGPSReady})
			select {
			case <-ready:
			case <-time.After(time.Second):
				t.Fatal("timed out waiting for GPS Ready")
			}
		})
	}
}

func assertPDSEventRegistration(t *testing.T, req Request, want byte) {
	t.Helper()
	if req.Service != pds.Service || req.MessageID != pds.MessageSetEventReport {
		t.Fatalf("request = service 0x%X message 0x%04X", req.Service, req.MessageID)
	}
	if len(req.TLVs) != 2 {
		t.Fatalf("TLVs len = %d, want 2", len(req.TLVs))
	}
	assertTLV(t, req.TLVs, 0x10, []byte{want})
	assertTLV(t, req.TLVs, 0x11, []byte{want})
}

type pdsIndicationTransport struct {
	fakeTransport
	indications chan Indication
	service     ServiceType
	clientID    uint8
	messageID   MessageID
}

func (t *pdsIndicationTransport) emit(indication Indication) {
	t.indications <- indication
}

func (t *pdsIndicationTransport) waitCalls(tb testing.TB, want int) {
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

func (t *pdsIndicationTransport) Indications(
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
