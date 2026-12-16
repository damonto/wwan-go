package qmi

import (
	"context"
	"fmt"

	"github.com/damonto/wwan-go/qcom"
)

func (b *Backend) FacilityLocks(ctx context.Context) ([]FacilityLock, error) {
	facilities := []Facility{FacilityNetwork, FacilityNetworkSubset, FacilityServiceProvider, FacilityCorporate}
	result := make([]FacilityLock, 0, len(facilities))
	for _, facility := range facilities {
		status, err := b.client.DMSGetCKStatus(ctx, uimFacility(facility))
		if err != nil {
			if isUnsupported(err) {
				return nil, fmt.Errorf("reading facility %d: %w: %w", facility, ErrNotSupported, err)
			}
			return nil, fmt.Errorf("reading facility %d: %w", facility, err)
		}
		result = append(result, FacilityLock{
			Facility:       facility,
			Enabled:        status.FacilityState != qcom.DMSFacilityDeactivated,
			Blocked:        status.FacilityState == qcom.DMSFacilityBlocked,
			VerifyRetries:  uint32(status.VerifyRetries),
			UnblockRetries: uint32(status.UnblockRetries),
		})
	}
	return result, nil
}

func (b *Backend) SetFacilityLock(ctx context.Context, facility Facility, enabled bool, key string) error {
	state := qcom.DMSFacilityDeactivated
	if enabled {
		state = qcom.DMSFacilityActivated
	}
	_, err := b.client.DMSSetCKProtection(ctx, qcom.DMSCKProtectionRequest{
		Facility: uimFacility(facility),
		State:    state,
		Key:      key,
	})
	if err != nil {
		return err
	}
	return nil
}

func (b *Backend) UnblockFacilityLock(ctx context.Context, facility Facility, key string) error {
	_, err := b.client.DMSUnblockCK(ctx, qcom.DMSCKUnblockRequest{Facility: uimFacility(facility), Key: key})
	if err != nil {
		return err
	}
	return nil
}

func uimFacility(facility Facility) qcom.DMSUIMFacility {
	switch facility {
	case FacilityNetworkSubset:
		return qcom.DMSUIMFacilityNetworkSubset
	case FacilityServiceProvider:
		return qcom.DMSUIMFacilityServiceProvider
	case FacilityCorporate:
		return qcom.DMSUIMFacilityCorporate
	default:
		return qcom.DMSUIMFacilityNetwork
	}
}
