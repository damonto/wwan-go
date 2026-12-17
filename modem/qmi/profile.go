package qmi

import (
	"context"
	"fmt"

	"github.com/damonto/wwan-go/modem/internal/watch"
	"github.com/damonto/wwan-go/qcom"
	"github.com/damonto/wwan-go/qcom/idl/wds"
)

func (b *Backend) Profiles(ctx context.Context) ([]Profile, error) {
	entries, err := qcom.Call(ctx, b.client, &wds.GetProfileListRequest{ProfileType: new(wds.ProfileType3GPP)})
	if err != nil {
		return nil, err
	}
	profiles := make([]Profile, 0, len(entries.ProfileList))
	for _, entry := range entries.ProfileList {
		id := wds.ProfileIdentifierType{ProfileType: entry.ProfileType, ProfileIndex: entry.ProfileIndex}
		settings, err := qcom.Call(ctx, b.client, &wds.GetProfileSettingsRequest{Profile: id})
		if err != nil {
			return nil, err
		}
		profiles = append(profiles, profileFromSettings(id, settings))
	}
	return profiles, nil
}

func (b *Backend) CreateProfile(ctx context.Context, cfg ProfileConfig) (Profile, error) {
	profileCfg := wds.CreateProfileRequest{
		ProfileType: wds.ProfileType3GPP, APNName: &cfg.APN, PDPType: new(pdpTypeFromIPFamily(cfg.IPFamily)),
		APNDisabledFlag: new(disabledFlag(cfg.Enabled)), APNTypeMask: new(apnTypeMask(cfg.APNType)),
	}
	if cfg.Username != "" {
		profileCfg.Username = &cfg.Username
	}
	if cfg.Password != "" {
		profileCfg.Password = &cfg.Password
	}
	if mask := authenticationMask(cfg.Authentication); mask != 0 {
		profileCfg.AuthenticationPreference = &mask
	}
	created, err := qcom.Call(ctx, b.client, &profileCfg)
	if err != nil {
		return Profile{}, err
	}
	id := created.Profile
	settings, err := qcom.Call(ctx, b.client, &wds.GetProfileSettingsRequest{Profile: id})
	if err != nil {
		return Profile{}, fmt.Errorf("reading created profile: %w", err)
	}
	return profileFromSettings(id, settings), nil
}

func (b *Backend) UpdateProfile(ctx context.Context, update ProfileUpdate) (Profile, error) {
	if update.ID < 0 || update.ID > 255 {
		return Profile{}, fmt.Errorf("invalid profile ID %d", update.ID)
	}
	id := wds.ProfileIdentifierType{ProfileType: wds.ProfileType3GPP, ProfileIndex: uint8(update.ID)}
	value := wds.ModifyProfileSettingsRequest{Profile: id, APNName: update.APN, Username: update.Username, Password: update.Password}
	if update.IPFamily != nil {
		pdp := pdpTypeFromIPFamily(*update.IPFamily)
		value.PDPType = &pdp
	}
	if update.Authentication != nil {
		auth := authenticationMask(*update.Authentication)
		value.AuthenticationPreference = &auth
	}
	if update.APNType != nil {
		apnType := apnTypeMask(*update.APNType)
		value.APNTypeMask = &apnType
	}
	if update.Enabled != nil {
		disabled := disabledFlag(*update.Enabled)
		value.APNDisabledFlag = &disabled
	}
	if _, err := qcom.Call(ctx, b.client, &value); err != nil {
		return Profile{}, err
	}
	settings, err := qcom.Call(ctx, b.client, &wds.GetProfileSettingsRequest{Profile: id})
	if err != nil {
		return Profile{}, fmt.Errorf("reading updated profile: %w", err)
	}
	return profileFromSettings(id, settings), nil
}

func (b *Backend) DeleteProfile(ctx context.Context, id int32) error {
	if id < 0 || id > 255 {
		return fmt.Errorf("deleting profile: profile ID %d exceeds 255", id)
	}
	if _, err := qcom.Call(ctx, b.client, &wds.DeleteProfileRequest{
		Profile: wds.ProfileIdentifierType{
			ProfileType:  wds.ProfileType3GPP,
			ProfileIndex: uint8(id),
		},
	}); err != nil {
		return err
	}
	return nil
}

func (b *Backend) WatchProfiles(ctx context.Context) (<-chan Result[[]Profile], error) {
	return watch.Poll(ctx, b.Profiles), nil
}

func pdpTypeFromIPFamily(family IPFamily) wds.PDPType {
	switch family {
	case IPFamilyIPv6:
		return wds.PDPTypePDPIPv6
	case IPFamilyIPv4v6:
		return wds.PDPTypePDPIpv4v6
	default:
		return wds.PDPTypePDPIPv4
	}
}

func ipFamilyFromPDPType(pdp wds.PDPType) IPFamily {
	switch pdp {
	case wds.PDPTypePDPIPv6:
		return IPFamilyIPv6
	case wds.PDPTypePDPIpv4v6:
		return IPFamilyIPv4v6
	case wds.PDPTypePDPIPv4:
		return IPFamilyIPv4
	default:
		return IPFamilyUnknown
	}
}

func authenticationMask(authentication Authentication) uint8 {
	var result uint8
	if authentication&AuthenticationPAP != 0 {
		result |= wds.MaskAuthPrefPAP
	}
	if authentication&(AuthenticationCHAP|AuthenticationMSCHAPv2) != 0 {
		result |= wds.MaskAuthPrefChap
	}
	return result
}

func authenticationFromMask(mask uint8) Authentication {
	var result Authentication
	if mask&wds.MaskAuthPrefPAP != 0 {
		result |= AuthenticationPAP
	}
	if mask&wds.MaskAuthPrefChap != 0 {
		result |= AuthenticationCHAP
	}
	return result
}

func disabledFlag(enabled bool) uint8 {
	if enabled {
		return 0
	}
	return 1
}

func profileFromSettings(id wds.ProfileIdentifierType, settings *wds.GetProfileSettingsResponse) Profile {
	return Profile{
		ID:             int32(id.ProfileIndex),
		APN:            valueOrZero(settings.APNName),
		IPFamily:       ipFamilyFromPDPType(valueOrZero(settings.PDPType)),
		Authentication: authenticationFromMask(valueOrZero(settings.AuthenticationPreference)),
		Username:       valueOrZero(settings.Username),
		Password:       valueOrZero(settings.Password),
		APNType:        apnTypeFromMask(valueOrZero(settings.APNTypeMask)),
		Enabled:        valueOrZero(settings.APNDisabledFlag) == 0,
	}
}

func apnTypeMask(value APNType) uint64 {
	var result uint64
	if value&APNTypeDefault != 0 {
		result |= wds.APNTypeMaskDefault
	}
	if value&APNTypeIMS != 0 {
		result |= wds.APNTypeMaskIMS
	}
	if value&APNTypeMMS != 0 {
		result |= wds.APNTypeMaskMms
	}
	if value&APNTypeTethering != 0 {
		result |= wds.APNTypeMaskDun
	}
	if value&APNTypeSUPL != 0 {
		result |= wds.APNTypeMaskSupl
	}
	if value&APNTypeEmergency != 0 {
		result |= wds.APNTypeMaskEmergency
	}
	return result
}

func apnTypeFromMask(value uint64) APNType {
	var result APNType
	if value&wds.APNTypeMaskDefault != 0 {
		result |= APNTypeDefault
	}
	if value&wds.APNTypeMaskIMS != 0 {
		result |= APNTypeIMS
	}
	if value&wds.APNTypeMaskMms != 0 {
		result |= APNTypeMMS
	}
	if value&wds.APNTypeMaskDun != 0 {
		result |= APNTypeTethering
	}
	if value&wds.APNTypeMaskSupl != 0 {
		result |= APNTypeSUPL
	}
	if value&wds.APNTypeMaskEmergency != 0 {
		result |= APNTypeEmergency
	}
	return result
}
