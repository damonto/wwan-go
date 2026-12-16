package mbim

import (
	"context"
	"errors"
	"fmt"
	"math"

	mbimproto "github.com/damonto/wwan-go/mbim"
	"github.com/damonto/wwan-go/modem/internal/watch"
)

func (b *Backend) Profiles(ctx context.Context) ([]Profile, error) {
	contexts, err := b.client.ProvisionedContextsV2(ctx)
	if err == nil {
		result := make([]Profile, len(contexts))
		for i, value := range contexts {
			result[i] = profileFromV2(value)
		}
		return result, nil
	}
	legacy, legacyErr := b.client.ProvisionedContexts(ctx)
	if legacyErr != nil {
		return nil, fmt.Errorf("reading profiles: %w", errors.Join(err, legacyErr))
	}
	result := make([]Profile, len(legacy))
	for i, value := range legacy {
		result[i] = profileFromV1(value)
	}
	return result, nil
}

func (b *Backend) CreateProfile(ctx context.Context, cfg ProfileConfig) (Profile, error) {
	value := profileV2Config(math.MaxUint32, cfg)
	contexts, v2Err := b.client.SetProvisionedContextV2(ctx, mbimproto.ContextOperationDefault, value)
	if v2Err == nil {
		for _, current := range contexts {
			if current.AccessString == cfg.APN && current.UserName == cfg.Username {
				return profileFromV2(current), nil
			}
		}
		return Profile{}, errors.New("creating profile: modem did not return the created V2 profile")
	}

	legacy := mbimproto.ProvisionedContext{ContextID: math.MaxUint32, ContextType: contextType(cfg.APNType), AccessString: cfg.APN, UserName: cfg.Username, Password: cfg.Password, AuthProtocol: authProtocol(cfg.Authentication)}
	contextsV1, err := b.client.SetProvisionedContext(ctx, legacy, "")
	if err != nil {
		return Profile{}, fmt.Errorf("creating profile: %w", errors.Join(v2Err, err))
	}
	for _, current := range contextsV1 {
		if current.AccessString == cfg.APN && current.UserName == cfg.Username {
			return profileFromV1(current), nil
		}
	}
	return Profile{}, errors.New("creating profile: modem did not return the created profile")
}

func (b *Backend) UpdateProfile(ctx context.Context, update ProfileUpdate) (Profile, error) {
	contextsV2, v2Err := b.client.ProvisionedContextsV2(ctx)
	if v2Err == nil {
		for _, current := range contextsV2 {
			if current.ContextID != uint32(update.ID) {
				continue
			}
			applyProfileV2Update(&current, update)
			updated, err := b.client.SetProvisionedContextV2(ctx, mbimproto.ContextOperationDefault, current)
			if err != nil {
				return Profile{}, err
			}
			for _, result := range updated {
				if result.ContextID == uint32(update.ID) {
					return profileFromV2(result), nil
				}
			}
			return Profile{}, fmt.Errorf("updating V2 profile: profile %d missing from response", update.ID)
		}
		return Profile{}, fmt.Errorf("updating V2 profile: profile %d not found", update.ID)
	}

	contexts, err := b.client.ProvisionedContexts(ctx)
	if err != nil {
		return Profile{}, fmt.Errorf("reading profiles: %w", errors.Join(v2Err, err))
	}
	if update.IPFamily != nil || update.Enabled != nil {
		return Profile{}, fmt.Errorf("updating legacy profile IP family or state: %w", ErrNotSupported)
	}
	var value *mbimproto.ProvisionedContext
	for i := range contexts {
		if contexts[i].ContextID == uint32(update.ID) {
			value = &contexts[i]
			break
		}
	}
	if value == nil {
		return Profile{}, fmt.Errorf("updating profile: profile %d not found", update.ID)
	}
	if update.APN != nil {
		value.AccessString = *update.APN
	}
	if update.Username != nil {
		value.UserName = *update.Username
	}
	if update.Password != nil {
		value.Password = *update.Password
	}
	if update.Authentication != nil {
		value.AuthProtocol = authProtocol(*update.Authentication)
	}
	if update.APNType != nil {
		value.ContextType = contextType(*update.APNType)
	}
	updated, err := b.client.SetProvisionedContext(ctx, *value, "")
	if err != nil {
		return Profile{}, err
	}
	for _, current := range updated {
		if current.ContextID == uint32(update.ID) {
			return profileFromV1(current), nil
		}
	}
	return Profile{}, fmt.Errorf("updating profile: profile %d missing from response", update.ID)
}

func profileV2Config(id uint32, cfg ProfileConfig) mbimproto.ProvisionedContextV2 {
	return mbimproto.ProvisionedContextV2{
		ContextID:    id,
		ContextType:  contextType(cfg.APNType),
		IPType:       contextIPType(cfg.IPFamily),
		State:        contextState(cfg.Enabled),
		Roaming:      mbimproto.ContextRoamingControlAllowAll,
		MediaType:    mbimproto.ContextMediaTypeCellularOnly,
		Source:       mbimproto.ContextSourceUser,
		AccessString: cfg.APN,
		UserName:     cfg.Username,
		Password:     cfg.Password,
		AuthProtocol: authProtocol(cfg.Authentication),
	}
}

func applyProfileV2Update(value *mbimproto.ProvisionedContextV2, update ProfileUpdate) {
	if update.APN != nil {
		value.AccessString = *update.APN
	}
	if update.Username != nil {
		value.UserName = *update.Username
	}
	if update.Password != nil {
		value.Password = *update.Password
	}
	if update.IPFamily != nil {
		value.IPType = contextIPType(*update.IPFamily)
	}
	if update.Authentication != nil {
		value.AuthProtocol = authProtocol(*update.Authentication)
	}
	if update.Enabled != nil {
		value.State = contextState(*update.Enabled)
	}
	if update.APNType != nil {
		value.ContextType = contextType(*update.APNType)
	}
}

func contextState(enabled bool) mbimproto.ContextState {
	if enabled {
		return mbimproto.ContextStateEnabled
	}
	return mbimproto.ContextStateDisabled
}

func (b *Backend) DeleteProfile(ctx context.Context, id int32) error {
	value := mbimproto.ProvisionedContextV2{ContextID: uint32(id), ContextType: mbimproto.ContextTypeInternet, IPType: mbimproto.ContextIPTypeDefault, State: mbimproto.ContextStateDisabled, Roaming: mbimproto.ContextRoamingControlAllowAll, MediaType: mbimproto.ContextMediaTypeCellularOnly, Source: mbimproto.ContextSourceUser}
	if _, err := b.client.SetProvisionedContextV2(ctx, mbimproto.ContextOperationDelete, value); err == nil {
		return nil
	} else {
		legacy := mbimproto.ProvisionedContext{ContextID: uint32(id), ContextType: mbimproto.ContextTypeNone}
		if _, legacyErr := b.client.SetProvisionedContext(ctx, legacy, ""); legacyErr != nil {
			return fmt.Errorf("deleting profile: %w", errors.Join(err, legacyErr))
		}
	}
	return nil
}

func (b *Backend) WatchProfiles(ctx context.Context) (<-chan Result[[]Profile], error) {
	return watch.Poll(ctx, b.Profiles), nil
}

func authProtocol(authentication Authentication) mbimproto.AuthProtocol {
	switch {
	case authentication&AuthenticationMSCHAPv2 != 0:
		return mbimproto.AuthProtocolMSCHAPV2
	case authentication&AuthenticationCHAP != 0:
		return mbimproto.AuthProtocolCHAP
	case authentication&AuthenticationPAP != 0:
		return mbimproto.AuthProtocolPAP
	default:
		return mbimproto.AuthProtocolNone
	}
}

func authentication(protocol mbimproto.AuthProtocol) Authentication {
	switch protocol {
	case mbimproto.AuthProtocolPAP:
		return AuthenticationPAP
	case mbimproto.AuthProtocolCHAP:
		return AuthenticationCHAP
	case mbimproto.AuthProtocolMSCHAPV2:
		return AuthenticationMSCHAPv2
	default:
		return AuthenticationNone
	}
}

func ipFamily(typ mbimproto.ContextIPType) IPFamily {
	switch typ {
	case mbimproto.ContextIPTypeIPv4:
		return IPFamilyIPv4
	case mbimproto.ContextIPTypeIPv6:
		return IPFamilyIPv6
	case mbimproto.ContextIPTypeIPv4v6, mbimproto.ContextIPTypeIPv4AndIPv6:
		return IPFamilyIPv4v6
	default:
		return IPFamilyUnknown
	}
}

func profileFromV1(value mbimproto.ProvisionedContext) Profile {
	return Profile{ID: int32(value.ContextID), APN: value.AccessString, Authentication: authentication(value.AuthProtocol), Username: value.UserName, Password: value.Password, APNType: apnType(value.ContextType), Enabled: true}
}

func profileFromV2(value mbimproto.ProvisionedContextV2) Profile {
	return Profile{ID: int32(value.ContextID), APN: value.AccessString, IPFamily: ipFamily(value.IPType), Authentication: authentication(value.AuthProtocol), Username: value.UserName, Password: value.Password, APNType: apnType(value.ContextType), Enabled: value.State == mbimproto.ContextStateEnabled}
}

func contextType(value APNType) mbimproto.ContextType {
	switch {
	case value&APNTypeDefault != 0:
		return mbimproto.ContextTypeInternet
	case value&APNTypeIMS != 0:
		return mbimproto.ContextTypeIMS
	case value&APNTypeMMS != 0:
		return mbimproto.ContextTypeMMS
	case value&APNTypeTethering != 0:
		return mbimproto.ContextTypeTethering
	case value&APNTypeSUPL != 0:
		return mbimproto.ContextTypeSUPL
	case value&APNTypeEmergency != 0:
		return mbimproto.ContextTypeEmergencyCalling
	default:
		return mbimproto.ContextTypeInternet
	}
}

func apnType(value mbimproto.ContextType) APNType {
	switch value {
	case mbimproto.ContextTypeInternet:
		return APNTypeDefault
	case mbimproto.ContextTypeIMS:
		return APNTypeIMS
	case mbimproto.ContextTypeMMS:
		return APNTypeMMS
	case mbimproto.ContextTypeTethering:
		return APNTypeTethering
	case mbimproto.ContextTypeSUPL:
		return APNTypeSUPL
	case mbimproto.ContextTypeEmergencyCalling:
		return APNTypeEmergency
	default:
		return 0
	}
}
