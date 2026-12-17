package wda_test

import (
	"testing"

	"github.com/damonto/wwan-go/qcom/idl/wda"
	"github.com/damonto/wwan-go/qcom/tlv"
)

func TestWDAGetDataFormatResponseUnmarshalTLVs(t *testing.T) {
	tests := []struct {
		name    string
		tlvs    tlv.TLVs
		check   func(*testing.T, wda.GetDataFormatResponse)
		wantErr bool
	}{
		{
			name: "raw IP and QMAP",
			tlvs: tlv.TLVs{
				tlv.Uint(0x10, uint8(0)),
				tlv.Uint(0x11, uint32(wda.LinkLayerIPMode)),
				tlv.Uint(0x12, uint32(wda.UlDataAggQmapV5Enabled)),
				tlv.Uint(0x13, uint32(wda.UlDataAggQmapV5Enabled)),
				tlv.Uint(0x15, uint32(32)),
				tlv.Uint(0x16, uint32(32768)),
				tlv.Uint(0x17, uint32(16)),
				tlv.Uint(0x18, uint32(16384)),
				tlv.Uint(0x19, uint32(wda.QosHdrFormat6Byte)),
				tlv.Uint(0x1A, uint32(4)),
				tlv.Uint(0x1B, uint8(1)),
			},
			check: func(t *testing.T, got wda.GetDataFormatResponse) {
				if got.LinkProt == nil || *got.LinkProt != wda.LinkLayerIPMode || got.UlDataAggregationProtocol == nil || *got.UlDataAggregationProtocol != wda.UlDataAggQmapV5Enabled || got.DlDataAggregationMaxSize == nil || *got.DlDataAggregationMaxSize != 32768 || got.UlDataAggregationMaxDatagrams == nil || *got.UlDataAggregationMaxDatagrams != 16 || got.FlowControl == nil || *got.FlowControl != 1 {
					t.Fatalf("format = %+v", got)
				}
			}}, {
			name: "optional fields absent",
			check: func(t *testing.T, got wda.GetDataFormatResponse) {
				if got.LinkProt != nil || got.QosFormat != nil {
					t.Fatalf("known flags set for empty response: %+v", got)
				}
			},
		},
		{
			name:    "truncated link protocol",
			tlvs:    tlv.TLVs{tlv.Bytes(0x11, []byte{2})},
			wantErr: true,
		},
		{
			name:    "truncated flow control",
			tlvs:    tlv.TLVs{tlv.Bytes(0x1B, nil)},
			wantErr: true,
		},
		{
			name:    "QoS format trailing byte",
			tlvs:    tlv.TLVs{tlv.Bytes(0x10, []byte{1, 0})},
			wantErr: true,
		},
		{
			name:    "uint32 trailing byte",
			tlvs:    tlv.TLVs{tlv.Bytes(0x11, make([]byte, 5))},
			wantErr: true,
		},
		{
			name:    "flow control trailing byte",
			tlvs:    tlv.TLVs{tlv.Bytes(0x1B, []byte{1, 0})},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var response wda.GetDataFormatResponse
			err := response.UnmarshalTLVs(append(tlv.TLVs{tlv.Uint(2, uint32(0))}, tt.tlvs...))
			if tt.wantErr {
				if err == nil {
					t.Fatal("UnmarshalTLVs() error = nil, want non-nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("UnmarshalTLVs() error = %v", err)
			}
			tt.check(t, response)
		})
	}
}
