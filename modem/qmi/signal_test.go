package qmi

import (
	"reflect"
	"testing"
	"time"

	"github.com/damonto/wwan-go/qcom/idl/nas"
)

func TestSignalFromInfo(t *testing.T) {
	tests := []struct {
		name string
		info nas.SigInfoIndication
		want Signal
	}{
		{
			name: "maps LTE measurements",
			info: nas.SigInfoIndication{

				LTESigInfo: &nas.LTESigInfoType{RSSI: -70, RSRQ: -10, RSRP: -95, Snr: 125},
			},
			want: Signal{
				Quality: 69,
				Radios: []RadioSignal{{
					Technology: TechnologyLTE,
					RSSI:       knownSignal(-70),
					RSRQ:       knownSignal(-10),
					RSRP:       knownSignal(-95),
					SNR:        knownSignal(12.5),
				}},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := signalFromInfo(tt.info); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("signalFromInfo() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestSignalReportConfigs(t *testing.T) {
	tests := []struct {
		name     string
		interval time.Duration
		wantRate uint8
		wantNil  bool
		wantErr  bool
	}{
		{name: "disabled", wantNil: true},
		{name: "subsecond rounds up", interval: time.Nanosecond, wantRate: 1},
		{name: "one second", interval: time.Second, wantRate: 1},
		{name: "fractional seconds round up", interval: time.Second + time.Nanosecond, wantRate: 2},
		{name: "maximum", interval: 5 * time.Second, wantRate: 5},
		{name: "over maximum", interval: 5*time.Second + time.Nanosecond, wantErr: true},
		{name: "negative", interval: -time.Second, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lte, nr5g, err := signalReportConfigs(tt.interval)
			if (err != nil) != tt.wantErr {
				t.Fatalf("signalReportConfigs() error = %v, wantErr %t", err, tt.wantErr)
			}
			if tt.wantErr {
				return
			}
			if tt.wantNil {
				if lte != nil || nr5g != nil {
					t.Fatalf("signalReportConfigs() = (%v, %v), want nil", lte, nr5g)
				}
				return
			}
			if lte == nil || nr5g == nil || uint8(lte.RptRate) != tt.wantRate || uint8(nr5g.RptRate) != tt.wantRate {
				t.Errorf("signalReportConfigs() = (%v, %v), want rate %d", lte, nr5g, tt.wantRate)
			}
		})
	}
}
