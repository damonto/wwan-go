package qmi

import (
	"context"
	"fmt"

	"github.com/damonto/wwan-go/modem/internal/watch"
	"github.com/damonto/wwan-go/qcom"
)

func (b *Backend) Profiles(ctx context.Context) ([]Profile, error) {
	entries, err := b.client.WDSProfiles(ctx, qcom.WDSProfileType3GPP)
	if err != nil {
		return nil, err
	}
	profiles := make([]Profile, 0, len(entries))
	for _, entry := range entries {
		settings, err := b.client.WDSProfileSettings(ctx, entry.ID)
		if err != nil {
			return nil, err
		}
		profiles = append(profiles, profileFromSettings(settings))
	}
	return profiles, nil
}

func (b *Backend) CreateProfile(ctx context.Context, cfg ProfileConfig) (Profile, error) {
	profileCfg := qcom.WDSProfileConfig{Type: qcom.WDSProfileType3GPP, APN: cfg.APN, PDPType: pdpTypeFromIPFamily(cfg.IPFamily), Username: cfg.Username, Password: cfg.Password, Authentication: authenticationMask(cfg.Authentication)}
	disabled := !cfg.Enabled
	profileCfg.APNDisabled = &disabled
	apnType := apnTypeMask(cfg.APNType)
	profileCfg.APNType = &apnType
	id, err := b.client.WDSCreateProfileWithConfig(ctx, profileCfg)
	if err != nil {
		return Profile{}, err
	}
	settings, err := b.client.WDSProfileSettings(ctx, id)
	if err != nil {
		return Profile{}, fmt.Errorf("reading created profile: %w", err)
	}
	return profileFromSettings(settings), nil
}

func (b *Backend) UpdateProfile(ctx context.Context, update ProfileUpdate) (Profile, error) {
	id := qcom.WDSProfileID{Type: qcom.WDSProfileType3GPP, Index: uint8(update.ID)}
	value := qcom.WDSProfileUpdate{APN: update.APN, Username: update.Username, Password: update.Password}
	if update.IPFamily != nil {
		pdp := pdpTypeFromIPFamily(*update.IPFamily)
		value.PDPType = &pdp
	}
	if update.Authentication != nil {
		auth := authenticationMask(*update.Authentication)
		value.Authentication = &auth
	}
	if update.APNType != nil {
		apnType := apnTypeMask(*update.APNType)
		value.APNType = &apnType
	}
	if update.Enabled != nil {
		disabled := !*update.Enabled
		value.APNDisabled = &disabled
	}
	if err := b.client.WDSUpdateProfile(ctx, id, value); err != nil {
		return Profile{}, err
	}
	settings, err := b.client.WDSProfileSettings(ctx, id)
	if err != nil {
		return Profile{}, fmt.Errorf("reading updated profile: %w", err)
	}
	return profileFromSettings(settings), nil
}

func (b *Backend) DeleteProfile(ctx context.Context, id int32) error {
	if id > 255 {
		return fmt.Errorf("deleting profile: profile ID %d exceeds 255", id)
	}
	if err := b.client.WDSDeleteProfile(ctx, uint8(id)); err != nil {
		return err
	}
	return nil
}

func (b *Backend) WatchProfiles(ctx context.Context) (<-chan Result[[]Profile], error) {
	return watch.Poll(ctx, b.Profiles), nil
}

func pdpTypeFromIPFamily(family IPFamily) qcom.WDSPDPType {
	switch family {
	case IPFamilyIPv6:
		return qcom.WDSPDPTypeIPv6
	case IPFamilyIPv4v6:
		return qcom.WDSPDPTypeIPv4v6
	default:
		return qcom.WDSPDPTypeIPv4
	}
}

func ipFamilyFromPDPType(pdp qcom.WDSPDPType) IPFamily {
	switch pdp {
	case qcom.WDSPDPTypeIPv6:
		return IPFamilyIPv6
	case qcom.WDSPDPTypeIPv4v6:
		return IPFamilyIPv4v6
	case qcom.WDSPDPTypeIPv4:
		return IPFamilyIPv4
	default:
		return IPFamilyUnknown
	}
}

func authenticationMask(authentication Authentication) qcom.WDSAuthenticationMask {
	var result qcom.WDSAuthenticationMask
	if authentication&AuthenticationPAP != 0 {
		result |= qcom.WDSAuthenticationPAP
	}
	if authentication&(AuthenticationCHAP|AuthenticationMSCHAPv2) != 0 {
		result |= qcom.WDSAuthenticationCHAP
	}
	return result
}

func authenticationFromMask(mask qcom.WDSAuthenticationMask) Authentication {
	var result Authentication
	if mask&qcom.WDSAuthenticationPAP != 0 {
		result |= AuthenticationPAP
	}
	if mask&qcom.WDSAuthenticationCHAP != 0 {
		result |= AuthenticationCHAP
	}
	return result
}

func profileFromSettings(settings qcom.WDSProfileSettings) Profile {
	return Profile{
		ID:             int32(settings.ID.Index),
		APN:            settings.APN,
		IPFamily:       ipFamilyFromPDPType(settings.PDPType),
		Authentication: authenticationFromMask(settings.Authentication),
		Username:       settings.Username,
		Password:       settings.Password,
		APNType:        apnTypeFromMask(settings.APNType),
		Enabled:        !settings.APNDisabled,
	}
}

func apnTypeMask(value APNType) qcom.WDSAPNTypeMask {
	var result qcom.WDSAPNTypeMask
	if value&APNTypeDefault != 0 {
		result |= qcom.WDSAPNTypeDefault
	}
	if value&APNTypeIMS != 0 {
		result |= qcom.WDSAPNTypeIMS
	}
	if value&APNTypeMMS != 0 {
		result |= qcom.WDSAPNTypeMMS
	}
	if value&APNTypeTethering != 0 {
		result |= qcom.WDSAPNTypeDUN
	}
	if value&APNTypeSUPL != 0 {
		result |= qcom.WDSAPNTypeSUPL
	}
	if value&APNTypeEmergency != 0 {
		result |= qcom.WDSAPNTypeEmergency
	}
	return result
}

func apnTypeFromMask(value qcom.WDSAPNTypeMask) APNType {
	var result APNType
	if value&qcom.WDSAPNTypeDefault != 0 {
		result |= APNTypeDefault
	}
	if value&qcom.WDSAPNTypeIMS != 0 {
		result |= APNTypeIMS
	}
	if value&qcom.WDSAPNTypeMMS != 0 {
		result |= APNTypeMMS
	}
	if value&qcom.WDSAPNTypeDUN != 0 {
		result |= APNTypeTethering
	}
	if value&qcom.WDSAPNTypeSUPL != 0 {
		result |= APNTypeSUPL
	}
	if value&qcom.WDSAPNTypeEmergency != 0 {
		result |= APNTypeEmergency
	}
	return result
}
