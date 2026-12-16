package modem

import (
	"context"
	"errors"
	"fmt"
)

func (m *Modem) NetworkStatus(ctx context.Context) (NetworkStatus, error) {
	b, err := m.currentBackend()
	if err != nil {
		return NetworkStatus{}, err
	}
	return b.NetworkStatus(ctx)
}

func (m *Modem) Register(ctx context.Context, cfg RegisterConfig) error {
	b, err := m.currentBackend()
	if err != nil {
		return err
	}
	return b.Register(ctx, cfg)
}

func (m *Modem) ScanNetworks(ctx context.Context) ([]Operator, error) {
	b, err := m.currentBackend()
	if err != nil {
		return nil, err
	}
	return b.ScanNetworks(ctx)
}

func (m *Modem) SetPacketServiceState(ctx context.Context, state PacketServiceState) error {
	b, err := m.currentBackend()
	if err != nil {
		return err
	}
	if state != PacketServiceAttached && state != PacketServiceDetached {
		return fmt.Errorf("setting packet service: state %d is not attach or detach", state)
	}
	return b.SetPacketServiceState(ctx, state)
}

func (m *Modem) FacilityLocks(ctx context.Context) ([]FacilityLock, error) {
	b, err := m.currentBackend()
	if err != nil {
		return nil, err
	}
	return b.FacilityLocks(ctx)
}

func (m *Modem) SetFacilityLock(ctx context.Context, facility Facility, enabled bool, key string) error {
	b, err := m.currentBackend()
	if err != nil {
		return err
	}
	if err := validateFacilityKey(facility, key); err != nil {
		return err
	}
	return b.SetFacilityLock(ctx, facility, enabled, key)
}

func (m *Modem) UnblockFacilityLock(ctx context.Context, facility Facility, key string) error {
	b, err := m.currentBackend()
	if err != nil {
		return err
	}
	if err := validateFacilityKey(facility, key); err != nil {
		return err
	}
	return b.UnblockFacilityLock(ctx, facility, key)
}

func validateFacilityKey(facility Facility, key string) error {
	if facility < FacilityNetwork || facility > FacilityCorporate {
		return fmt.Errorf("setting facility lock: facility %d is invalid", facility)
	}
	if len(key) == 0 || len(key) > 8 {
		return fmt.Errorf("setting facility lock: key length %d is outside 1..8", len(key))
	}
	for i := range len(key) {
		if key[i] == 0 || key[i] > 0x7f {
			return errors.New("setting facility lock: key must contain non-NUL ASCII characters")
		}
	}
	return nil
}

func (m *Modem) InitialEPSBearer(ctx context.Context) (InitialEPSConfig, error) {
	b, err := m.currentBackend()
	if err != nil {
		return InitialEPSConfig{}, err
	}
	return b.InitialEPSBearer(ctx)
}

func (m *Modem) InitialEPSSettings(ctx context.Context) (InitialEPSConfig, error) {
	b, err := m.currentBackend()
	if err != nil {
		return InitialEPSConfig{}, err
	}
	return b.InitialEPSSettings(ctx)
}

func (m *Modem) SetInitialEPSSettings(ctx context.Context, cfg InitialEPSConfig) (InitialEPSConfig, error) {
	b, err := m.currentBackend()
	if err != nil {
		return InitialEPSConfig{}, err
	}
	if cfg.ProfileID < 0 {
		return InitialEPSConfig{}, errors.New("setting initial EPS settings: profile ID is negative")
	}
	if cfg.IPFamily != 0 && cfg.IPFamily&^IPFamilyIPv4v6 != 0 {
		return InitialEPSConfig{}, fmt.Errorf("setting initial EPS settings: IP family %#x is invalid", cfg.IPFamily)
	}
	return b.SetInitialEPSSettings(ctx, cfg)
}

func (m *Modem) CellInfo(ctx context.Context) ([]CellInfo, error) {
	b, err := m.currentBackend()
	if err != nil {
		return nil, err
	}
	return b.CellInfo(ctx)
}

func (m *Modem) WatchNetwork(ctx context.Context) (<-chan Result[NetworkStatus], error) {
	b, err := m.currentBackend()
	if err != nil {
		return nil, err
	}
	return startStream(ctx, m.lifetime, b.WatchNetwork, nil)
}
