package mbim

import (
	"context"
	"errors"
	"fmt"

	mbimproto "github.com/damonto/wwan-go/mbim"
)

func (b *Backend) InitialEPSBearer(ctx context.Context) (InitialEPSConfig, error) {
	info, err := b.client.LTEAttachInfo(ctx)
	if err != nil {
		return InitialEPSConfig{}, err
	}
	return InitialEPSConfig{
		APN:            info.AccessString,
		IPFamily:       ipFamily(info.IPType),
		Authentication: authentication(info.AuthProtocol),
		Username:       info.UserName,
		Password:       info.Password,
	}, nil
}

func (b *Backend) InitialEPSSettings(ctx context.Context) (InitialEPSConfig, error) {
	configurations, err := b.client.LTEAttachConfigurations(ctx)
	if err != nil {
		return InitialEPSConfig{}, err
	}
	for _, current := range configurations {
		if current.Roaming == mbimproto.LTEAttachRoamingControlHome {
			return initialEPSConfig(current), nil
		}
	}
	return InitialEPSConfig{}, fmt.Errorf("reading initial EPS settings: home configuration: %w", ErrNotSupported)
}

func (b *Backend) SetInitialEPSSettings(ctx context.Context, cfg InitialEPSConfig) (InitialEPSConfig, error) {
	configurations, err := b.client.LTEAttachConfigurations(ctx)
	if err != nil {
		return InitialEPSConfig{}, err
	}
	home := mbimproto.LTEAttachConfiguration{
		IPType:       contextIPType(cfg.IPFamily),
		Roaming:      mbimproto.LTEAttachRoamingControlHome,
		Source:       mbimproto.ContextSourceUser,
		AccessString: cfg.APN,
		UserName:     cfg.Username,
		Password:     cfg.Password,
		AuthProtocol: authProtocol(cfg.Authentication),
	}
	found := false
	for i := range configurations {
		if configurations[i].Roaming == mbimproto.LTEAttachRoamingControlHome {
			configurations[i] = home
			found = true
			break
		}
	}
	if !found {
		configurations = append(configurations, home)
	}
	updated, err := b.client.SetLTEAttachConfigurations(ctx, mbimproto.LTEAttachContextOperationDefault, configurations)
	if err != nil {
		return InitialEPSConfig{}, err
	}
	for _, current := range updated {
		if current.Roaming == mbimproto.LTEAttachRoamingControlHome {
			return initialEPSConfig(current), nil
		}
	}
	return InitialEPSConfig{}, errors.New("setting initial EPS settings: home configuration missing from response")
}

func initialEPSConfig(value mbimproto.LTEAttachConfiguration) InitialEPSConfig {
	return InitialEPSConfig{
		APN:            value.AccessString,
		IPFamily:       ipFamily(value.IPType),
		Authentication: authentication(value.AuthProtocol),
		Username:       value.UserName,
		Password:       value.Password,
	}
}
