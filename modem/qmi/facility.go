package qmi

import (
	"context"
	"fmt"

	"github.com/damonto/wwan-go/qcom"
	"github.com/damonto/wwan-go/qcom/idl/dms"
)

func (b *Backend) FacilityLocks(ctx context.Context) ([]FacilityLock, error) {
	facilities := []Facility{FacilityNetwork, FacilityNetworkSubset, FacilityServiceProvider, FacilityCorporate}
	result := make([]FacilityLock, 0, len(facilities))
	for _, facility := range facilities {
		status, err := qcom.Call(ctx, b.client, &dms.UIMGetCkStatusRequest{Facility: uimFacility(facility)})
		if err != nil {
			if isUnsupported(err) {
				return nil, fmt.Errorf("reading facility %d: %w: %w", facility, ErrNotSupported, err)
			}
			return nil, fmt.Errorf("reading facility %d: %w", facility, err)
		}
		result = append(result, FacilityLock{
			Facility:       facility,
			Enabled:        status.FacilityInfo.FacilityState != dms.FacilityDeactivated,
			Blocked:        status.FacilityInfo.FacilityState == dms.FacilityBlocked,
			VerifyRetries:  uint32(status.FacilityInfo.VerifyRetiesLeft),
			UnblockRetries: uint32(status.FacilityInfo.UnblockRetriesLeft),
		})
	}
	return result, nil
}

func (b *Backend) SetFacilityLock(ctx context.Context, facility Facility, enabled bool, key string) error {
	state := dms.FacilityDeactivated
	if enabled {
		state = dms.FacilityActivated
	}
	_, err := qcom.Call(ctx, b.client, &dms.UIMSetCkProtectionRequest{
		FacilitySetCkInfo: dms.FacilitySetCkInfoType{
			Facility:      uimFacility(facility),
			FacilityState: state,
			FacilityCk:    key,
		},
	})
	if err != nil {
		return err
	}
	return nil
}

func (b *Backend) UnblockFacilityLock(ctx context.Context, facility Facility, key string) error {
	_, err := qcom.Call(ctx, b.client, &dms.UIMUnblockCkRequest{
		FacilityUnblockInfo: dms.FacilityUnblockInfoType{
			Facility:          uimFacility(facility),
			FacilityUnblockCk: key,
		},
	})
	if err != nil {
		return err
	}
	return nil
}

func uimFacility(facility Facility) dms.GSMPersoFacility {
	switch facility {
	case FacilityNetworkSubset:
		return dms.PersoFacilityNetworkSubset
	case FacilityServiceProvider:
		return dms.PersoFacilityServiceProvider
	case FacilityCorporate:
		return dms.PersoFacilityCorporate
	default:
		return dms.PersoFacilityNetwork
	}
}
