package qcom

import (
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"

	"github.com/damonto/wwan-go/qcom/idl/wds"
)

func validateWDSAuthentication(authentication uint8) error {
	const supported = wds.MaskAuthPrefPAP | wds.MaskAuthPrefChap
	if authentication&^supported != 0 {
		return fmt.Errorf("unsupported WDS authentication mask 0x%02X", authentication)
	}
	return nil
}

func validateWDSString(value string, maxLength int) error {
	if strings.IndexByte(value, 0) >= 0 {
		return errors.New("value contains a NUL byte")
	}
	if len(value) > maxLength {
		return fmt.Errorf("value length %d exceeds maximum %d", len(value), maxLength)
	}
	return nil
}

func uniqueWDSIPs(ips []net.IP) []net.IP {
	unique := make([]net.IP, 0, len(ips))
	for _, ip := range ips {
		if len(ip) == 0 || slices.ContainsFunc(unique, ip.Equal) {
			continue
		}
		unique = append(unique, slices.Clone(ip))
	}
	return unique
}

func verboseReason(v *wds.VerboseCallEndReasonType) WDSVerboseCallEndReason {
	if v == nil {
		return WDSVerboseCallEndReason{}
	}
	return WDSVerboseCallEndReason{Type: v.CallEndReasonType, Reason: int16(v.CallEndReason)}
}

func runtimeIPv4(v *uint32) net.IP {
	if v == nil {
		return nil
	}
	return net.IPv4(byte(*v>>24), byte(*v>>16), byte(*v>>8), byte(*v))
}

func runtimeSettings(raw *wds.GetRuntimeSettingsResponse) (WDSRuntimeSettings, error) {
	var result WDSRuntimeSettings
	if err := result.addresses(raw); err != nil {
		return WDSRuntimeSettings{}, err
	}
	if v := raw.ProfileName; v != nil {
		result.ProfileName = *v
		result.ProfileNameKnown = true
	}
	if v := raw.PDPType; v != nil {
		result.PDPType = *v
		result.PDPTypeKnown = true
	}
	if v := raw.APNName; v != nil {
		result.APN = *v
		result.APNKnown = true
	}
	if v := raw.Username; v != nil {
		result.Username = *v
		result.UsernameKnown = true
	}
	if v := raw.AuthenticationPreference; v != nil {
		result.Authentication = *v
		result.AuthenticationKnown = true
	}
	if v := raw.UMTSRequestedQos; v != nil {
		result.UMTSGrantedQoS = *v
		result.UMTSGrantedQoSKnown = true
	}
	if v := raw.GPRSRequestedQos; v != nil {
		result.GPRSGrantedQoS = *v
		result.GPRSGrantedQoSKnown = true
	}
	if v := raw.Profile; v != nil {
		result.ProfileID = wds.ProfileIdentifierType(*v)
		result.ProfileIDKnown = true
	}
	if v := raw.PcscfAddrUsingPCO; v != nil {
		result.PCSCFUsingPCO = *v != 0
		result.PCSCFUsingPCOKnown = true
	}
	if v := raw.TechnologyName; v != nil {
		result.ExtendedTechnology = *v
		result.ExtendedTechnologyKnown = true
	}
	if v := raw.IPFamily; v != nil {
		result.IPFamily = *v
		if result.IPFamily != wds.IPFamilyIPv4 && result.IPFamily != wds.IPFamilyIPv6 {
			return WDSRuntimeSettings{}, errors.New("invalid WDS IP family")
		}
	}
	if raw.ImCnFlag != nil {
		result.IMCN = *raw.ImCnFlag == 1
	}
	if v := raw.PcscfIPv4ServerAddrList; v != nil {
		for _, addr := range v.PcscfIPv4AddrList {
			result.PCSCFIPs = append(result.PCSCFIPs, runtimeIPv4(&addr.PcscfIPv4Address))
		}
	}
	if v := raw.PcscfIPv6ServerAddrList; v != nil {
		for _, addr := range v.PcscfIPv6AddrList {
			result.PCSCFIPs = append(result.PCSCFIPs, addr.PcscfIPv6Addr[:])
		}
	}
	if v := raw.FQDN; v != nil {
		for _, domain := range v.FQDNList {
			result.PCSCFDomains = append(result.PCSCFDomains, domain.FQDN)
		}
	}
	if v := raw.DomainNameList; v != nil {
		for _, domain := range v.DomainNameList {
			result.DomainNames = append(result.DomainNames, domain.DomainName)
		}
	}
	result.PCSCFIPs = uniqueWDSIPs(result.PCSCFIPs)
	return result, nil
}

func (r *WDSRuntimeSettings) addresses(raw *wds.GetRuntimeSettingsResponse) error {
	r.LocalIPv4 = runtimeIPv4(raw.IPv4AddressPreference)
	r.IPv4Gateway = runtimeIPv4(raw.IPv4GatewayAddr)
	r.IPv4SubnetMask = runtimeIPv4(raw.IPv4SubnetMask)
	if v := raw.IPv6Addr; v != nil {
		if v.IPv6PrefixLength > 128 {
			return errors.New("invalid WDS IPv6 prefix")
		}
		r.LocalIPv6 = v.IPv6Addr[:]
		r.IPv6PrefixLength = v.IPv6PrefixLength
	}
	if v := raw.IPv6GatewayAddr; v != nil {
		if v.IPv6PrefixLength > 128 {
			return errors.New("invalid WDS gateway prefix")
		}
		r.IPv6Gateway = v.IPv6Addr[:]
	}
	for _, dns := range []*uint32{raw.PrimaryDNSIPv4AddressPreference, raw.SecondaryDNSIPv4AddressPreference} {
		if dns != nil {
			r.DNS = append(r.DNS, runtimeIPv4(dns))
		}
	}
	for _, dns := range []*[16]byte{raw.PrimaryDNSIPv6Address, raw.SecondaryDNSIPv6Address} {
		if dns != nil {
			r.DNS = append(r.DNS, dns[:])
		}
	}
	if v := raw.MTU; v != nil {
		r.MTU = *v
	}
	if v := raw.OperatorReservedPCO; v != nil {
		r.OperatorReservedPCO = *v
		r.OperatorReservedPCOKnown = true
	}
	return nil
}

const WDSIPPreferenceDefault wds.IPFamilyPreference = 0

// WDSTechnologyPreference is the WDS technology preference bit mask.
type WDSTechnologyPreference uint8

// WDSSIOPort identifies a legacy modem SIO data port.
type WDSSIOPort uint16

// WDSMuxDataPort describes the logical data channel assigned to a WDS client.
type WDSMuxDataPort struct {
	Endpoint   *wds.DataEpIDType
	MuxID      uint8
	Reversed   bool
	ClientType wds.ClientType
}

// WDSVerboseCallEndReason is the structured WDS call failure reason.
type WDSVerboseCallEndReason struct {
	Type   wds.VerboseCallEndReasonTypeEnum
	Reason int16
}

// WDSRuntimeSettingsMask selects fields returned by WDS Get Runtime Settings.
type WDSRuntimeSettingsMask uint32

const (
	WDSRuntimeRequestedIMSSettings = wds.MaskReqSettingsIPAddr |
		wds.MaskReqSettingsPcscfAddrUsingPCO |
		wds.MaskReqSettingsPcscfServerAddrList |
		wds.MaskReqSettingsIPFamily |
		wds.MaskReqSettingsImCnFlag

	WDSRuntimeRequestedNetworkSettings = wds.MaskReqSettingsDNSAddr |
		wds.MaskReqSettingsIPAddr |
		wds.MaskReqSettingsGatewayInfo |
		wds.MaskReqSettingsMTU |
		wds.MaskReqSettingsIPFamily

	WDSRuntimeRequestedProfileSettings = wds.MaskReqSettingsProfileID |
		wds.MaskReqSettingsProfileName |
		wds.MaskReqSettingsPDPType |
		wds.MaskReqSettingsAPNName |
		wds.MaskReqSettingsUsername |
		wds.MaskReqSettingsAuthProtocol |
		wds.MaskReqSettingsTechnologyName
)

// WDSRuntimeSettings holds active packet-data profile and network settings.
type WDSRuntimeSettings struct {
	ProfileID           wds.ProfileIdentifierType
	ProfileIDKnown      bool
	ProfileName         string
	ProfileNameKnown    bool
	PDPType             wds.PDPType
	PDPTypeKnown        bool
	APN                 string
	APNKnown            bool
	Username            string
	UsernameKnown       bool
	Authentication      uint8
	AuthenticationKnown bool
	UMTSGrantedQoS      wds.UMTSQosType
	UMTSGrantedQoSKnown bool
	GPRSGrantedQoS      wds.GPRSQosType
	GPRSGrantedQoSKnown bool

	LocalIPv4                net.IP
	LocalIPv6                net.IP
	IPv4Gateway              net.IP
	IPv4SubnetMask           net.IP
	IPv6Gateway              net.IP
	IPv6PrefixLength         uint8
	DNS                      []net.IP
	MTU                      uint32
	PCSCFIPs                 []net.IP
	PCSCFUsingPCO            bool
	PCSCFUsingPCOKnown       bool
	PCSCFDomains             []string
	DomainNames              []string
	IPFamily                 wds.IPFamily
	IMCN                     bool
	ExtendedTechnology       wds.TechnologyName
	ExtendedTechnologyKnown  bool
	OperatorReservedPCO      wds.OpReservedPCOInfoType
	OperatorReservedPCOKnown bool
}
