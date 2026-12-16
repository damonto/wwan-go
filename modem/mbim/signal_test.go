package mbim

import (
	"reflect"
	"testing"

	mbimproto "github.com/damonto/wwan-go/mbim"
)

func TestSignalFromState(t *testing.T) {
	tests := []struct {
		name  string
		state mbimproto.SignalStateInfo
		want  Signal
	}{
		{
			name:  "maps RSSI",
			state: mbimproto.SignalStateInfo{RSSI: 20},
			want: Signal{
				Quality: 65,
				Radios:  []RadioSignal{{RSSI: knownSignal(-73)}},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := signalFromState(tt.state); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("signalFromState() = %+v, want %+v", got, tt.want)
			}
		})
	}
}
