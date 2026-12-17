package wds_test

import (
	"bytes"
	"testing"

	"github.com/damonto/wwan-go/qcom/idl/common"
	"github.com/damonto/wwan-go/qcom/idl/wds"
	"github.com/damonto/wwan-go/qcom/tlv"
)

func TestBindMuxDataEndpoint(t *testing.T) {
	for _, tt := range []struct {
		name     string
		endpoint wds.DataEpIDType
		want     []byte
	}{
		{"BAM DMUX", wds.DataEpIDType{EpType: common.DataEpTypeBamDmux, IfaceID: 1}, []byte{5, 0, 0, 0, 1, 0, 0, 0}},
		{"HSUSB", wds.DataEpIDType{EpType: common.DataEpTypeHsusb, IfaceID: 0x12345678}, []byte{2, 0, 0, 0, 0x78, 0x56, 0x34, 0x12}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			req := wds.BindMuxDataPortRequest{EpID: &tt.endpoint}
			got, err := req.MarshalTLVs()
			if err != nil || len(got) != 1 || got[0].Type != 0x10 || got[0].Len != 8 || !bytes.Equal(got[0].Value, tt.want) {
				t.Fatalf("endpoint = %v, %v", got, err)
			}
			var decoded wds.BindMuxDataPortRequest
			if err := decoded.UnmarshalTLVs(got); err != nil || decoded.EpID == nil || *decoded.EpID != tt.endpoint {
				t.Fatalf("decoded = %+v, %v", decoded, err)
			}
			for _, bad := range [][]byte{tt.want[:7], append(tt.want, 0)} {
				if err := decoded.UnmarshalTLVs(tlv.TLVs{{Type: 0x10, Len: uint16(len(bad)), Value: bad}}); err == nil {
					t.Errorf("accepted %x", bad)
				}
			}
		})
	}
}
