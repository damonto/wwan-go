package mbim

import (
	"context"
	"fmt"

	mbimproto "github.com/damonto/wwan-go/mbim"
)

func (b *Backend) SetPowerState(ctx context.Context, state PowerState) error {
	var radio mbimproto.RadioSwitchState
	switch state {
	case PowerStateOff, PowerStateLow:
		radio = mbimproto.RadioSwitchStateOff
	case PowerStateOn:
		radio = mbimproto.RadioSwitchStateOn
	default:
		return fmt.Errorf("setting power state: state %d is invalid", state)
	}
	if _, err := b.client.SetRadioState(ctx, radio); err != nil {
		return err
	}
	return nil
}

func (b *Backend) PowerState(ctx context.Context) (PowerState, error) {
	radio, err := b.client.RadioState(ctx)
	if err != nil {
		return PowerStateUnknown, err
	}
	return powerState(radio), nil
}

func (b *Backend) Reset(ctx context.Context) error {
	if err := b.client.ResetDevice(ctx); err != nil {
		return err
	}
	return nil
}

func powerState(state mbimproto.RadioStateInfo) PowerState {
	if state.HwRadioState == mbimproto.RadioSwitchStateOff || state.SwRadioState == mbimproto.RadioSwitchStateOff {
		return PowerStateLow
	}
	return PowerStateOn
}
