package wds_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/damonto/wwan-go/qcom/idl/wds"
	"github.com/damonto/wwan-go/qcom/tlv"
)

func TestProfileWireFields(t *testing.T) {
	id := wds.ProfileIdentifierType{ProfileType: wds.ProfileType3GPP, ProfileIndex: 7}
	req := wds.ModifyProfileSettingsRequest{
		Profile:                  id,
		APNName:                  new("ims"),
		Username:                 new(""),
		AuthenticationPreference: new(uint8(0)),
		APNTypeMask:              new(uint64(wds.APNTypeMaskIMS | wds.APNTypeMaskEmergency)),
	}
	values, err := req.MarshalTLVs()
	if err != nil {
		t.Fatal(err)
	}
	assertTLV(t, values, 1, []byte{0, 7})
	assertTLV(t, values, 0x14, []byte("ims"))
	assertTLV(t, values, 0x1b, []byte{})
	assertTLV(t, values, 0x1d, []byte{0})
	assertTLV(t, values, 0xdd, []byte{2, 2, 0, 0, 0, 0, 0, 0})
	if _, ok := tlv.Value(values, 0x1c); ok {
		t.Fatal("unset password was encoded")
	}
	req.APNName = new(strings.Repeat("a", 151))
	if _, err := req.MarshalTLVs(); err == nil {
		t.Fatal("oversize APN accepted")
	}
}

func TestProfileSettingsMalformed(t *testing.T) {
	for _, tag := range []byte{0x11, 0x15, 0x17, 0x18, 0x1d, 0x2f, 0xdd} {
		var resp wds.GetProfileSettingsResponse
		if err := resp.UnmarshalTLVs(tlv.TLVs{tlv.Uint(2, uint32(0)), tlv.Bytes(tag, nil)}); err == nil {
			t.Errorf("accepted empty TLV %#x", tag)
		}
	}
}

func TestWDSSetEventReportRequest(t *testing.T) {
	req := wds.SetEventReportRequest{
		ReportChannelRate: new(uint8(1)),
		ReportStats: &wds.StatisticsIndicatorType{
			StatsPeriod: 5,
			StatsMask:   wds.MaskStatsTxPacketsOK | wds.MaskStatsRxBytesOK,
		},
		ReportDataBearerTech: new(uint8(0)),
	}
	values, err := req.MarshalTLVs()
	if err != nil {
		t.Fatal(err)
	}
	assertTLV(t, values, 0x10, []byte{1})
	assertTLV(t, values, 0x11, []byte{5, 0x81, 0, 0, 0})
	assertTLV(t, values, 0x12, []byte{0})
}

func assertTLV(t *testing.T, values tlv.TLVs, tag byte, want []byte) {
	t.Helper()
	if b, ok := tlv.Value(values, tag); !ok || !bytes.Equal(b, want) {
		t.Fatalf("TLV %#x = %x, want %x", tag, b, want)
	}
}
