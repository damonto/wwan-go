package qmi

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/damonto/wwan-go/qcom"
	"github.com/damonto/wwan-go/qcom/idl/sar"
	"github.com/damonto/wwan-go/qcom/idl/wds"
	"github.com/damonto/wwan-go/qcom/tlv"
)

func TestSARSetRFStateRequest(t *testing.T) {
	tests := []struct {
		name      string
		state     sar.RFStateEnumType
		wantError bool
	}{
		{name: "lowest", state: sar.RFStateDefault},
		{name: "highest", state: sar.RFState20},
		{name: "out of range", state: sar.RFState20 + 1, wantError: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var calls []radioTestCall
			if !tt.wantError {
				calls = append(calls, func(req qcom.Request) (qcom.Response, error) {
					value, ok := req.TLVs.Find(1)
					if req.Service != sar.Service ||
						req.MessageID != sar.MessageRFSetState ||
						!ok ||
						!bytes.Equal(value.Value, binary.LittleEndian.AppendUint32(nil, uint32(tt.state))) {
						t.Fatalf("request %+v", req)
					}
					return successfulStatusResponse(req), nil
				})
			}
			b := newRadioTestBackend(t, calls...)
			if err := b.SetSAR(t.Context(), SARState{Enabled: true, PowerLevel: uint32(tt.state)}); (err != nil) != tt.wantError {
				t.Fatalf("SetSARRFState: %v", err)
			}
		})
	}
}

func TestSARGetRFStateResponseUnmarshalTLVs(t *testing.T) {
	tests := []struct {
		name      string
		tlvs      tlv.TLVs
		want      sar.RFStateEnumType
		wantError bool
	}{
		{name: "state", tlvs: tlv.TLVs{tlv.Uint(0x10, uint32(sar.RFState7))}, want: sar.RFState7},
		{name: "missing", wantError: true},
		{name: "truncated", tlvs: tlv.TLVs{tlv.Bytes(0x10, []byte{7, 0, 0})}, wantError: true},
		{name: "trailing byte", tlvs: tlv.TLVs{tlv.Bytes(0x10, []byte{7, 0, 0, 0, 0})}, wantError: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := newRadioTestBackend(t, expectRadioRequest(t, sar.Service, sar.MessageRFGetState, tt.tlvs...))
			got, err := b.SAR(t.Context())
			if (err != nil) != tt.wantError {
				t.Fatalf("UnmarshalTLVs() error = %v, wantError %v", err, tt.wantError)
			}
			if err == nil && got.PowerLevel != uint32(tt.want) {
				t.Fatalf("State = %d, want %d", got.PowerLevel, tt.want)
			}
		})
	}
}

func TestInitialEPSRejectsInvalidPrefix(t *testing.T) {
	for _, tag := range []byte{0x16, 0x17} {
		b := newRadioTestBackend(t, expectRadioRequest(t, wds.Service, wds.MessageGetLTEAttachParams, tlv.Bytes(tag, append(make([]byte, 16), 129))))
		if _, err := b.InitialEPSBearer(t.Context()); err == nil {
			t.Errorf("accepted prefix length 129 in TLV %#x", tag)
		}
	}
}
