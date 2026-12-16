package qmi

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"unicode"
	"unicode/utf8"

	"github.com/damonto/wwan-go/modem/sms"
	"github.com/damonto/wwan-go/qcom"
)

func (b *Backend) PreferredNetworks(ctx context.Context) ([]PreferredNetwork, error) {
	result, err := b.client.PreferredNetworks(ctx)
	if err != nil {
		return nil, err
	}
	networks := make([]PreferredNetwork, len(result.Networks))
	for i, network := range result.Networks {
		networks[i] = PreferredNetwork{OperatorID: network.PLMN.String(), Technology: technologyFromPLMNAccess(network.AccessTechnology)}
	}
	return networks, nil
}

func (b *Backend) SetPreferredNetworks(ctx context.Context, networks []PreferredNetwork) error {
	values := make([]qcom.NASPreferredNetwork, len(networks))
	for i, network := range networks {
		var plmn qcom.NASPLMN
		if err := plmn.UnmarshalText([]byte(network.OperatorID)); err != nil {
			return fmt.Errorf("setting preferred network %d: %w", i, err)
		}
		values[i] = qcom.NASPreferredNetwork{PLMN: plmn, AccessTechnology: plmnAccessFromTechnology(network.Technology)}
	}
	clear := true
	if err := b.client.SetPreferredNetworks(ctx, qcom.NASPreferredNetworksConfig{Networks: values, ClearPrevious: &clear}); err != nil {
		return err
	}
	return nil
}

func (b *Backend) NetworkStatus(ctx context.Context) (NetworkStatus, error) {
	serving, err := b.client.NASServingSystem(ctx)
	if err != nil {
		return NetworkStatus{}, err
	}
	return networkStatusFromServing(serving), nil
}

func networkStatusFromServing(serving qcom.NASServingSystem) NetworkStatus {
	result := NetworkStatus{
		Registration:     registrationStateFromServingSystem(serving),
		PacketService:    packetServiceStateFromAttachState(serving.PSAttachState),
		Technology:       technologyFromNASRadios(serving.RadioInterfaces),
		Available:        technologyFromNASRadios(serving.RadioInterfaces),
		LocationAreaCode: uint32(serving.LocationAreaCode),
		TrackingAreaCode: uint32(serving.TrackingAreaCode),
		CellID:           uint64(serving.CellID),
	}
	if serving.PLMNKnown {
		result.OperatorID = serving.PLMN.String()
		result.OperatorName = decodeNetworkDescription(serving.PLMN.Description)
	}
	if serving.RoamingIndicatorKnown && serving.RoamingIndicator == qcom.NASRoamingIndicatorRoaming {
		result.RoamingText = "roaming"
	}
	return result
}

func decodeNetworkDescription(value string) string {
	raw := []byte(value)
	if decoded, ok := printableString(raw); ok {
		return decoded
	}

	// Some Qualcomm firmware returns this nominally textual field as packed
	// GSM 7-bit. Keep the same best-effort fallback used by libqmi.
	septets := sms.UnpackSeptets(raw, 0, len(raw)*8/7)
	for len(septets) > 0 && septets[len(septets)-1] == 0 {
		septets = septets[:len(septets)-1]
	}
	var gsm7 sms.GSM7
	if err := gsm7.UnmarshalBinary(septets); err == nil {
		// Encoding detection needs canonical GSM7. Receive-side fallback must
		// not make arbitrary UCS-2 bytes look like a valid operator name.
		canonical, err := gsm7.MarshalBinary()
		if err == nil && bytes.Equal(canonical, septets) {
			if decoded, ok := printableString([]byte(gsm7.String())); ok {
				return decoded
			}
		}
	}

	for len(raw) >= 2 && raw[len(raw)-2] == 0 && raw[len(raw)-1] == 0 {
		raw = raw[:len(raw)-2]
	}
	var ucs2 sms.UCS2LE
	if err := ucs2.UnmarshalBinary(raw); err == nil {
		if decoded, ok := printableString([]byte(ucs2.String())); ok {
			return decoded
		}
	}
	return ""
}

func printableString(value []byte) (string, bool) {
	value = bytes.TrimRight(value, "\x00")
	if !utf8.Valid(value) {
		return "", false
	}
	for _, r := range string(value) {
		if r == '\r' || r == '\n' || r == '\t' {
			continue
		}
		if !unicode.IsPrint(r) {
			return "", false
		}
	}
	return string(value), true
}

// Register selects a network automatically or manually.
//
// System Selection Preference carries the selection because Initiate Network
// Register is deprecated in the Qualcomm NAS definitions and is not implemented
// consistently: MSM8916 firmware answers it with "device unsupported" while
// accepting the equivalent selection preference. Initiate Network Register is
// kept as the fallback for firmware that rejects the preference instead.
func (b *Backend) Register(ctx context.Context, cfg RegisterConfig) error {
	selection := qcom.NASNetworkSelection{Mode: qcom.NASNetworkSelectionAutomatic}
	registration := qcom.NASNetworkRegistration{Action: qcom.NASRegisterAutomatically}
	if cfg.OperatorID != "" {
		var plmn qcom.NASPLMN
		if err := plmn.UnmarshalText([]byte(cfg.OperatorID)); err != nil {
			return fmt.Errorf("registering network: %w", err)
		}
		radio := nasRadioFromTechnology(cfg.Technology)
		selection.Mode = qcom.NASNetworkSelectionManual
		selection.PLMN = plmn
		registration.Action = qcom.NASRegisterManually
		registration.Manual = &qcom.NASManualRegistration{PLMN: plmn, RadioInterface: radio}
		// Constrain the radio interface only when the caller named one. An
		// unconstrained request must leave the modem's own mode preference intact.
		if radio != qcom.NASRadioInterfaceNoChange {
			selection.RadioInterface = &radio
		}
	}
	err := b.client.SetSystemSelectionPreference(ctx, qcom.NASSystemSelectionConfig{NetworkSelection: &selection})
	if isUnsupported(err) {
		err = b.client.RegisterNetwork(ctx, registration)
	}
	// "No effect" reports that the modem already uses the requested selection,
	// which is the state the caller asked for.
	if err != nil && !errors.Is(err, qcom.QMIErrorNoEffect) {
		return err
	}
	return nil
}

func (b *Backend) ScanNetworks(ctx context.Context) ([]Operator, error) {
	scan, err := b.client.NetworkScan(ctx, qcom.NASNetworkScanConfig{})
	if err != nil {
		return nil, err
	}
	operators := make([]Operator, len(scan.Networks))
	for i, network := range scan.Networks {
		operators[i] = Operator{
			ID:         network.PLMN.String(),
			Name:       decodeNetworkDescription(network.PLMN.Description),
			Technology: technologyFromNASRadios(network.RadioInterfaces),
			Available:  network.Status.InUse() == qcom.NASNetworkInUseAvailable,
			Current:    network.Status.InUse() == qcom.NASNetworkInUseCurrent,
			Forbidden:  network.Status.Forbidden() == qcom.NASNetworkForbidden,
		}
	}
	return operators, nil
}

func (b *Backend) SetPacketServiceState(ctx context.Context, state PacketServiceState) error {
	action := qcom.NASPSAttach
	if state == PacketServiceDetached {
		action = qcom.NASPSDetach
	}
	if err := b.client.NASAttachDetach(ctx, action); err != nil {
		return err
	}
	return nil
}

func technologyFromNASRadios(radios []qcom.NASRadioInterface) Technology {
	var result Technology
	for _, radio := range radios {
		result |= technologyFromNASRadio(radio)
	}
	return result
}

func technologyFromNASRadio(radio qcom.NASRadioInterface) Technology {
	switch radio {
	case qcom.NASRadioInterfaceGSM:
		return TechnologyGSM
	case qcom.NASRadioInterfaceUMTS:
		return TechnologyUMTS
	case qcom.NASRadioInterfaceLTE:
		return TechnologyLTE
	case qcom.NASRadioInterfaceLTEM1:
		return TechnologyLTECatM
	case qcom.NASRadioInterfaceLTENB1:
		return TechnologyLTENB
	case qcom.NASRadioInterfaceNR5G:
		return TechnologyNR5GNSA | TechnologyNR5GSA
	default:
		return 0
	}
}

func registrationStateFromServingSystem(serving qcom.NASServingSystem) RegistrationState {
	switch serving.RegistrationState {
	case qcom.NASRegistrationNotRegistered:
		return RegistrationIdle
	case qcom.NASRegistrationSearching:
		return RegistrationSearching
	case qcom.NASRegistrationDenied:
		return RegistrationDenied
	case qcom.NASRegistrationRegistered:
		if serving.RoamingIndicatorKnown && serving.RoamingIndicator == qcom.NASRoamingIndicatorRoaming {
			return RegistrationRoaming
		}
		return RegistrationHome
	default:
		return RegistrationUnknown
	}
}

func packetServiceStateFromAttachState(state qcom.NASAttachState) PacketServiceState {
	switch state {
	case qcom.NASAttachAttached:
		return PacketServiceAttached
	case qcom.NASAttachDetached:
		return PacketServiceDetached
	default:
		return PacketServiceUnknown
	}
}

func technologyFromPLMNAccess(access qcom.NASPLMNAccessTechnology) Technology {
	var result Technology
	if access&(qcom.NASPLMNAccessGSM|qcom.NASPLMNAccessGSMCompact) != 0 {
		result |= TechnologyGSM
	}
	if access&qcom.NASPLMNAccessUTRAN != 0 {
		result |= TechnologyUMTS
	}
	if access&qcom.NASPLMNAccessEUTRAN != 0 {
		result |= TechnologyLTE
	}
	if access&qcom.NASPLMNAccessNGRAN != 0 {
		result |= TechnologyNR5GSA | TechnologyNR5GNSA
	}
	return result
}

func plmnAccessFromTechnology(technology Technology) qcom.NASPLMNAccessTechnology {
	if technology == 0 || technology == TechnologyAny {
		return qcom.NASPLMNAccessAll
	}
	var result qcom.NASPLMNAccessTechnology
	if technology&TechnologyGSM != 0 {
		result |= qcom.NASPLMNAccessGSM
	}
	if technology&TechnologyUMTS != 0 {
		result |= qcom.NASPLMNAccessUTRAN
	}
	if technology&(TechnologyLTE|TechnologyLTECatM|TechnologyLTENB) != 0 {
		result |= qcom.NASPLMNAccessEUTRAN
	}
	if technology&(TechnologyNR5GNSA|TechnologyNR5GSA) != 0 {
		result |= qcom.NASPLMNAccessNGRAN
	}
	return result
}

// nasRadioFromTechnology maps a requested technology onto the radio interface
// accepted by manual registration. Registration takes GSM, UMTS, LTE, NR5G, or
// "no change"; "no service" is not a selectable interface, so an unset or
// unmappable technology becomes "no change" and leaves the choice to the modem.
func nasRadioFromTechnology(technology Technology) qcom.NASRadioInterface {
	switch {
	case technology&TechnologyNR5GSA != 0:
		return qcom.NASRadioInterfaceNR5G
	case technology&TechnologyLTE != 0:
		return qcom.NASRadioInterfaceLTE
	case technology&TechnologyUMTS != 0:
		return qcom.NASRadioInterfaceUMTS
	case technology&TechnologyGSM != 0:
		return qcom.NASRadioInterfaceGSM
	default:
		return qcom.NASRadioInterfaceNoChange
	}
}
