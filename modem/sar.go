package modem

import "context"

func (m *Modem) SAR(ctx context.Context) (SARState, error) {
	b, err := m.currentBackend()
	if err != nil {
		return SARState{}, err
	}
	return b.SAR(ctx)
}

func (m *Modem) SetSAR(ctx context.Context, state SARState) error {
	b, err := m.currentBackend()
	if err != nil {
		return err
	}
	return b.SetSAR(ctx, state)
}
