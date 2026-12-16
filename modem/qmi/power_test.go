package qmi

import (
	"testing"

	"github.com/damonto/wwan-go/qcom"
)

func TestPowerState(t *testing.T) {
	tests := []struct {
		name string
		mode qcom.DMSOperatingMode
		want PowerState
	}{
		{name: "online", mode: qcom.DMSOperatingModeOnline, want: PowerStateOn},
		{name: "low power", mode: qcom.DMSOperatingModeLowPower, want: PowerStateLow},
		{name: "persistent low power", mode: qcom.DMSOperatingModePersistentLowPower, want: PowerStateLow},
		{name: "mode-only low power", mode: qcom.DMSOperatingModeModeOnlyLowPower, want: PowerStateLow},
		{name: "offline", mode: qcom.DMSOperatingModeOffline, want: PowerStateOff},
		{name: "shutting down", mode: qcom.DMSOperatingModeShuttingDown, want: PowerStateOff},
		{name: "factory test", mode: qcom.DMSOperatingModeFactoryTest, want: PowerStateUnknown},
		{name: "resetting", mode: qcom.DMSOperatingModeResetting, want: PowerStateUnknown},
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
		info qcom.DMSGetOperatingModeResponse
		want PowerState
	}{
		{
			name: "online",
			info: qcom.DMSGetOperatingModeResponse{Mode: qcom.DMSOperatingModeOnline},
			want: PowerStateOn,
		},
		{
			name: "hardware restriction overrides online",
			info: qcom.DMSGetOperatingModeResponse{
				Mode:                    qcom.DMSOperatingModeOnline,
				HardwareRestricted:      true,
				HardwareRestrictedKnown: true,
			},
			want: PowerStateLow,
		},
		{
			name: "hardware restriction preserves offline",
			info: qcom.DMSGetOperatingModeResponse{
				Mode:                    qcom.DMSOperatingModeOffline,
				HardwareRestricted:      true,
				HardwareRestrictedKnown: true,
			},
			want: PowerStateOff,
		},
		{
			name: "hardware restriction resolves unknown mode as radio off",
			info: qcom.DMSGetOperatingModeResponse{
				Mode:                    qcom.DMSOperatingModeResetting,
				HardwareRestricted:      true,
				HardwareRestrictedKnown: true,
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
