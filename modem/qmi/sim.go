package qmi

import (
	"context"
	"encoding/hex"
	"fmt"
	"slices"
	"time"

	"github.com/damonto/wwan-go/modem/contract"
	"github.com/damonto/wwan-go/qcom"
	"github.com/damonto/wwan-go/qcom/idl/dms"
	"github.com/damonto/wwan-go/qcom/idl/uim"
	"github.com/damonto/wwan-go/sim/simfile"
)

const (
	qmiSIMICCIDFileSize     = 10
	qmiSIMICCIDTimeout      = 2 * time.Second
	qmiSIMEnrichmentTimeout = 5 * time.Second
)

func (b *Backend) SIMInfo(ctx context.Context) (SIMInfo, error) {
	status, err := b.client.CardStatus(ctx)
	if err != nil {
		return SIMInfo{}, err
	}
	slot := cardStatusSlot(status, b.client.LogicalSlot())
	result := b.simInfoFromCardStatus(ctx, status)
	if result.State == SIMStateAbsent || result.State == SIMStateFailure || !canQueryCard(status, slot) {
		return result, nil
	}
	enrichmentCtx, cancel := context.WithTimeout(ctx, qmiSIMEnrichmentTimeout)
	defer cancel()
	if len(result.ATR) == 0 {
		if r, err := qcom.Call(enrichmentCtx, b.client, &uim.GetATRRequest{Slot: slot}); err == nil && r.ATRValue != nil {
			result.ATR = *r.ATRValue
		}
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
	slot := cardStatusSlot(status, b.client.LogicalSlot())
	card := cardAt(status, slot)
	if card == nil || !cardStatusValid(*card) || card.State != uim.CardStatePresent {
		return result
	}
	result.ATR = slices.Clone(card.ATR)
	result.ICCID = decodeSlotICCID(card.ICCID)
	if len(card.EID) == 16 {
		result.EID = hex.EncodeToString(card.EID)
	}
	if !canQueryCard(status, slot) {
		return result
	}
	if result.ICCID == "" {
		iccid, err := b.readSIMICCID(ctx, slot)
		if err != nil {
			return result
		}
		result.ICCID = iccid
	}
	if !simIdentityReady(status) {
		return result
	}
	if metadata, ok := b.cachedSIMMetadata(result.ICCID); ok {
		applySIMMetadata(&result, metadata)
	}
	return result
}

// GetCardStatus and GetATR address logical slots. An unprovisioned card
// has no primary GW index, so use the client's selected logical slot.
func cardStatusSlot(status qcom.CardStatus, fallback uim.Slot) uim.Slot {
	if status.IndexGWPrimary == 0xffff {
		return fallback
	}
	index := int(status.IndexGWPrimary >> 8)
	if index >= len(status.Cards) {
		return 0
	}
	return uim.Slot(index + 1)
}

func cardAt(status qcom.CardStatus, slot uim.Slot) *qcom.Card {
	if slot < 1 || int(slot) > len(status.Cards) {
		return nil
	}
	return &status.Cards[slot-1]
}

// Qualcomm UIM marks even an absent state unknown when validity is false.
func cardStatusValid(card qcom.Card) bool {
	return card.StatusValid == nil || *card.StatusValid
}

func canQueryCard(status qcom.CardStatus, slot uim.Slot) bool {
	card := cardAt(status, slot)
	if card == nil || !cardStatusValid(*card) || card.State != uim.CardStatePresent || (card.SIMBusy != nil && *card.SIMBusy) {
		return false
	}
	if _, app, ok := primarySIMApplication(status); ok {
		return app.State != uim.AppStateUnknown && app.State != uim.AppStateDetected
	}
	// A card without a provisioning session can still host an ISD-R. Defer
	// active queries while the modem initializes any candidate SIM application.
	for _, app := range card.Applications {
		if (app.Type == uim.AppTypeSIM || app.Type == uim.AppTypeUSIM) && (app.State == uim.AppStateUnknown || app.State == uim.AppStateDetected) {
			return false
		}
	}
	return true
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

func (b *Backend) readSIMICCID(ctx context.Context, slot uim.Slot) (string, error) {
	// EF_ICCID belongs to the MF. QCRIL reads it on the card slot even
	// when there is no primary GW provisioning session.
	session, err := qcom.CardSessionForSlot(uint8(slot))
	if err != nil {
		return "", err
	}
	readCtx, cancel := context.WithTimeout(ctx, qmiSIMICCIDTimeout)
	defer cancel()
	raw, err := b.client.ReadTransparent(readCtx, qcom.TransparentRead{
		File:   qcom.File{Session: session, Path: []byte{0x3F, 0x00, 0x2F, 0xE2}},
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
		if slot.IsEUICCKnown && slot.IsEUICC && len(slot.EID) == 16 {
			slots[i].EID = hex.EncodeToString(slot.EID)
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
			if !cardStatusValid(card) || card.State != uim.CardStateAbsent {
				return SIMStateUnknown
			}
		}
		return SIMStateAbsent
	}
	card, app, ok := primarySIMApplication(status)
	if !cardStatusValid(card) {
		return SIMStateUnknown
	}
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
