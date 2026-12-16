package modem

import (
	"context"
	"fmt"
	"time"
)

const (
	powerStatePollInterval  = time.Second
	powerStateChangeTimeout = 30 * time.Second
)

func (m *Modem) PowerState(ctx context.Context) (PowerState, error) {
	b, err := m.currentBackend()
	if err != nil {
		return PowerStateUnknown, err
	}
	return b.PowerState(ctx)
}

// SetPowerState requests a power state and waits for the modem to report it.
func (m *Modem) SetPowerState(ctx context.Context, state PowerState) error {
	b, err := m.currentBackend()
	if err != nil {
		return err
	}
	ctx, cancel := withLifetime(ctx, m.lifetime)
	defer cancel()
	return m.setPowerState(ctx, b, state)
}

func (m *Modem) setPowerState(ctx context.Context, b coreBackend, state PowerState) error {
	if err := b.SetPowerState(ctx, state); err != nil {
		return fmt.Errorf("setting modem power state: %w", err)
	}
	waitCtx, cancel := context.WithTimeout(ctx, powerStateChangeTimeout)
	defer cancel()
	if _, err := pollUntil(waitCtx, powerStatePollInterval, b.PowerState, func(current PowerState) bool {
		return powerStateReached(m.Protocol(), state, current)
	}); err != nil {
		return fmt.Errorf("setting modem power state: waiting for state %d: %w", state, err)
	}
	return nil
}

func powerStateReached(protocol Protocol, requested, current PowerState) bool {
	if current == requested {
		return true
	}
	// MBIM represents both Off and Low with the same observable radio-off state.
	return protocol == ProtocolMBIM && requested == PowerStateOff && current == PowerStateLow
}

func (m *Modem) Reset(ctx context.Context) error {
	b, err := m.currentBackend()
	if err != nil {
		return err
	}
	return b.Reset(ctx)
}
