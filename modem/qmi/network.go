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
	"github.com/damonto/wwan-go/qcom/idl/nas"
)

func (b *Backend) PreferredNetworks(ctx context.Context) ([]PreferredNetwork, error) {
	r, err := qcom.Call(ctx, b.client, &nas.GetPreferredNetworksRequest{})
	if err != nil {
		return nil, err
	}
	entries, digits := r.NAS3GPPPreferredNetworks, r.NAS3GPPMNCIncludesPCSDigit
	if r.NAS3GPPPreferredNetworksExt != nil {
		entries, digits = r.NAS3GPPPreferredNetworksExt, r.NAS3GPPMNCIncludesPCSDigitExt
	}
	networks := make([]PreferredNetwork, 0, len(valueOrZero(entries)))
	for _, n := range valueOrZero(entries) {
		networks = append(networks, PreferredNetwork{
			OperatorID: operatorID(n.MobileCountryCode, n.MobileNetworkCode, valueOrZero(digits)...),
			Technology: technologyFromPLMNAccess(n.RadioAccessTechnology),
		})
	}
	return networks, nil
}

func (b *Backend) SetPreferredNetworks(ctx context.Context, networks []PreferredNetwork) error {
	if len(networks) > nas.X3GPPPreferredNetworksListMax {
		return fmt.Errorf("preferred network count %d exceeds %d", len(networks), nas.X3GPPPreferredNetworksListMax)
	}
	entries := make([]nas.X3GPPPreferredNetworksType, len(networks))
	digits := make([]nas.MNCPCSDigitIncludeStatusType, len(networks))
	for i, network := range networks {
		p, err := parseOperatorID(network.OperatorID)
		if err != nil {
			return fmt.Errorf("setting preferred network %d: %w", i, err)
		}
		entries[i] = nas.X3GPPPreferredNetworksType{
			MobileCountryCode:     p.MCC,
			MobileNetworkCode:     p.MNC,
			RadioAccessTechnology: plmnAccessFromTechnology(network.Technology),
		}
		digits[i] = p
	}
	req := nas.SetPreferredNetworksRequest{NAS3GPPPreferredNetworks: &entries, ClearPrevPreferredNetworks: new(uint8(1))}
	if len(digits) > 0 {
		req.NAS3GPPMNCIncludesPCSDigit = &digits
	}
	_, err := qcom.Call(ctx, b.client, &req)
	return err
}

func parseOperatorID(id string) (nas.MNCPCSDigitIncludeStatusType, error) {
	var p nas.MNCPCSDigitIncludeStatusType
	if len(id) != 5 && len(id) != 6 {
		return p, fmt.Errorf("operator ID %q must contain 5 or 6 digits", id)
	}
	for i, digit := range []byte(id) {
		if digit < '0' || digit > '9' {
			return p, fmt.Errorf("invalid operator ID %q", id)
		}
		if i < 3 {
			p.MCC = p.MCC*10 + uint16(digit-'0')
		} else {
			p.MNC = p.MNC*10 + uint16(digit-'0')
		}
	}
	p.MNCIncludesPCSDigit = uint8(len(id) - 5)
	return p, nil
}

func operatorID(mcc, mnc uint16, digits ...nas.MNCPCSDigitIncludeStatusType) string {
	for _, p := range digits {
		if p.MCC != mcc || p.MNC != mnc {
			continue
		}
		if p.MNCIncludesPCSDigit != 0 {
			return fmt.Sprintf("%03d%03d", mcc, mnc)
		}
		break
	}
	return fmt.Sprintf("%03d%02d", mcc, mnc)
}

func (b *Backend) NetworkStatus(ctx context.Context) (NetworkStatus, error) {
	r, err := qcom.Call(ctx, b.client, &nas.GetServingSystemRequest{})
	if err != nil {
		return NetworkStatus{}, err
	}
	return networkStatusFromServing(nas.ServingSystemIndication{
		ServingSystem:       r.ServingSystem,
		RoamingIndicator:    r.RoamingIndicator,
		CurrentPLMN:         r.CurrentPLMN,
		MNCIncludesPCSDigit: r.MNCIncludesPCSDigit,
		LAC:                 r.LAC,
		TAC:                 r.TAC,
		CellID:              r.CellID,
	}), nil
}

func networkStatusFromServing(r nas.ServingSystemIndication) NetworkStatus {
	technology := technologyFromNASRadios(r.ServingSystem.RadioIf)
	roaming := r.RoamingIndicator != nil && *r.RoamingIndicator == nas.RoamingIndOn
	result := NetworkStatus{
		Registration:     registrationStateFromServingSystem(r.ServingSystem.RegistrationState, roaming),
		PacketService:    packetServiceStateFromAttachState(r.ServingSystem.PsAttachState),
		Technology:       technology,
		Available:        technology,
		LocationAreaCode: uint32(valueOrZero(r.LAC)),
		TrackingAreaCode: uint32(valueOrZero(r.TAC)),
		CellID:           uint64(valueOrZero(r.CellID)),
	}
	if p := r.CurrentPLMN; p != nil {
		digits := valueOrZero(r.MNCIncludesPCSDigit)
		result.OperatorID = operatorID(p.MobileCountryCode, p.MobileNetworkCode, digits)
		result.OperatorName = decodeNetworkDescription(p.NetworkDescription)
	}
	if roaming {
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
	selection := nas.SetSystemSelectionPreferenceRequest{NetSelPref: &nas.NetSelPrefType{NetSelPref: nas.NetSelPrefAutomatic}}
	registration := nas.InitiateNetworkRegisterRequest{RegisterAction: nas.AutoRegister}
	if cfg.OperatorID != "" {
		plmn, err := parseOperatorID(cfg.OperatorID)
		if err != nil {
			return fmt.Errorf("registering network: %w", err)
		}
		radio := nasRadioFromTechnology(cfg.Technology)
		selection.NetSelPref = &nas.NetSelPrefType{NetSelPref: nas.NetSelPrefManual, MCC: plmn.MCC, MNC: plmn.MNC}
		selection.MNCIncludesPCSDigit = &plmn.MNCIncludesPCSDigit
		registration.RegisterAction = nas.ManualRegister
		registration.ManualNetworkRegisterInfo = &nas.ManualNetworkRegisterInfoType{
			MobileCountryCode:     plmn.MCC,
			MobileNetworkCode:     plmn.MNC,
			RadioAccessTechnology: radio,
		}
		registration.MNCIncludesPCSDigit = &plmn.MNCIncludesPCSDigit
		// Constrain the radio interface only when the caller named one. An
		// unconstrained request must leave the modem's own mode preference intact.
		if radio != nas.RadioIfNoChange {
			selection.RAT = &radio
		}
	}
	_, err := qcom.Call(ctx, b.client, &selection)
	if isUnsupported(err) {
		_, err = qcom.Call(ctx, b.client, &registration)
	}
	// "No effect" reports that the modem already uses the requested selection,
	// which is the state the caller asked for.
	if err != nil && !errors.Is(err, qcom.QMIErrorNoEffect) {
		return err
	}
	return nil
}

func (b *Backend) ScanNetworks(ctx context.Context) ([]Operator, error) {
	scan, err := b.client.NetworkScan(ctx, nas.PerformNetworkScanRequest{})
	if err != nil {
		return nil, err
	}
	digits := valueOrZero(scan.MNCIncludesPCSDigit)
	networks := valueOrZero(scan.NAS3GPPNetworkInfo)
	operators := make([]Operator, 0, len(networks))
	first := make(map[string]int, len(networks))
	for _, n := range networks {
		id := operatorID(n.MobileCountryCode, n.MobileNetworkCode, digits...)
		if _, ok := first[id]; !ok {
			first[id] = len(operators)
		}
		operators = append(operators, Operator{
			ID:        id,
			Name:      decodeNetworkDescription(n.NetworkDescription),
			Available: n.NetworkStatus&nas.NetworkStatusAvailable != 0,
			Current:   n.NetworkStatus&nas.NetworkStatusCurrentServing != 0,
			Forbidden: n.NetworkStatus&nas.NetworkStatusForbidden != 0,
		})
	}
	// Some firmware only reports a PLMN in the RAT or MNC digit list.
	lookup := func(mcc, mnc uint16) *Operator {
		id := operatorID(mcc, mnc, digits...)
		if i, ok := first[id]; ok {
			return &operators[i]
		}
		first[id] = len(operators)
		operators = append(operators, Operator{ID: id})
		return &operators[len(operators)-1]
	}
	for _, r := range valueOrZero(scan.NASNetworkRadioAccessTechnology) {
		lookup(r.MCC, r.MNC).Technology |= technologyFromNASRadio(nas.RadioIf(r.RAT))
	}
	for _, p := range digits {
		lookup(p.MCC, p.MNC)
	}
	return operators, nil
}

func (b *Backend) SetPacketServiceState(ctx context.Context, state PacketServiceState) error {
	action := nas.PsActionAttach
	if state == PacketServiceDetached {
		action = nas.PsActionDetach
	}
	_, err := qcom.Call(ctx, b.client, &nas.InitiateAttachRequest{PsAttachAction: &action})
	return err
}

func technologyFromNASRadios(radios []nas.RadioIf) Technology {
	var result Technology
	for _, radio := range radios {
		result |= technologyFromNASRadio(radio)
	}
	return result
}

func technologyFromNASRadio(radio nas.RadioIf) Technology {
	switch radio {
	case nas.RadioIfGSM:
		return TechnologyGSM
	case nas.RadioIfUMTS:
		return TechnologyUMTS
	case nas.RadioIfLTE:
		return TechnologyLTE
	case nas.RadioIf(nas.RadioLTEM1):
		return TechnologyLTECatM
	case nas.RadioIf(nas.RadioLTENB1):
		return TechnologyLTENB
	case nas.RadioIfNR5G:
		return TechnologyNR5GNSA | TechnologyNR5GSA
	default:
		return 0
	}
}

func registrationStateFromServingSystem(state nas.RegistrationState, roaming bool) RegistrationState {
	switch state {
	case nas.NotRegistered:
		return RegistrationIdle
	case nas.NotRegisteredSearching:
		return RegistrationSearching
	case nas.RegistrationDenied:
		return RegistrationDenied
	case nas.Registered:
		if roaming {
			return RegistrationRoaming
		}
		return RegistrationHome
	default:
		return RegistrationUnknown
	}
}

func packetServiceStateFromAttachState(state nas.PsAttachState) PacketServiceState {
	switch state {
	case nas.PsAttached:
		return PacketServiceAttached
	case nas.PsDetached:
		return PacketServiceDetached
	default:
		return PacketServiceUnknown
	}
}

func technologyFromPLMNAccess(access uint16) Technology {
	var result Technology
	if access&(nas.PLMNAccessTechnologyIdentifierGSM|nas.PLMNAccessTechnologyIdentifierGSMCompact) != 0 {
		result |= TechnologyGSM
	}
	if access&nas.PLMNAccessTechnologyIdentifierUtran != 0 {
		result |= TechnologyUMTS
	}
	if access&nas.PLMNAccessTechnologyIdentifierEutran != 0 {
		result |= TechnologyLTE
	}
	if access&nas.PLMNAccessTechnologyIdentifierNgran != 0 {
		result |= TechnologyNR5GSA | TechnologyNR5GNSA
	}
	return result
}

func plmnAccessFromTechnology(technology Technology) uint16 {
	if technology == 0 || technology == TechnologyAny {
		return nas.PLMNAccessTechnologyIdentifierAll
	}
	var result uint16
	if technology&TechnologyGSM != 0 {
		result |= nas.PLMNAccessTechnologyIdentifierGSM
	}
	if technology&TechnologyUMTS != 0 {
		result |= nas.PLMNAccessTechnologyIdentifierUtran
	}
	if technology&(TechnologyLTE|TechnologyLTECatM|TechnologyLTENB) != 0 {
		result |= nas.PLMNAccessTechnologyIdentifierEutran
	}
	if technology&(TechnologyNR5GNSA|TechnologyNR5GSA) != 0 {
		result |= nas.PLMNAccessTechnologyIdentifierNgran
	}
	return result
}

// nasRadioFromTechnology maps a requested technology onto the radio interface
// accepted by manual registration. Registration takes GSM, UMTS, LTE, NR5G, or
// "no change"; "no service" is not a selectable interface, so an unset or
// unmappable technology becomes "no change" and leaves the choice to the modem.
func nasRadioFromTechnology(technology Technology) nas.RadioIf {
	switch {
	case technology&TechnologyNR5GSA != 0:
		return nas.RadioIfNR5G
	case technology&TechnologyLTE != 0:
		return nas.RadioIfLTE
	case technology&TechnologyUMTS != 0:
		return nas.RadioIfUMTS
	case technology&TechnologyGSM != 0:
		return nas.RadioIfGSM
	default:
		return nas.RadioIfNoChange
	}
}
