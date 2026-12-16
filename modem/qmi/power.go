package qmi

import (
	"context"
	"fmt"

	"github.com/damonto/wwan-go/qcom"
)

func (b *Backend) SetPowerState(ctx context.Context, state PowerState) error {
	var mode qcom.DMSOperatingMode
	switch state {
	case PowerStateOff:
		mode = qcom.DMSOperatingModeOffline
	case PowerStateLow:
		mode = qcom.DMSOperatingModeLowPower
	case PowerStateOn:
		mode = qcom.DMSOperatingModeOnline
	default:
		return fmt.Errorf("setting power state: state %d is invalid", state)
	}
	if err := b.client.SetOperatingMode(ctx, mode); err != nil {
		return err
	}
	return nil
}

func (b *Backend) PowerState(ctx context.Context) (PowerState, error) {
	info, err := b.client.OperatingModeInfo(ctx)
	if err != nil {
		return PowerStateUnknown, err
	}
	return powerStateFromInfo(info), nil
}

func (b *Backend) Reset(ctx context.Context) error {
	b.ipaMu.Lock()
	defer b.ipaMu.Unlock()
	if err := b.client.DMSReset(ctx); err != nil {
		return err
	}
	clear(b.ipaReady)
	return nil
}

func powerState(mode qcom.DMSOperatingMode) PowerState {
	switch mode {
	case qcom.DMSOperatingModeOnline:
		return PowerStateOn
	case qcom.DMSOperatingModeLowPower,
		qcom.DMSOperatingModePersistentLowPower,
		qcom.DMSOperatingModeModeOnlyLowPower:
		return PowerStateLow
	case qcom.DMSOperatingModeOffline, qcom.DMSOperatingModeShuttingDown:
		return PowerStateOff
	default:
		return PowerStateUnknown
	}
}

func powerStateFromInfo(info qcom.DMSGetOperatingModeResponse) PowerState {
	return effectivePowerState(info.Mode, info.HardwareRestrictedKnown && info.HardwareRestricted)
}

func effectivePowerState(mode qcom.DMSOperatingMode, restricted bool) PowerState {
	state := powerState(mode)
	if !restricted || state == PowerStateOff {
		return state
	}
	return PowerStateLow
}
