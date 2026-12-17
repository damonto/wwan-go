package qcom

import (
	"encoding/binary"
	"net"
	"slices"
	"testing"

	"github.com/damonto/wwan-go/qcom/idl/wds"
	"github.com/damonto/wwan-go/qcom/tlv"
)

func TestStartNetworkIncludesProfileAndCredentials(t *testing.T) {
	session := &PDNSession{wdsClientID: 7}
	cfg := pdnOpenConfig{
		PDNConfig: PDNConfig{
			APN:            "ims",
			ProfileIndex:   3,
			Username:       "user",
			Password:       "pass",
			Authentication: wds.MaskAuthPrefPAP,
		},
	}
	req, err := session.startRequest(cfg)
	if err != nil {
		t.Fatal(err)
	}
	assertTLV(t, req.TLVs, 0x14, []byte("ims"))
	assertTLV(t, req.TLVs, 0x16, []byte{1})
	assertTLV(t, req.TLVs, 0x17, []byte("user"))
	assertTLV(t, req.TLVs, 0x18, []byte("pass"))
	assertTLV(t, req.TLVs, 0x31, []byte{3})
	if _, ok := tlv.Value(req.TLVs, 0x35); ok {
		t.Fatal("call type should be absent")
	}
}

func TestWDSGetRuntimeSettingsResponseUnmarshalTLVs(t *testing.T) {
	localIPv6 := net.ParseIP("2001:db8::1").To16()
	pcscfIPv6 := net.ParseIP("2001:db8::2").To16()
	operatorPCO := []byte{0xCC, 0x01, 0x01, 0x00, 0x01, 0x02, 0xAA, 0xBB, 0x34, 0x12}
	umtsQoS := []byte{3}
	for _, value := range []uint32{100, 200, 50, 75} {
		umtsQoS = binary.LittleEndian.AppendUint32(umtsQoS, value)
	}
	umtsQoS = append(umtsQoS, 1)
	umtsQoS = binary.LittleEndian.AppendUint32(umtsQoS, 1500)
	umtsQoS = append(umtsQoS, 2, 3, 1)
	umtsQoS = binary.LittleEndian.AppendUint32(umtsQoS, 40)
	umtsQoS = binary.LittleEndian.AppendUint32(umtsQoS, 2)
	gprsQoS := appendUint32sForTest(1, 2, 3, 4, 5)

	tests := []struct {
		name        string
		tlvs        tlv.TLVs
		wantErr     bool
		wantIPv4    net.IP
		wantIPv6    net.IP
		wantPCSCF   []net.IP
		wantDNS     []net.IP
		wantGateway net.IP
		wantMask    net.IP
		wantMTU     uint32
		wantFamily  wds.IPFamily
		wantIMCN    bool
		checkExtra  func(*testing.T, WDSRuntimeSettings)
	}{
		{
			name: "runtime addresses and pcscf",
			tlvs: tlv.TLVs{
				tlv.Bytes(0x10, []byte("carrier-profile")),
				tlv.Uint(0x11, uint8(wds.PDPTypePDPIpv4v6)),
				tlv.Bytes(0x14, []byte("internet")),
				tlv.Bytes(0x1E, []byte{3, 2, 1, 10}),
				tlv.Bytes(0x1B, []byte("subscriber")),
				tlv.Uint(0x1D, uint8(wds.MaskAuthPrefChap)),
				tlv.Bytes(0x1F, []byte{byte(wds.ProfileType3GPP), 7}),
				tlv.Bytes(0x17, umtsQoS),
				tlv.Bytes(0x19, gprsQoS),
				tlv.Bytes(0x25, append(slices.Clone(localIPv6), 64)),
				tlv.Bytes(0x15, []byte{8, 8, 8, 8}),
				tlv.Bytes(0x20, []byte{1, 2, 1, 10}),
				tlv.Bytes(0x21, []byte{0, 255, 255, 255}),
				tlv.Uint(0x29, uint32(1428)),
				tlv.Bytes(0x23, ipv4ListForTest(net.IPv4(198, 51, 100, 10))),
				tlv.Uint(0x22, uint8(1)),
				tlv.Bytes(0x24, wdsDomainListForTest("pcscf.example")),
				tlv.Bytes(0x2E, ipv6ListForTest(pcscfIPv6)),
				tlv.Bytes(0x2A, wdsDomainListForTest("example", "carrier.example")),
				tlv.Bytes(0x2B, []byte{byte(wds.IPFamilyIPv6)}),
				tlv.Bytes(0x2C, []byte{1}),
				tlv.Bytes(0x2D, []byte{0x80, 0x88}),
				tlv.Bytes(0x2F, operatorPCO),
			},
			wantIPv4:    net.IPv4(10, 1, 2, 3),
			wantIPv6:    localIPv6,
			wantPCSCF:   []net.IP{net.IPv4(198, 51, 100, 10), pcscfIPv6},
			wantDNS:     []net.IP{net.IPv4(8, 8, 8, 8)},
			wantGateway: net.IPv4(10, 1, 2, 1),
			wantMask:    net.IPv4(255, 255, 255, 0),
			wantMTU:     1428,
			wantFamily:  wds.IPFamilyIPv6,
			wantIMCN:    true,
			checkExtra: func(t *testing.T, settings WDSRuntimeSettings) {
				if !settings.ProfileIDKnown || settings.ProfileID != (wds.ProfileIdentifierType{ProfileType: wds.ProfileType3GPP, ProfileIndex: 7}) ||
					!settings.ProfileNameKnown || settings.ProfileName != "carrier-profile" ||
					!settings.PDPTypeKnown || settings.PDPType != wds.PDPTypePDPIpv4v6 ||
					!settings.APNKnown || settings.APN != "internet" ||
					!settings.UsernameKnown || settings.Username != "subscriber" ||
					!settings.AuthenticationKnown || settings.Authentication != wds.MaskAuthPrefChap {
					t.Fatalf("profile settings = %+v", settings)
				}
				if !settings.UMTSGrantedQoSKnown || settings.UMTSGrantedQoS.MaxDownlinkBitrate != 200 ||
					settings.UMTSGrantedQoS.MaxSduSize != 1500 || settings.UMTSGrantedQoS.TrafficHandlingPriority != 2 ||
					!settings.GPRSGrantedQoSKnown || settings.GPRSGrantedQoS.MeanThroughputClass != 5 {
					t.Fatalf("granted QoS = %+v / %+v", settings.UMTSGrantedQoS, settings.GPRSGrantedQoS)
				}
				if !settings.PCSCFUsingPCOKnown || !settings.PCSCFUsingPCO ||
					!slices.Equal(settings.PCSCFDomains, []string{"pcscf.example"}) ||
					!slices.Equal(settings.DomainNames, []string{"example", "carrier.example"}) {
					t.Fatalf("domain settings = %+v", settings)
				}
				if !settings.ExtendedTechnologyKnown || settings.ExtendedTechnology != wds.TechnologyNameEpc ||
					!settings.OperatorReservedPCOKnown || settings.OperatorReservedPCO.MCC != 460 ||
					settings.OperatorReservedPCO.MNC != 1 || settings.OperatorReservedPCO.MNCIncludesPCSDigit == 0 ||
					!slices.Equal(settings.OperatorReservedPCO.AppSpecificInfo, []byte{0xAA, 0xBB}) ||
					settings.OperatorReservedPCO.ContainerID != 0x1234 {
					t.Fatalf("extended settings = %+v", settings)
				}
			},
		},
		{
			name:    "short local ipv4 fails",
			tlvs:    tlv.TLVs{tlv.Bytes(0x1E, []byte{10, 1, 2})},
			wantErr: true,
		},
		{
			name:    "truncated pcscf ipv4 list fails",
			tlvs:    tlv.TLVs{tlv.Bytes(0x23, []byte{1, 198})},
			wantErr: true,
		},
		{
			name:    "trailing pcscf ipv4 list fails",
			tlvs:    tlv.TLVs{tlv.Bytes(0x23, append(ipv4ListForTest(net.IPv4(198, 51, 100, 10)), 0))},
			wantErr: true,
		},
		{
			name:    "trailing pcscf ipv6 list fails",
			tlvs:    tlv.TLVs{tlv.Bytes(0x2E, append(ipv6ListForTest(pcscfIPv6), 0))},
			wantErr: true,
		},
		{
			name:    "trailing scalar fails",
			tlvs:    tlv.TLVs{tlv.Bytes(0x29, make([]byte, 5))},
			wantErr: true,
		},
		{
			name:    "empty IMCN fails",
			tlvs:    tlv.TLVs{tlv.Bytes(0x2C, nil)},
			wantErr: true,
		},
		{
			name:    "domain list trailing data fails",
			tlvs:    tlv.TLVs{tlv.Bytes(0x2A, append(wdsDomainListForTest("example"), 0))},
			wantErr: true,
		},
		{
			name:    "pcscf domain value truncated fails",
			tlvs:    tlv.TLVs{tlv.Bytes(0x24, []byte{1, 3, 0, 'i'})},
			wantErr: true,
		},
		{
			name:    "operator PCO trailing data fails",
			tlvs:    tlv.TLVs{tlv.Bytes(0x2F, append(slices.Clone(operatorPCO), 0))},
			wantErr: true,
		},
		{
			name:    "extended technology trailing data fails",
			tlvs:    tlv.TLVs{tlv.Bytes(0x2D, make([]byte, 3))},
			wantErr: true,
		},
		{
			name:    "UMTS granted QoS trailing data fails",
			tlvs:    tlv.TLVs{tlv.Bytes(0x17, make([]byte, 34))},
			wantErr: true,
		},
		{
			name:    "GPRS granted QoS truncated fails",
			tlvs:    tlv.TLVs{tlv.Bytes(0x19, make([]byte, 19))},
			wantErr: true,
		},
		{
			name:    "invalid active IP family fails",
			tlvs:    tlv.TLVs{tlv.Bytes(0x2B, []byte{byte(wds.IPFamilyPrefUnspec)})},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var raw wds.GetRuntimeSettingsResponse
			err := raw.UnmarshalTLVs(withResultTLV(tt.tlvs))
			var got WDSRuntimeSettings
			if err == nil {
				got, err = runtimeSettings(&raw)
			}
			if tt.wantErr {
				if err == nil {
					t.Fatal("UnmarshalTLVs() error = nil, want non-nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("UnmarshalTLVs() error = %v", err)
			}
			if !got.LocalIPv4.Equal(tt.wantIPv4) {
				t.Fatalf("LocalIPv4 = %v, want %v", got.LocalIPv4, tt.wantIPv4)
			}
			if !got.LocalIPv6.Equal(tt.wantIPv6) {
				t.Fatalf("LocalIPv6 = %v, want %v", got.LocalIPv6, tt.wantIPv6)
			}
			if got.IPFamily != tt.wantFamily {
				t.Fatalf("IPFamily = %d, want %d", got.IPFamily, tt.wantFamily)
			}
			if got.IMCN != tt.wantIMCN {
				t.Fatalf("IMCN = %v, want %v", got.IMCN, tt.wantIMCN)
			}
			if len(got.PCSCFIPs) != len(tt.wantPCSCF) {
				t.Fatalf("PCSCFIPs len = %d, want %d", len(got.PCSCFIPs), len(tt.wantPCSCF))
			}
			for i, want := range tt.wantPCSCF {
				if !got.PCSCFIPs[i].Equal(want) {
					t.Fatalf("PCSCFIPs[%d] = %v, want %v", i, got.PCSCFIPs[i], want)
				}
			}
			if len(got.DNS) != len(tt.wantDNS) {
				t.Fatalf("DNS len = %d, want %d", len(got.DNS), len(tt.wantDNS))
			}
			for i, want := range tt.wantDNS {
				if !got.DNS[i].Equal(want) {
					t.Fatalf("DNS[%d] = %v, want %v", i, got.DNS[i], want)
				}
			}
			if !got.IPv4Gateway.Equal(tt.wantGateway) {
				t.Fatalf("IPv4Gateway = %v, want %v", got.IPv4Gateway, tt.wantGateway)
			}
			if !got.IPv4SubnetMask.Equal(tt.wantMask) {
				t.Fatalf("IPv4SubnetMask = %v, want %v", got.IPv4SubnetMask, tt.wantMask)
			}
			if got.MTU != tt.wantMTU {
				t.Fatalf("MTU = %d, want %d", got.MTU, tt.wantMTU)
			}
			if tt.checkExtra != nil {
				tt.checkExtra(t, got)
			}
		})
	}
}

func wdsDomainListForTest(domains ...string) []byte {
	value := []byte{byte(len(domains))}
	for _, domain := range domains {
		value = binary.LittleEndian.AppendUint16(value, uint16(len(domain)))
		value = append(value, domain...)
	}
	return value
}

func ptr[T any](value T) *T { return &value }

func TestWDSStartNetworkInterfaceResponseUnmarshalTLVs(t *testing.T) {
	tests := []struct {
		name           string
		tlvs           tlv.TLVs
		wantErr        bool
		want           uint32
		wantCallEnd    wds.CallEndReason
		wantVerbose    WDSVerboseCallEndReason
		wantHasCallEnd bool
		wantHasVerbose bool
	}{
		{name: "handle present", tlvs: tlv.TLVs{tlv.Bytes(0x01, []byte{4, 3, 2, 1})}, want: 0x01020304},
		{name: "handle missing", wantErr: true},
		{
			name: "call end reasons without handle",
			tlvs: tlv.TLVs{
				tlv.Bytes(0x10, uint16ValueForTest(uint16(wds.CerUnspecified))),
				tlv.Bytes(0x11, verboseCallEndReasonForTest(wds.VcerTypeInternal, 241)),
			},
			wantCallEnd: wds.CerUnspecified,
			wantVerbose: WDSVerboseCallEndReason{
				Type:   wds.VcerTypeInternal,
				Reason: wds.VcerInternalIfaceInUseCfgMatch,
			},
			wantHasCallEnd: true,
			wantHasVerbose: true,
		},
		{name: "short handle fails", tlvs: tlv.TLVs{tlv.Bytes(0x01, []byte{1, 2})}, wantErr: true},
		{name: "handle trailing data fails", tlvs: tlv.TLVs{tlv.Bytes(0x01, make([]byte, 5))}, wantErr: true},
		{name: "short call end reason fails", tlvs: tlv.TLVs{tlv.Bytes(0x10, []byte{1})}, wantErr: true},
		{name: "call end reason trailing data fails", tlvs: tlv.TLVs{tlv.Bytes(0x10, make([]byte, 3))}, wantErr: true},
		{name: "short verbose call end reason fails", tlvs: tlv.TLVs{tlv.Bytes(0x11, []byte{2, 0, 1})}, wantErr: true},
		{name: "verbose call end reason trailing data fails", tlvs: tlv.TLVs{tlv.Bytes(0x11, make([]byte, 5))}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got wds.StartNetworkInterfaceResponse
			resp := successResponse(wds.MessageStartNetworkInterface, tt.tlvs...)
			if tt.wantHasCallEnd {
				resp = errorResponse(wds.MessageStartNetworkInterface, QMIErrorInternal, tt.tlvs...)
			}
			err := got.UnmarshalTLVs(resp.TLVs)
			if tt.wantErr {
				if err == nil {
					t.Fatal("UnmarshalTLVs() error = nil, want non-nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("UnmarshalTLVs() error = %v", err)
			}
			if got.PktDataHandle != tt.want {
				t.Fatalf("PacketDataHandle = 0x%08X, want 0x%08X", got.PktDataHandle, tt.want)
			}
			if (got.CallEndReason != nil) != tt.wantHasCallEnd {
				t.Fatalf("HasCallEndReason = %v, want %v", (got.CallEndReason != nil), tt.wantHasCallEnd)
			}
			if got.CallEndReason != nil && *got.CallEndReason != tt.wantCallEnd {
				t.Fatalf("CallEndReason = %d, want %d", got.CallEndReason, tt.wantCallEnd)
			}
			if (got.VerboseCallEndReason != nil) != tt.wantHasVerbose {
				t.Fatalf("HasVerboseCallEndReason = %v, want %v", (got.VerboseCallEndReason != nil), tt.wantHasVerbose)
			}
			if verboseReason(got.VerboseCallEndReason) != tt.wantVerbose {
				t.Fatalf("VerboseCallEndReason = %+v, want %+v", got.VerboseCallEndReason, tt.wantVerbose)
			}
		})
	}
}

func uint16ValueForTest(value uint16) []byte {
	out := make([]byte, 2)
	binary.LittleEndian.PutUint16(out, value)
	return out
}

func uint32ValueForTest(value uint32) []byte {
	out := make([]byte, 4)
	binary.LittleEndian.PutUint32(out, value)
	return out
}

func verboseCallEndReasonForTest(reasonType wds.VerboseCallEndReasonTypeEnum, reason int16) []byte {
	out := make([]byte, 4)
	binary.LittleEndian.PutUint16(out[:2], uint16(reasonType))
	binary.LittleEndian.PutUint16(out[2:], uint16(reason))
	return out
}

func ipv4ListForTest(ip net.IP) []byte {
	out := make([]byte, 5)
	out[0] = 1
	v4 := ip.To4()
	out[1], out[2], out[3], out[4] = v4[3], v4[2], v4[1], v4[0]
	return out
}

func ipv6ListForTest(ip net.IP) []byte {
	out := make([]byte, 17)
	out[0] = 1
	copy(out[1:], ip.To16())
	return out
}
