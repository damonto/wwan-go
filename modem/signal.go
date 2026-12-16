package modem

import "context"

func (m *Modem) Signal(ctx context.Context) (Signal, error) {
	b, err := m.currentBackend()
	if err != nil {
		return Signal{}, err
	}
	return b.Signal(ctx)
}

func (m *Modem) SetSignalThresholds(ctx context.Context, thresholds SignalThresholds) error {
	b, err := m.currentBackend()
	if err != nil {
		return err
	}
	return b.SetSignalThresholds(ctx, thresholds)
}

func (m *Modem) WatchSignal(ctx context.Context) (<-chan Result[Signal], error) {
	b, err := m.currentBackend()
	if err != nil {
		return nil, err
	}
	return startStream(ctx, m.lifetime, b.WatchSignal, nil)
}
