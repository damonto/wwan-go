package qcom

import (
	"context"
	"errors"
	"fmt"

	"github.com/damonto/wwan-go/qcom/idl/uim"
)

// PINOperationResult contains optional modem details returned by a PIN operation.
type PINOperationResult struct {
	VerifyRetries  uint8
	UnblockRetries uint8
	RetriesKnown   bool
	EncryptedPIN1  []byte
}

func (c *Client) SetPINProtection(ctx context.Context, req uim.SetPINProtectionRequest) (PINOperationResult, error) {
	data := req.SetPINProtection
	if err := validatePINReference(req.SessionInformation.AID, data.PINID, req.PINKeyRefID, true); err != nil {
		return PINOperationResult{}, err
	}
	if req.IndicationToken != nil {
		return PINOperationResult{}, errors.New("use qcom.CallAsync for token-based PIN operations")
	}
	if err := validatePINValue(data.PINValue); err != nil {
		return PINOperationResult{}, fmt.Errorf("validating PIN: %w", err)
	}
	resp, err := Call(ctx, c, &req)
	if resp == nil {
		return PINOperationResult{}, err
	}
	return pinResult(resp.RetriesLeft, resp.EncryptedPIN1, resp.IndicationToken, resp.CardResult, err)
}

func (c *Client) VerifyPIN(ctx context.Context, req uim.VerifyPINRequest) (PINOperationResult, error) {
	data := req.VerifyPIN
	if err := validatePINReference(req.SessionInformation.AID, data.PINID, req.PINKeyRefID, true); err != nil {
		return PINOperationResult{}, err
	}
	if req.IndicationToken != nil {
		return PINOperationResult{}, errors.New("use qcom.CallAsync for token-based PIN operations")
	}
	if err := validatePINValue(data.PINValue); err != nil {
		return PINOperationResult{}, fmt.Errorf("validating PIN: %w", err)
	}
	resp, err := Call(ctx, c, &req)
	if resp == nil {
		return PINOperationResult{}, err
	}
	return pinResult(resp.RetriesLeft, resp.EncryptedPIN1, resp.IndicationToken, resp.CardResult, err)
}

func (c *Client) UnblockPIN(ctx context.Context, req uim.UnblockPINRequest) (PINOperationResult, error) {
	data := req.UnblockPIN
	if err := validatePINReference(req.SessionInformation.AID, data.PINID, req.PINKeyRefID, false); err != nil {
		return PINOperationResult{}, err
	}
	if req.IndicationToken != nil {
		return PINOperationResult{}, errors.New("use qcom.CallAsync for token-based PIN operations")
	}
	if err := validatePINValue(data.PUKValue); err != nil {
		return PINOperationResult{}, fmt.Errorf("validating PUK: %w", err)
	}
	if err := validatePINValue(data.NewPINValue); err != nil {
		return PINOperationResult{}, fmt.Errorf("validating NewPIN: %w", err)
	}
	resp, err := Call(ctx, c, &req)
	if resp == nil {
		return PINOperationResult{}, err
	}
	return pinResult(resp.RetriesLeft, resp.EncryptedPIN1, resp.IndicationToken, resp.CardResult, err)
}

func (c *Client) ChangePIN(ctx context.Context, req uim.ChangePINRequest) (PINOperationResult, error) {
	data := req.ChangePIN
	if err := validatePINReference(req.SessionInformation.AID, data.PINID, req.PINKeyRefID, true); err != nil {
		return PINOperationResult{}, err
	}
	if req.IndicationToken != nil {
		return PINOperationResult{}, errors.New("use qcom.CallAsync for token-based PIN operations")
	}
	if err := validatePINValue(data.OldPINValue); err != nil {
		return PINOperationResult{}, fmt.Errorf("validating OldPIN: %w", err)
	}
	if err := validatePINValue(data.NewPINValue); err != nil {
		return PINOperationResult{}, fmt.Errorf("validating NewPIN: %w", err)
	}
	resp, err := Call(ctx, c, &req)
	if resp == nil {
		return PINOperationResult{}, err
	}
	return pinResult(resp.RetriesLeft, resp.EncryptedPIN1, resp.IndicationToken, resp.CardResult, err)
}

func pinResult(retries *uim.PINRetriesLeftType, encrypted *uim.EncryptedPINType, token *uint32, card *uim.CardResultType, err error) (PINOperationResult, error) {
	var result PINOperationResult
	if retries != nil {
		result.RetriesKnown = true
		result.VerifyRetries = retries.VerifyLeft
		result.UnblockRetries = retries.UnblockLeft
	}
	if encrypted != nil {
		result.EncryptedPIN1 = encrypted.EncPIN1Value
	}
	if err != nil {
		return result, err
	}
	if token != nil {
		return result, errors.New("unexpected PIN indication token")
	}
	return result, checkCard(card)
}

func checkCard(card *uim.CardResultType) error {
	if card != nil {
		sw := uint16(card.SW1)<<8 | uint16(card.SW2)
		if sw != 0x9000 {
			return cardStatusError(sw)
		}
	}
	return nil
}
func validatePINReference(aid []byte, id uim.PINID, keyReference *uim.PINKeyRef, allowHidden bool) error {
	if err := validateUIMAIDLength(aid); err != nil {
		return err
	}
	if id < uim.PINIDPIN1 || id > uim.PINIDHiddenKey || !allowHidden && id == uim.PINIDHiddenKey {
		return fmt.Errorf("invalid PIN ID %d", id)
	}
	if keyReference != nil && (*keyReference < uim.PINKeyRefAppl1 || *keyReference > uim.PINKeyRefAppl8) {
		return fmt.Errorf("invalid PIN key reference %d", *keyReference)
	}
	return nil
}

func validatePINValue(value []byte) error {
	if len(value) == 0 {
		return errors.New("value is empty")
	}

	for i := range len(value) {
		if value[i] > 0x7F {
			return errors.New("value contains a non-ASCII character")
		}
	}
	return nil
}

// Authenticate returns the synchronous card result for a UIM challenge.
func (c *Client) Authenticate(ctx context.Context, req uim.AuthenticateRequest) ([]byte, error) {
	if req.IndicationToken != nil {
		return nil, errors.New("use qcom.CallAsync for token-based authentication")
	}
	resp, err := Call(ctx, c, &req)
	if err != nil {
		return nil, err
	}
	if err := checkCard(resp.CardResult); err != nil {
		return nil, err
	}
	if resp.Content == nil {
		return nil, errors.New("authenticating QMI UIM: authenticate result TLV missing")
	}
	return *resp.Content, nil
}

type cardStatusError uint16

func (e cardStatusError) Error() string {
	return fmt.Sprintf("unexpected status word 0x%04X", uint16(e))
}
