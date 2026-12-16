package qcom

import (
	"fmt"
	"net"
)

// WDSIPFamily identifies the address family negotiated for an active WDS call.
type WDSIPFamily uint8

const (
	WDSIPFamilyIPv4 WDSIPFamily = 4
	WDSIPFamilyIPv6 WDSIPFamily = 6
)

// WDSIPPreference selects the address family requested when starting a WDS
// call. The zero value omits the optional QMI TLV and lets the modem use its
// default. QMI value 8 means unspecified; it is not an active dual-stack
// family value.
type WDSIPPreference uint8

const (
	WDSIPPreferenceDefault     WDSIPPreference = 0
	WDSIPPreferenceIPv4        WDSIPPreference = 4
	WDSIPPreferenceIPv6        WDSIPPreference = 6
	WDSIPPreferenceUnspecified WDSIPPreference = 8
)

func (p WDSIPPreference) String() string {
	switch p {
	case WDSIPPreferenceDefault:
		return "default"
	case WDSIPPreferenceIPv4:
		return "ipv4"
	case WDSIPPreferenceIPv6:
		return "ipv6"
	case WDSIPPreferenceUnspecified:
		return "unspecified"
	default:
		return fmt.Sprintf("preference-%d", p)
	}
}

// WDSCallType identifies the origin of a WDS packet-data call.
type WDSCallType uint8

const (
	WDSCallTypeLaptop WDSCallType = iota
	WDSCallTypeEmbedded
)

// WDSTechnologyPreference is the WDS technology preference bit mask.
type WDSTechnologyPreference uint8

const (
	WDSTechnologyPreference3GPP WDSTechnologyPreference = 1 << iota
	WDSTechnologyPreference3GPP2
)

// WDSExtendedTechnologyPreference selects one specific packet-data technology.
type WDSExtendedTechnologyPreference uint16

const (
	WDSExtendedTechnologyCDMA           WDSExtendedTechnologyPreference = 32769
	WDSExtendedTechnologyUMTS           WDSExtendedTechnologyPreference = 32772
	WDSExtendedTechnologyEPC            WDSExtendedTechnologyPreference = 34944
	WDSExtendedTechnologyEMBMS          WDSExtendedTechnologyPreference = 34946
	WDSExtendedTechnologyModemLinkLocal WDSExtendedTechnologyPreference = 34952
)

// WDSAuthenticationMask selects the authentication protocols offered for a
// packet-data call or stored profile. The zero value omits the optional field.
type WDSAuthenticationMask uint8

const (
	WDSAuthenticationPAP WDSAuthenticationMask = 1 << iota
	WDSAuthenticationCHAP
)

// WDSSIOPort identifies a legacy modem SIO data port.
type WDSSIOPort uint16

const (
	WDSSIOPortA2MuxRMNET0 WDSSIOPort = 0x0E04 + iota
	WDSSIOPortA2MuxRMNET1
	WDSSIOPortA2MuxRMNET2
	WDSSIOPortA2MuxRMNET3
	WDSSIOPortA2MuxRMNET4
	WDSSIOPortA2MuxRMNET5
	WDSSIOPortA2MuxRMNET6
	WDSSIOPortA2MuxRMNET7
)

// WDSDataEndpointType is kept for source compatibility.
// Deprecated: use DataEndpointType.
type WDSDataEndpointType = DataEndpointType

const (
	WDSDataEndpointReserved = DataEndpointReserved
	WDSDataEndpointHSIC     = DataEndpointHSIC
	WDSDataEndpointHSUSB    = DataEndpointHSUSB
	WDSDataEndpointPCIe     = DataEndpointPCIe
	WDSDataEndpointEmbedded = DataEndpointEmbedded
	WDSDataEndpointBAMDMUX  = DataEndpointBAMDMUX
)

// WDSDataEndpoint is kept for source compatibility.
// Deprecated: use DataEndpoint.
type WDSDataEndpoint = DataEndpoint

// WDSMuxDataPort describes the logical data channel assigned to a WDS client.
type WDSMuxDataPort struct {
	Endpoint   *DataEndpoint
	MuxID      uint8
	Reversed   bool
	ClientType WDSClientType
}

type WDSClientType uint32

const (
	WDSClientTypeReserved WDSClientType = iota
	WDSClientTypeTethered
)

// WDSCallEndReason is the basic WDS call end reason returned by start-network.
type WDSCallEndReason uint16

const (
	WDSCallEndReasonGenericUnspecified WDSCallEndReason = 1
)

// WDSVerboseCallEndReasonType selects the namespace for a verbose WDS call end reason.
type WDSVerboseCallEndReasonType uint16

const (
	WDSVerboseCallEndReasonTypeMIP      WDSVerboseCallEndReasonType = 1
	WDSVerboseCallEndReasonTypeInternal WDSVerboseCallEndReasonType = 2
	WDSVerboseCallEndReasonTypeCM       WDSVerboseCallEndReasonType = 3
	WDSVerboseCallEndReasonType3GPP     WDSVerboseCallEndReasonType = 6
	WDSVerboseCallEndReasonTypePPP      WDSVerboseCallEndReasonType = 7
	WDSVerboseCallEndReasonTypeEHRPD    WDSVerboseCallEndReasonType = 8
	WDSVerboseCallEndReasonTypeIPv6     WDSVerboseCallEndReasonType = 9
)

// Internal verbose call-end reasons returned in the WDS type-2 namespace.
const (
	WDSVerboseCallEndReasonInternalPDNIPv4CallDisallowed     int16 = 208
	WDSVerboseCallEndReasonInternalPDNIPv6CallDisallowed     int16 = 210
	WDSVerboseCallEndReasonInternalCallAlreadyPresent        int16 = 236
	WDSVerboseCallEndReasonInternalInterfaceInUse            int16 = 237
	WDSVerboseCallEndReasonInternalInterfaceInUseConfigMatch int16 = 241
)

// 3GPP verbose call-end reasons returned in the WDS type-6 namespace.
const (
	WDSVerboseCallEndReason3GPPOperatorDeterminedBarring    int16 = 8
	WDSVerboseCallEndReason3GPPLLCSNDCPFailure              int16 = 25
	WDSVerboseCallEndReason3GPPInsufficientResources        int16 = 26
	WDSVerboseCallEndReason3GPPUnknownAPN                   int16 = 27
	WDSVerboseCallEndReason3GPPUnknownPDP                   int16 = 28
	WDSVerboseCallEndReason3GPPAuthenticationFailed         int16 = 29
	WDSVerboseCallEndReason3GPPGGSNReject                   int16 = 30
	WDSVerboseCallEndReason3GPPActivationReject             int16 = 31
	WDSVerboseCallEndReason3GPPOptionNotSupported           int16 = 32
	WDSVerboseCallEndReason3GPPOptionUnsubscribed           int16 = 33
	WDSVerboseCallEndReason3GPPOptionTemporarilyOutOfOrder  int16 = 34
	WDSVerboseCallEndReason3GPPNSAPIAlreadyUsed             int16 = 35
	WDSVerboseCallEndReason3GPPRegularDeactivation          int16 = 36
	WDSVerboseCallEndReason3GPPQoSNotAccepted               int16 = 37
	WDSVerboseCallEndReason3GPPNetworkFailure               int16 = 38
	WDSVerboseCallEndReason3GPPUMTSReactivationRequested    int16 = 39
	WDSVerboseCallEndReason3GPPFeatureNotSupported          int16 = 40
	WDSVerboseCallEndReason3GPPTFTSemanticError             int16 = 41
	WDSVerboseCallEndReason3GPPTFTSyntaxError               int16 = 42
	WDSVerboseCallEndReason3GPPUnknownPDPContext            int16 = 43
	WDSVerboseCallEndReason3GPPFilterSemanticError          int16 = 44
	WDSVerboseCallEndReason3GPPFilterSyntaxError            int16 = 45
	WDSVerboseCallEndReason3GPPPDPWithoutActiveTFT          int16 = 46
	WDSVerboseCallEndReason3GPPIPv4OnlyAllowed              int16 = 50
	WDSVerboseCallEndReason3GPPIPv6OnlyAllowed              int16 = 51
	WDSVerboseCallEndReason3GPPSingleAddressBearerOnly      int16 = 52
	WDSVerboseCallEndReason3GPPInvalidTransactionID         int16 = 81
	WDSVerboseCallEndReason3GPPMessageIncorrectSemantic     int16 = 95
	WDSVerboseCallEndReason3GPPInvalidMandatoryInformation  int16 = 96
	WDSVerboseCallEndReason3GPPMessageTypeUnsupported       int16 = 97
	WDSVerboseCallEndReason3GPPMessageTypeIncompatibleState int16 = 98
	WDSVerboseCallEndReason3GPPUnknownInformationElement    int16 = 99
	WDSVerboseCallEndReason3GPPConditionalInformationError  int16 = 100
	WDSVerboseCallEndReason3GPPMessageProtocolStateMismatch int16 = 101
	WDSVerboseCallEndReason3GPPProtocolError                int16 = 111
	WDSVerboseCallEndReason3GPPAPNTypeConflict              int16 = 112
)

// WDSVerboseCallEndReason is the structured WDS call failure reason.
type WDSVerboseCallEndReason struct {
	Type   WDSVerboseCallEndReasonType
	Reason int16
}

// WDSRuntimeSettingsMask selects fields returned by WDS Get Runtime Settings.
type WDSRuntimeSettingsMask uint32

const (
	WDSRuntimeMaskProfileID WDSRuntimeSettingsMask = 1 << iota
	WDSRuntimeMaskProfileName
	WDSRuntimeMaskPDPType
	WDSRuntimeMaskAPN
	WDSRuntimeMaskDNSAddress
	WDSRuntimeMaskGrantedQoS
	WDSRuntimeMaskUsername
	WDSRuntimeMaskAuthentication
	WDSRuntimeMaskIPAddress
	WDSRuntimeMaskGatewayInfo
	WDSRuntimeMaskPCSCFUsingPCO
	WDSRuntimeMaskPCSCFServer
	WDSRuntimeMaskPCSCFDomainName
	WDSRuntimeMaskMTU
	WDSRuntimeMaskDomainName
	WDSRuntimeMaskIPFamily
	WDSRuntimeMaskIMCNFlag
	WDSRuntimeMaskExtendedTechnology
	WDSRuntimeMaskOperatorReservedPCO

	WDSRuntimeRequestedIMSSettings = WDSRuntimeMaskIPAddress |
		WDSRuntimeMaskPCSCFUsingPCO |
		WDSRuntimeMaskPCSCFServer |
		WDSRuntimeMaskIPFamily |
		WDSRuntimeMaskIMCNFlag

	WDSRuntimeRequestedNetworkSettings = WDSRuntimeMaskDNSAddress |
		WDSRuntimeMaskIPAddress |
		WDSRuntimeMaskGatewayInfo |
		WDSRuntimeMaskMTU |
		WDSRuntimeMaskIPFamily

	WDSRuntimeRequestedProfileSettings = WDSRuntimeMaskProfileID |
		WDSRuntimeMaskProfileName |
		WDSRuntimeMaskPDPType |
		WDSRuntimeMaskAPN |
		WDSRuntimeMaskUsername |
		WDSRuntimeMaskAuthentication |
		WDSRuntimeMaskExtendedTechnology
)

// WDSOperatorReservedPCO contains one operator-provided protocol configuration
// option returned for an active packet-data call.
type WDSOperatorReservedPCO struct {
	MCC                 uint16
	MNC                 uint16
	MNCIncludesPCSDigit bool
	AppSpecificInfo     []byte
	ContainerID         uint16
}

// WDSUMTSGrantedQoS contains the QoS values granted to an active UMTS call.
type WDSUMTSGrantedQoS struct {
	TrafficClass              uint8
	MaximumUplinkBitrate      uint32
	MaximumDownlinkBitrate    uint32
	GuaranteedUplinkBitrate   uint32
	GuaranteedDownlinkBitrate uint32
	DeliveryOrder             uint8
	MaximumSDUSize            uint32
	SDUErrorRatio             uint8
	ResidualBitErrorRatio     uint8
	ErroneousSDUDelivery      uint8
	TransferDelay             uint32
	TrafficHandlingPriority   uint32
}

// WDSGPRSGrantedQoS contains the QoS classes granted to an active GPRS call.
type WDSGPRSGrantedQoS struct {
	PrecedenceClass     uint32
	DelayClass          uint32
	ReliabilityClass    uint32
	PeakThroughputClass uint32
	MeanThroughputClass uint32
}

// WDSRuntimeSettings holds active packet-data profile and network settings.
type WDSRuntimeSettings struct {
	ProfileID           WDSProfileID
	ProfileIDKnown      bool
	ProfileName         string
	ProfileNameKnown    bool
	PDPType             WDSPDPType
	PDPTypeKnown        bool
	APN                 string
	APNKnown            bool
	Username            string
	UsernameKnown       bool
	Authentication      WDSAuthenticationMask
	AuthenticationKnown bool
	UMTSGrantedQoS      WDSUMTSGrantedQoS
	UMTSGrantedQoSKnown bool
	GPRSGrantedQoS      WDSGPRSGrantedQoS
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
	IPFamily                 WDSIPFamily
	IMCN                     bool
	ExtendedTechnology       WDSExtendedTechnologyPreference
	ExtendedTechnologyKnown  bool
	OperatorReservedPCO      WDSOperatorReservedPCO
	OperatorReservedPCOKnown bool
}
