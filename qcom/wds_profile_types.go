package qcom

import (
	"net/netip"
)

// WDSProfileType identifies a modem data-profile technology family.
type WDSProfileType uint8

const (
	WDSProfileType3GPP WDSProfileType = iota
	WDSProfileType3GPP2
	WDSProfileTypeEPC
)

// WDSProfileFamily identifies the profile family used by WDS default-profile operations.
type WDSProfileFamily uint8

const (
	WDSProfileFamilyEmbedded WDSProfileFamily = iota
	WDSProfileFamilyTethered
)

// WDSPDPType identifies the packet data protocol stored in a 3GPP profile.
type WDSPDPType uint8

const (
	WDSPDPTypeIPv4 WDSPDPType = iota
	WDSPDPTypePPP
	WDSPDPTypeIPv6
	WDSPDPTypeIPv4v6
	WDSPDPTypeNonIP
)

// WDSPDPHeaderCompression identifies the header-compression mode stored in a
// WDS profile.
type WDSPDPHeaderCompression uint8

const (
	WDSPDPHeaderCompressionOff WDSPDPHeaderCompression = iota
	WDSPDPHeaderCompressionManufacturerPreferred
	WDSPDPHeaderCompressionRFC1144
	WDSPDPHeaderCompressionRFC2507
	WDSPDPHeaderCompressionRFC3095
)

// WDSPDPDataCompression identifies the data-compression mode stored in a WDS
// profile.
type WDSPDPDataCompression uint8

const (
	WDSPDPDataCompressionOff WDSPDPDataCompression = iota
	WDSPDPDataCompressionManufacturerPreferred
	WDSPDPDataCompressionV42bis
	WDSPDPDataCompressionV44
)

// WDSPDPAccessControl identifies the access-control policy for a PDP context.
type WDSPDPAccessControl uint8

const (
	WDSPDPAccessControlNone WDSPDPAccessControl = iota
	WDSPDPAccessControlReject
	WDSPDPAccessControlPermission
)

// WDSAddressAllocationPreference identifies how the modem should obtain an IP
// address for a profile.
type WDSAddressAllocationPreference uint8

const (
	WDSAddressAllocationNAS WDSAddressAllocationPreference = iota
	WDSAddressAllocationDHCP
)

// WDSQoSClassIdentifier identifies an LTE QoS class.
type WDSQoSClassIdentifier uint8

const (
	WDSQoSClassNetworkAssigned WDSQoSClassIdentifier = iota
	WDSQoSClassGuaranteedBitrate1
	WDSQoSClassGuaranteedBitrate2
	WDSQoSClassGuaranteedBitrate3
	WDSQoSClassGuaranteedBitrate4
	WDSQoSClassNonGuaranteedBitrate5
	WDSQoSClassNonGuaranteedBitrate6
	WDSQoSClassNonGuaranteedBitrate7
	WDSQoSClassNonGuaranteedBitrate8
)

// WDSAPNTypeMask identifies the standardized uses assigned to an APN.
type WDSAPNTypeMask uint64

const (
	WDSAPNTypeDefault WDSAPNTypeMask = 1 << iota
	WDSAPNTypeIMS
	WDSAPNTypeMMS
	WDSAPNTypeDUN
	WDSAPNTypeSUPL
	WDSAPNTypeHIPRI
	WDSAPNTypeFOTA
	WDSAPNTypeCBS
	WDSAPNTypeIA
	WDSAPNTypeEmergency
	WDSAPNTypeUT
	WDSAPNTypeMCX
)

const wdsAPNTypeAll = WDSAPNTypeDefault |
	WDSAPNTypeIMS |
	WDSAPNTypeMMS |
	WDSAPNTypeDUN |
	WDSAPNTypeSUPL |
	WDSAPNTypeHIPRI |
	WDSAPNTypeFOTA |
	WDSAPNTypeCBS |
	WDSAPNTypeIA |
	WDSAPNTypeEmergency |
	WDSAPNTypeUT |
	WDSAPNTypeMCX

// WDSUMTSQoSWithSignaling combines UMTS QoS parameters with the signed
// signaling-indication value used by the QMI profile messages.
type WDSUMTSQoSWithSignaling struct {
	QoS                 WDSUMTSGrantedQoS
	SignalingIndication int8
}

// WDSLTEQoS contains LTE profile QoS parameters in bits per second.
type WDSLTEQoS struct {
	ClassIdentifier           WDSQoSClassIdentifier
	GuaranteedDownlinkBitrate uint32
	MaximumDownlinkBitrate    uint32
	GuaranteedUplinkBitrate   uint32
	MaximumUplinkBitrate      uint32
}

// WDSVLANRange is the inclusive VLAN ID range assigned to a profile.
type WDSVLANRange struct {
	Start uint16
	End   uint16
}

// WDSProfileID identifies a stored modem data profile.
type WDSProfileID struct {
	Type  WDSProfileType
	Index uint8
}

// WDSProfile is one entry returned by WDS Get Profile List.
type WDSProfile struct {
	ID   WDSProfileID
	Name string
}

// WDSProfileConfig contains fields used when creating a persistent packet-data
// profile. Invalid IP addresses and nil pointer fields are omitted.
type WDSProfileConfig struct {
	Type           WDSProfileType
	Name           string
	APN            string
	PDPType        WDSPDPType
	Username       string
	Password       string
	Authentication WDSAuthenticationMask

	HeaderCompression *WDSPDPHeaderCompression
	DataCompression   *WDSPDPDataCompression
	PrimaryIPv4DNS    netip.Addr
	SecondaryIPv4DNS  netip.Addr
	UMTSRequestedQoS  *WDSUMTSGrantedQoS
	UMTSMinimumQoS    *WDSUMTSGrantedQoS
	GPRSRequestedQoS  *WDSGPRSGrantedQoS
	GPRSMinimumQoS    *WDSGPRSGrantedQoS

	IPv4AddressPreference netip.Addr
	PCSCFUsingPCO         *bool
	PDPAccessControl      *WDSPDPAccessControl
	PCSCFUsingDHCP        *bool
	IMCN                  *bool
	PDPContextNumber      *uint8
	PDPContextSecondary   *bool
	PDPContextPrimaryID   *uint8
	IPv6AddressPreference netip.Addr

	UMTSRequestedQoSWithSignaling *WDSUMTSQoSWithSignaling
	UMTSMinimumQoSWithSignaling   *WDSUMTSQoSWithSignaling
	PrimaryIPv6DNS                netip.Addr
	SecondaryIPv6DNS              netip.Addr
	AddressAllocationPreference   *WDSAddressAllocationPreference
	LTEQoS                        *WDSLTEQoS
	APNDisabled                   *bool
	RoamingDisallowed             *bool
	VLAN                          *WDSVLANRange
	APNType                       *WDSAPNTypeMask
}

// WDSProfileUpdate contains optional changes for a stored profile. A nil
// field is left unchanged; a non-nil string may be empty to clear that field.
type WDSProfileUpdate struct {
	Name           *string
	APN            *string
	PDPType        *WDSPDPType
	Username       *string
	Password       *string
	Authentication *WDSAuthenticationMask

	HeaderCompression *WDSPDPHeaderCompression
	DataCompression   *WDSPDPDataCompression
	PrimaryIPv4DNS    *netip.Addr
	SecondaryIPv4DNS  *netip.Addr
	UMTSRequestedQoS  *WDSUMTSGrantedQoS
	UMTSMinimumQoS    *WDSUMTSGrantedQoS
	GPRSRequestedQoS  *WDSGPRSGrantedQoS
	GPRSMinimumQoS    *WDSGPRSGrantedQoS

	IPv4AddressPreference *netip.Addr
	PCSCFUsingPCO         *bool
	PDPAccessControl      *WDSPDPAccessControl
	PCSCFUsingDHCP        *bool
	IMCN                  *bool
	PDPContextNumber      *uint8
	PDPContextSecondary   *bool
	PDPContextPrimaryID   *uint8
	IPv6AddressPreference *netip.Addr

	UMTSRequestedQoSWithSignaling *WDSUMTSQoSWithSignaling
	UMTSMinimumQoSWithSignaling   *WDSUMTSQoSWithSignaling
	PrimaryIPv6DNS                *netip.Addr
	SecondaryIPv6DNS              *netip.Addr
	AddressAllocationPreference   *WDSAddressAllocationPreference
	LTEQoS                        *WDSLTEQoS
	APNDisabled                   *bool
	RoamingDisallowed             *bool
	VLAN                          *WDSVLANRange
	APNType                       *WDSAPNTypeMask
	CLATEnabled                   *bool
	IPv6PrefixDelegation          *bool
}

// WDSProfileSettings contains optional WDS profile fields. Each Known flag
// distinguishes an absent TLV from its type's zero value.
type WDSProfileSettings struct {
	ID WDSProfileID

	Name          string
	NameKnown     bool
	APN           string
	APNKnown      bool
	PDPType       WDSPDPType
	PDPKnown      bool
	Username      string
	UsernameKnown bool
	Password      string
	PasswordKnown bool

	Authentication      WDSAuthenticationMask
	AuthenticationKnown bool

	HeaderCompression      WDSPDPHeaderCompression
	HeaderCompressionKnown bool
	DataCompression        WDSPDPDataCompression
	DataCompressionKnown   bool
	PrimaryIPv4DNS         netip.Addr
	PrimaryIPv4DNSKnown    bool
	SecondaryIPv4DNS       netip.Addr
	SecondaryIPv4DNSKnown  bool
	UMTSRequestedQoS       WDSUMTSGrantedQoS
	UMTSRequestedQoSKnown  bool
	UMTSMinimumQoS         WDSUMTSGrantedQoS
	UMTSMinimumQoSKnown    bool
	GPRSRequestedQoS       WDSGPRSGrantedQoS
	GPRSRequestedQoSKnown  bool
	GPRSMinimumQoS         WDSGPRSGrantedQoS
	GPRSMinimumQoSKnown    bool

	IPv4AddressPreference      netip.Addr
	IPv4AddressPreferenceKnown bool
	PCSCFUsingPCO              bool
	PCSCFUsingPCOKnown         bool
	PDPAccessControl           WDSPDPAccessControl
	PDPAccessControlKnown      bool
	PCSCFUsingDHCP             bool
	PCSCFUsingDHCPKnown        bool
	IMCN                       bool
	IMCNKnown                  bool
	PDPContextNumber           uint8
	PDPContextNumberKnown      bool
	PDPContextSecondary        bool
	PDPContextSecondaryKnown   bool
	PDPContextPrimaryID        uint8
	PDPContextPrimaryIDKnown   bool
	IPv6AddressPreference      netip.Addr
	IPv6AddressPreferenceKnown bool

	UMTSRequestedQoSWithSignaling      WDSUMTSQoSWithSignaling
	UMTSRequestedQoSWithSignalingKnown bool
	UMTSMinimumQoSWithSignaling        WDSUMTSQoSWithSignaling
	UMTSMinimumQoSWithSignalingKnown   bool
	PrimaryIPv6DNS                     netip.Addr
	PrimaryIPv6DNSKnown                bool
	SecondaryIPv6DNS                   netip.Addr
	SecondaryIPv6DNSKnown              bool
	AddressAllocationPreference        WDSAddressAllocationPreference
	AddressAllocationPreferenceKnown   bool
	LTEQoS                             WDSLTEQoS
	LTEQoSKnown                        bool
	APNDisabled                        bool
	APNDisabledKnown                   bool
	RoamingDisallowed                  bool
	RoamingDisallowedKnown             bool
	VLAN                               WDSVLANRange
	VLANKnown                          bool
	APNType                            WDSAPNTypeMask
	APNTypeKnown                       bool
	CLATEnabled                        bool
	CLATEnabledKnown                   bool
	IPv6PrefixDelegation               bool
	IPv6PrefixDelegationKnown          bool
}
