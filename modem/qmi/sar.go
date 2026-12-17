package qmi

import (
	"context"
	"errors"
	"fmt"

	"github.com/damonto/wwan-go/qcom"
	"github.com/damonto/wwan-go/qcom/idl/sar"
)

func (b *Backend) SAR(ctx context.Context) (SARState, error) {
	r, err := qcom.Call(ctx, b.client, &sar.RFGetStateRequest{})
	if err != nil {
		if isSARUnsupported(err) {
			return SARState{}, fmt.Errorf("reading SAR state: %w: %w", ErrNotSupported, err)
		}
		return SARState{}, err
	}
	if r.SarRFState == nil {
		return SARState{}, errors.New("missing SAR RF state")
	}
	return SARState{Enabled: true, PowerLevel: uint32(*r.SarRFState)}, nil
}

func (b *Backend) SetSAR(ctx context.Context, state SARState) error {
	if !state.Enabled {
		return errors.New("setting SAR state: disabling SAR is not supported")
	}
	if state.PowerLevel > uint32(sar.RFState20) {
		return fmt.Errorf("SAR RF state %d is out of range", state.PowerLevel)
	}
	_, err := qcom.Call(ctx, b.client, &sar.RFSetStateRequest{SarRFState: sar.RFStateEnumType(state.PowerLevel)})
	return err
}
