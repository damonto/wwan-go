package qcom

import (
	"bytes"
	"slices"
	"testing"

	"github.com/damonto/wwan-go/qcom/idl/uim"
	"github.com/damonto/wwan-go/qcom/tlv"
)

func TestExtendedCardStatus(t *testing.T) {
	// One GW provisioning application on logical slot 3, no 1X applications.
	value := append([]byte{1, 0, 2, 0}, encodeCardStatusForLogicalSlot(3, true)[8:]...)
	info := []byte{3, 0, 0, 0, 0, 0, 0, 2, 0x98, 0x76, 1, 0x3b, 0}
	tr := &fakeTransport{t: t, calls: []transportCall{{
		check: func(r Request) {
			if r.MessageID != 0x2f {
				t.Fatalf("message %x", r.MessageID)
			}
			assertTLV(t, r.TLVs, 0x10, []byte{1})
		},
		resp: successResponse(0x2f, tlv.Bytes(0x13, value), tlv.Bytes(0x14, []byte{3, 0, 0, 2}), tlv.Bytes(0x15, []byte{3, 1, 1, 0}), tlv.Bytes(0x17, info)),
	}}}
	c := &Client{transport: tr, clientIDs: map[ServiceType]uint8{uim.Service: 7}}
	c.logicalSlot.Store(3)
	got, err := c.CardStatus(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !got.logicalSlotReady(3) ||
		got.IndexGWPrimary != 0x200 ||
		got.IndexGWSecondary != 0xffff ||
		got.Index1XPrimary != 0xffff ||
		!slices.Equal(got.IndexGW, []uint16{0x200}) {
		t.Fatalf("status %+v", got)
	}
	card := got.Cards[2]
	if card.HotSwap == nil ||
		*card.HotSwap != 2 ||
		card.SIMBusy == nil ||
		*card.SIMBusy ||
		!bytes.Equal(card.ATR, []byte{0x3b}) ||
		!bytes.Equal(card.ICCID, []byte{0x98, 0x76}) {
		t.Fatalf("card %+v", card)
	}
	fields := tlv.TLVs{tlv.Bytes(0x12, value), tlv.Bytes(0x14, info)}
	got, err = decodeCardStatusChange(fields)
	if err != nil {
		t.Fatal(err)
	}
	clear(fields[1].Value)
	if !got.logicalSlotReady(3) || got.Cards[2].SIMBusy != nil || !bytes.Equal(got.Cards[2].ICCID, []byte{0x98, 0x76}) {
		t.Fatalf("indication %+v", got)
	}
}

func TestCardStatusValidityAndLimits(t *testing.T) {
	if got, err := decodeCardStatusChange(tlv.TLVs{tlv.Bytes(0x10, encodeCardStatus(true)), tlv.Bytes(0x11, []byte{1, 0})}); err != nil || got.Ready() {
		t.Fatalf("invalid slot %+v, %v", got, err)
	}
	for _, tt := range []struct {
		name  string
		value []byte
	}{
		{"too many provisioned applications", append([]byte{6}, make([]byte, 14)...)},
		{"too many cards", []byte{0, 0, 6}},
		{"too many applications", []byte{0, 0, 1, 1, 0, 0, 0, 0, 21}},
		{"truncated", []byte{1, 0}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := decodeCardStatusChange(tlv.TLVs{tlv.Bytes(0x12, tt.value)}); err == nil {
				t.Fatal("accepted invalid extended status")
			}
		})
	}
}

func TestUIMExtendedSlotInfo(t *testing.T) {
	eid := append([]byte{2, 0, 16}, bytes.Repeat([]byte{0x12}, 16)...)
	fields := tlv.TLVs{tlv.Bytes(0x10, encodeSlotStatus(2)), tlv.Bytes(0x12, eid), tlv.Bytes(0x13, []byte{2, 3, 0, 2, 1})}
	status, err := decodeSlotStatusChange(fields)
	if err != nil {
		t.Fatal(err)
	}
	clear(fields[1].Value)
	if !bytes.Equal(status.Slots[1].EID, eid[3:]) ||
		status.Slots[0].ExtendedState != uim.ExtendedCardStateUnknown ||
		!status.Slots[1].ExtendedStateKnown ||
		status.Slots[1].ExtendedError != uim.CardErrorCodePowerDown {
		t.Fatalf("slots = %+v", status.Slots)
	}
	for _, bad := range [][]byte{nil, {1, 0}, {2, 0, 1, 1}, {2, 0, 16}, {2, 0, 0, 0}} {
		if _, err := decodeSlotStatusChange(tlv.TLVs{fields[0], tlv.Bytes(0x12, bad)}); err == nil {
			t.Errorf("invalid slot EID %x accepted", bad)
		}
	}
	tr := &fakeTransport{t: t, calls: []transportCall{
		uimSlotCall(t, 0x63, nil, tlv.Bytes(0x10, []byte{2, 2, 0, 0, 0, 1, 0, 0, 0})),
		uimSlotCall(t, 0x6a, []byte{1, 1, 0, 1}, tlv.Bytes(0x10, []byte{1, 0x83, 1, 0xaa})),
	}}
	c := &Client{transport: tr, clientIDs: map[ServiceType]uint8{uim.Service: 7}}
	mapping, err := c.PhysicalSlotMapping(t.Context())
	if err != nil || len(mapping) != 2 || mapping[0] != 2 || mapping[1] != 1 {
		t.Fatalf("mapping = %v, %v", mapping, err)
	}
	response, err := CallOnce(t.Context(), c, &uim.TerminalCapabilityRequest{Slot: c.LogicalSlot()})
	if err != nil {
		t.Fatal(err)
	}
	caps := optionalItems(response.TerminalCapabilityTLV)
	if len(caps) != 1 || caps[0].Tag != 0x83 || !bytes.Equal(caps[0].Value, []byte{0xaa}) {
		t.Fatalf("caps = %v, %v", caps, err)
	}
}

// Responses and indications have different extended-status tags. The caller
// chooses the schema from the message direction, even when a TLV is missing.
func TestCardStatusRequiresResult(t *testing.T) {
	tr := &fakeTransport{t: t, calls: []transportCall{{resp: Response{MessageID: uim.MessageGetCardStatus, TLVs: tlv.TLVs{tlv.Bytes(0x10, encodeCardStatus(true))}}}}}
	c := &Client{transport: tr, clientIDs: map[ServiceType]uint8{uim.Service: 7}}
	if _, err := c.CardStatus(t.Context()); err == nil {
		t.Fatal("accepted a response without the QMI result")
	}
}
