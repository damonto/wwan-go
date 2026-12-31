package qcom

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/damonto/wwan-go/qcom/idl/uim"
	"github.com/damonto/wwan-go/qcom/tlv"
)

func TestSlotPollDeadlineCause(t *testing.T) {
	for _, duringCheck := range []bool{true, false} {
		t.Run(fmt.Sprintf("deadline during check=%t", duringCheck), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(t.Context(), time.Millisecond)
				defer cancel()
				cause := fmt.Errorf("slot status: %w", context.DeadlineExceeded)
				err := pollSlotActivation(ctx, "waiting for card readiness", func(ctx context.Context) (bool, error) {
					if duringCheck {
						<-ctx.Done()
					}
					return false, cause
				})
				if !errors.Is(err, cause) || err.Error() != "waiting for card readiness: slot status: context deadline exceeded" {
					t.Fatalf("pollSlotActivation() error = %v, want one wrapped slot status deadline", err)
				}
			})
		})
	}
}

func TestClientSlotPrimitives(t *testing.T) {
	transport := &fakeTransport{
		t: t,
		calls: []transportCall{
			{
				check: func(req Request) {
					if req.MessageID != uim.MessageGetSlotsStatus {
						t.Fatalf("MessageID = 0x%04X, want 0x%04X", req.MessageID, uim.MessageGetSlotsStatus)
					}
					assertRequestTimeout(t, req, slotStatusTimeout)
					if len(req.TLVs) != 0 {
						t.Fatalf("TLVs = %+v, want empty", req.TLVs)
					}
				},
				resp: successResponse(uim.MessageGetSlotsStatus, tlv.Bytes(0x10, encodeSlotStatus(2))),
			},
			{
				check: func(req Request) {
					if req.MessageID != uim.MessageSwitchSlot {
						t.Fatalf("MessageID = 0x%04X, want 0x%04X", req.MessageID, uim.MessageSwitchSlot)
					}
					assertRequestTimeout(t, req, DefaultRequestTimeout)
					assertTLV(t, req.TLVs, 0x01, []byte{0x01})
					assertTLV(t, req.TLVs, 0x02, []byte{0x02, 0x00, 0x00, 0x00})
				},
				resp: successResponse(uim.MessageSwitchSlot),
			},
			{
				check: func(req Request) {
					if req.MessageID != uim.MessageGetCardStatus {
						t.Fatalf("MessageID = 0x%04X, want 0x%04X", req.MessageID, uim.MessageGetCardStatus)
					}
					assertRequestTimeout(t, req, DefaultRequestTimeout)
					if len(req.TLVs) != 0 {
						t.Fatalf("TLVs = %+v, want empty", req.TLVs)
					}
				},
				resp: successResponse(uim.MessageGetCardStatus, tlv.Bytes(0x10, encodeCardStatus(true))),
			},
		},
	}
	reader := &Client{
		transport: transport,
		slot:      2,
		clientIDs: map[ServiceType]uint8{uim.Service: 7},
	}

	slotStatus, err := reader.SlotStatus(context.Background())
	if err != nil {
		t.Fatalf("SlotStatus() error = %v", err)
	}
	if slotStatus.ActiveSlot != 2 {
		t.Fatalf("SlotStatus().ActiveSlot = %d, want 2", slotStatus.ActiveSlot)
	}
	if len(slotStatus.Slots) != 2 {
		t.Fatalf("SlotStatus().Slots length = %d, want 2", len(slotStatus.Slots))
	}
	if slotStatus.Slots[1].PhysicalSlotStatus != uim.PhysicalSlotStateActive || slotStatus.Slots[1].LogicalSlot != 1 {
		t.Fatalf("SlotStatus().Slots[1] = %+v, want active logical slot 1", slotStatus.Slots[1])
	}

	if _, err := Call(context.Background(), reader, &uim.SwitchSlotRequest{LogicalSlot: 1, PhysicalSlot: 2}); err != nil {
		t.Fatalf("SwitchSlot() error = %v", err)
	}

	cardStatus, err := reader.CardStatus(context.Background())
	if err != nil {
		t.Fatalf("CardStatus() error = %v", err)
	}
	if !cardStatus.Ready() {
		t.Fatal("CardStatus().Ready() = false, want true")
	}
	if len(cardStatus.Cards) != 1 {
		t.Fatalf("CardStatus().Cards length = %d, want 1", len(cardStatus.Cards))
	}
	card := cardStatus.Cards[0]
	if card.State != uim.CardStatePresent || card.UPINState != uim.PINStateUnknown || card.ErrorCode != uim.CardErrorCodeUnknown {
		t.Fatalf("CardStatus().Cards[0] = %+v, want present card with zero PIN/error fields", card)
	}
	if len(card.Applications) != 1 {
		t.Fatalf("CardStatus().Cards[0].Applications length = %d, want 1", len(card.Applications))
	}
	app := card.Applications[0]
	if app.Type != uim.AppTypeUSIM || app.State != uim.AppStateReady || app.PIN2State != uim.PINStateUnknown {
		t.Fatalf("CardStatus().Cards[0].Applications[0] = %+v, want ready USIM app", app)
	}
	if transport.idx != len(transport.calls) {
		t.Fatalf("Do() calls = %d, want %d", transport.idx, len(transport.calls))
	}
}

func TestUIMStatusEnumValues(t *testing.T) {
	tests := []struct {
		name string
		got  uint8
		want uint8
	}{
		{name: "card null bytes", got: uint8(uim.CardErrorCodeNullBytes), want: 8},
		{name: "card SAP connected", got: uint8(uim.CardErrorCodeSapConnected), want: 9},
		{name: "card command timeout", got: uint8(uim.CardErrorCodeCmdTimeout), want: 10},
		{name: "personalization unknown", got: uint8(uim.PersoFeatureStatusUnknown), want: 11},
		{name: "personalization service provider name", got: uint8(uim.PersoFeatureStatusGWServiceProviderName), want: 12},
		{name: "personalization carrier", got: uint8(uim.CardApplicationPersonalizationFeatureStatusGWCarrier), want: 17},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.got != tt.want {
				t.Fatalf("enum value = %d, want %d", tt.got, tt.want)
			}
		})
	}
}

func TestCardStatusLogicalSlotReady(t *testing.T) {
	readyCard := Card{
		State: uim.CardStatePresent,
		Applications: []CardApplication{{
			Type:  uim.AppTypeUSIM,
			State: uim.AppStateReady,
		}},
	}
	notReadyCard := Card{State: uim.CardStatePresent}
	tests := []struct {
		name        string
		status      CardStatus
		logicalSlot uint8
		want        bool
	}{
		{name: "logical slot 1 ready", status: CardStatus{Cards: []Card{readyCard, notReadyCard}}, logicalSlot: 1, want: true},
		{name: "logical slot 2 not ready", status: CardStatus{Cards: []Card{readyCard, notReadyCard}}, logicalSlot: 2},
		{name: "logical slot 2 ready", status: CardStatus{Cards: []Card{notReadyCard, readyCard}}, logicalSlot: 2, want: true},
		{name: "logical slot missing", status: CardStatus{Cards: []Card{readyCard}}, logicalSlot: 2},
		{name: "logical slot zero", status: CardStatus{Cards: []Card{readyCard}}, logicalSlot: 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.status.logicalSlotReady(tt.logicalSlot); got != tt.want {
				t.Fatalf("logicalSlotReady(%d) = %t, want %t", tt.logicalSlot, got, tt.want)
			}
		})
	}
}

func TestDecodeSlotStatusPhysicalSlotInformation(t *testing.T) {
	tests := []struct {
		name    string
		tlvs    tlv.TLVs
		check   func(*testing.T, SlotStatus)
		wantErr bool
	}{
		{
			name: "with physical slot information",
			tlvs: tlv.TLVs{
				tlv.Bytes(0x10, encodeSlotStatus(2)),
				tlv.Bytes(0x11, encodeSlotInformation()),
			},
			check: func(t *testing.T, got SlotStatus) {
				t.Helper()
				if got.ActiveSlot != 2 {
					t.Fatalf("ActiveSlot = %d, want 2", got.ActiveSlot)
				}
				slot := got.Slots[1]
				if slot.CardProtocol != uim.CardProtocolUICC {
					t.Fatalf("CardProtocol = %d, want %d", slot.CardProtocol, uim.CardProtocolUICC)
				}
				if slot.ValidApplications != 3 {
					t.Fatalf("ValidApplications = %d, want 3", slot.ValidApplications)
				}
				if !bytes.Equal(slot.ATR, []byte{0x3B, 0x9F}) {
					t.Fatalf("ATR = % X, want 3B 9F", slot.ATR)
				}
				if !slot.IsEUICC {
					t.Fatal("IsEUICC = false, want true")
				}
			},
		},
		{
			name: "without physical slot information",
			tlvs: tlv.TLVs{
				tlv.Bytes(0x10, encodeSlotStatus(1)),
			},
			check: func(t *testing.T, got SlotStatus) {
				t.Helper()
				slot := got.Slots[0]
				if slot.CardProtocol != uim.CardProtocolUnknown || slot.ValidApplications != 0 || len(slot.ATR) != 0 || slot.IsEUICC {
					t.Fatalf("Slots[0] = %+v, want zero physical slot information fields", slot)
				}
			},
		},
		{
			name: "physical slot information count mismatch",
			tlvs: tlv.TLVs{
				tlv.Bytes(0x10, encodeSlotStatus(1)),
				tlv.Bytes(0x11, []byte{
					0x01,
					0x01, 0x00, 0x00, 0x00,
					0x01,
					0x01, 0x3B,
					0x00,
				}),
			},
			wantErr: true,
		},
		{
			name: "truncated physical slot information",
			tlvs: tlv.TLVs{
				tlv.Bytes(0x10, encodeSlotStatus(1)),
				tlv.Bytes(0x11, []byte{
					0x02,
					0x01, 0x00, 0x00, 0x00,
					0x01,
					0x01, 0x3B,
				}),
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := decodeSlotStatusChange(tt.tlvs)
			if tt.wantErr {
				if err == nil {
					t.Fatal("UnmarshalTLVs() error = nil, want error")
				}
				return
			}
			if err != nil {
				t.Fatalf("UnmarshalTLVs() error = %v", err)
			}
			tt.check(t, got)
		})
	}
}
