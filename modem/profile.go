package modem

import (
	"context"
	"errors"
	"fmt"
)

func (m *Modem) Profiles(ctx context.Context) ([]Profile, error) {
	b, err := m.currentBackend()
	if err != nil {
		return nil, err
	}
	return b.Profiles(ctx)
}

func (m *Modem) CreateProfile(ctx context.Context, cfg ProfileConfig) (Profile, error) {
	b, err := m.currentBackend()
	if err != nil {
		return Profile{}, err
	}
	if cfg.APNType&^APNTypeAny != 0 {
		return Profile{}, fmt.Errorf("creating profile: APN type %#x is invalid", cfg.APNType)
	}
	return b.CreateProfile(ctx, cfg)
}

func (m *Modem) UpdateProfile(ctx context.Context, update ProfileUpdate) (Profile, error) {
	b, err := m.currentBackend()
	if err != nil {
		return Profile{}, err
	}
	if update.ID < 0 {
		return Profile{}, errors.New("updating profile: profile ID is negative")
	}
	if update.APNType != nil && *update.APNType&^APNTypeAny != 0 {
		return Profile{}, fmt.Errorf("updating profile: APN type %#x is invalid", *update.APNType)
	}
	return b.UpdateProfile(ctx, update)
}

func (m *Modem) DeleteProfile(ctx context.Context, id int32) error {
	b, err := m.currentBackend()
	if err != nil {
		return err
	}
	if id < 0 {
		return errors.New("deleting profile: profile ID is negative")
	}
	return b.DeleteProfile(ctx, id)
}

func (m *Modem) WatchProfiles(ctx context.Context) (<-chan Result[[]Profile], error) {
	b, err := m.currentBackend()
	if err != nil {
		return nil, err
	}
	return startStream(ctx, m.lifetime, b.WatchProfiles, nil)
}
