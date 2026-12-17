package qcom

import (
	"context"
	"encoding/binary"
	"slices"
	"testing"

	"github.com/damonto/wwan-go/qcom/idl/nas"
	"github.com/damonto/wwan-go/qcom/tlv"
)

const (
	nasTLVScanNetworkTypes      = 0x10
	nasTLVScanType              = 0x11
	nasTLVScanBandPreference    = 0x12
	nasTLVScanLTEBandPreference = 0x13
	nasTLVScanTDSBandPreference = 0x14
	nasTLVScanScope             = 0x1A
	nasTLVScanLTEBandsExtended  = 0x1B

	nasTLVScanNetworks      = 0x10
	nasTLVScanRadioAccess   = 0x11
	nasTLVScanMNCThreeDigit = 0x12
	nasTLVScanResult        = 0x13
	nasTLVScanNameSources   = 0x16

	nasTLVRegisterAction        = 0x01
	nasTLVRegisterManualNetwork = 0x10
	nasTLVRegisterDuration      = 0x11
	nasTLVRegisterMNCThreeDigit = 0x12
)

func TestNASPerformNetworkScanRequest(t *testing.T) {
	networkTypes := uint8(nas.NetworkTypeLTEOnly | nas.NetworkTypeWCDMAOnly)
	scanType := nas.ScanTypePLMN
	band := uint64(0x0102030405060708)
	lteBand := uint64(0x1122334455667788)
	tdsBand := uint64(0x3F)
	scope := nas.ScanScopeAcqDb
	lteExtended := nas.LTEBandPrefMaskExtType{Bits1To64: 1, Bits65To128: 2, Bits129To192: 3, Bits193To256: 4}
	tests := []struct {
		name    string
		config  nas.PerformNetworkScanRequest
		check   func(*testing.T, Request)
		wantErr bool
	}{
		{
			name: "all filters",
			config: nas.PerformNetworkScanRequest{
				NetworkType:     &networkTypes,
				ScanType:        &scanType,
				BandPref:        &band,
				LTEBandPref:     &lteBand,
				TDSCDMABandPref: &tdsBand,
				ScanScope:       &scope,
				LTEBandPrefExt:  &lteExtended,
			},
			check: func(t *testing.T, req Request) {
				assertTLV(t, req.TLVs, nasTLVScanNetworkTypes, []byte{0x06})
				assertTLV(t, req.TLVs, nasTLVScanType, []byte{0, 0, 0, 0})
				assertTLV(t, req.TLVs, nasTLVScanBandPreference, binary.LittleEndian.AppendUint64(nil, uint64(band)))
				assertTLV(t, req.TLVs, nasTLVScanLTEBandPreference, binary.LittleEndian.AppendUint64(nil, uint64(lteBand)))
				assertTLV(t, req.TLVs, nasTLVScanTDSBandPreference, binary.LittleEndian.AppendUint64(nil, uint64(tdsBand)))
				assertTLV(t, req.TLVs, nasTLVScanScope, []byte{1, 0, 0, 0})
				assertTLV(t, req.TLVs, nasTLVScanLTEBandsExtended, mustMarshalBinary(t, lteExtended))
			},
		},
		{
			name: "empty filters",
			check: func(t *testing.T, req Request) {
				if len(req.TLVs) != 0 {
					t.Fatalf("TLVs len = %d, want 0", len(req.TLVs))
				}
			},
		},
		{
			name:    "scan type out of range",
			config:  nas.PerformNetworkScanRequest{ScanType: ptr(nas.ScanTypeCellSearch + 1)},
			wantErr: true,
		},
		{name: "scope out of range", config: nas.PerformNetworkScanRequest{ScanScope: ptr(nas.ScanScopeAcqDb + 1)}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.wantErr {
				if _, err := (&Client{}).NetworkScan(t.Context(), tt.config); err == nil {
					t.Fatal("invalid scan accepted")
				}
				return
			}
			req, err := NewRequest(&tt.config)
			if err != nil {
				t.Fatalf("Request() error = %v", err)
			}
			if req.Service != nas.Service ||
				req.MessageID != nas.MessagePerformNetworkScan {
				t.Fatalf("Request() = %+v", req)
			}
			tt.check(t, req)
		})
	}
}

func TestNASNetworkScanUnmarshalTLVs(t *testing.T) {
	networks := []byte{2, 0, 0xcc, 1, 1, 0, 0x65, 7, 'C', 'a', 'r', 'r', 'i', 'e', 'r', 0x36, 1, 4, 1, 0xaa, 4, 'A', 'w', 'a', 'y'}
	radios := []byte{3, 0, 0xcc, 1, 1, 0, 8, 0xcc, 1, 1, 0, 12, 0x36, 1, 4, 1, 8}
	mncDigits := []byte{2, 0, 0xcc, 1, 1, 0, 1, 0x36, 1, 4, 1, 1}
	nameSources := []byte{2}
	nameSources = binary.LittleEndian.AppendUint32(nameSources, uint32(nas.NwNameSourceNitz))
	nameSources = binary.LittleEndian.AppendUint32(nameSources, uint32(nas.NwNameSourceMCCMNC))
	tests := []struct {
		name        string
		tlvs        tlv.TLVs
		hasNetworks bool
		wantErr     bool
	}{
		{name: "no optional fields"},
		{
			name: "visible LTE and NR networks",
			tlvs: tlv.TLVs{
				tlv.Bytes(nasTLVScanNetworks, networks),
				tlv.Bytes(nasTLVScanNameSources, nameSources),
				tlv.Bytes(nasTLVScanRadioAccess, radios),
				tlv.Bytes(nasTLVScanMNCThreeDigit, mncDigits),
				tlv.Uint(nasTLVScanResult, uint32(nas.ScanSuccess)),
			},
			hasNetworks: true,
		},
		{name: "network count truncated", tlvs: tlv.TLVs{tlv.Bytes(nasTLVScanNetworks, []byte{1})}, wantErr: true},
		{
			name:    "network count too large",
			tlvs:    tlv.TLVs{tlv.Bytes(nasTLVScanNetworks, []byte{nas.PreferredPLMNListMax + 1, 0})},
			wantErr: true,
		},
		{name: "network entry truncated", tlvs: tlv.TLVs{tlv.Bytes(nasTLVScanNetworks, []byte{1, 0, 1, 0})}, wantErr: true},
		{
			name:    "network description truncated",
			tlvs:    tlv.TLVs{tlv.Bytes(nasTLVScanNetworks, []byte{1, 0, 1, 0, 2, 0, 0, 2, 'A'})},
			wantErr: true,
		},
		{name: "network trailing data", tlvs: tlv.TLVs{tlv.Bytes(nasTLVScanNetworks, []byte{0, 0, 1})}, wantErr: true},
		{name: "name source count truncated", tlvs: tlv.TLVs{tlv.Bytes(nasTLVScanNameSources, nil)}, wantErr: true},
		{
			name: "name source length mismatch",
			tlvs: tlv.TLVs{
				tlv.Bytes(nasTLVScanNetworks, []byte{1, 0, 1, 0, 2, 0, 0, 0}),
				tlv.Bytes(nasTLVScanNameSources, []byte{1, 0}),
			},
			wantErr: true,
		},
		{
			name: "name source count mismatch",
			tlvs: tlv.TLVs{
				tlv.Bytes(nasTLVScanNetworks, []byte{1, 0, 1, 0, 2, 0, 0, 0}),
				tlv.Bytes(nasTLVScanNameSources, []byte{0}),
			},
			wantErr: true,
		},
		{name: "radio count truncated", tlvs: tlv.TLVs{tlv.Bytes(nasTLVScanRadioAccess, []byte{1})}, wantErr: true},
		{name: "radio list truncated", tlvs: tlv.TLVs{tlv.Bytes(nasTLVScanRadioAccess, []byte{1, 0, 1})}, wantErr: true},
		{name: "MNC digit count truncated", tlvs: tlv.TLVs{tlv.Bytes(nasTLVScanMNCThreeDigit, []byte{1})}, wantErr: true},
		{name: "MNC digit list truncated", tlvs: tlv.TLVs{tlv.Bytes(nasTLVScanMNCThreeDigit, []byte{1, 0, 1})}, wantErr: true},
		{name: "result truncated", tlvs: tlv.TLVs{tlv.Bytes(nasTLVScanResult, make([]byte, 3))}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := runNetworkScan(t, tt.tlvs)
			if tt.wantErr {
				if err == nil {
					t.Fatal("UnmarshalTLVs() error = nil, want non-nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("UnmarshalTLVs() error = %v", err)
			}
			if (got.NAS3GPPNetworkInfo != nil) != tt.hasNetworks {
				t.Fatalf("networks=%v", got.NAS3GPPNetworkInfo)
			}
			if !tt.hasNetworks {
				return
			}
			if len(*got.NAS3GPPNetworkInfo) != 2 ||
				(*got.NAS3GPPNetworkInfo)[0].NetworkDescription != "Carrier" ||
				(*got.NAS3GPPNetworkInfo)[1].NetworkStatus != 0xaa ||
				len(*got.NASNetworkRadioAccessTechnology) != 3 ||
				(*got.MNCIncludesPCSDigit)[0].MNCIncludesPCSDigit != 1 ||
				*got.ScanResult != nas.ScanSuccess ||
				!slices.Equal(*got.NwNameSource, []nas.NwNameSourceEnumType{nas.NwNameSourceNitz, nas.NwNameSourceMCCMNC}) {
				t.Fatalf("scan=%+v", got)
			}
		})
	}
}

func runNetworkScan(t *testing.T, fields tlv.TLVs) (*nas.PerformNetworkScanResponse, error) {
	t.Helper()
	tr := &fakeTransport{t: t, calls: []transportCall{{resp: successResponse(nas.MessagePerformNetworkScan, fields...)}}}
	c := &Client{transport: tr, clientIDs: map[ServiceType]uint8{nas.Service: 7}}
	return c.NetworkScan(t.Context(), nas.PerformNetworkScanRequest{})
}

func TestNASInitiateNetworkRegisterRequest(t *testing.T) {
	duration := nas.Permanent
	tests := []struct {
		name         string
		registration nas.InitiateNetworkRegisterRequest
		check        func(*testing.T, Request)
	}{
		{
			name:         "automatic",
			registration: nas.InitiateNetworkRegisterRequest{RegisterAction: nas.AutoRegister},
			check: func(t *testing.T, req Request) {
				assertTLV(t, req.TLVs, nasTLVRegisterAction, []byte{1})
				if len(req.TLVs) != 1 {
					t.Fatalf("TLVs len = %d, want 1", len(req.TLVs))
				}
			},
		},
		{
			name: "manual",
			registration: nas.InitiateNetworkRegisterRequest{
				RegisterAction:            nas.ManualRegister,
				ManualNetworkRegisterInfo: &nas.ManualNetworkRegisterInfoType{MobileCountryCode: 460, MobileNetworkCode: 1, RadioAccessTechnology: nas.RadioIfLTE},
				MNCIncludesPCSDigit:       new(uint8(1)),
				ChangeDuration:            &duration,
			},
			check: func(t *testing.T, req Request) {
				assertTLV(t, req.TLVs, nasTLVRegisterAction, []byte{2})
				assertTLV(t, req.TLVs, nasTLVRegisterManualNetwork, []byte{0xCC, 0x01, 1, 0, 8})
				assertTLV(t, req.TLVs, nasTLVRegisterDuration, []byte{1})
				assertTLV(t, req.TLVs, nasTLVRegisterMNCThreeDigit, []byte{1})
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req, err := NewRequest(&tt.registration)
			if err != nil {
				t.Fatalf("Request() error = %v", err)
			}
			if req.Service != nas.Service ||
				req.MessageID != nas.MessageInitiateNetworkRegister {
				t.Fatalf("Request() = %+v", req)
			}
			tt.check(t, req)
		})
	}
}

func TestClientNASNetworkMessageMapping(t *testing.T) {
	tests := []struct {
		name string
		call func(*Client) error
		want MessageID
		resp Response
	}{
		{
			name: "network scan",
			call: func(c *Client) error {
				_, err := c.NetworkScan(context.Background(), nas.PerformNetworkScanRequest{})
				return err
			},
			want: nas.MessagePerformNetworkScan,
			resp: successResponse(nas.MessagePerformNetworkScan),
		},
		{
			name: "network register",
			call: func(c *Client) error {
				_, err := Call(t.Context(), c, &nas.InitiateNetworkRegisterRequest{RegisterAction: nas.AutoRegister})
				return err
			},
			want: nas.MessageInitiateNetworkRegister,
			resp: successResponse(nas.MessageInitiateNetworkRegister),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &fakeTransport{t: t, calls: []transportCall{{
				check: func(req Request) {
					if req.Service != nas.Service || req.ClientID != 7 || req.MessageID != tt.want {
						t.Fatalf("request = service 0x%02X, client %d, message 0x%04X; want NAS/7/0x%04X", req.Service, req.ClientID, req.MessageID, tt.want)
					}
					if tt.want == nas.MessagePerformNetworkScan && req.Timeout != DefaultNASNetworkScanTimeout {
						t.Fatalf("scan timeout = %v, want %v", req.Timeout, DefaultNASNetworkScanTimeout)
					}
				},
				resp: tt.resp,
			}}}
			client := &Client{transport: transport, slot: 1, clientIDs: map[ServiceType]uint8{nas.Service: 7}}
			if err := tt.call(client); err != nil {
				t.Fatalf("call() error = %v", err)
			}
		})
	}
}

func TestNASScanCIoTFilters(t *testing.T) {
	fields, err := NewRequest(&nas.PerformNetworkScanRequest{
		CIoTLTEOpModePref: new(uint64(nas.CIoTLTEOpModePrefM1 | nas.CIoTLTEOpModePrefNB1)),
		LTEM1BandPref:     new(uint64(0)),
		LTENB1BandPref:    new(uint64(1 << 63)),
		LTEM1BandPrefExt:  &nas.LTEBandPrefMaskExtType{Bits65To128: 2},
		LTENB1BandPrefExt: &nas.LTEBandPrefMaskExtType{Bits193To256: 4},
	})
	if err != nil {
		t.Fatal(err)
	}
	assertTLV(t, fields.TLVs, 0x15, []byte{6, 0, 0, 0, 0, 0, 0, 0})
	assertTLV(t, fields.TLVs, 0x16, make([]byte, 8))
	assertTLV(t, fields.TLVs, 0x17, []byte{0, 0, 0, 0, 0, 0, 0, 128})
	assertTLV(t, fields.TLVs, 0x18, []byte{8: 2, 31: 0})
	assertTLV(t, fields.TLVs, 0x19, []byte{24: 4, 31: 0})
}

func TestNASScanCellResults(t *testing.T) {
	networks := []byte{2, 0, 1, 0, 2, 0, 0, 0, 3, 0, 4, 0, 0, 0}
	pci := []byte{1, 1, 2, 3, 4, 5, 0, 6, 0, 0, 0, 1, 1, 0, 2, 0, 1, 0xa0, 0xff, 28: 0}
	lte := []byte{1, 5: 42, 14: 0x9c, 15: 0xff, 24: 1, 25: 1, 27: 2, 29: 1}
	values := tlv.TLVs{
		tlv.Bytes(0x10, networks),
		tlv.Bytes(0x11, []byte{1, 0, 5, 0, 6, 0, 8}),
		tlv.Bytes(0x15, []byte{1, 1, 0, 2, 0, 7, 0, 0, 0, 0xa1, 0xff, 0xff, 0xff}),
		tlv.Bytes(0x17, pci),
		tlv.Bytes(0x18, []byte{1, 1, 0, 2, 0, 2, 0, 0, 0}),
		tlv.Bytes(0x19, []byte{1, 0x34, 0x12, 19: 0}),
		tlv.Bytes(0x1a, lte),
		tlv.Bytes(0x1b, []byte{0}),
		tlv.Bytes(0x1c, []byte{2, 1, 0xff}),
	}
	scan, err := runNetworkScan(t, values)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range values {
		clear(v.Value)
	}
	if len(*scan.NAS3GPPNetworkInfo) != 2 || !slices.Equal(*scan.SIB2UprLayerIndValue, []byte{1, 0xff}) ||
		(*scan.CSGSigInfo)[0].SignalStrength != -95 || scan.PCIPLMNInfo.SignalInfo.RSRP != -96 ||
		scan.PCIPLMNInfo.PCICellInfo[0].PLMN[0].MNC != 2 || (*scan.LTEOpMode)[0].LTEOpMode != 2 ||
		(*scan.GERANCellSearchInfo)[0].ARFCN != 0x1234 || (*scan.LTEM1CellSearchInfo)[0].RSRP != -100 || (*scan.LTEM1CellSearchInfo)[0].PLMN[0].MCC != 1 ||
		scan.LTENB1CellSearchInfo == nil || len(*scan.LTENB1CellSearchInfo) != 0 {
		t.Fatalf("scan = %+v", scan)
	}
}

func TestNASScanInvalidCellResults(t *testing.T) {
	for _, tt := range []struct {
		name  string
		field tlv.TLV
	}{
		{"CSG truncated", tlv.Bytes(0x15, []byte{1, 1, 0})},
		{"PCI count", tlv.Bytes(0x17, []byte{6})},
		{"LTE mode trailing byte", tlv.Bytes(0x18, []byte{0, 0})},
		{"GERAN count", tlv.Bytes(0x19, []byte{9})},
		{"M1 truncated PLMN", tlv.Bytes(0x1a, []byte{1, 24: 1})},
		{"NB1 count", tlv.Bytes(0x1b, []byte{9})},
		{"SIB2 without PLMN", tlv.Bytes(0x1c, []byte{1, 1})},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if scan, err := runNetworkScan(t, tlv.TLVs{tt.field}); err == nil || scan != nil {
				t.Fatalf("scan = %+v, err = %v", scan, err)
			}
		})
	}
}

func mustMarshalBinary(t *testing.T, value any) []byte {
	t.Helper()
	encoded, err := binary.Append(nil, binary.LittleEndian, value)
	if err != nil {
		t.Fatalf("MarshalBinary() error = %v", err)
	}
	return encoded
}
