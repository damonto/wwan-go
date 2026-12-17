package qcom

import (
	"context"
	"errors"
	"fmt"

	"github.com/damonto/wwan-go/qcom/idl/uim"
)

// UIMEUICCResetOptions selects data to erase. The full reset option must
// be used alone and is encoded by omitting the mask (UIM IDL 0x5A).
type UIMEUICCResetOptions uint64

const UIMResetEntireEUICC UIMEUICCResetOptions = 1 << 63

// UIMResetEUICCMemory permanently erases the selected eUICC data.
func (c *Client) UIMResetEUICCMemory(ctx context.Context, options UIMEUICCResetOptions) error {
	req := uim.EUICCMemoryResetRequest{Slot: c.LogicalSlot()}
	if options != UIMResetEntireEUICC {
		if options == 0 || options&^(uim.ResetTestProfiles|uim.ResetOperationalProfiles|uim.ResetToDefaultSMDPAddress) != 0 {
			return errors.New("invalid eUICC memory reset selection")
		}
		req.ResetOption = new(uint64(options))
	}
	if _, err := CallOnce(ctx, c, &req); err != nil {
		return fmt.Errorf("resetting eUICC memory: %w", err)
	}
	return nil
}

func validateDownloadProgress(raw *uim.AddProfileIndication) error {
	if raw.Slot < 1 || raw.Slot > 5 {
		return errors.New("invalid eUICC progress slot")
	}
	if raw.Percentage != nil && *raw.Percentage > 100 {
		return errors.New("invalid eUICC download percentage")
	}
	if policy := raw.ProfilePolicyRules; policy != nil && policy.UserConsentNeeded > 1 {
		return errors.New("invalid eUICC download policy")
	}
	return nil
}

// UIMDownloadError provides the final failed ADD_PROFILE indication.
type UIMDownloadError struct{ Progress uim.AddProfileIndication }

func (e *UIMDownloadError) Error() string {
	if e.Progress.ErrorCause == nil {
		return "eUICC profile download failed"
	}
	return fmt.Sprintf("eUICC profile download error %d", *e.Progress.ErrorCause)
}

// UIMAddProfile starts a modem-managed profile download and waits for the
// installation result. Slot zero selects the active logical slot. The callback
// runs synchronously and may call UIMProfileUserConsent. A callback error or
// context cancellation stops local monitoring. The modem may continue the
// download. Supply a deadline for ctx.
func (c *Client) UIMAddProfile(ctx context.Context, req uim.AddProfileRequest, progress func(uim.AddProfileIndication) error) error {
	// The indication identifies a slot but carries no operation token.
	if !c.uimDownloadMu.TryLock() {
		return errors.New("a UIM profile download is already active")
	}
	defer c.uimDownloadMu.Unlock()
	if req.Slot == 0 {
		req.Slot = c.LogicalSlot()
	}
	if req.Slot < 1 || req.Slot > 5 {
		return fmt.Errorf("invalid UIM logical slot %d", req.Slot)
	}
	if req.UserConsentSupported != nil && *req.UserConsentSupported > 1 {
		return errors.New("invalid eUICC user consent flag")
	}
	if len(req.ActivationCode) == 0 {
		return errors.New("empty eUICC activation code")
	}
	cmd, err := NewRequest(&req)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	_, updates, err := c.exchange(ctx, cmd, &cmd.MessageID, false)
	if err != nil {
		return fmt.Errorf("adding UIM profile: %w", err)
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case ind, ok := <-updates:
			if !ok {
				if err := ctx.Err(); err != nil {
					return err
				}
				return errors.New("UIM profile download stream closed before completion")
			}
			var update uim.AddProfileIndication
			if err := update.UnmarshalTLVs(ind.TLVs); err != nil {
				return err
			}
			if err := validateDownloadProgress(&update); err != nil {
				return err
			}
			if update.Slot != req.Slot {
				continue
			}
			if progress != nil {
				if err := progress(update); err != nil {
					return err
				}
			}
			switch update.ProfileDownloadStatus {
			case uim.ProfileDownloadError:
				return &UIMDownloadError{Progress: update}
			case uim.ProfileInstallationComplete:
				return nil
			}
		}
	}
}

// UIMProfileUserConsent answers a pending request on the indicated logical slot.
func (c *Client) UIMProfileUserConsent(ctx context.Context, slot uim.Slot, accept bool) error {
	if slot < 1 || slot > 5 {
		return fmt.Errorf("invalid UIM logical slot %d", slot)
	}
	req := uim.ProfileUserConsentRequest{Slot: slot, UserOK: boolByte(accept)}
	_, err := CallOnce(ctx, c, &req)
	return err
}

func validateProfileID(id uim.ProfileID) error {
	if id < uim.ProfileID1 || id > uim.ProfileID8 {
		return fmt.Errorf("UIM profile ID %d is outside 1..8", id)
	}
	return nil
}

// UIMEID reads the eUICC identifier as 16 octets in card order.
func (c *Client) UIMEID(ctx context.Context) ([]byte, error) {
	req := uim.GetEIDRequest{Slot: c.LogicalSlot()}
	res, err := CallOnce(ctx, c, &req)
	if err != nil {
		return nil, fmt.Errorf("reading UIM EID: %w", err)
	}
	if res.EIDValue == nil {
		return nil, errors.New("reading UIM EID: EID missing")
	}
	eid := *res.EIDValue
	if len(eid) != 16 {
		return nil, fmt.Errorf("reading UIM EID: length %d, want 16", len(eid))
	}
	return eid, nil
}

// UIMProfiles checks the profile IDs returned for the active logical slot.
func (c *Client) UIMProfiles(ctx context.Context) (*uim.GetSIMProfileResponse, error) {
	r, err := CallOnce(ctx, c, &uim.GetSIMProfileRequest{Slot: c.LogicalSlot()})
	if err != nil {
		return nil, fmt.Errorf("listing UIM profiles: %w", err)
	}
	for _, p := range optionalItems(r.ProfileInfo) {
		if err := validateProfileID(p.ProfileID); err != nil {
			return nil, err
		}
	}
	if p := r.ActiveProfileInfo; p != nil {
		if err := validateProfileID(p.ProfileID); err != nil {
			return nil, err
		}
	}
	return r, nil
}

// UIMSetProfileEnabled enables or disables a profile. This can interrupt
// service and may delete a profile subject to a delete-on-disable rule.
func (c *Client) UIMSetProfileEnabled(ctx context.Context, id uim.ProfileID, enabled bool) error {
	if err := validateProfileID(id); err != nil {
		return err
	}
	req := uim.SetSIMProfileRequest{
		Slot: c.LogicalSlot(), ProfileID: id, EnableProfile: new(boolByte(enabled)),
	}
	if _, err := CallOnce(ctx, c, &req); err != nil {
		return fmt.Errorf("setting UIM profile state: %w", err)
	}
	return nil
}

// UIMDeleteProfile permanently removes the specified profile.
func (c *Client) UIMDeleteProfile(ctx context.Context, id uim.ProfileID) error {
	if err := validateProfileID(id); err != nil {
		return err
	}
	req := uim.DeleteProfileRequest{Slot: c.LogicalSlot(), ProfileID: id}
	if _, err := CallOnce(ctx, c, &req); err != nil {
		return fmt.Errorf("deleting UIM profile: %w", err)
	}
	return nil
}

// UIMUpdateProfileNickname sets a nickname, or removes it when nickname is nil.
func (c *Client) UIMUpdateProfileNickname(ctx context.Context, id uim.ProfileID, nickname *string) error {
	if err := validateProfileID(id); err != nil {
		return err
	}
	req := uim.UpdateProfileNicknameRequest{Slot: c.LogicalSlot(), ProfileID: id}
	if nickname != nil {
		req.Nickname = new([]byte(*nickname))
	}
	if _, err := CallOnce(ctx, c, &req); err != nil {
		return fmt.Errorf("updating UIM profile nickname: %w", err)
	}
	return nil
}
