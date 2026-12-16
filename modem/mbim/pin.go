package mbim

import (
	"context"
	"errors"
	"math"

	mbimproto "github.com/damonto/wwan-go/mbim"
	"github.com/damonto/wwan-go/modem/contract"
)

func simPINStatus(pin mbimproto.PINInfo) contract.SIMPINStatus {
	result := contract.SIMPINStatus{Supported: true, Lock: contract.SIMLockUnknown}
	if pin.State == mbimproto.PINStateUnlocked {
		result.Lock = contract.SIMLockNone
	}
	if pin.State == mbimproto.PINStateLocked {
		switch pin.Type {
		case mbimproto.PINTypePIN1:
			result.Lock = contract.SIMLockPIN
		case mbimproto.PINTypePUK1:
			result.Lock = contract.SIMLockPUK
		default:
			result.Lock = contract.SIMLockOther
		}
		if result.Lock == contract.SIMLockPIN || result.Lock == contract.SIMLockPUK {
			result.Enabled, result.EnabledKnown = true, true
		}
	}
	if pin.RemainingAttempts == unknownPINAttempts || pin.RemainingAttempts == math.MaxUint32 {
		return result
	}
	switch pin.Type {
	case mbimproto.PINTypePIN1:
		result.PINRetries, result.PINRetriesKnown = pin.RemainingAttempts, true
	case mbimproto.PINTypePUK1:
		result.PUKRetries, result.PUKRetriesKnown = pin.RemainingAttempts, true
		if pin.State == mbimproto.PINStateLocked && pin.RemainingAttempts == 0 {
			result.Lock = contract.SIMLockBlocked
		}
	}
	return result
}

// SIMPINStatus combines the current lock with PIN1's protection descriptor.
func (b *Backend) SIMPINStatus(ctx context.Context) (contract.SIMPINStatus, error) {
	return readSIMPINStatus(ctx, b.client)
}

type simPINStatusReader interface {
	PIN(context.Context) (mbimproto.PINInfo, error)
	PINList(context.Context) (mbimproto.PINListInfo, error)
}

func readSIMPINStatus(ctx context.Context, reader simPINStatusReader) (contract.SIMPINStatus, error) {
	pin, err := reader.PIN(ctx)
	if errors.Is(err, mbimproto.StatusNoDeviceSupport) {
		return contract.SIMPINStatus{}, contract.ErrNotSupported
	}
	if err != nil && !errors.Is(err, mbimproto.StatusPINRequired) {
		return contract.SIMPINStatus{}, err
	}
	result := simPINStatus(pin)
	if err != nil && pin.Type == mbimproto.PINTypeNone {
		result.Lock = contract.SIMLockUnknown
	}
	list, listErr := reader.PINList(ctx)
	if listErr == nil {
		switch list.PIN1.Mode {
		case mbimproto.PINModeNotSupported:
			result.Supported = false
			result.EnabledKnown = false
		case mbimproto.PINModeEnabled, mbimproto.PINModeDisabled:
			result.EnabledKnown, result.Enabled = true, list.PIN1.Mode == mbimproto.PINModeEnabled
		}

	} else if ctx.Err() != nil {
		return contract.SIMPINStatus{}, ctx.Err()
	}
	// A failed PIN_LIST read must not erase a usable PIN/PUK unlock result.
	return result, nil
}

func pinOperationError(result mbimproto.PINInfo, err error) error {
	if err == nil {
		return nil
	}
	status := simPINStatus(result)
	var reason error
	switch {
	case errors.Is(err, mbimproto.StatusNoDeviceSupport):
		reason = contract.ErrNotSupported
	case errors.Is(err, mbimproto.StatusPINRequired):
		reason = contract.ErrPINRequired
	case errors.Is(err, mbimproto.StatusFailure):
		// The returned PIN_INFO is authoritative even on command failure.
		switch status.Lock {
		case contract.SIMLockBlocked:
			reason = contract.ErrPINPermanentlyBlocked
		case contract.SIMLockPUK:
			reason = contract.ErrPUKRequired
		case contract.SIMLockPIN:
			reason = contract.ErrIncorrectPIN
		}
	}
	if result.Type == mbimproto.PINTypeNone {
		status = contract.SIMPINStatus{Lock: contract.SIMLockUnknown}
	}
	return &contract.PINOperationError{Status: status, Reason: reason, Cause: err}
}

const unknownPINAttempts = 0x00ffffff

func applyPINRetries(info *SIMInfo, pin mbimproto.PINInfo) {
	// MBIM 1.0 specifies 0x00ffffff for an unknown value, while common
	// implementations also use an all-bits-set uint32.
	if pin.RemainingAttempts == unknownPINAttempts || pin.RemainingAttempts == math.MaxUint32 {
		return
	}

	retries := uint8(min(pin.RemainingAttempts, math.MaxUint8))
	switch pin.Type {
	case mbimproto.PINTypePIN1:
		info.PINRetries = retries
	case mbimproto.PINTypePUK1:
		info.PUKRetries = retries
	}
}

func (b *Backend) SendPIN(ctx context.Context, pin string) error {
	result, err := b.client.SetPIN(ctx, mbimproto.PINTypePIN1, mbimproto.PINOperationEnter, pin, "")
	return pinOperationError(result, err)
}

func (b *Backend) SendPUK(ctx context.Context, puk, newPIN string) error {
	result, err := b.client.SetPIN(ctx, mbimproto.PINTypePUK1, mbimproto.PINOperationEnter, puk, newPIN)
	return pinOperationError(result, err)
}

func (b *Backend) EnablePIN(ctx context.Context, pin string, enabled bool) error {
	operation := mbimproto.PINOperationDisable
	if enabled {
		operation = mbimproto.PINOperationEnable
	}
	result, err := b.client.SetPIN(ctx, mbimproto.PINTypePIN1, operation, pin, "")
	return pinOperationError(result, err)
}

func (b *Backend) ChangePIN(ctx context.Context, oldPIN, newPIN string) error {
	result, err := b.client.SetPIN(ctx, mbimproto.PINTypePIN1, mbimproto.PINOperationChange, oldPIN, newPIN)
	return pinOperationError(result, err)
}
