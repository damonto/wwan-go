package nas_test

import (
	"encoding/binary"
	"slices"
	"testing"

	"github.com/damonto/wwan-go/qcom/idl/nas"
	"github.com/damonto/wwan-go/qcom/tlv"
)

func TestGetCellLocationInfoResponseRejectsMalformedTLVs(t *testing.T) {
	validGERAN := binary.LittleEndian.AppendUint32(nil, 1)
	validGERAN = append(validGERAN, 0x64, 0xF0, 0x10)
	validGERAN = binary.LittleEndian.AppendUint16(validGERAN, 2)
	validGERAN = binary.LittleEndian.AppendUint16(validGERAN, 3)
	validGERAN = append(validGERAN, 4)
	validGERAN = binary.LittleEndian.AppendUint32(validGERAN, 5)
	validGERAN = binary.LittleEndian.AppendUint16(validGERAN, 6)
	validGERAN = append(validGERAN, 0)

	validUMTS := binary.LittleEndian.AppendUint16(nil, 1)
	validUMTS = append(validUMTS, 0x64, 0xF0, 0x10)
	for range 5 {
		validUMTS = binary.LittleEndian.AppendUint16(validUMTS, 2)
	}
	validUMTS = append(validUMTS, 0, 0)

	validLTEIntra := []byte{1, 0x64, 0xF0, 0x10}
	validLTEIntra = binary.LittleEndian.AppendUint16(validLTEIntra, 1)
	validLTEIntra = binary.LittleEndian.AppendUint32(validLTEIntra, 2)
	validLTEIntra = binary.LittleEndian.AppendUint16(validLTEIntra, 3)
	validLTEIntra = binary.LittleEndian.AppendUint16(validLTEIntra, 4)
	validLTEIntra = append(validLTEIntra, 5, 6, 7, 8, 0)

	tests := []struct {
		name string
		tlv  tlv.TLV
	}{
		{name: "GERAN truncated", tlv: tlv.Bytes(0x10, validGERAN[:len(validGERAN)-1])},
		{name: "GERAN neighbor truncated", tlv: tlv.Bytes(0x10, append(slices.Clone(validGERAN[:len(validGERAN)-1]), 1))},
		{name: "GERAN trailing data", tlv: tlv.Bytes(0x10, append(slices.Clone(validGERAN), 1))},
		{name: "UMTS truncated", tlv: tlv.Bytes(0x11, validUMTS[:len(validUMTS)-1])},
		{name: "UMTS monitored cell truncated", tlv: tlv.Bytes(0x11, append(slices.Clone(validUMTS[:len(validUMTS)-2]), 1))},
		{name: "CDMA length", tlv: tlv.Bytes(0x12, make([]byte, 15))},
		{name: "LTE intrafrequency truncated", tlv: tlv.Bytes(0x13, validLTEIntra[:len(validLTEIntra)-1])},
		{name: "LTE intrafrequency cell truncated", tlv: tlv.Bytes(0x13, append(slices.Clone(validLTEIntra[:len(validLTEIntra)-1]), 1))},
		{name: "LTE interfrequency truncated", tlv: tlv.Bytes(0x14, []byte{1, 1})},
		{name: "LTE GERAN truncated", tlv: tlv.Bytes(0x15, []byte{1, 1})},
		{name: "LTE WCDMA truncated", tlv: tlv.Bytes(0x16, []byte{1, 1})},
		{name: "UMTS cell ID length", tlv: tlv.Bytes(0x17, make([]byte, 3))},
		{name: "UMTS LTE neighbor truncated", tlv: tlv.Bytes(0x18, []byte{0, 0, 0, 0, 1})},
		{name: "LTE timing advance length", tlv: tlv.Bytes(0x1E, make([]byte, 3))},
		{name: "LTE intra EARFCN length", tlv: tlv.Bytes(0x27, make([]byte, 3))},
		{name: "LTE inter EARFCN count missing", tlv: tlv.Bytes(0x28, nil)},
		{name: "LTE inter EARFCN truncated", tlv: tlv.Bytes(0x28, []byte{1, 0, 0, 0})},
		{name: "UMTS LTE EARFCN trailing data", tlv: tlv.Bytes(0x29, []byte{0, 1})},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got nas.GetCellLocationInfoResponse
			if err := got.UnmarshalTLVs(tlv.TLVs{tlv.Uint(2, uint32(0)), tt.tlv}); err == nil {
				t.Fatal("UnmarshalTLVs() error = nil, want malformed TLV error")
			}
		})
	}
}
