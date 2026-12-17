package qmi

import (
	"context"
	"fmt"

	"github.com/damonto/wwan-go/qcom"
	"github.com/damonto/wwan-go/qcom/idl/dms"
)

func (b *Backend) SetPowerState(ctx context.Context, state PowerState) error {
	var mode dms.OperatingMode
	switch state {
	case PowerStateOff:
		mode = dms.OpModeOffline
	case PowerStateLow:
		mode = dms.OpModeLowPower
	case PowerStateOn:
		mode = dms.OpModeOnline
	default:
		return fmt.Errorf("setting power state: state %d is invalid", state)
	}
	if _, err := qcom.Call(ctx, b.client, &dms.SetOperatingModeRequest{OperatingMode: mode}); err != nil {
		return err
	}
	return nil
}

func (b *Backend) PowerState(ctx context.Context) (PowerState, error) {
	info, err := qcom.Call(ctx, b.client, &dms.GetOperatingModeRequest{})
	if err != nil {
		return PowerStateUnknown, err
	}
	return powerStateFromInfo(*info), nil
}

func (b *Backend) Reset(ctx context.Context) error {
	b.ipaMu.Lock()
	defer b.ipaMu.Unlock()
	if _, err := qcom.Call(ctx, b.client, &dms.ResetRequest{}); err != nil {
		return err
	}
	clear(b.ipaReady)
	return nil
}

func powerState(mode dms.OperatingMode) PowerState {
	switch mode {
	case dms.OpModeOnline:
		return PowerStateOn
	case dms.OpModeLowPower,
		dms.OpModePersistentLowPower,
		dms.OpModeModeOnlyLowPower:
		return PowerStateLow
	case dms.OpModeOffline, dms.OpModeShuttingDown:
		return PowerStateOff
	default:
		return PowerStateUnknown
	}
}

func powerStateFromInfo(info dms.GetOperatingModeResponse) PowerState {
	return effectivePowerState(info.OperatingMode, valueOrZero(info.HardwareControlledMode) != 0)
}

func effectivePowerState(mode dms.OperatingMode, restricted bool) PowerState {
	state := powerState(mode)
	if !restricted || state == PowerStateOff {
		return state
	}
	return PowerStateLow
}
