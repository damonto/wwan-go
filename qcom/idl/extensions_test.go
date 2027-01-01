package idl_test

import (
	"bytes"
	"testing"

	"github.com/damonto/wwan-go/qcom/idl"
	"github.com/damonto/wwan-go/qcom/idl/ctl"
	"github.com/damonto/wwan-go/qcom/idl/dms"
	"github.com/damonto/wwan-go/qcom/idl/loc"
	"github.com/damonto/wwan-go/qcom/idl/nas"
	"github.com/damonto/wwan-go/qcom/idl/oma"
	"github.com/damonto/wwan-go/qcom/idl/pds"
	"github.com/damonto/wwan-go/qcom/idl/ssc"
	"github.com/damonto/wwan-go/qcom/idl/wda"
	"github.com/damonto/wwan-go/qcom/tlv"
)

// These additions do not exist in the Qualcomm C oracle. Keep the expected
// wire bytes independent of both the generator and the shared codec.
func TestSupplementalMessages(t *testing.T) {
	for _, tc := range []struct {
		name         string
		message      idl.TLVCodec
		want         []byte
		rawLastField bool
	}{
		{
			name:         "CTL path without length prefix",
			message:      &ctl.InternalProxyOpenRequest{DevicePath: "/dev/x"},
			want:         []byte{1, 6, 0, '/', 'd', 'e', 'v', '/', 'x'},
			rawLastField: true,
		},
		{
			name:    "WDA hardware",
			message: &wda.GetEthernetConfigResponse{HardwareConfig: new(uint32(0x1234))},
			want:    []byte{2, 4, 0, 0, 0, 0, 0, 16, 4, 0, 0x34, 0x12, 0, 0},
		},
		{name: "OMA explicit zero", message: &oma.StartSessionRequest{SessionType: new(uint8)}, want: []byte{16, 1, 0, 0}},
		{
			name: "PDS tracking",
			message: &pds.SetDefaultTrackingSessionRequest{
				Info: pds.SetDefaultTrackingSessionRequestInfoType{
					SessionOperation:    1,
					PositionDataTimeout: 2,
					Interval:            0x1234,
					AccuracyThreshold:   10,
				},
			},
			want: []byte{1, 10, 0, 1, 2, 0x34, 0x12, 0, 0, 10, 0, 0, 0},
		},
		{name: "SSC two-byte count", message: &ssc.ControlRequest{Data: []byte{1, 2, 3}}, want: []byte{1, 5, 0, 3, 0, 1, 2, 3}},
		{
			name: "LOC network order address and little endian port",
			message: &loc.SetServerRequest{
				ServerType: 1,
				IPv6: &loc.SetServerRequestIPv6Type{
					IPv6Address: [16]byte{0x20, 1, 0xd, 0xb8, 15: 1},
					IPv6Port:    0x1234,
				},
			},
			want: []byte{1, 4, 0, 1, 0, 0, 0, 17, 20, 0, 0x20, 1, 0xd, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 0x34, 0x12, 0, 0},
		},
		{
			name: "DMS fixed unique ID and nested string",
			message: &dms.SetFirmwarePreferenceRequest{
				List: []dms.SetFirmwarePreferenceRequestListType{
					{
						Type:     1,
						UniqueID: [16]byte{0xa, 15: 0xf},
						BuildID:  "AB",
					},
				},
			},
			want: []byte{1, 21, 0, 1, 1, 0xa, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0xf, 2, 'A', 'B'},
		},
		{
			name:    "DMS maximum without download list",
			message: &dms.SetFirmwarePreferenceResponse{MaximumBuildIDLength: new(uint8(80))},
			want:    []byte{2, 4, 0, 0, 0, 0, 0, 16, 1, 0, 80},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fields, err := tc.message.MarshalTLVs()
			if err != nil {
				t.Fatal(err)
			}
			b, err := fields.MarshalBinary()
			if err != nil || !bytes.Equal(b, tc.want) {
				t.Fatalf("encoded %x, want %x, error %v", b, tc.want, err)
			}
			if err := tc.message.UnmarshalTLVs(fields); err != nil {
				t.Fatal(err)
			}
			if !tc.rawLastField {
				last := fields[len(fields)-1]
				fields[len(fields)-1] = tlv.Bytes(last.Type, last.Value[:len(last.Value)-1])
				if err := tc.message.UnmarshalTLVs(fields); err == nil {
					t.Fatal("accepted truncated field")
				}
			}
			for _, v := range fields {
				clear(v.Value)
			}
			fields, err = tc.message.MarshalTLVs()
			if err != nil {
				t.Fatal(err)
			}
			b, err = fields.MarshalBinary()
			if err != nil || !bytes.Equal(b, tc.want) {
				t.Fatalf("input mutation or failed decode changed message to %x, %v", b, err)
			}
		})
	}
}

func TestNRCellLocation(t *testing.T) {
	var r nas.GetCellLocationInfoResponse
	cell := []byte{0x64, 0xf0, 0x10, 1, 2, 3, 8, 7, 6, 5, 4, 3, 2, 1, 0x34, 0x12, 0xf6, 0xff, 0x9c, 0xff, 20, 0}
	fields := tlv.TLVs{tlv.Bytes(2, make([]byte, 4)), tlv.Bytes(0x2e, []byte{4, 3, 2, 1}), tlv.Bytes(0x2f, cell)}
	if err := r.UnmarshalTLVs(fields); err != nil {
		t.Fatal(err)
	}
	got := r.NR5GCellInformation
	if r.NR5GARFCN == nil || *r.NR5GARFCN != 0x01020304 || got == nil || got.GlobalCellID != 0x0102030405060708 || got.PhysicalCellID != 0x1234 || got.RSRQ != -10 || got.RSRP != -100 || got.Snr != 20 || got.TrackingAreaCode != [3]byte{1, 2, 3} {
		t.Fatalf("unexpected NR data %+v", got)
	}
	for _, bad := range [][]byte{cell[:21], append(cell, 0)} {
		fields[2] = tlv.Bytes(0x2f, bad)
		if err := r.UnmarshalTLVs(fields); err == nil {
			t.Fatalf("accepted %d-byte cell", len(bad))
		}
	}
}
