package qmi

import (
	"context"
	"errors"
	"fmt"

	"github.com/damonto/wwan-go/qcom"
)

func (b *Backend) SAR(ctx context.Context) (SARState, error) {
	state, err := b.client.SARRFState(ctx)
	if err != nil {
		if isSARUnsupported(err) {
			return SARState{}, fmt.Errorf("reading SAR state: %w: %w", ErrNotSupported, err)
		}
		return SARState{}, err
	}
	return SARState{Enabled: true, PowerLevel: uint32(state)}, nil
}

func (b *Backend) SetSAR(ctx context.Context, state SARState) error {
	if !state.Enabled {
		return errors.New("setting SAR state: disabling SAR is not supported")
	}
	if err := b.client.SetSARRFState(ctx, qcom.SARRFState(state.PowerLevel)); err != nil {
		return err
	}
	return nil
}
