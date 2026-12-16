package modem

import (
	"context"
	"slices"
)

func (m *Modem) Capabilities(ctx context.Context) (Capabilities, error) {
	b, err := m.currentBackend()
	if err != nil {
		return Capabilities{}, err
	}
	return b.Capabilities(ctx)
}

func (m *Modem) SetCapabilities(ctx context.Context, technologies Technology) error {
	b, err := m.currentBackend()
	if err != nil {
		return err
	}
	return b.SetCapabilities(ctx, technologies)
}

func (m *Modem) Modes(ctx context.Context) ([]Mode, Mode, error) {
	b, err := m.currentBackend()
	if err != nil {
		return nil, Mode{}, err
	}
	return b.Modes(ctx)
}

func (m *Modem) SetModes(ctx context.Context, mode Mode) error {
	b, err := m.currentBackend()
	if err != nil {
		return err
	}
	return b.SetModes(ctx, mode)
}

func (m *Modem) SupportedBands(ctx context.Context) ([]Band, error) {
	b, err := m.currentBackend()
	if err != nil {
		return nil, err
	}
	return b.SupportedBands(ctx)
}

func (m *Modem) Bands(ctx context.Context) ([]Band, error) {
	b, err := m.currentBackend()
	if err != nil {
		return nil, err
	}
	return b.Bands(ctx)
}

// SetBands selects radio bands.
func (m *Modem) SetBands(ctx context.Context, bands []Band) error {
	b, err := m.currentBackend()
	if err != nil {
		return err
	}
	return b.SetBands(ctx, slices.Clone(bands))
}
