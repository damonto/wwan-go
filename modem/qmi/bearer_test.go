package qmi

import (
	"net"
	"net/netip"
	"reflect"
	"testing"

	"github.com/damonto/wwan-go/qcom"
	"github.com/damonto/wwan-go/qcom/idl/common"
	"github.com/damonto/wwan-go/qcom/idl/wds"
)

func TestPDNConfigUsesDiscoveredDataPort(t *testing.T) {
	tests := []struct {
		name            string
		port            Port
		muxID           uint8
		wantSIOPort     qcom.WDSSIOPort
		wantFallback    bool
		wantMux         bool
		wantInterfaceID uint32
	}{
		{name: "generic network port"},
		{
			name: "IPA mux network port",
			port: Port{QMIEndpoint: QMIEndpoint{
				Type:            QMIEndpointEmbedded,
				InterfaceNumber: 1,
			}},
			muxID:           3,
			wantMux:         true,
			wantInterfaceID: 1,
		},
		{
			name: "BAM-DMUX network port",
			port: Port{QMIEndpoint: QMIEndpoint{
				Type:            QMIEndpointBAMDMUX,
				InterfaceNumber: 3,
				SIOPort:         0x0e07,
			}},
			wantSIOPort:     qcom.WDSSIOPortA2MuxRMNET3,
			wantFallback:    true,
			wantInterfaceID: 3,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := pdnConfig(ConnectConfig{APN: "internet", ProfileID: 7}, wds.IPFamilyPrefIPv4, tt.port, tt.muxID)
			if cfg.LegacyMuxDataPort != tt.wantSIOPort {
				t.Errorf("LegacyMuxDataPort = %#x, want %#x", cfg.LegacyMuxDataPort, tt.wantSIOPort)
			}
			if (cfg.MuxDataPort != nil) != tt.wantMux {
				t.Fatalf("MuxDataPort present = %v, want %v", cfg.MuxDataPort != nil, tt.wantMux)
			}
			if cfg.MuxDataPort != nil {
				endpoint := cfg.MuxDataPort.Endpoint
				if endpoint == nil || endpoint.EpType != common.DataEpTypeEmbedded || endpoint.IfaceID != tt.wantInterfaceID {
					t.Errorf("MuxDataPort endpoint = %#v, want embedded interface %d", endpoint, tt.wantInterfaceID)
				}
				if cfg.MuxDataPort.MuxID != tt.muxID {
					t.Errorf("MuxDataPort MuxID = %d, want %d", cfg.MuxDataPort.MuxID, tt.muxID)
				}
			}
			if (cfg.LegacyMuxFallback != nil) != tt.wantFallback {
				t.Fatalf("LegacyMuxFallback present = %v, want %v", cfg.LegacyMuxFallback != nil, tt.wantFallback)
			}
			if cfg.LegacyMuxFallback != nil {
				endpoint := cfg.LegacyMuxFallback.Endpoint
				if endpoint == nil || endpoint.EpType != common.DataEpTypeBamDmux || endpoint.IfaceID != tt.wantInterfaceID {
					t.Errorf("LegacyMuxFallback endpoint = %#v, want BAM-DMUX interface %d", endpoint, tt.wantInterfaceID)
				}
				if cfg.LegacyMuxFallback.MuxID != 0 {
					t.Errorf("LegacyMuxFallback MuxID = %d, want unbound 0", cfg.LegacyMuxFallback.MuxID)
				}
			}
			if cfg.APN != "internet" || cfg.ProfileIndex != 7 || cfg.IPPreference != wds.IPFamilyPrefIPv4 {
				t.Errorf("PDN config = %#v, want APN/profile/IP preference preserved", cfg)
			}
		})
	}
}

func TestNetworkConfig(t *testing.T) {
	tests := []struct {
		name string
		info qcom.PDNInfo
		want NetworkConfig
	}{
		{
			name: "dual stack",
			info: qcom.PDNInfo{
				LocalIPv4: net.ParseIP("192.0.2.2"), IPv4SubnetMask: net.IPv4(255, 255, 255, 0),
				IPv4Gateway: net.ParseIP("192.0.2.1"), LocalIPv6: net.ParseIP("2001:db8::2"),
				IPv6PrefixLength: 64, IPv6Gateway: net.ParseIP("2001:db8::1"),
				DNS: []net.IP{net.ParseIP("1.1.1.1"), net.ParseIP("2001:4860:4860::8888")}, MTU: 1500,
			},
			want: NetworkConfig{Interface: "wwan0", Addresses: []netip.Prefix{
				netip.MustParsePrefix("192.0.2.2/24"), netip.MustParsePrefix("2001:db8::2/64"),
			}, Gateways: []netip.Addr{netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("2001:db8::1")},
				DNS: []netip.Addr{netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("2001:4860:4860::8888")}, MTU: 1500},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := networkConfig("wwan0", tt.info); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("networkConfig() = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestIPPreferences(t *testing.T) {
	tests := []struct {
		name   string
		family IPFamily
		want   []wds.IPFamilyPreference
	}{
		{name: "default", family: IPFamilyUnknown, want: []wds.IPFamilyPreference{qcom.WDSIPPreferenceDefault}},
		{name: "IPv4", family: IPFamilyIPv4, want: []wds.IPFamilyPreference{wds.IPFamilyPrefIPv4}},
		{name: "IPv6", family: IPFamilyIPv6, want: []wds.IPFamilyPreference{wds.IPFamilyPrefIPv6}},
		{name: "dual stack", family: IPFamilyIPv4v6, want: []wds.IPFamilyPreference{wds.IPFamilyPrefIPv4, wds.IPFamilyPrefIPv6}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ipPreferences(tt.family); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ipPreferences() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestMergeNetworkConfigs(t *testing.T) {
	tests := []struct {
		name  string
		infos []qcom.PDNInfo
		want  NetworkConfig
	}{
		{
			name: "combines families and uses the smaller MTU",
			infos: []qcom.PDNInfo{
				{
					LocalIPv4: net.ParseIP("192.0.2.2"), IPv4SubnetMask: net.IPv4(255, 255, 255, 0),
					IPv4Gateway: net.ParseIP("192.0.2.1"), DNS: []net.IP{net.ParseIP("1.1.1.1")}, MTU: 1500,
				},
				{
					LocalIPv6: net.ParseIP("2001:db8::2"), IPv6PrefixLength: 64,
					IPv6Gateway: net.ParseIP("2001:db8::1"), DNS: []net.IP{net.ParseIP("1.1.1.1"), net.ParseIP("2001:4860:4860::8888")}, MTU: 1420,
				},
			},
			want: NetworkConfig{
				Interface: "wwan0",
				Addresses: []netip.Prefix{netip.MustParsePrefix("192.0.2.2/24"), netip.MustParsePrefix("2001:db8::2/64")},
				Gateways:  []netip.Addr{netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("2001:db8::1")},
				DNS:       []netip.Addr{netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("2001:4860:4860::8888")},
				MTU:       1420,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := mergeNetworkConfigs("wwan0", tt.infos); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("mergeNetworkConfigs() = %#v, want %#v", got, tt.want)
			}
		})
	}
}
