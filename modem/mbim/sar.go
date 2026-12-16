package mbim

import (
	"context"
	"math"

	mbimproto "github.com/damonto/wwan-go/mbim"
)

func (b *Backend) SAR(ctx context.Context) (SARState, error) {
	config, err := b.client.SARConfig(ctx)
	if err != nil {
		return SARState{}, err
	}
	result := SARState{Enabled: config.BackoffState == mbimproto.SARBackoffStateEnabled}
	if len(config.States) > 0 {
		result.PowerLevel = config.States[0].BackoffIndex
	}
	return result, nil
}

func (b *Backend) SetSAR(ctx context.Context, state SARState) error {
	backoff := mbimproto.SARBackoffStateDisabled
	if state.Enabled {
		backoff = mbimproto.SARBackoffStateEnabled
	}
	_, err := b.client.SetSARConfig(ctx, mbimproto.SARConfig{
		Mode:         mbimproto.SARControlModeOS,
		BackoffState: backoff,
		States:       []mbimproto.SARConfigState{{AntennaIndex: math.MaxUint32, BackoffIndex: state.PowerLevel}},
	})
	if err != nil {
		return err
	}
	return nil
}
