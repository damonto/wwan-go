package nas_test

import (
	"bytes"
	"testing"

	"github.com/damonto/wwan-go/qcom/idl/nas"
	"github.com/damonto/wwan-go/qcom/tlv"
)

func TestNASAttachDetach(t *testing.T) {
	tests := []struct {
		name   string
		action nas.PsAttachAction
	}{
		{name: "attach", action: nas.PsActionAttach},
		{name: "detach", action: nas.PsActionDetach},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := nas.InitiateAttachRequest{PsAttachAction: &tt.action}
			service, id, _ := req.QMICommand()
			fields, err := req.MarshalTLVs()
			if err != nil || service != nas.Service || id != nas.MessageInitiateAttach {
				t.Fatalf("attach request=%+v, %v", req, err)
			}
			if v, ok := tlv.Value(fields, 0x10); !ok || !bytes.Equal(v, []byte{byte(tt.action)}) {
				t.Fatalf("attach action = %x", v)
			}

		})
	}
}

func TestNASPreferredNetworks(t *testing.T) {
	var r nas.GetPreferredNetworksResponse
	err := r.UnmarshalTLVs(tlv.TLVs{tlv.Uint(2, uint32(0)),
		tlv.Bytes(0x10, []byte{2, 0, 0xcc, 1, 0, 0, 0, 0x40, 0x36, 1, 4, 1, 0, 0x50}),
		tlv.Bytes(0x11, []byte{1, 0, 1, 0, 1, 0, 0xff, 0xff}),
		tlv.Bytes(0x12, []byte{2, 0xcc, 1, 0, 0, 0, 0x36, 1, 4, 1, 1}),
		tlv.Bytes(0x13, []byte{1, 1, 0, 1, 0, 1}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(*r.NAS3GPPPreferredNetworks) != 2 ||
		(*r.Static3GPPPreferredNetworks)[0].RadioAccessTechnology != 0xffff ||
		(*r.NAS3GPPMNCIncludesPCSDigit)[1].MNCIncludesPCSDigit != 1 ||
		(*r.Static3GPPMNCIncludesPCSDigit)[0].MCC != 1 {
		t.Fatalf("networks=%+v", r)
	}
}

func TestNASPreferredNetworksRejectsMalformedTLVs(t *testing.T) {
	tests := []struct {
		name  string
		typ   byte
		value []byte
	}{
		{name: "network count missing", typ: 0x10, value: []byte{1}},
		{name: "network truncated", typ: 0x10, value: []byte{1, 0, 0}},
		{name: "static count too large", typ: 0x11, value: []byte{41, 0}},
		{name: "MNC status count missing", typ: 0x12},
		{name: "MNC status truncated", typ: 0x12, value: []byte{1, 0}},
		{name: "static MNC status trailing", typ: 0x13, value: []byte{0, 1}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var networks nas.GetPreferredNetworksResponse
			if err := networks.UnmarshalTLVs(tlv.TLVs{tlv.Uint(2, uint32(0)), tlv.Bytes(tt.typ, tt.value)}); err == nil {
				t.Fatal("UnmarshalTLVs() error = nil, want non-nil")
			}
		})
	}
}

func TestGetSystemSelectionPreferenceResponseRejectsMalformedTLVs(t *testing.T) {
	tests := []struct {
		name string
		tlv  tlv.TLV
	}{
		{name: "emergency mode", tlv: tlv.Bytes(0x10, nil)},
		{name: "mode preference", tlv: tlv.Bytes(0x11, []byte{1})},
		{name: "band preference", tlv: tlv.Bytes(0x12, make([]byte, 7))},
		{name: "PRL preference", tlv: tlv.Bytes(0x13, []byte{1})},
		{name: "roaming preference", tlv: tlv.Bytes(0x14, []byte{1})},
		{name: "LTE band preference", tlv: tlv.Bytes(0x15, make([]byte, 7))},
		{name: "network selection", tlv: tlv.Bytes(0x16, nil)},
		{name: "service domain", tlv: tlv.Bytes(0x18, make([]byte, 3))},
		{name: "GSM/WCDMA order", tlv: tlv.Bytes(0x19, make([]byte, 3))},
		{name: "TD-SCDMA bands", tlv: tlv.Bytes(0x1A, make([]byte, 7))},
		{name: "manual PLMN", tlv: tlv.Bytes(0x1B, make([]byte, 4))},
		{name: "acquisition order count", tlv: tlv.Bytes(0x1C, nil)},
		{name: "acquisition order list", tlv: tlv.Bytes(0x1C, []byte{2, 8})},
		{name: "acquisition order too long", tlv: tlv.Bytes(0x1C, []byte{10 + 1})},
		{name: "registration restriction", tlv: tlv.Bytes(0x1D, make([]byte, 3))},
		{name: "usage preference", tlv: tlv.Bytes(0x1F, make([]byte, 3))},
		{name: "voice domain", tlv: tlv.Bytes(0x20, make([]byte, 3))},
		{name: "LTE disable cause", tlv: tlv.Bytes(0x21, make([]byte, 3))},
		{name: "disabled RAT mask", tlv: tlv.Bytes(0x22, []byte{1})},
		{name: "extended LTE bands", tlv: tlv.Bytes(0x23, make([]byte, 31))},
		{name: "NR5G bands", tlv: tlv.Bytes(0x28, make([]byte, 63))},
		{name: "NR5G disable mode", tlv: tlv.Bytes(0x2B, make([]byte, 3))},
		{name: "NR5G SA bands", tlv: tlv.Bytes(0x2C, make([]byte, 63))},
		{name: "NR5G NSA bands", tlv: tlv.Bytes(0x2D, make([]byte, 63))},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got nas.GetSystemSelectionPreferenceResponse
			if err := got.UnmarshalTLVs(tlv.TLVs{tlv.Uint(2, uint32(0)), tt.tlv}); err == nil {
				t.Fatal("UnmarshalTLVs() error = nil, want non-nil")
			}
		})
	}
}
