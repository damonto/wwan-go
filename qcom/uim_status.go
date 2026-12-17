package qcom

import (
	"errors"
	"fmt"
	"slices"

	"github.com/damonto/wwan-go/qcom/idl/uim"
	"github.com/damonto/wwan-go/qcom/tlv"
)

type SlotStatus struct {
	ActiveSlot uint8
	Slots      []Slot
}

type Slot struct {
	PhysicalCardStatus uim.PhysicalCardState
	PhysicalSlotStatus uim.PhysicalSlotState
	LogicalSlot        uint8
	ICCID              []byte
	CardProtocol       uim.CardProtocol
	ValidApplications  uint8
	ATR                []byte
	IsEUICC            bool
	IsEUICCKnown       bool
	// EID contains the 16 raw octets when reported for this physical slot.
	EID                []byte
	ExtendedState      uim.ExtendedCardState
	ExtendedError      uim.CardErrorCode
	ExtendedStateKnown bool
}

type CardStatus struct {
	// Extended provisioning indexes use the high byte for the zero-based
	// slot and the low byte for its application. 0xffff means no session.
	// Both lists are nil for a legacy card status.
	IndexGW, Index1X []uint16
	IndexGWPrimary   uint16
	Index1XPrimary   uint16
	IndexGWSecondary uint16
	Index1XSecondary uint16
	Cards            []Card
}

type Card struct {
	StatusValid     *bool
	SIMBusy         *bool
	HotSwap         *uint8
	Mode            *uim.CardMode
	ICCID, ATR, EID []byte
	State           uim.CardState
	UPINState       uim.PINState
	UPINRetries     byte
	UPUKRetries     byte
	ErrorCode       uim.CardErrorCode
	Applications    []CardApplication
}

type CardApplication struct {
	Type                          uim.AppType
	State                         uim.AppState
	PersonalizationState          uim.PersoState
	PersonalizationFeature        uim.PersoFeatureStatus
	PersonalizationRetries        byte
	PersonalizationUnblockRetries byte
	AID                           []byte
	UPINReplacesPIN1              byte
	PIN1State                     uim.PINState
	PIN1Retries                   byte
	PUK1Retries                   byte
	PIN2State                     uim.PINState
	PIN2Retries                   byte
	PUK2Retries                   byte
}

func decodeSlotStatusChange(values tlv.TLVs) (SlotStatus, error) {
	var ind uim.SlotStatusChangeIndication
	if err := ind.UnmarshalTLVs(values); err != nil {
		return SlotStatus{}, err
	}
	return slotStatus(&uim.GetSlotsStatusResponse{
		PhysicalSlotStatus: ind.PhysicalSlotStatus, PhysicalSlotInformation: ind.PhysicalSlotInformation,
		SlotEIDInfo: ind.SlotEIDInfo, ExtendedCardState: ind.ExtendedCardState,
	})
}

func slotStatus(r *uim.GetSlotsStatusResponse) (SlotStatus, error) {
	if r.PhysicalSlotStatus == nil {
		return SlotStatus{}, errors.New("reading slot status: status TLV missing")
	}
	count := len(*r.PhysicalSlotStatus)
	if r.PhysicalSlotInformation != nil && len(*r.PhysicalSlotInformation) != count || r.SlotEIDInfo != nil && len(*r.SlotEIDInfo) != count || r.ExtendedCardState != nil && len(*r.ExtendedCardState) != count {
		return SlotStatus{}, errors.New("reading slot status: inconsistent slot counts")
	}
	status := SlotStatus{Slots: make([]Slot, count)}
	for i, v := range *r.PhysicalSlotStatus {
		slot := &status.Slots[i]
		slot.PhysicalCardStatus, slot.PhysicalSlotStatus = v.PhysicalCardStatus, v.PhysicalSlotState
		slot.LogicalSlot, slot.ICCID = uint8(v.LogicalSlot), v.ICCID
		if slot.PhysicalSlotStatus == uim.PhysicalSlotStateActive {
			status.ActiveSlot = uint8(i + 1)
		}
		if r.PhysicalSlotInformation != nil {
			info := (*r.PhysicalSlotInformation)[i]
			slot.CardProtocol, slot.ValidApplications, slot.ATR = info.CardProtocol, info.NumApp, info.ATRValue
			slot.IsEUICC, slot.IsEUICCKnown = info.IsEUICC != 0, true
		}
		if r.SlotEIDInfo != nil {
			slot.EID = (*r.SlotEIDInfo)[i].EID
			if len(slot.EID) != 0 && len(slot.EID) != 16 {
				return SlotStatus{}, fmt.Errorf("invalid EID length %d", len(slot.EID))
			}
		}
		if r.ExtendedCardState != nil {
			state := (*r.ExtendedCardState)[i]
			slot.ExtendedState, slot.ExtendedError, slot.ExtendedStateKnown = state.CardState, state.ErrorCode, true
		}
	}
	return status, nil
}

func decodeCardStatusChange(values tlv.TLVs) (CardStatus, error) {
	var ind uim.StatusChangeIndication
	if err := ind.UnmarshalTLVs(values); err != nil {
		return CardStatus{}, err
	}
	return cardStatus(&uim.GetCardStatusResponse{
		CardStatus: ind.CardStatus, ExtendedCardStatus: ind.ExtendedCardStatus,
		CardStatusValidity: ind.CardStatusValidity, CardMode: ind.CardMode, ExtendedCardInfo: ind.ExtendedCardInfo,
	})
}

func cardStatus(r *uim.GetCardStatusResponse) (CardStatus, error) {
	var status CardStatus
	if ext := r.ExtendedCardStatus; ext != nil {
		status.IndexGW, status.Index1X = ext.IndexGW, ext.Index1X
		status.IndexGWPrimary, status.IndexGWSecondary = provisioningIndexes(ext.IndexGW)
		status.Index1XPrimary, status.Index1XSecondary = provisioningIndexes(ext.Index1X)
		for _, card := range ext.CardInfo {
			status.Cards = append(status.Cards, decodeUIMCard(card))
		}
	} else if legacy := r.CardStatus; legacy != nil {
		status.IndexGWPrimary, status.IndexGWSecondary = legacy.IndexGWPri, legacy.IndexGWSec
		status.Index1XPrimary, status.Index1XSecondary = legacy.Index1XPri, legacy.Index1XSec
		for _, card := range legacy.CardInfo {
			status.Cards = append(status.Cards, decodeUIMCard(uim.ExtendedCardInfoType{CardState: uim.ExtendedCardState(card.CardState), Upin: card.Upin, ErrorCode: card.ErrorCode, AppInfo: card.AppInfo}))
		}
	} else {
		return CardStatus{}, errors.New("reading card status: status TLV missing")
	}

	for i := range status.Cards {
		card := &status.Cards[i]
		if a := r.CardStatusValidity; a != nil && i < len(*a) {
			card.StatusValid = new((*a)[i] != 0)
		}
		if a := r.SIMBusyStatus; a != nil && i < len(*a) {
			card.SIMBusy = new((*a)[i] != 0)
		}
		if a := r.CardMode; a != nil && i < len(*a) {
			card.Mode = new((*a)[i])
		}
		if a := r.ExtendedHotSwap; a != nil && i < len(*a) {
			card.HotSwap = new(uint8((*a)[i]))
		} else if a := r.HotSwap; a != nil && i < len(*a) {
			card.HotSwap = new(uint8((*a)[i]))
		}
		if a := r.ExtendedCardInfo; a != nil && i < len(*a) {
			info := (*a)[i]
			card.ICCID, card.ATR, card.EID = info.ICCID, info.ATR, info.EID
		}
	}
	return status, nil
}

func provisioningIndexes(indexes []uint16) (uint16, uint16) {
	pair := [2]uint16{0xffff, 0xffff}
	copy(pair[:], indexes)
	return pair[0], pair[1]
}

func decodeUIMCard(raw uim.ExtendedCardInfoType) Card {
	card := Card{
		State:        uim.CardState(raw.CardState),
		UPINState:    raw.Upin.PINState,
		UPINRetries:  raw.Upin.PINRetries,
		UPUKRetries:  raw.Upin.PUKRetries,
		ErrorCode:    raw.ErrorCode,
		Applications: make([]CardApplication, len(raw.AppInfo)),
	}
	for i, app := range raw.AppInfo {
		card.Applications[i] = CardApplication{
			Type:                          app.AppType,
			State:                         app.AppState,
			PersonalizationState:          app.PersoState,
			PersonalizationFeature:        app.PersoFeature,
			PersonalizationRetries:        app.PersoRetries,
			PersonalizationUnblockRetries: app.PersoUnblockRetries,
			AID:                           app.AIDValue,
			UPINReplacesPIN1:              byte(app.UnivPIN),
			PIN1State:                     app.PIN1.PINState,
			PIN1Retries:                   app.PIN1.PINRetries,
			PUK1Retries:                   app.PIN1.PUKRetries,
			PIN2State:                     app.PIN2.PINState,
			PIN2Retries:                   app.PIN2.PINRetries,
			PUK2Retries:                   app.PIN2.PUKRetries,
		}
	}
	return card
}

func (s CardStatus) Ready() bool {
	return slices.ContainsFunc(s.Cards, cardReady)
}

func (s CardStatus) logicalSlotReady(logicalSlot uint8) bool {
	index := int(logicalSlot) - 1
	return index >= 0 && index < len(s.Cards) && cardReady(s.Cards[index])
}

func cardReady(card Card) bool {
	if card.State != uim.CardStatePresent || (card.StatusValid != nil && !*card.StatusValid) {
		return false
	}
	for _, app := range card.Applications {
		if app.Type == uim.AppTypeUSIM && app.State == uim.AppStateReady {
			return true
		}
	}
	return false
}
