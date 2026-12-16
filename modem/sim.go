package modem

import (
	"context"
	"errors"
)

func (m *Modem) SIMInfo(ctx context.Context) (SIMInfo, error) {
	b, err := m.currentBackend()
	if err != nil {
		return SIMInfo{}, err
	}
	return b.SIMInfo(ctx)
}

func (m *Modem) SIMSlots(ctx context.Context) ([]SIMSlot, error) {
	b, err := m.currentBackend()
	if err != nil {
		return nil, err
	}
	return b.SIMSlots(ctx)
}

func (m *Modem) SetPrimarySIMSlot(ctx context.Context, slot uint8) error {
	b, err := m.currentBackend()
	if err != nil {
		return err
	}
	if slot == 0 {
		return errors.New("setting primary SIM slot: slot is zero")
	}
	return b.SetPrimarySIMSlot(ctx, slot)
}

func (m *Modem) SendPIN(ctx context.Context, pin string) error {
	b, err := m.currentBackend()
	if err != nil {
		return err
	}
	return b.SendPIN(ctx, pin)
}

func (m *Modem) SendPUK(ctx context.Context, puk, newPIN string) error {
	b, err := m.currentBackend()
	if err != nil {
		return err
	}
	return b.SendPUK(ctx, puk, newPIN)
}

func (m *Modem) EnablePIN(ctx context.Context, pin string, enabled bool) error {
	b, err := m.currentBackend()
	if err != nil {
		return err
	}
	return b.EnablePIN(ctx, pin, enabled)
}

func (m *Modem) ChangePIN(ctx context.Context, oldPIN, newPIN string) error {
	b, err := m.currentBackend()
	if err != nil {
		return err
	}
	return b.ChangePIN(ctx, oldPIN, newPIN)
}

func (m *Modem) PreferredNetworks(ctx context.Context) ([]PreferredNetwork, error) {
	b, err := m.currentBackend()
	if err != nil {
		return nil, err
	}
	return b.PreferredNetworks(ctx)
}

func (m *Modem) SetPreferredNetworks(ctx context.Context, networks []PreferredNetwork) error {
	b, err := m.currentBackend()
	if err != nil {
		return err
	}
	return b.SetPreferredNetworks(ctx, networks)
}

func (m *Modem) WatchSIM(ctx context.Context) (<-chan Result[SIMInfo], error) {
	b, err := m.currentBackend()
	if err != nil {
		return nil, err
	}
	return startStream(ctx, m.lifetime, b.WatchSIM, nil)
}
