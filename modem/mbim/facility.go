package mbim

import (
	"context"

	mbimproto "github.com/damonto/wwan-go/mbim"
)

func (b *Backend) FacilityLocks(ctx context.Context) ([]FacilityLock, error) {
	list, err := b.client.PINList(ctx)
	if err != nil {
		return nil, err
	}
	active, activeErr := b.client.PIN(ctx)
	result := []FacilityLock{
		facilityLock(FacilityNetwork, list.Network),
		facilityLock(FacilityNetworkSubset, list.NetworkSubset),
		facilityLock(FacilityServiceProvider, list.ServiceProvider),
		facilityLock(FacilityCorporate, list.Corporate),
	}
	if activeErr == nil {
		for i := range result {
			facility, blocked := facilityFromPINType(active.Type)
			if result[i].Facility != facility {
				continue
			}
			result[i].Enabled = result[i].Enabled || active.State == mbimproto.PINStateLocked
			result[i].Blocked = blocked && active.State == mbimproto.PINStateLocked
			if blocked {
				result[i].UnblockRetries = active.RemainingAttempts
			} else {
				result[i].VerifyRetries = active.RemainingAttempts
			}
		}
	}
	return result, nil
}

func (b *Backend) SetFacilityLock(ctx context.Context, facility Facility, enabled bool, key string) error {
	operation := mbimproto.PINOperationDisable
	if enabled {
		operation = mbimproto.PINOperationEnable
	}
	if _, err := b.client.SetPIN(ctx, pinType(facility), operation, key, ""); err != nil {
		return err
	}
	return nil
}

func (b *Backend) UnblockFacilityLock(ctx context.Context, facility Facility, key string) error {
	if _, err := b.client.SetPIN(ctx, pukType(facility), mbimproto.PINOperationEnter, key, ""); err != nil {
		return err
	}
	return nil
}

func facilityLock(facility Facility, desc mbimproto.PINDesc) FacilityLock {
	return FacilityLock{Facility: facility, Enabled: desc.Mode == mbimproto.PINModeEnabled}
}

func pinType(facility Facility) mbimproto.PINType {
	switch facility {
	case FacilityNetworkSubset:
		return mbimproto.PINTypeNetworkSubset
	case FacilityServiceProvider:
		return mbimproto.PINTypeServiceProvider
	case FacilityCorporate:
		return mbimproto.PINTypeCorporate
	default:
		return mbimproto.PINTypeNetwork
	}
}

func pukType(facility Facility) mbimproto.PINType {
	switch facility {
	case FacilityNetworkSubset:
		return mbimproto.PINTypeNetworkSubsetPUK
	case FacilityServiceProvider:
		return mbimproto.PINTypeServiceProviderPUK
	case FacilityCorporate:
		return mbimproto.PINTypeCorporatePUK
	default:
		return mbimproto.PINTypeNetworkPUK
	}
}

func facilityFromPINType(pin mbimproto.PINType) (Facility, bool) {
	switch pin {
	case mbimproto.PINTypeNetwork, mbimproto.PINTypeNetworkPUK:
		return FacilityNetwork, pin == mbimproto.PINTypeNetworkPUK
	case mbimproto.PINTypeNetworkSubset, mbimproto.PINTypeNetworkSubsetPUK:
		return FacilityNetworkSubset, pin == mbimproto.PINTypeNetworkSubsetPUK
	case mbimproto.PINTypeServiceProvider, mbimproto.PINTypeServiceProviderPUK:
		return FacilityServiceProvider, pin == mbimproto.PINTypeServiceProviderPUK
	case mbimproto.PINTypeCorporate, mbimproto.PINTypeCorporatePUK:
		return FacilityCorporate, pin == mbimproto.PINTypeCorporatePUK
	default:
		return 0, false
	}
}
