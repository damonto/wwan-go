package qmi

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/damonto/wwan-go/qcom"
)

func (b *Backend) InitialEPSBearer(ctx context.Context) (InitialEPSConfig, error) {
	parameters, err := b.client.WDSLTEAttachParameters(ctx)
	if errors.Is(err, qcom.QMIErrorInformationUnavailable) {
		return InitialEPSConfig{}, nil
	}
	if err != nil {
		return InitialEPSConfig{}, err
	}
	result := InitialEPSConfig{}
	if parameters.APNKnown {
		result.APN = parameters.APN
	}
	if parameters.IPSupportKnown {
		result.IPFamily = ipFamilyFromAttachSupport(parameters.IPSupport)
	}
	if list, listErr := b.client.WDSLTEAttachPDNList(ctx); listErr == nil && list.CurrentKnown && len(list.Current) > 0 {
		result.ProfileID = int32(list.Current[0])
	}
	return result, nil
}

func (b *Backend) InitialEPSSettings(ctx context.Context) (InitialEPSConfig, error) {
	list, err := b.client.WDSLTEAttachPDNList(ctx)
	if err != nil {
		return InitialEPSConfig{}, err
	}
	if !list.CurrentKnown || len(list.Current) == 0 {
		return b.InitialEPSBearer(ctx)
	}
	if list.Current[0] > math.MaxUint8 {
		return InitialEPSConfig{}, fmt.Errorf("reading initial EPS settings: profile ID %d exceeds 255", list.Current[0])
	}
	settings, err := b.client.WDSProfileSettings(ctx, qcom.WDSProfileID{Type: qcom.WDSProfileType3GPP, Index: uint8(list.Current[0])})
	if err != nil {
		return InitialEPSConfig{}, fmt.Errorf("reading initial EPS profile %d: %w", list.Current[0], err)
	}
	return initialEPSFromProfile(profileFromSettings(settings)), nil
}

func (b *Backend) SetInitialEPSSettings(ctx context.Context, cfg InitialEPSConfig) (InitialEPSConfig, error) {
	list, err := b.client.WDSLTEAttachPDNList(ctx)
	if err != nil {
		return InitialEPSConfig{}, fmt.Errorf("reading initial EPS profile list: %w", err)
	}
	profileID := cfg.ProfileID
	profileKnown := profileID != 0
	created := false
	if !profileKnown && list.CurrentKnown && len(list.Current) > 0 {
		profileID = int32(list.Current[0])
	}
	if profileID > math.MaxUint8 {
		return InitialEPSConfig{}, fmt.Errorf("setting initial EPS settings: profile ID %d exceeds 255", profileID)
	}

	if profileKnown {
		apn, family, auth := cfg.APN, cfg.IPFamily, cfg.Authentication
		username, password, enabled := cfg.Username, cfg.Password, true
		_, err = b.UpdateProfile(ctx, ProfileUpdate{
			ID:             profileID,
			APN:            &apn,
			IPFamily:       &family,
			Authentication: &auth,
			Username:       &username,
			Password:       &password,
			Enabled:        &enabled,
		})
		if err != nil {
			return InitialEPSConfig{}, fmt.Errorf("setting initial EPS profile: %w", err)
		}
	} else {
		profile, createErr := b.CreateProfile(ctx, ProfileConfig{
			APN:            cfg.APN,
			IPFamily:       cfg.IPFamily,
			Authentication: cfg.Authentication,
			Username:       cfg.Username,
			Password:       cfg.Password,
			Enabled:        true,
		})
		if createErr != nil {
			return InitialEPSConfig{}, fmt.Errorf("creating initial EPS profile: %w", createErr)
		}
		profileID = profile.ID
		created = true
		profileKnown = true
	}

	profiles := []uint16{uint16(profileID)}
	if list.CurrentKnown {
		for _, current := range list.Current {
			if current != uint16(profileID) {
				profiles = append(profiles, current)
			}
		}
	}
	action := qcom.WDSAttachPDNListNoAction
	if err := b.client.WDSSetLTEAttachPDNList(ctx, profiles, &action); err != nil {
		setErr := fmt.Errorf("setting initial EPS profile list: %w", err)
		if created {
			setErr = errors.Join(setErr, b.DeleteProfile(ctx, profileID))
		}
		return InitialEPSConfig{}, setErr
	}
	return b.InitialEPSSettings(ctx)
}

func ipFamilyFromAttachSupport(value qcom.WDSIPSupportType) IPFamily {
	switch value {
	case qcom.WDSIPSupportIPv4:
		return IPFamilyIPv4
	case qcom.WDSIPSupportIPv6:
		return IPFamilyIPv6
	case qcom.WDSIPSupportIPv4v6:
		return IPFamilyIPv4v6
	default:
		return IPFamilyUnknown
	}
}

func initialEPSFromProfile(profile Profile) InitialEPSConfig {
	return InitialEPSConfig{
		ProfileID:      profile.ID,
		APN:            profile.APN,
		IPFamily:       profile.IPFamily,
		Authentication: profile.Authentication,
		Username:       profile.Username,
		Password:       profile.Password,
	}
}
