package qmi

import (
	"context"
	"errors"

	"github.com/damonto/wwan-go/modem/contract"
	"github.com/damonto/wwan-go/qcom"
	"github.com/damonto/wwan-go/qcom/idl/uim"
)

// primarySIMApplication uses the provisioning session, not array order.
func primarySIMApplication(status qcom.CardStatus) (qcom.Card, qcom.CardApplication, bool) {
	cardIndex, appIndex := int(status.IndexGWPrimary>>8), int(status.IndexGWPrimary&0xff)
	if cardIndex >= len(status.Cards) {
		return qcom.Card{}, qcom.CardApplication{}, false
	}
	card := status.Cards[cardIndex]
	if !cardStatusValid(card) || card.State != uim.CardStatePresent || appIndex >= len(card.Applications) {
		return card, qcom.CardApplication{}, false
	}
	app := card.Applications[appIndex]
	return card, app, app.Type == uim.AppTypeSIM || app.Type == uim.AppTypeUSIM
}

func simPINStatus(status qcom.CardStatus) contract.SIMPINStatus {
	result := contract.SIMPINStatus{Lock: contract.SIMLockUnknown}
	card, app, ok := primarySIMApplication(status)
	if !ok {
		return result
	}
	result.Supported = true
	state, pin, puk := app.PIN1State, app.PIN1Retries, app.PUK1Retries
	if app.UPINReplacesPIN1 != 0 {
		state, pin, puk = card.UPINState, card.UPINRetries, card.UPUKRetries
	}
	result.PINRetries, result.PUKRetries = uint32(pin), uint32(puk)
	switch state {
	case uim.PINStateEnabledNotVerified:
		result.Lock = contract.SIMLockPIN
	case uim.PINStateEnabledVerified, uim.PINStateDisabled:
		result.Lock = contract.SIMLockNone
	case uim.PINStateBlocked:
		result.Lock = contract.SIMLockPUK
	case uim.PINStatePermanentlyBlocked:
		result.Lock = contract.SIMLockBlocked
	default:
		// Application state can identify a lock before the PIN descriptor is ready.
		switch app.State {
		case uim.AppStatePIN1OrUpinReq:
			result.Lock = contract.SIMLockPIN
		case uim.AppStatePUK1OrPUKReq:
			result.Lock = contract.SIMLockPUK
		case uim.AppStatePIN1PermBlocked:
			result.Lock = contract.SIMLockBlocked
		}
	}
	if state >= uim.PINStateEnabledNotVerified && state <= uim.PINStatePermanentlyBlocked {
		result.EnabledKnown, result.Enabled = true, state != uim.PINStateDisabled
		result.PINRetriesKnown, result.PUKRetriesKnown = true, true
	}
	if (result.Lock == contract.SIMLockNone || result.Lock == contract.SIMLockUnknown) && app.State == uim.AppStatePersonCheckReq {
		result.Lock = contract.SIMLockOther
	}
	return result
}

// SIMPINStatus reads PIN1 (or its replacing UPIN) for the primary GW application.
func (b *Backend) SIMPINStatus(ctx context.Context) (contract.SIMPINStatus, error) {
	status, err := b.client.CardStatus(ctx)
	if isUnsupported(err) {
		return contract.SIMPINStatus{}, contract.ErrNotSupported
	}
	if err != nil {
		return contract.SIMPINStatus{}, err
	}
	return simPINStatus(status), nil
}

func (b *Backend) simPINID(ctx context.Context) (uim.PINID, error) {
	status, err := b.client.CardStatus(ctx)
	if err != nil {
		return 0, err
	}
	_, app, ok := primarySIMApplication(status)
	if !ok {
		return 0, contract.ErrNotSupported
	}
	if app.UPINReplacesPIN1 != 0 {
		return uim.PINIDUniversal, nil
	}
	return uim.PINIDPIN1, nil
}

func pinOperationError(result qcom.PINOperationResult, err error) error {
	if err == nil {
		return nil
	}
	status := contract.SIMPINStatus{Supported: true, Lock: contract.SIMLockUnknown,
		PINRetries: uint32(result.VerifyRetries), PUKRetries: uint32(result.UnblockRetries),
		PINRetriesKnown: result.RetriesKnown, PUKRetriesKnown: result.RetriesKnown}
	var reason error
	switch {
	case errors.Is(err, qcom.QMIErrorPINAlwaysBlocked):
		reason, status.Lock = contract.ErrPINPermanentlyBlocked, contract.SIMLockBlocked
	case errors.Is(err, qcom.QMIErrorPINBlocked), errors.Is(err, qcom.QMIErrorPUKRestriction):
		reason, status.Lock = contract.ErrPUKRequired, contract.SIMLockPUK
	case errors.Is(err, qcom.QMIErrorIncorrectPIN):
		reason = contract.ErrIncorrectPIN
	case errors.Is(err, qcom.QMIErrorPINRestriction):
		reason, status.Lock = contract.ErrPINRequired, contract.SIMLockPIN
	case isUnsupported(err):
		reason = contract.ErrNotSupported
	}
	return &contract.PINOperationError{Status: status, Reason: reason, Cause: err}
}

func (b *Backend) SendPIN(ctx context.Context, pin string) error {
	id, err := b.simPINID(ctx)
	if err != nil {
		return err
	}
	result, err := b.client.VerifyPIN(ctx, uim.VerifyPINRequest{
		SessionInformation: uim.SessionInformationType{SessionType: uim.SessionTypePrimaryGW},
		VerifyPIN:          uim.VerifyPINType{PINID: id, PINValue: []byte(pin)},
	})
	return pinOperationError(result, err)
}

func (b *Backend) SendPUK(ctx context.Context, puk, newPIN string) error {
	id, err := b.simPINID(ctx)
	if err != nil {
		return err
	}
	result, err := b.client.UnblockPIN(ctx, uim.UnblockPINRequest{
		SessionInformation: uim.SessionInformationType{SessionType: uim.SessionTypePrimaryGW},
		UnblockPIN: uim.UnblockPINType{
			PINID:       id,
			PUKValue:    []byte(puk),
			NewPINValue: []byte(newPIN),
		},
	})
	return pinOperationError(result, err)
}

func (b *Backend) EnablePIN(ctx context.Context, pin string, enabled bool) error {
	id, err := b.simPINID(ctx)
	if err != nil {
		return err
	}
	operation := uim.PINOperationDisable
	if enabled {
		operation = uim.PINOperationEnable
	}
	result, err := b.client.SetPINProtection(ctx, uim.SetPINProtectionRequest{
		SessionInformation: uim.SessionInformationType{SessionType: uim.SessionTypePrimaryGW},
		SetPINProtection: uim.SetPINProtectionType{
			PINID:        id,
			PINOperation: operation,
			PINValue:     []byte(pin),
		},
	})
	return pinOperationError(result, err)
}

func (b *Backend) ChangePIN(ctx context.Context, oldPIN, newPIN string) error {
	id, err := b.simPINID(ctx)
	if err != nil {
		return err
	}
	result, err := b.client.ChangePIN(ctx, uim.ChangePINRequest{
		SessionInformation: uim.SessionInformationType{SessionType: uim.SessionTypePrimaryGW},
		ChangePIN: uim.ChangePINType{
			PINID:       id,
			OldPINValue: []byte(oldPIN),
			NewPINValue: []byte(newPIN),
		},
	})
	return pinOperationError(result, err)
}
