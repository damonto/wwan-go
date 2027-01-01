package qcom

import (
	"context"
	"encoding/binary"
	"errors"
	"testing"
	"time"

	"github.com/damonto/wwan-go/qcom/idl/loc"
	"github.com/damonto/wwan-go/qcom/tlv"
)

func TestLOCOperationMode(t *testing.T) {
	tests := []struct {
		name       string
		indication tlv.TLVs
		want       *uint32
		wantErr    error
	}{
		{
			name: "success",
			indication: tlv.TLVs{
				tlv.Uint(0x01, uint32(loc.IndicationStatusSuccess)),
				tlv.Uint(0x10, uint32(loc.OperationModeMsb)),
			},
			want: new(uint32(loc.OperationModeMsb)),
		},
		{
			name:       "asynchronous failure",
			indication: tlv.TLVs{tlv.Uint(0x01, uint32(LOCIndicationStatus(loc.IndicationStatusEngineBusy)))},
			wantErr:    LOCIndicationStatus(loc.IndicationStatusEngineBusy),
		},
		{
			name:       "mode missing",
			indication: tlv.TLVs{tlv.Uint(0x01, uint32(loc.IndicationStatusSuccess))},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &locAsyncTransport{
				fakeTransport: fakeTransport{t: t, calls: []transportCall{{
					check: func(req Request) {
						if req.Service != loc.Service || req.MessageID != loc.MessageGetOperationMode {
							t.Fatalf("request = service 0x%X message 0x%04X", req.Service, req.MessageID)
						}
					},
					resp: successResponse(loc.MessageGetOperationMode),
				}}},
				indication: Indication{Service: loc.Service, ClientID: 7, MessageID: loc.MessageGetOperationMode, TLVs: tt.indication},
			}
			client := &Client{transport: transport, slot: 1, clientIDs: map[ServiceType]uint8{loc.Service: 7}}

			got, err := CallLOC(context.Background(), client, &loc.GetOperationModeRequest{})
			if tt.wantErr != nil {
				if err == nil {
					t.Fatal("LOCOperationMode() error = nil, want non-nil")
				}
				if status, ok := tt.wantErr.(LOCIndicationStatus); ok && !errors.Is(err, status) {
					t.Fatalf("LOCOperationMode() error = %v, want status %v", err, status)
				}
				return
			}
			if err != nil {
				t.Fatalf("LOCOperationMode() error = %v", err)
			}
			if tt.want == nil {
				if got.OperationMode != nil {
					t.Fatalf("OperationMode = %d, want absent", *got.OperationMode)
				}
				return
			}
			if got.OperationMode == nil || *got.OperationMode != *tt.want {
				t.Fatalf("LOCOperationMode() = %+v, want %d", got, *tt.want)
			}
		})
	}
}

func TestLOCEventReferences(t *testing.T) {
	tests := []struct {
		name string
	}{
		{name: "watcher preserves caller mask"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &watchTransport{}
			transport.fakeTransport = fakeTransport{t: t, calls: []transportCall{
				{
					check: func(req Request) { assertLOCEventMask(t, req, loc.EventRegistrationFlagPositionReport) },
					resp:  successResponse(loc.MessageRegisterEvents),
				},
				{check: func(req Request) {
					assertLOCEventMask(t, req, loc.EventRegistrationFlagPositionReport|loc.EventRegistrationFlagNMEA)
				}, resp: successResponse(loc.MessageRegisterEvents)},
				{
					check: func(req Request) { assertLOCEventMask(t, req, loc.EventRegistrationFlagPositionReport) },
					resp:  successResponse(loc.MessageRegisterEvents),
				},
			}}

			client := &Client{transport: transport, slot: 1, clientIDs: map[ServiceType]uint8{loc.Service: 7}}

			if err := client.LOCRegisterEvents(context.Background(), loc.RegisterEventsRequest{
				EventRegistrationMask: loc.EventRegistrationFlagPositionReport,
			}); err != nil {
				t.Fatalf("LOCRegisterEvents() error = %v", err)
			}
			checkSharedWatch(t, client, transport, testWatch((*Client).LOCWatchNMEA))
		})
	}
}

func TestLOCWatchNMEA(t *testing.T) {
	tests := []struct {
		name string
	}{
		{name: "forward sentence"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			transport := &locNMEAIndicationTransport{fakeTransport: fakeTransport{t: t, calls: []transportCall{
				{
					check: func(req Request) { assertLOCEventMask(t, req, loc.EventRegistrationFlagNMEA) },
					resp:  successResponse(loc.MessageRegisterEvents),
				},
				{check: func(req Request) { assertLOCEventMask(t, req, 0) }, resp: successResponse(loc.MessageRegisterEvents)},
			}}}
			client := &Client{transport: transport, slot: 1, clientIDs: map[ServiceType]uint8{loc.Service: 7}}

			out, err := client.LOCWatchNMEA(ctx)
			if err != nil {
				t.Fatalf("LOCWatchNMEA() error = %v", err)
			}
			if transport.service != loc.Service || transport.clientID != 7 || transport.messageID != loc.MessageNMEA {
				t.Fatalf("Indications() = service 0x%X client %d message 0x%04X", transport.service, transport.clientID, transport.messageID)
			}
			transport.emit(Indication{
				Service: loc.Service, ClientID: 7, MessageID: loc.MessageNMEA,
				TLVs: tlv.TLVs{tlv.Bytes(0x01, []byte("$GPGGA,watch\r\n"))},
			})

			select {
			case got := <-out:
				if got != "$GPGGA,watch\r\n" {
					t.Fatalf("sentence = %q", got)
				}
			case <-time.After(time.Second):
				t.Fatal("timed out waiting for LOC NMEA")
			}
			cancel()
			transport.waitCalls(t, 2)
		})
	}
}

func assertLOCEventMask(t *testing.T, req Request, want uint64) {
	t.Helper()
	if req.Service != loc.Service || req.MessageID != loc.MessageRegisterEvents {
		t.Fatalf("request = service 0x%X message 0x%04X", req.Service, req.MessageID)
	}
	assertTLV(t, req.TLVs, 0x01, binary.LittleEndian.AppendUint64(nil, uint64(want)))
}

type locAsyncTransport struct {
	fakeTransport
	indications chan Indication
	indication  Indication
}

type locNMEAIndicationTransport struct {
	fakeTransport
	indications chan Indication
	service     ServiceType
	clientID    uint8
	messageID   MessageID
}

func (t *locNMEAIndicationTransport) emit(indication Indication) {
	t.indications <- indication
}

func (t *locNMEAIndicationTransport) waitCalls(tb testing.TB, want int) {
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

func (t *locAsyncTransport) Indications(
	ctx context.Context,
	_ ServiceType,
	_ uint8,
	_ MessageID,
) (<-chan Indication, error) {
	t.indications = make(chan Indication, 1)
	go func() {
		<-ctx.Done()
		close(t.indications)
	}()
	return t.indications, nil
}

func (t *locAsyncTransport) Do(ctx context.Context, req Request) (Response, error) {
	resp, err := t.fakeTransport.Do(ctx, req)
	if err == nil {
		t.indications <- t.indication
	}
	return resp, err
}

func (t *locNMEAIndicationTransport) Indications(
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

func TestLOCWatchPositionReports(t *testing.T) {
	tests := []struct {
		name string
	}{
		{name: "register forward and release"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			transport := &locNMEAIndicationTransport{fakeTransport: fakeTransport{t: t, calls: []transportCall{
				{
					check: func(req Request) { assertLOCEventMask(t, req, loc.EventRegistrationFlagPositionReport) },
					resp:  successResponse(loc.MessageRegisterEvents),
				},
				{check: func(req Request) { assertLOCEventMask(t, req, 0) }, resp: successResponse(loc.MessageRegisterEvents)},
			}}}
			client := &Client{transport: transport, slot: 1, clientIDs: map[ServiceType]uint8{loc.Service: 7}}

			out, err := client.LOCWatchPositionReports(ctx)
			if err != nil {
				t.Fatalf("LOCWatchPositionReports() error = %v", err)
			}
			if transport.service != loc.Service || transport.clientID != 7 || transport.messageID != loc.MessagePositionReport {
				t.Fatalf("Indications() = service 0x%X client %d message 0x%04X", transport.service, transport.clientID, transport.messageID)
			}
			transport.emit(Indication{
				Service: loc.Service, ClientID: 7, MessageID: loc.MessagePositionReport,
				TLVs: tlv.TLVs{tlv.Uint(0x01, uint32(loc.SessionStatusInProgress)), tlv.Uint(0x02, uint8(4))},
			})

			select {
			case got := <-out:
				if got.SessionStatus != loc.SessionStatusInProgress || got.SessionID != 4 {
					t.Fatalf("report = %+v", got)
				}
			case <-time.After(time.Second):
				t.Fatal("timed out waiting for LOC position report")
			}
			cancel()
			transport.waitCalls(t, 2)
		})
	}
}
