package mbim

import (
	"errors"
	"net"
	"net/netip"
	"reflect"
	"testing"

	mbimproto "github.com/damonto/wwan-go/mbim"
)

func TestNetworkConfig(t *testing.T) {
	tests := []struct {
		name string
		info mbimproto.IPConfigurationInfo
		want NetworkConfig
	}{
		{
			name: "dual stack",
			info: mbimproto.IPConfigurationInfo{
				IPv4Addresses: []mbimproto.IPAddress{{IP: net.ParseIP("198.51.100.2"), PrefixLength: 25}},
				IPv6Addresses: []mbimproto.IPAddress{{IP: net.ParseIP("2001:db8:1::2"), PrefixLength: 56}},
				IPv4Gateway:   net.ParseIP("198.51.100.1"), IPv6Gateway: net.ParseIP("2001:db8:1::1"),
				IPv4DNSServers: []net.IP{net.ParseIP("8.8.8.8")}, IPv6DNSServers: []net.IP{net.ParseIP("2001:4860:4860::8844")},
				IPv4MTU: 1420, IPv6MTU: 1500,
			},
			want: NetworkConfig{Interface: "wwan1", Addresses: []netip.Prefix{
				netip.MustParsePrefix("198.51.100.2/25"), netip.MustParsePrefix("2001:db8:1::2/56"),
			}, Gateways: []netip.Addr{netip.MustParseAddr("198.51.100.1"), netip.MustParseAddr("2001:db8:1::1")},
				DNS: []netip.Addr{netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("2001:4860:4860::8844")}, MTU: 1500},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := networkConfig("wwan1", tt.info); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("networkConfig() = %#v, want %#v", got, tt.want)
			}
		})
	}
}

// The test modem rejects Connect commands with StatusNoDeviceSupport.
func TestInternetSessionDisconnectFailure(t *testing.T) {
	for _, tt := range []struct {
		name         string
		connected    bool
		wantCloseErr error
	}{
		{name: "active session remains retryable", connected: true, wantCloseErr: mbimproto.StatusNoDeviceSupport},
		{name: "inactive session releases its slot"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			b, _ := newMessagingTestBackend(t, nil, mbimproto.StatusNone)
			client := &staleSessionClient{maximum: 1}
			id, err := b.reserveSession(t.Context(), client, nil, internetSession)
			if err != nil {
				t.Fatal(err)
			}
			s := &session{backend: b, id: id, infoValue: BearerInfo{Connected: tt.connected}}
			if err := s.Disconnect(t.Context()); !errors.Is(err, mbimproto.StatusNoDeviceSupport) {
				t.Fatalf("Disconnect = %v", err)
			}
			if (b.allocation.slot(id).owner == b) != tt.connected || s.Info().Connected != tt.connected {
				t.Fatal("unexpected reservation or connection state after Disconnect")
			}
			if err := s.Close(); !errors.Is(err, tt.wantCloseErr) {
				t.Fatalf("Close = %v", err)
			}
			if s.Info().Connected || b.allocation.slot(id).owner != nil {
				t.Fatal("Close retained a local session")
			}
			client.states = map[uint32]mbimproto.ActivationState{id: mbimproto.ActivationStateActivated}
			if _, err := b.reserveSession(t.Context(), client, &id, internetSession); err == nil {
				t.Fatal("reused an active session")
			}
			delete(client.states, id)
			if _, err := b.reserveSession(t.Context(), client, &id, internetSession); err != nil {
				t.Fatal(err)
			}
			if err := s.Close(); err != nil || b.allocation.slot(id).owner != b {
				t.Fatalf("repeated Close affected the new reservation: %v", err)
			}
			b.releaseSession(id)
		})
	}
}
