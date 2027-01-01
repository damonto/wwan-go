package idl_test

import (
	"bytes"
	"encoding"
	"encoding/json"
	"fmt"
	"maps"
	"testing"

	"github.com/damonto/wwan-go/qcom/idl/cat2"
	"github.com/damonto/wwan-go/qcom/idl/wda"
	"github.com/damonto/wwan-go/qcom/idl/wds"
)

func TestEnumJSON(t *testing.T) {
	type record struct {
		Mode    cat2.ConfigMode
		Family  wds.IPFamilyPreference
		Reasons map[wds.VerboseCallEndReasonTypeEnum]wds.CallEndReason
	}
	for _, tt := range []struct {
		name   string
		input  string
		output string
		want   record
	}{
		{
			"named codes",
			`{"Mode":" Decoded-Pull ","Family":"IPv6","Reasons":{"INTERNAL":"generic-unspecified"}}`,
			`{"Mode":"decoded-pull","Family":"ipv6","Reasons":{"internal":"generic-unspecified"}}`,
			record{cat2.ConfigModeDecodedPullonly, wds.IPFamilyPrefIPv6, map[wds.VerboseCallEndReasonTypeEnum]wds.CallEndReason{wds.VcerTypeInternal: wds.CerUnspecified}},
		},
		{
			"numeric spellings of known codes",
			`{"Mode":"5","Family":"2","Reasons":{"12":"1"}}`,
			`{"Mode":"custom-raw","Family":"non-ip","Reasons":{"handoff":"generic-unspecified"}}`,
			record{cat2.ConfigModeCustomRaw, wds.IPFamilyPrefNonIP, map[wds.VerboseCallEndReasonTypeEnum]wds.CallEndReason{wds.VcerTypeHandoff: wds.CerUnspecified}},
		},
		{
			"unlabelled signed codes",
			`{"Mode":"-128","Family":"127","Reasons":{"-32768":"32767"}}`,
			`{"Mode":"-128","Family":"127","Reasons":{"-32768":"32767"}}`,
			record{-128, 127, map[wds.VerboseCallEndReasonTypeEnum]wds.CallEndReason{-32768: 32767}},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var got record
			if err := json.Unmarshal([]byte(tt.input), &got); err != nil {
				t.Fatal(err)
			}
			if got.Mode != tt.want.Mode || got.Family != tt.want.Family || !maps.Equal(got.Reasons, tt.want.Reasons) {
				t.Fatalf("decoded = %+v, want %+v", got, tt.want)
			}
			if data, err := json.Marshal(got); err != nil || string(data) != tt.output {
				t.Errorf("Marshal() = %s, %v, want %s", data, err, tt.output)
			}
		})
	}
}

func TestEnumTextRejectsInvalidCodes(t *testing.T) {
	type code interface {
		encoding.TextUnmarshaler
		fmt.Stringer
	}
	for _, tt := range []struct {
		value code
		below string
		above string
	}{
		{new(cat2.ConfigModeGobi), "-129", "128"},
		{new(wds.IPFamilyPrefIPv4), "-129", "128"},
		{new(wds.CerUnspecified), "-32769", "32768"},
		{new(wds.VcerTypePpp), "-32769", "32768"},
		{new(wda.UlDataAggQmapV5Enabled), "-1", "4294967296"},
		{new(wda.DlDataAggQmapV4Enabled), "-1", "4294967296"},
	} {
		t.Run(fmt.Sprintf("%T", tt.value), func(t *testing.T) {
			original := tt.value.String()
			for _, input := range []string{"", "bad-label", "1.5", tt.below, tt.above} {
				if err := tt.value.UnmarshalText([]byte(input)); err == nil || tt.value.String() != original {
					t.Errorf("UnmarshalText(%q) = %s, %v, want an error and %s", input, tt.value, err, original)
				}
			}
		})
	}
}

func TestAggregationProtocolText(t *testing.T) {
	for _, tt := range []struct {
		uplink   wda.UlDataAggProtocol
		downlink wda.DlDataAggProtocol
		label    string
	}{
		{wda.UlDataAggDisabled, wda.DlDataAggDisabled, "disabled"},
		{wda.UlDataAggTlpEnabled, wda.DlDataAggTlpEnabled, "TLP"},
		{wda.UlDataAggQcNcmEnabled, wda.DlDataAggQcNcmEnabled, "QC-NCM"},
		{wda.UlDataAggMbimEnabled, wda.DlDataAggMbimEnabled, "MBIM"},
		{wda.UlDataAggRndisEnabled, wda.DlDataAggRndisEnabled, "RNDIS"},
		{wda.UlDataAggQmapEnabled, wda.DlDataAggQmapEnabled, "QMAP"},
		{wda.UlDataAggQmapV2Enabled, wda.DlDataAggQmapV2Enabled, "QMAPv2"},
		{wda.UlDataAggQmapV3Enabled, wda.DlDataAggQmapV3Enabled, "QMAPv3"},
		{wda.UlDataAggQmapV4Enabled, wda.DlDataAggQmapV4Enabled, "QMAPv4"},
		{wda.UlDataAggQmapV5Enabled, wda.DlDataAggQmapV5Enabled, "QMAPv5"},
		{0xffffffff, 0xffffffff, "4294967295"},
	} {
		t.Run(tt.label, func(t *testing.T) {
			for _, value := range []encoding.TextMarshaler{tt.uplink, tt.downlink} {
				if text, err := value.MarshalText(); err != nil || string(text) != tt.label {
					t.Fatalf("MarshalText(%T) = %q, %v, want %q", value, text, err, tt.label)
				}
			}
			var uplink wda.UlDataAggProtocol
			if err := uplink.UnmarshalText([]byte(tt.label)); err != nil || uplink != tt.uplink {
				t.Errorf("uplink = %d, %v, want %d", uplink, err, tt.uplink)
			}
			var downlink wda.DlDataAggProtocol
			if err := downlink.UnmarshalText([]byte(tt.label)); err != nil || downlink != tt.downlink {
				t.Errorf("downlink = %d, %v, want %d", downlink, err, tt.downlink)
			}
		})
	}
}

func TestCallEndReasonLabels(t *testing.T) {
	for _, tt := range []struct {
		reason wds.CallEndReason
		label  string
	}{
		{wds.CerAuthFailed, "generic-authentication-failed"},
		{wds.CerCDMALock, "cdma-lock"},
		{wds.CerUnknownAPN, "gsm-wcdma-unknown-apn"},
		{wds.CerHdrCsTimeout, "evdo-hdr-connection-setup-timeout"},
	} {
		t.Run(tt.label, func(t *testing.T) {
			text, err := tt.reason.MarshalText()
			if err != nil || string(text) != tt.label {
				t.Fatalf("MarshalText() = %q, %v, want %q", text, err, tt.label)
			}
			var decoded wds.CallEndReason
			if err := decoded.UnmarshalText(text); err != nil || decoded != tt.reason {
				t.Errorf("UnmarshalText() = %d, %v, want %d", decoded, err, tt.reason)
			}
		})
	}
}

func TestEnumTextToQMIRequest(t *testing.T) {
	var req cat2.SetConfigurationRequest
	if err := json.Unmarshal([]byte(`{"CATConfigMode":"custom-raw"}`), &req); err != nil {
		t.Fatal(err)
	}
	values, err := req.MarshalTLVs()
	if err != nil {
		t.Fatal(err)
	}
	want := []byte{0x01, 0x01, 0x00, 0x05}
	if data, err := values.MarshalBinary(); err != nil || !bytes.Equal(data, want) {
		t.Errorf("CAT configuration TLVs = %x, %v, want %x", data, err, want)
	}
}
