package qmi

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/damonto/wwan-go/modem/contract"
	"github.com/damonto/wwan-go/qcom"
	"github.com/damonto/wwan-go/qcom/idl/dms"
	"github.com/damonto/wwan-go/qcom/idl/uim"
	"github.com/damonto/wwan-go/sim/simfile"
)

var qmiSIMICCIDFile = qcom.File{
	Session: uim.SessionTypePrimaryGW,
	Path:    []byte{0x3F, 0x00, 0x2F, 0xE2},
}

const (
	qmiSIMICCIDFileSize     = 10
	qmiSIMICCIDTimeout      = 2 * time.Second
	qmiSIMEnrichmentTimeout = 5 * time.Second
)

func (b *Backend) SIMInfo(ctx context.Context) (SIMInfo, error) {
	result, err := b.simInfo(ctx)
	if err != nil {
		return SIMInfo{}, err
	}
	if result.State == SIMStateAbsent {
		return result, nil
	}
	enrichmentCtx, cancel := context.WithTimeout(ctx, qmiSIMEnrichmentTimeout)
	defer cancel()
	if r, err := qcom.Call(enrichmentCtx, b.client, &uim.GetATRRequest{Slot: uim.Slot(b.client.Slot())}); err == nil && r.ATRValue != nil {
		result.ATR = *r.ATRValue
	}
	if result.ICCID == "" {
		if value, readErr := qcom.Call(enrichmentCtx, b.client, &dms.UIMGetICCIDRequest{}); readErr == nil {
			result.ICCID = value.UIMID
		}
	}
	if result.State != SIMStateReady || result.ICCID == "" {
		return result, nil
	}
	if value, readErr := qcom.Call(enrichmentCtx, b.client, &dms.UIMGetIMSIRequest{}); readErr == nil {
		result.IMSI = value.IMSI
	}
	if value, readErr := qcom.Call(enrichmentCtx, b.client, &dms.GetMsisdnRequest{}); readErr == nil && value.VoiceNumber != "" {
		result.OwnNumbers = []string{value.VoiceNumber}
	}
	applySIMMetadata(&result, b.simMetadata(enrichmentCtx, result.ICCID))
	return result, nil
}

func (b *Backend) simInfo(ctx context.Context) (SIMInfo, error) {
	status, err := b.client.CardStatus(ctx)
	if err != nil {
		return SIMInfo{}, err
	}
	return b.simInfoFromCardStatus(ctx, status), nil
}

func (b *Backend) simInfoFromCardStatus(ctx context.Context, status qcom.CardStatus) SIMInfo {
	result := basicSIMInfo(status, b.client.Slot())
	if !simIdentityReady(status) {
		return result
	}
	iccid, err := b.readSIMICCID(ctx)
	if err != nil {
		return result
	}
	result.ICCID = iccid
	if metadata, ok := b.cachedSIMMetadata(iccid); ok {
		applySIMMetadata(&result, metadata)
	}
	return result
}

func simIdentityReady(status qcom.CardStatus) bool {
	_, app, ok := primarySIMApplication(status)
	return ok && app.State == uim.AppStateReady
}

func basicSIMInfo(status qcom.CardStatus, slot uint8) SIMInfo {
	pin := simPINStatus(status)
	return SIMInfo{Slot: slot, State: simStateFromCardStatus(status), PINStatus: pin,
		PINRetries: uint8(min(pin.PINRetries, 255)), PUKRetries: uint8(min(pin.PUKRetries, 255))}
}

func (b *Backend) readSIMICCID(ctx context.Context) (string, error) {
	readCtx, cancel := context.WithTimeout(ctx, qmiSIMICCIDTimeout)
	defer cancel()
	raw, err := b.client.ReadTransparent(readCtx, qcom.TransparentRead{
		File:   qmiSIMICCIDFile,
		Length: qmiSIMICCIDFileSize,
	})
	if err != nil {
		return "", fmt.Errorf("reading UIM EF_ICCID: %w", err)
	}
	var iccid simfile.ICCID
	if err := iccid.UnmarshalBinary(raw); err != nil {
		return "", fmt.Errorf("decoding UIM EF_ICCID: %w", err)
	}
	return iccid.String(), nil
}

func (b *Backend) SIMSlots(ctx context.Context) ([]SIMSlot, error) {
	status, err := b.client.SlotStatus(ctx)
	if err != nil {
		return nil, err
	}
	return simSlotsFromStatus(status), nil
}

func simSlotsFromStatus(status qcom.SlotStatus) []SIMSlot {
	slots := make([]SIMSlot, len(status.Slots))
	for i, slot := range status.Slots {
		slots[i] = SIMSlot{
			Index:  uint8(i + 1),
			Active: slot.PhysicalSlotStatus == uim.PhysicalSlotStateActive,
			State:  simStateFromPhysicalCardState(slot.PhysicalCardStatus),
			ICCID:  decodeSlotICCID(slot.ICCID),
			ATR:    slices.Clone(slot.ATR),
		}
	}
	return slots
}

func decodeSlotICCID(value []byte) string {
	if len(value) == 0 {
		return ""
	}
	if slices.IndexFunc(value, func(b byte) bool { return b < '0' || b > '9' }) == -1 {
		return string(value)
	}
	var iccid simfile.ICCID
	if err := iccid.UnmarshalBinary(value); err == nil {
		return iccid.String()
	}
	return ""
}

func (b *Backend) SetPrimarySIMSlot(ctx context.Context, slot uint8) error {
	_, err := qcom.Call(ctx, b.client, &uim.SwitchSlotRequest{LogicalSlot: 1, PhysicalSlot: uim.PhysicalSlot(slot)})
	return err
}

func simStateFromCardStatus(status qcom.CardStatus) SIMState {
	if len(status.Cards) == 0 {
		return SIMStateAbsent
	}
	if int(status.IndexGWPrimary>>8) >= len(status.Cards) {
		for _, card := range status.Cards {
			if card.State != uim.CardStateAbsent {
				return SIMStateUnknown
			}
		}
		return SIMStateAbsent
	}
	card, app, ok := primarySIMApplication(status)
	if card.State == uim.CardStateAbsent {
		return SIMStateAbsent
	}
	if card.State == uim.CardStateError {
		return SIMStateFailure
	}
	if !ok {
		return SIMStateUnknown
	}
	switch simPINStatus(status).Lock {
	case contract.SIMLockPIN, contract.SIMLockPUK, contract.SIMLockBlocked, contract.SIMLockOther:
		return SIMStateLocked
	}
	if app.State == uim.AppStateReady {
		return SIMStateReady
	}
	if app.State == uim.AppStatePersonCheckReq {
		return SIMStateLocked
	}
	return SIMStateUnknown
}

func simStateFromPhysicalCardState(state uim.PhysicalCardState) SIMState {
	switch state {
	case uim.PhysicalCardStateAbsent:
		return SIMStateAbsent
	case uim.PhysicalCardStatePresent:
		return SIMStateReady
	default:
		return SIMStateUnknown
	}
}
