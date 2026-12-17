package qcom

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/damonto/wwan-go/qcom/idl/uim"
)

const (
	slotReadyTimeout  = 5 * time.Second
	slotPollInterval  = 500 * time.Millisecond
	slotStatusTimeout = 1 * time.Second
)

func (c *Client) ActivateSlot(ctx context.Context) error {
	status, err := c.SlotStatus(ctx)
	if err != nil {
		if errors.Is(err, QMIErrorNotSupported) {
			c.logicalSlot.Store(1)
			return nil
		}
		return fmt.Errorf("activating slot %d: %w", c.slot, err)
	}
	logicalSlot, active, err := status.activeLogicalSlot(c.slot)
	if err != nil {
		return fmt.Errorf("activating slot %d: %w", c.slot, err)
	}
	if active {
		c.logicalSlot.Store(uint32(logicalSlot))
		return nil
	}
	logicalSlot, err = status.firstActiveLogicalSlot()
	if err != nil {
		return fmt.Errorf("activating slot %d: %w", c.slot, err)
	}
	req := uim.SwitchSlotRequest{LogicalSlot: uim.Slot(logicalSlot), PhysicalSlot: uim.PhysicalSlot(c.slot)}
	if _, err := Call(ctx, c, &req); err != nil && !errors.Is(err, QMIErrorNoEffect) {
		return fmt.Errorf("activating slot %d: %w", c.slot, err)
	}

	activationCtx, cancel := context.WithTimeout(ctx, slotReadyTimeout)
	defer cancel()
	if err := c.waitForSlotMapping(activationCtx, logicalSlot); err != nil {
		return fmt.Errorf("activating slot %d: %w", c.slot, err)
	}
	if err := c.waitForCardReady(activationCtx, logicalSlot); err != nil {
		return fmt.Errorf("activating slot %d: %w", c.slot, err)
	}
	c.logicalSlot.Store(uint32(logicalSlot))
	return nil
}

func (s SlotStatus) activeLogicalSlot(physicalSlot uint8) (uint8, bool, error) {
	index := int(physicalSlot) - 1
	if index < 0 || index >= len(s.Slots) {
		return 0, false, fmt.Errorf("physical slot %d is missing from slot status", physicalSlot)
	}
	physicalSlotStatus := s.Slots[index]
	if physicalSlotStatus.PhysicalSlotStatus != uim.PhysicalSlotStateActive {
		return 0, false, nil
	}
	logicalSlot := physicalSlotStatus.LogicalSlot
	if logicalSlot == 0 {
		return 0, false, fmt.Errorf("active physical slot %d has no logical-slot mapping", physicalSlot)
	}
	return logicalSlot, true, nil
}

func (s SlotStatus) firstActiveLogicalSlot() (uint8, error) {
	for physicalSlot, status := range s.Slots {
		if status.PhysicalSlotStatus != uim.PhysicalSlotStateActive {
			continue
		}
		if status.LogicalSlot == 0 {
			return 0, fmt.Errorf("active physical slot %d has no logical-slot mapping", physicalSlot+1)
		}
		return status.LogicalSlot, nil
	}
	return 0, errors.New("no active logical slot")
}

func (c *Client) SlotStatus(ctx context.Context) (SlotStatus, error) {
	r, err := call(ctx, c, &uim.GetSlotsStatusRequest{}, false, slotStatusTimeout)
	if err != nil {
		return SlotStatus{}, err
	}
	return slotStatus(r)
}

func (c *Client) waitForSlotMapping(ctx context.Context, logicalSlot uint8) error {
	return pollSlotActivation(ctx, "waiting for slot mapping", func(ctx context.Context) (bool, error) {
		status, err := c.SlotStatus(ctx)
		if err != nil {
			return false, err
		}
		mappedSlot, active, err := status.activeLogicalSlot(c.slot)
		if err != nil || !active {
			return false, err
		}
		if mappedSlot != logicalSlot {
			return false, fmt.Errorf("physical slot %d maps to logical slot %d, want %d", c.slot, mappedSlot, logicalSlot)
		}
		return true, nil
	})
}

func (c *Client) waitForCardReady(ctx context.Context, logicalSlot uint8) error {
	return pollSlotActivation(ctx, "waiting for card readiness", func(ctx context.Context) (bool, error) {
		status, err := c.cardStatus(ctx, logicalSlot > 2)
		return err == nil && status.logicalSlotReady(logicalSlot), err
	})
}

func pollSlotActivation(ctx context.Context, action string, check func(context.Context) (bool, error)) error {
	var lastErr error
	for {
		ready, err := check(ctx)
		if err == nil && ready {
			return nil
		}
		lastErr = err
		if ctx.Err() != nil {
			if lastErr != nil && !errors.Is(lastErr, ctx.Err()) {
				return fmt.Errorf("%s: %w", action, errors.Join(ctx.Err(), lastErr))
			}
			return fmt.Errorf("%s: %w", action, ctx.Err())
		}

		timer := time.NewTimer(slotPollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			if lastErr != nil {
				return fmt.Errorf("%s: %w", action, errors.Join(ctx.Err(), lastErr))
			}
			return fmt.Errorf("%s: %w", action, ctx.Err())
		case <-timer.C:
		}
	}
}

// CardStatus requests extended status when the active logical slot exceeds
// the two slots supported by the legacy response.
func (c *Client) CardStatus(ctx context.Context) (CardStatus, error) {
	return c.cardStatus(ctx, c.LogicalSlot() > 2)
}

// ExtendedCardStatus requests up to five slots and twenty applications per
// card. Older firmware may return legacy status instead.
func (c *Client) ExtendedCardStatus(ctx context.Context) (CardStatus, error) {
	return c.cardStatus(ctx, true)
}

func (c *Client) cardStatus(ctx context.Context, extended bool) (CardStatus, error) {
	var req uim.GetCardStatusRequest
	if extended {
		req.ExtendedCardStatus = new(uint8(1))
	}
	r, err := CallOnce(ctx, c, &req)
	if err != nil {
		return CardStatus{}, err
	}
	return cardStatus(r)
}

// Slot returns the physical slot configured when opening the client.
func (c *Client) Slot() uint8 {
	return c.slot
}

// LogicalSlot returns the UIM slot selected by ActivateSlot, defaulting to slot 1.
func (c *Client) LogicalSlot() uim.Slot {
	if slot := uim.Slot(c.logicalSlot.Load()); slot != 0 {
		return slot
	}
	return 1
}

// PhysicalSlotMapping returns one-based physical slots in logical slot order.
// Nil means the modem omitted the mapping.
func (c *Client) PhysicalSlotMapping(ctx context.Context) ([]uim.PhysicalSlot, error) {
	res, err := CallOnce(ctx, c, &uim.GetPhysicalSlotMappingRequest{})
	if err != nil {
		return nil, err
	}
	slots := optionalItems(res.LogicalSlot)
	if err := validatePhysicalSlots(slots); err != nil {
		return nil, err
	}
	return slots, nil
}

func validatePhysicalSlots(slots []uim.PhysicalSlot) error {
	for _, slot := range slots {
		if slot < 1 || slot > 5 {
			return fmt.Errorf("invalid physical slot %d", slot)
		}
	}
	return nil
}

// SwitchSlotExtended explicitly remaps physical slots in logical slot order.
// This does not wait for the new mapping to become active.
func (c *Client) SwitchSlotExtended(ctx context.Context, physical []uim.PhysicalSlot) error {
	if len(physical) < 1 || len(physical) > 5 {
		return fmt.Errorf("invalid UIM slot count %d", len(physical))
	}
	if err := validatePhysicalSlots(physical); err != nil {
		return err
	}
	req := uim.SwitchSlotExtRequest{LogicalSlot: physical}
	_, err := CallOnce(ctx, c, &req)
	return err
}

// MapProvisioningSessionsToSlots changes selected provisioning sessions.
// Index zero denotes the primary session. Zero slot entries are omitted.
func (c *Client) MapProvisioningSessionsToSlots(ctx context.Context, slots [5]uint8) error {
	if slots == [5]uint8{} {
		return errors.New("no provisioning slot selected")
	}
	var req uim.MapProvisioningSessionsToSlotsRequest
	dst := [5]**uim.Slot{&req.PrimarySlot, &req.SecondarySlot, &req.TertiarySlot, &req.QuaternarySlot, &req.QuinarySlot}
	for i, slot := range slots {
		if slot > 5 {
			return fmt.Errorf("invalid provisioning slot %d", slot)
		}
		if slot != 0 {
			*dst[i] = new(uim.Slot(slot))
		}
	}
	_, err := CallOnce(ctx, c, &req)
	return err
}

func (c *Client) PowerOffSIM(ctx context.Context, slot uint8) error {
	if slot == 0 {
		return errors.New("powering off QMI UIM SIM: slot is zero")
	}
	_, err := Call(ctx, c, &uim.PowerDownRequest{Slot: uim.Slot(slot)})
	return err
}

func (c *Client) PowerOnSIM(ctx context.Context, req uim.PowerUpRequest) error {
	if req.Slot == 0 {
		return errors.New("powering on QMI UIM SIM: slot is zero")
	}
	_, err := Call(ctx, c, &req)
	return err
}
