package mbim

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"

	mbimproto "github.com/damonto/wwan-go/mbim"
	"github.com/damonto/wwan-go/modem/contract"
)

type simATRReader interface {
	QueryUICCATR(context.Context) ([]byte, error)
}

type simPINReader interface {
	PIN(context.Context) (mbimproto.PINInfo, error)
}

func (b *Backend) SIMInfo(ctx context.Context) (SIMInfo, error) {
	ready, err := b.client.SubscriberReadyStatus(ctx)
	if err != nil {
		return SIMInfo{}, err
	}
	result := simInfoFromSubscriber(ready)
	state, pin, pinValid := resolveSubscriberSIMState(ctx, ready.ReadyState, b.client)
	result.State = state
	if pinValid {
		applyPINRetries(&result, pin)
		result.PINStatus = simPINStatus(pin)
		if pin.Type == mbimproto.PINTypeNone && state == SIMStateLocked {
			result.PINStatus.Lock = contract.SIMLockUnknown
		}
	}
	result.ATR = readSIMATR(ctx, ready.ReadyState, b.client)
	if result.State == SIMStateAbsent {
		return result, nil
	}
	if result.State != SIMStateReady || result.ICCID == "" {
		return result, nil
	}
	metadata := b.simMetadata(ctx, result.ICCID)
	result.OperatorID = metadata.OperatorID
	result.OperatorName = metadata.OperatorName
	result.GID1 = metadata.GID1
	result.SPN = metadata.SPN
	return result, nil
}

func readSIMATR(ctx context.Context, state mbimproto.SubscriberReadyState, reader simATRReader) []byte {
	switch state {
	case mbimproto.SubscriberReadyStateInitialized,
		mbimproto.SubscriberReadyStateNotActivated,
		mbimproto.SubscriberReadyStateDeviceLocked,
		mbimproto.SubscriberReadyStateNoESIMProfile:
	default:
		return nil
	}
	atr, err := reader.QueryUICCATR(ctx)
	if err != nil {
		return nil
	}
	return slices.Clone(atr)
}

func simInfoFromSubscriber(ready mbimproto.SubscriberReadyStatusResponse) SIMInfo {
	result := SIMInfo{
		State:      simState(ready.ReadyState),
		Slot:       uint8(ready.SlotID + 1),
		ICCID:      ready.SIMICCID,
		IMSI:       ready.SubscriberID,
		OwnNumbers: append([]string(nil), ready.TelephoneNumbers...),
	}
	if result.Slot == 0 {
		result.Slot = 1
	}
	return result
}

func (b *Backend) querySIMState(ctx context.Context) (SIMState, error) {
	ready, err := b.client.SubscriberReadyStatus(ctx)
	if err != nil {
		return SIMStateUnknown, err
	}
	state, _, _ := resolveSubscriberSIMState(ctx, ready.ReadyState, b.client)
	return state, nil
}

func resolveSubscriberSIMState(
	ctx context.Context,
	readyState mbimproto.SubscriberReadyState,
	reader simPINReader,
) (SIMState, mbimproto.PINInfo, bool) {
	state := simState(readyState)
	if readyState != mbimproto.SubscriberReadyStateDeviceLocked &&
		readyState != mbimproto.SubscriberReadyStateInitialized {
		return state, mbimproto.PINInfo{}, false
	}

	pin, err := reader.PIN(ctx)
	if errors.Is(err, mbimproto.StatusPINRequired) {
		// Some devices return PIN_REQUIRED instead of a successful PIN1 response.
		return SIMStateLocked, pin, true
	}
	if err != nil {
		return state, pin, false
	}
	if pin.State != mbimproto.PINStateLocked {
		return state, pin, true
	}
	if pin.Type == mbimproto.PINTypePIN1 || pin.Type == mbimproto.PINTypePUK1 {
		return SIMStateLocked, pin, true
	}
	// The public contract cannot describe PIN2 or personalization locks. Do not
	// misreport those as a SIM PIN lock.
	return state, pin, true
}

func (b *Backend) SIMSlots(ctx context.Context) ([]SIMSlot, error) {
	capabilities, err := b.client.SystemCapabilities(ctx)
	if err != nil {
		return nil, err
	}
	mappings, err := b.client.DeviceSlotMappings(ctx)
	if err != nil {
		return nil, err
	}
	active := uint32(math.MaxUint32)
	if len(mappings) > 0 {
		active = mappings[0].Slot
	}
	slots := make([]SIMSlot, capabilities.Slots)
	for i := range capabilities.Slots {
		status, err := b.client.SlotInfoStatus(ctx, i)
		if err != nil {
			return nil, fmt.Errorf("reading SIM slot %d: %w", i+1, err)
		}
		slots[i] = SIMSlot{Index: uint8(i + 1), Active: i == active, State: slotSIMState(status.State)}
	}
	if sim, simErr := b.SIMInfo(ctx); simErr == nil {
		populateActiveSIMSlot(slots, sim)
	} else if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return slots, nil
}

func populateActiveSIMSlot(slots []SIMSlot, sim SIMInfo) {
	for i := range slots {
		if !slots[i].Active {
			continue
		}
		slots[i].ICCID = sim.ICCID
		slots[i].EID = sim.EID
		slots[i].ATR = slices.Clone(sim.ATR)
		return
	}
}

func (b *Backend) SetPrimarySIMSlot(ctx context.Context, slot uint8) error {
	if _, err := b.client.SetDeviceSlotMappings(ctx, []mbimproto.SlotMapping{{Slot: uint32(slot - 1)}}); err != nil {
		return err
	}
	return nil
}

func simState(state mbimproto.SubscriberReadyState) SIMState {
	switch state {
	case mbimproto.SubscriberReadyStateInitialized:
		return SIMStateReady
	case mbimproto.SubscriberReadyStateSIMNotInserted, mbimproto.SubscriberReadyStateNoESIMProfile:
		return SIMStateAbsent
	case mbimproto.SubscriberReadyStateDeviceLocked:
		// CID_SUBSCRIBER_READY_STATUS does not identify which lock is active.
		// CID_PIN is the source of truth for SIM PIN and PUK locks.
		return SIMStateUnknown
	case mbimproto.SubscriberReadyStateBadSIM, mbimproto.SubscriberReadyStateFailure:
		return SIMStateFailure
	default:
		return SIMStateUnknown
	}
}

func slotSIMState(state mbimproto.UICCSlotState) SIMState {
	switch state {
	case mbimproto.UICCSlotStateOffEmpty, mbimproto.UICCSlotStateEmpty, mbimproto.UICCSlotStateActiveESIMNoProfiles:
		return SIMStateAbsent
	case mbimproto.UICCSlotStateActive, mbimproto.UICCSlotStateActiveESIM:
		return SIMStateReady
	case mbimproto.UICCSlotStateError:
		return SIMStateFailure
	default:
		return SIMStateUnknown
	}
}
