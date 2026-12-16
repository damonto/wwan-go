package mbim

import (
	"context"

	mbimproto "github.com/damonto/wwan-go/mbim"
)

func (b *Backend) PreferredNetworks(ctx context.Context) ([]PreferredNetwork, error) {
	providers, err := b.client.PreferredProviders(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]PreferredNetwork, len(providers))
	for i, provider := range providers {
		result[i] = PreferredNetwork{OperatorID: provider.ID, Technology: technologyFromCellularClass(provider.CellularClass)}
	}
	return result, nil
}

func (b *Backend) SetPreferredNetworks(ctx context.Context, networks []PreferredNetwork) error {
	providers := make([]mbimproto.Provider, len(networks))
	for i, network := range networks {
		providers[i] = mbimproto.Provider{ID: network.OperatorID, State: mbimproto.ProviderStatePreferred, CellularClass: cellularClass(network.Technology), RSSI: 99, ErrorRate: 99}
	}
	if _, err := b.client.SetPreferredProviders(ctx, providers); err != nil {
		return err
	}
	return nil
}

func (b *Backend) NetworkStatus(ctx context.Context) (NetworkStatus, error) {
	registration, err := b.client.RegistrationState(ctx)
	if err != nil {
		return NetworkStatus{}, err
	}
	packet, err := b.client.PacketService(ctx)
	if err != nil {
		return NetworkStatus{}, err
	}
	result := networkStatus(registration, packet)
	if location, locationErr := b.client.LocationInfoStatus(ctx); locationErr == nil {
		result.LocationAreaCode = location.LocationAreaCode
		result.TrackingAreaCode = location.TrackingAreaCode
		result.CellID = uint64(location.CellID)
	}
	return result, nil
}

func networkStatus(registration mbimproto.RegistrationStateInfo, packet mbimproto.PacketServiceInfo) NetworkStatus {
	result := NetworkStatus{}
	applyRegistration(&result, registration)
	applyPacketService(&result, packet)
	return result
}

func applyRegistration(result *NetworkStatus, registration mbimproto.RegistrationStateInfo) {
	result.Registration = registrationState(registration.RegisterState)
	result.Available = technologyFromDataClass(mbimproto.DataClass(registration.AvailableDataClasses))
	result.OperatorID = registration.ProviderID
	result.OperatorName = registration.ProviderName
	result.RoamingText = registration.RoamingText
}

func applyPacketService(result *NetworkStatus, packet mbimproto.PacketServiceInfo) {
	result.PacketService = PacketServiceState(packet.PacketServiceState)
	result.Technology = technologyFromDataClass(packet.CurrentDataClass)
	result.UplinkBitsPerSecond = packet.UplinkSpeed
	result.DownlinkBitsPerSecond = packet.DownlinkSpeed
}

func (b *Backend) Register(ctx context.Context, cfg RegisterConfig) error {
	action := mbimproto.RegisterActionAutomatic
	if cfg.OperatorID != "" {
		action = mbimproto.RegisterActionManual
	}
	if _, err := b.client.SetRegistrationState(
		ctx,
		cfg.OperatorID,
		action,
		dataClass(b.client.Version().MBIMExVersion, cfg.Technology),
	); err != nil {
		return err
	}
	return nil
}

func (b *Backend) ScanNetworks(ctx context.Context) ([]Operator, error) {
	providers, err := b.client.VisibleProviders(ctx, mbimproto.VisibleProvidersActionFullScan)
	if err != nil {
		return nil, err
	}
	result := make([]Operator, len(providers))
	for i, provider := range providers {
		result[i] = Operator{
			ID:         provider.ID,
			Name:       provider.Name,
			Technology: technologyFromCellularClass(provider.CellularClass),
			Available:  provider.State&mbimproto.ProviderStateVisible != 0,
			Current:    provider.State&mbimproto.ProviderStateRegistered != 0,
			Forbidden:  provider.State&mbimproto.ProviderStateForbidden != 0,
		}
	}
	return result, nil
}

func (b *Backend) SetPacketServiceState(ctx context.Context, state PacketServiceState) error {
	action := mbimproto.PacketServiceActionAttach
	if state == PacketServiceDetached {
		action = mbimproto.PacketServiceActionDetach
	}
	if _, err := b.client.SetPacketService(ctx, action); err != nil {
		return err
	}
	return nil
}

func registrationState(state mbimproto.RegisterState) RegistrationState {
	switch state {
	case mbimproto.RegisterStateDeregistered:
		return RegistrationIdle
	case mbimproto.RegisterStateSearching:
		return RegistrationSearching
	case mbimproto.RegisterStateHome:
		return RegistrationHome
	case mbimproto.RegisterStateRoaming, mbimproto.RegisterStatePartner:
		return RegistrationRoaming
	case mbimproto.RegisterStateDenied:
		return RegistrationDenied
	default:
		return RegistrationUnknown
	}
}

func dataClass(mbimExVersion uint16, technology Technology) mbimproto.DataClass {
	var result mbimproto.DataClass
	if technology&TechnologyGSM != 0 {
		result |= mbimproto.DataClassGPRS | mbimproto.DataClassEDGE
	}
	if technology&TechnologyUMTS != 0 {
		result |= mbimproto.DataClassUMTS | mbimproto.DataClassHSDPA | mbimproto.DataClassHSUPA
	}
	if technology&(TechnologyLTE|TechnologyLTECatM|TechnologyLTENB) != 0 {
		result |= mbimproto.DataClassLTE
	}
	if technology&modeNR5G != 0 {
		if mbimExVersion >= mbimExVersion30 {
			result |= mbimproto.DataClass5G
		} else {
			if technology&TechnologyNR5GNSA != 0 {
				result |= mbimproto.DataClass5GNSA
			}
			if technology&TechnologyNR5GSA != 0 {
				result |= mbimproto.DataClass5GSA
			}
		}
	}
	return result
}

func technologyFromCellularClass(class mbimproto.CellularClass) Technology {
	if class&mbimproto.CellularClassGSM != 0 {
		return TechnologyGSM | TechnologyUMTS | TechnologyLTE | TechnologyNR5GNSA | TechnologyNR5GSA
	}
	return 0
}

func cellularClass(technology Technology) mbimproto.CellularClass {
	if technology&TechnologyAny != 0 {
		return mbimproto.CellularClassGSM
	}
	return mbimproto.CellularClassNone
}
