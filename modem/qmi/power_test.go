package qmi

import (
	"testing"

	"github.com/damonto/wwan-go/qcom/idl/dms"
)

func TestPowerState(t *testing.T) {
	tests := []struct {
		name string
		mode dms.OperatingMode
		want PowerState
	}{
		{name: "online", mode: dms.OpModeOnline, want: PowerStateOn},
		{name: "low power", mode: dms.OpModeLowPower, want: PowerStateLow},
		{name: "persistent low power", mode: dms.OpModePersistentLowPower, want: PowerStateLow},
		{name: "mode-only low power", mode: dms.OpModeModeOnlyLowPower, want: PowerStateLow},
		{name: "offline", mode: dms.OpModeOffline, want: PowerStateOff},
		{name: "shutting down", mode: dms.OpModeShuttingDown, want: PowerStateOff},
		{name: "factory test", mode: dms.OpModeFactoryTestMode, want: PowerStateUnknown},
		{name: "resetting", mode: dms.OpModeResetting, want: PowerStateUnknown},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := powerState(tt.mode); got != tt.want {
				t.Errorf("powerState(%d) = %d, want %d", tt.mode, got, tt.want)
			}
		})
	}
}

func TestPowerStateFromInfo(t *testing.T) {
	tests := []struct {
		name string
		info dms.GetOperatingModeResponse
		want PowerState
	}{
		{
			name: "online",
			info: dms.GetOperatingModeResponse{OperatingMode: dms.OpModeOnline},
			want: PowerStateOn,
		},
		{
			name: "hardware restriction overrides online",
			info: dms.GetOperatingModeResponse{
				OperatingMode:          dms.OpModeOnline,
				HardwareControlledMode: new(uint8(1)),
			},
			want: PowerStateLow,
		},
		{
			name: "hardware restriction preserves offline",
			info: dms.GetOperatingModeResponse{
				OperatingMode:          dms.OpModeOffline,
				HardwareControlledMode: new(uint8(1)),
			},
			want: PowerStateOff,
		},
		{
			name: "hardware restriction resolves unknown mode as radio off",
			info: dms.GetOperatingModeResponse{
				OperatingMode:          dms.OpModeResetting,
				HardwareControlledMode: new(uint8(1)),
			},
			want: PowerStateLow,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := powerStateFromInfo(tt.info); got != tt.want {
				t.Errorf("powerStateFromInfo() = %v, want %v", got, tt.want)
			}
		})
	}
}
