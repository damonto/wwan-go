package qmi

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/damonto/wwan-go/qcom"
	"github.com/damonto/wwan-go/qcom/idl/wds"
)

func (b *Backend) InitialEPSBearer(ctx context.Context) (InitialEPSConfig, error) {
	parameters, err := qcom.Call(ctx, b.client, &wds.GetLTEAttachParamsRequest{})
	if errors.Is(err, qcom.QMIErrorInformationUnavailable) {
		return InitialEPSConfig{}, nil
	}
	if err != nil {
		return InitialEPSConfig{}, err
	}
	for _, addr := range []*wds.RuntimeIPv6AddrType{parameters.IPv6Addr, parameters.IPv6GatewayAddr} {
		if addr != nil && addr.IPv6PrefixLength > 128 {
			return InitialEPSConfig{}, fmt.Errorf("reading LTE attach: invalid IPv6 prefix length %d", addr.IPv6PrefixLength)
		}
	}
	result := InitialEPSConfig{APN: valueOrZero(parameters.APNString)}
	if parameters.IPType != nil {
		result.IPFamily = ipFamilyFromAttachSupport(*parameters.IPType)
	}
	if list, listErr := b.attachProfiles(ctx); listErr == nil && len(list) > 0 {
		result.ProfileID = int32(list[0])
	}
	return result, nil
}

func (b *Backend) attachProfiles(ctx context.Context) ([]uint16, error) {
	r, err := qcom.Call(ctx, b.client, &wds.GetLTEAttachPDNListRequest{})
	if err != nil {
		return nil, err
	}
	return valueOrZero(r.AttachPDNList), nil
}

func (b *Backend) InitialEPSSettings(ctx context.Context) (InitialEPSConfig, error) {
	list, err := b.attachProfiles(ctx)
	if err != nil {
		return InitialEPSConfig{}, err
	}
	if len(list) == 0 {
		return b.InitialEPSBearer(ctx)
	}
	if list[0] > math.MaxUint8 {
		return InitialEPSConfig{}, fmt.Errorf("reading initial EPS settings: profile ID %d exceeds 255", list[0])
	}
	id := wds.ProfileIdentifierType{ProfileType: wds.ProfileType3GPP, ProfileIndex: uint8(list[0])}
	settings, err := qcom.Call(ctx, b.client, &wds.GetProfileSettingsRequest{Profile: id})
	if err != nil {
		return InitialEPSConfig{}, fmt.Errorf("reading initial EPS profile %d: %w", list[0], err)
	}
	return initialEPSFromProfile(profileFromSettings(id, settings)), nil
}

func (b *Backend) SetInitialEPSSettings(ctx context.Context, cfg InitialEPSConfig) (InitialEPSConfig, error) {
	list, err := b.attachProfiles(ctx)
	if err != nil {
		return InitialEPSConfig{}, fmt.Errorf("reading initial EPS profile list: %w", err)
	}
	profileID := cfg.ProfileID
	profileKnown := profileID != 0
	created := false
	if !profileKnown && len(list) > 0 {
		profileID = int32(list[0])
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
	for _, current := range list {
		if current != uint16(profileID) {
			profiles = append(profiles, current)
		}
	}
	action := wds.AttachPDNListActionNone
	if err := b.client.WDSSetLTEAttachPDNList(ctx, profiles, &action); err != nil {
		setErr := fmt.Errorf("setting initial EPS profile list: %w", err)
		if created {
			setErr = errors.Join(setErr, b.DeleteProfile(ctx, profileID))
		}
		return InitialEPSConfig{}, setErr
	}
	return b.InitialEPSSettings(ctx)
}

func ipFamilyFromAttachSupport(value wds.IPSupportType) IPFamily {
	switch value {
	case wds.IPSupportTypeIPv4:
		return IPFamilyIPv4
	case wds.IPSupportTypeIPv6:
		return IPFamilyIPv6
	case wds.IPSupportTypeIpv4v6:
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
