package qmi

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/damonto/wwan-go/modem/contract"
	"github.com/damonto/wwan-go/qcom"
	"github.com/damonto/wwan-go/qcom/tlv"
)

type simInfoTestTransport struct {
	appState          qcom.ApplicationState
	rawICCID          []byte
	dmsICCID          string
	imsi              string
	transparentReadOK bool
}

func (t *simInfoTestTransport) Do(_ context.Context, req qcom.Request) (qcom.Response, error) {
	switch req.MessageID {
	case qcom.MessageRegisterEvents:
		return simInfoTestResponse(req), nil
	case qcom.MessageGetCardStatus:
		return simInfoTestResponse(req, tlv.Bytes(0x10, encodeSIMCardStatus(t.appState))), nil
	case qcom.MessageReadTransparent:
		if !t.transparentReadOK {
			return simInfoTestErrorResponse(req, qcom.QMIErrorNotSupported), nil
		}
		data := binary.LittleEndian.AppendUint16(nil, uint16(len(t.rawICCID)))
		data = append(data, t.rawICCID...)
		return simInfoTestResponse(req,
			tlv.Bytes(0x10, []byte{0x90, 0x00}),
			tlv.Bytes(0x11, data),
		), nil
	case qcom.MessageDMSUIMGetICCID:
		return simInfoTestResponse(req, tlv.Bytes(0x01, []byte(t.dmsICCID))), nil
	case qcom.MessageDMSUIMGetIMSI:
		return simInfoTestResponse(req, tlv.Bytes(0x01, []byte(t.imsi))), nil
	case qcom.MessageDMSGetMSISDN:
		return simInfoTestResponse(req, tlv.Bytes(0x01, nil)), nil
	default:
		return qcom.Response{}, fmt.Errorf("unexpected QMI message 0x%04X", req.MessageID)
	}
}

func (*simInfoTestTransport) ClientID(context.Context, qcom.ServiceType) (uint8, error) {
	return 7, nil
}

func (*simInfoTestTransport) Close() error { return nil }

func (*simInfoTestTransport) Indications(ctx context.Context, _ qcom.ServiceType, _ uint8, _ qcom.MessageID) (<-chan qcom.Indication, error) {
	out := make(chan qcom.Indication)
	go func() {
		<-ctx.Done()
		close(out)
	}()
	return out, nil
}

func TestSIMInfoFallsBackToDMSICCID(t *testing.T) {
	const (
		iccid = "8986000000000000000"
		imsi  = "310260000000000"
	)
	tests := []struct {
		name              string
		appState          qcom.ApplicationState
		transparentReadOK bool
		wantState         SIMState
		wantIMSI          string
	}{
		{
			name:      "locked SIM",
			appState:  qcom.ApplicationStatePIN1OrUPINRequired,
			wantState: SIMStateLocked,
		},
		{
			name:      "EF_ICCID unavailable",
			appState:  qcom.ApplicationStateReady,
			wantState: SIMStateReady,
			wantIMSI:  imsi,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &simInfoTestTransport{
				appState:          tt.appState,
				dmsICCID:          iccid,
				imsi:              imsi,
				transparentReadOK: tt.transparentReadOK,
			}
			client, err := qcom.NewClient(transport)
			if err != nil {
				t.Fatalf("NewClient() error = %v", err)
			}
			backend := New(client, "/dev/test")
			backend.metadataKey = iccid
			backend.metadata = SIMInfo{ICCID: iccid}

			got, err := backend.SIMInfo(t.Context())
			if err != nil {
				t.Fatalf("SIMInfo() error = %v", err)
			}
			if got.State != tt.wantState || got.ICCID != iccid || got.IMSI != tt.wantIMSI {
				t.Fatalf("SIMInfo() = %+v, want state %d ICCID %q IMSI %q", got, tt.wantState, iccid, tt.wantIMSI)
			}
		})
	}
}

func TestWatchSIMEnrichesInitialSnapshot(t *testing.T) {
	const (
		iccid = "8986000000000000000"
		imsi  = "310260000000000"
	)
	tests := []struct {
		name string
	}{
		{name: "ready SIM without subsequent indications"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &simInfoTestTransport{
				appState:          qcom.ApplicationStateReady,
				rawICCID:          []byte{0x98, 0x68, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0xF0},
				dmsICCID:          iccid,
				imsi:              imsi,
				transparentReadOK: true,
			}
			client, err := qcom.NewClient(transport)
			if err != nil {
				t.Fatalf("NewClient() error = %v", err)
			}
			backend := New(client, "/dev/test")
			backend.enrichDelay = 10 * time.Millisecond
			backend.metadataKey = iccid
			backend.metadata = SIMInfo{ICCID: iccid}
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()

			stream, err := backend.WatchSIM(ctx)
			if err != nil {
				t.Fatalf("WatchSIM() error = %v", err)
			}
			initial := receiveSIMInfo(ctx, t, stream)
			if initial.Err != nil {
				t.Fatalf("initial result error = %v", initial.Err)
			}
			if initial.Value.ICCID != iccid || initial.Value.IMSI != "" {
				t.Fatalf("initial SIM info = %+v, want ICCID %q without IMSI", initial.Value, iccid)
			}

			enriched := receiveSIMInfo(ctx, t, stream)
			if enriched.Err != nil {
				t.Fatalf("enriched result error = %v", enriched.Err)
			}
			if enriched.Value.ICCID != iccid || enriched.Value.IMSI != imsi {
				t.Fatalf("enriched SIM info = %+v, want ICCID %q IMSI %q", enriched.Value, iccid, imsi)
			}
		})
	}
}

func receiveSIMInfo(ctx context.Context, t *testing.T, stream <-chan Result[SIMInfo]) Result[SIMInfo] {
	t.Helper()
	select {
	case result, ok := <-stream:
		if !ok {
			t.Fatal("SIM stream closed")
		}
		return result
	case <-ctx.Done():
		t.Fatalf("waiting for SIM info: %v", ctx.Err())
		return Result[SIMInfo]{}
	}
}

func simInfoTestResponse(req qcom.Request, values ...tlv.TLV) qcom.Response {
	return qcom.Response{
		Service:       req.Service,
		ClientID:      req.ClientID,
		TransactionID: req.TransactionID,
		MessageID:     req.MessageID,
		TLVs: append(tlv.TLVs{
			tlv.Bytes(0x02, []byte{0x00, 0x00, 0x00, 0x00}),
		}, values...),
	}
}

func simInfoTestErrorResponse(req qcom.Request, qmiErr qcom.QMIError) qcom.Response {
	result := binary.LittleEndian.AppendUint16([]byte{0x01, 0x00}, uint16(qmiErr))
	return qcom.Response{
		Service:       req.Service,
		ClientID:      req.ClientID,
		TransactionID: req.TransactionID,
		MessageID:     req.MessageID,
		TLVs:          tlv.TLVs{tlv.Bytes(0x02, result)},
	}
}

func encodeSIMCardStatus(appState qcom.ApplicationState) []byte {
	value := make([]byte, 8)
	value = append(value,
		0x01,
		byte(qcom.CardStatePresent), 0x00, 0x00, 0x00, 0x00,
		0x01,
		byte(qcom.ApplicationTypeUSIM), byte(appState),
	)
	return append(value, make([]byte, 12)...)
}

type simIdentityTransport struct {
	t        *testing.T
	requests []qcom.Request
	data     []byte
}

func (t *simIdentityTransport) Do(ctx context.Context, req qcom.Request) (qcom.Response, error) {
	t.requests = append(t.requests, req)
	if req.Service != qcom.ServiceUIM || req.MessageID != qcom.MessageReadTransparent {
		t.t.Fatalf("request = service 0x%02X message 0x%04X, want UIM read transparent", req.Service, req.MessageID)
	}
	deadline, ok := ctx.Deadline()
	if !ok || time.Until(deadline) > qmiSIMICCIDTimeout {
		t.t.Fatalf("ICCID request deadline = %v, want at most %v", deadline, qmiSIMICCIDTimeout)
	}
	data := binary.LittleEndian.AppendUint16(nil, uint16(len(t.data)))
	data = append(data, t.data...)
	return qcom.Response{
		Service: req.Service, ClientID: req.ClientID, TransactionID: req.TransactionID, MessageID: req.MessageID,
		TLVs: tlv.TLVs{
			tlv.Bytes(0x02, []byte{0, 0, 0, 0}),
			tlv.Bytes(0x10, []byte{0x90, 0x00}),
			tlv.Bytes(0x11, data),
		},
	}, nil
}

func (*simIdentityTransport) ClientID(context.Context, qcom.ServiceType) (uint8, error) {
	return 7, nil
}

func (*simIdentityTransport) Close() error { return nil }

type simATRTransport struct {
	requests []qcom.Request
	appState qcom.ApplicationState
	atr      []byte
	atrErr   error
}

func (t *simATRTransport) Do(_ context.Context, req qcom.Request) (qcom.Response, error) {
	t.requests = append(t.requests, req)
	switch {
	case req.Service == qcom.ServiceUIM && req.MessageID == qcom.MessageGetCardStatus:
		status := make([]byte, 8)
		status = append(status, 1)
		status = append(status, byte(qcom.CardStatePresent), 0, 0, 0, 0, 1)
		status = append(status, byte(qcom.ApplicationTypeUSIM), byte(t.appState))
		status = append(status, make([]byte, 12)...)
		return qcom.Response{
			Service: req.Service, ClientID: req.ClientID, TransactionID: req.TransactionID, MessageID: req.MessageID,
			TLVs: tlv.TLVs{
				tlv.Bytes(0x02, []byte{0, 0, 0, 0}),
				tlv.Bytes(0x10, status),
			},
		}, nil
	case req.Service == qcom.ServiceUIM && req.MessageID == qcom.MessageGetATR:
		if t.atrErr != nil {
			return qcom.Response{}, t.atrErr
		}
		value := append([]byte{byte(len(t.atr))}, t.atr...)
		return qcom.Response{
			Service: req.Service, ClientID: req.ClientID, TransactionID: req.TransactionID, MessageID: req.MessageID,
			TLVs: tlv.TLVs{
				tlv.Bytes(0x02, []byte{0, 0, 0, 0}),
				tlv.Bytes(0x10, value),
			},
		}, nil
	default:
		return qcom.Response{}, errors.New("subscriber identity unavailable")
	}
}

func (*simATRTransport) ClientID(context.Context, qcom.ServiceType) (uint8, error) {
	return 7, nil
}

func (*simATRTransport) Close() error { return nil }

func TestSIMInfoReadsIndependentATR(t *testing.T) {
	errATR := errors.New("ATR unavailable")
	tests := []struct {
		name      string
		appState  qcom.ApplicationState
		atr       []byte
		atrErr    error
		wantState SIMState
		wantATR   []byte
	}{
		{
			name:      "locked SIM",
			appState:  qcom.ApplicationStatePIN1OrUPINRequired,
			atr:       []byte{0x3B, 0x80, 0x81, 0x2F, 0x82, 0xAC},
			wantState: SIMStateLocked,
			wantATR:   []byte{0x3B, 0x80, 0x81, 0x2F, 0x82, 0xAC},
		},
		{
			name:      "ready SIM",
			appState:  qcom.ApplicationStateReady,
			atr:       []byte{0x3B, 0x00},
			wantState: SIMStateReady,
			wantATR:   []byte{0x3B, 0x00},
		},
		{
			name:      "ATR unavailable",
			appState:  qcom.ApplicationStatePIN1OrUPINRequired,
			atrErr:    errATR,
			wantState: SIMStateLocked,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &simATRTransport{appState: tt.appState, atr: tt.atr, atrErr: tt.atrErr}
			client, err := qcom.NewClient(transport)
			if err != nil {
				t.Fatalf("NewClient() error = %v", err)
			}
			backend := New(client, "/dev/test")

			got, err := backend.SIMInfo(t.Context())
			if err != nil {
				t.Fatalf("SIMInfo() error = %v", err)
			}
			if got.State != tt.wantState {
				t.Fatalf("SIM state = %d, want %d", got.State, tt.wantState)
			}
			if !bytes.Equal(got.ATR, tt.wantATR) {
				t.Fatalf("ATR = % X, want % X", got.ATR, tt.wantATR)
			}
			atrCalls := 0
			for _, req := range transport.requests {
				if req.Service == qcom.ServiceUIM && req.MessageID == qcom.MessageGetATR {
					atrCalls++
				}
			}
			if atrCalls != 1 {
				t.Fatalf("ATR request count = %d, want 1", atrCalls)
			}
		})
	}
}

func TestSIMInfoFromCardStatus(t *testing.T) {
	rawICCID := []byte{0x98, 0x68, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0xF0}
	tests := []struct {
		name       string
		appState   qcom.ApplicationState
		metadata   SIMInfo
		metadataID string
		want       SIMInfo
		wantRead   bool
	}{
		{
			name:     "refreshing USIM does not read files",
			appState: qcom.ApplicationStateDetected,
			want:     SIMInfo{State: SIMStateUnknown, Slot: 1, PINRetries: 3, PUKRetries: 10},
		},
		{
			name:     "ready USIM reads only ICCID",
			appState: qcom.ApplicationStateReady,
			want:     SIMInfo{State: SIMStateReady, Slot: 1, ICCID: "8986000000000000000", PINRetries: 3, PUKRetries: 10},
			wantRead: true,
		},
		{
			name:       "ready USIM applies cached metadata",
			appState:   qcom.ApplicationStateReady,
			metadataID: "8986000000000000000",
			metadata: SIMInfo{
				ICCID: "8986000000000000000", IMSI: "310260000000000",
				OperatorID: "310260", OperatorName: "Example", GID1: "AB", SPN: "Example",
			},
			want: SIMInfo{
				State: SIMStateReady, Slot: 1, ICCID: "8986000000000000000", IMSI: "310260000000000",
				OperatorID: "310260", OperatorName: "Example", GID1: "AB", SPN: "Example",
				PINRetries: 3, PUKRetries: 10,
			},
			wantRead: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &simIdentityTransport{t: t, data: rawICCID}
			client, err := qcom.NewClient(transport)
			if err != nil {
				t.Fatalf("NewClient() error = %v", err)
			}
			backend := New(client, "/dev/test")
			backend.metadataKey = tt.metadataID
			backend.metadata = tt.metadata
			status := qcom.CardStatus{Cards: []qcom.Card{{
				State: qcom.CardStatePresent,
				Applications: []qcom.CardApplication{{
					Type: qcom.ApplicationTypeUSIM, State: tt.appState, PIN1Retries: 3, PUK1Retries: 10,
				}},
			}}}

			tt.want.PINStatus = contract.SIMPINStatus{Supported: true, Lock: contract.SIMLockUnknown, PINRetries: 3, PUKRetries: 10}
			got := backend.simInfoFromCardStatus(context.Background(), status)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("simInfoFromCardStatus() = %+v, want %+v", got, tt.want)
			}
			if (len(transport.requests) == 1) != tt.wantRead {
				t.Fatalf("read count = %d, wantRead %t", len(transport.requests), tt.wantRead)
			}
			if tt.wantRead {
				fileValue, ok := tlv.Value(transport.requests[0].TLVs, 0x02)
				if !ok || !bytes.Equal(fileValue, []byte{0xE2, 0x2F, 0x02, 0x00, 0x3F}) {
					t.Fatalf("ICCID file TLV = % X, want EF_ICCID", fileValue)
				}
			}
		})
	}
}

func TestSIMSlotsFromStatus(t *testing.T) {
	tests := []struct {
		name   string
		status qcom.SlotStatus
		want   []SIMSlot
	}{
		{
			name: "preserves ATR without trusting modem classification",
			status: qcom.SlotStatus{Slots: []qcom.Slot{{
				PhysicalCardStatus: qcom.PhysicalCardStatePresent,
				PhysicalSlotStatus: qcom.SlotStateActive,
				ATR:                []byte{0x3B, 0x80, 0x81, 0x2F, 0x82, 0xAC},
				IsEUICC:            true,
			}}},
			want: []SIMSlot{{
				Index:  1,
				Active: true,
				State:  SIMStateReady,
				ATR:    []byte{0x3B, 0x80, 0x81, 0x2F, 0x82, 0xAC},
			}},
		},
		{
			name:   "empty status",
			status: qcom.SlotStatus{},
			want:   []SIMSlot{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := simSlotsFromStatus(tt.status)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("simSlotsFromStatus() = %+v, want %+v", got, tt.want)
			}
			if len(got) == 0 || len(got[0].ATR) == 0 {
				return
			}
			original := tt.status.Slots[0].ATR[0]
			got[0].ATR[0] = 0
			if tt.status.Slots[0].ATR[0] != original {
				t.Fatal("simSlotsFromStatus() returned an aliased ATR")
			}
		})
	}
}
