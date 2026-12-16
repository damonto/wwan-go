package mbim

import (
	"reflect"
	"testing"

	mbimproto "github.com/damonto/wwan-go/mbim"
)

func TestNetworkStatus(t *testing.T) {
	tests := []struct {
		name         string
		registration mbimproto.RegistrationStateInfo
		packet       mbimproto.PacketServiceInfo
		want         NetworkStatus
	}{
		{
			name: "maps registration and packet service",
			registration: mbimproto.RegistrationStateInfo{
				RegisterState:        mbimproto.RegisterStateRoaming,
				AvailableDataClasses: uint32(mbimproto.DataClassLTE),
				ProviderID:           "46001",
				ProviderName:         "carrier",
				RoamingText:          "roaming",
			},
			packet: mbimproto.PacketServiceInfo{
				PacketServiceState: mbimproto.PacketServiceStateAttached,
				CurrentDataClass:   mbimproto.DataClassLTE,
				UplinkSpeed:        1_000,
				DownlinkSpeed:      2_000,
			},
			want: NetworkStatus{
				Registration:          RegistrationRoaming,
				PacketService:         PacketServiceAttached,
				Technology:            TechnologyLTE,
				Available:             TechnologyLTE,
				OperatorID:            "46001",
				OperatorName:          "carrier",
				RoamingText:           "roaming",
				UplinkBitsPerSecond:   1_000,
				DownlinkBitsPerSecond: 2_000,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := networkStatus(tt.registration, tt.packet); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("networkStatus() = %+v, want %+v", got, tt.want)
			}
		})
	}
}
