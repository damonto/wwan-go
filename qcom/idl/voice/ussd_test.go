package voice_test

import (
	"encoding/binary"
	"testing"

	"github.com/damonto/wwan-go/qcom/idl/voice"
	"github.com/damonto/wwan-go/qcom/tlv"
)

func TestDecodeOrigUSSDResponse(t *testing.T) {
	tests := []struct {
		name string
		tlvs tlv.TLVs
	}{
		{
			name: "Qualcomm call control",
			tlvs: tlv.TLVs{
				tlv.Bytes(0x10, binary.LittleEndian.AppendUint16(nil, 0x1234)),
				tlv.Bytes(0x11, []byte{byte(voice.AlphaDcsGSM), 2, 'h', 'i'}),
				tlv.Bytes(0x12, []byte{byte(voice.UssDcsASCII), 2, 'o', 'k'}),
				tlv.Bytes(0x13, []byte{byte(voice.CcResultTypeSups)}),
				tlv.Bytes(0x14, []byte{7}),
				tlv.Bytes(0x15, []byte{byte(voice.CcSupsResultServiceTypeUSSD), 0}),
				tlv.Bytes(0x16, []byte{2, 'A', 0, 'B', 0}),
				tlv.Bytes(0x18, binary.LittleEndian.AppendUint16(nil, 500)),
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got voice.OrigUSSDResponse
			err := got.UnmarshalTLVs(append(tlv.TLVs{tlv.Uint(2, uint32(0))}, tt.tlvs...))
			if err != nil {
				t.Fatalf("voice.OrigUSSDResponse.UnmarshalTLVs() error = %v", err)
			}
			if got.FailureCause == nil || *got.FailureCause != 0x1234 || got.UssInfo == nil || string(got.UssInfo.UssData) != "ok" {
				t.Fatalf("network result = %+v", got)
			}
			if got.AlphaID == nil || string(got.AlphaID.AlphaText) != "hi" || got.CcResultType == nil || *got.CcResultType != voice.CcResultTypeSups {
				t.Fatalf("call-control result = %+v", got)
			}
			if got.CallID == nil || *got.CallID != 7 || got.CcSupsResult == nil || got.CcSupsResult.ServiceType != voice.CcSupsResultServiceTypeUSSD {
				t.Fatalf("supplementary result = %+v", got)
			}
			if got.UssInfoUtf16 == nil || len(*got.UssInfoUtf16) != 2 || (*got.UssInfoUtf16)[0] != 'A' || got.SIPErrorCode == nil || *got.SIPErrorCode != 500 {
				t.Fatalf("extended result = %+v", got)
			}
		})
	}
}

func TestVoiceUSSDDecodersRejectMalformedValues(t *testing.T) {
	for _, v := range [][]byte{nil, {1}, {1, 2, 'x'}, {1, 1, 'x', 'y'}} {
		var r voice.OrigUSSDResponse
		if err := r.UnmarshalTLVs(tlv.TLVs{tlv.Uint(2, uint32(0)), tlv.Bytes(0x12, v)}); err == nil {
			t.Errorf("accepted USSD %x", v)
		}
	}
}
