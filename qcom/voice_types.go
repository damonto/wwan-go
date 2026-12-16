package qcom

// VoiceCallState is the current modem state of a voice call.
type VoiceCallState uint8

const (
	VoiceCallStateOriginating   VoiceCallState = 0x01
	VoiceCallStateIncoming      VoiceCallState = 0x02
	VoiceCallStateConversation  VoiceCallState = 0x03
	VoiceCallStateCCInProgress  VoiceCallState = 0x04
	VoiceCallStateAlerting      VoiceCallState = 0x05
	VoiceCallStateHold          VoiceCallState = 0x06
	VoiceCallStateWaiting       VoiceCallState = 0x07
	VoiceCallStateDisconnecting VoiceCallState = 0x08
	VoiceCallStateEnd           VoiceCallState = 0x09
	VoiceCallStateSetup         VoiceCallState = 0x0A
	VoiceCallStatePreAlerting   VoiceCallState = 0x0B
)

// VoiceCallType identifies the media and emergency class of a call.
type VoiceCallType uint8

const (
	VoiceCallTypeVoice            VoiceCallType = 0x00
	VoiceCallTypeVoiceForced      VoiceCallType = 0x01
	VoiceCallTypeVoiceIP          VoiceCallType = 0x02
	VoiceCallTypeVideo            VoiceCallType = 0x03
	VoiceCallTypeVideoShare       VoiceCallType = 0x04
	VoiceCallTypeTest             VoiceCallType = 0x05
	VoiceCallTypeOTAPA            VoiceCallType = 0x06
	VoiceCallTypeStandardOTASP    VoiceCallType = 0x07
	VoiceCallTypeNonstandardOTASP VoiceCallType = 0x08
	VoiceCallTypeEmergency        VoiceCallType = 0x09
	VoiceCallTypeSupplementary    VoiceCallType = 0x0A
	VoiceCallTypeEmergencyIP      VoiceCallType = 0x0B
	VoiceCallTypeECall            VoiceCallType = 0x0C
	VoiceCallTypeEmergencyVideo   VoiceCallType = 0x0D
)

// VoiceCallDirection identifies a mobile-originated or mobile-terminated call.
type VoiceCallDirection uint8

const (
	VoiceCallDirectionMO VoiceCallDirection = 0x01
	VoiceCallDirectionMT VoiceCallDirection = 0x02
)

// VoiceCallMode is the access technology carrying a voice call.
type VoiceCallMode uint8

const (
	VoiceCallModeNoService VoiceCallMode = iota
	VoiceCallModeCDMA
	VoiceCallModeGSM
	VoiceCallModeUMTS
	VoiceCallModeLTE
	VoiceCallModeTDSCDMA
	VoiceCallModeUnknown
	VoiceCallModeWLAN
	VoiceCallModeNR5G
)

// VoiceALS identifies the alternate-line-service line of a call.
type VoiceALS uint8

const (
	VoiceALSLine1 VoiceALS = iota
	VoiceALSLine2
)

// VoiceSubscription identifies the subscription bound to a Voice client.
type VoiceSubscription uint8

const (
	VoiceSubscriptionPrimary VoiceSubscription = iota
	VoiceSubscriptionSecondary
	VoiceSubscriptionTertiary
)

// VoicePresentation describes whether the remote party number may be shown.
type VoicePresentation uint8

const (
	VoicePresentationAllowed     VoicePresentation = 0x00
	VoicePresentationRestricted  VoicePresentation = 0x01
	VoicePresentationUnavailable VoicePresentation = 0x02
	VoicePresentationPayphone    VoicePresentation = 0x04
)

// VoiceCLIR selects temporary calling-line identification restriction.
type VoiceCLIR uint8

const (
	VoiceCLIRSuppression VoiceCLIR = 0x01
	VoiceCLIRInvocation  VoiceCLIR = 0x02
)

// VoiceIPPresentation controls number presentation for an IP call.
type VoiceIPPresentation uint32

const (
	VoiceIPPresentationAllowed VoiceIPPresentation = iota
	VoiceIPPresentationRestricted
)

// VoiceCallAttribute is a transmit/receive media-direction mask.
type VoiceCallAttribute uint64

const (
	VoiceCallAttributeTX VoiceCallAttribute = 1 << iota
	VoiceCallAttributeRX
)

// VoiceRTTMode selects real-time text for an IP call.
type VoiceRTTMode uint32

const (
	VoiceRTTDisabled VoiceRTTMode = iota
	VoiceRTTFull
)

// VoiceDialService selects the radio domain used to originate a call.
type VoiceDialService uint32

const (
	VoiceDialServiceAutomatic       VoiceDialService = 0x01
	VoiceDialServiceGSM             VoiceDialService = 0x02
	VoiceDialServiceWCDMA           VoiceDialService = 0x03
	VoiceDialServiceCDMAAutomatic   VoiceDialService = 0x04
	VoiceDialServiceGSMWCDMA        VoiceDialService = 0x05
	VoiceDialServiceLTE             VoiceDialService = 0x06
	VoiceDialServiceTDSCDMA         VoiceDialService = 0x07
	VoiceDialServiceGSMWCDMATDSCDMA VoiceDialService = 0x08
	VoiceDialServiceCSOnly          VoiceDialService = 0x09
	VoiceDialServicePSOnly          VoiceDialService = 0x0A
	VoiceDialServiceNR5G            VoiceDialService = 0x0B
)

// VoiceCall contains the stable, commonly used fields from QMI Voice call
// information and all-call-status messages.
type VoiceCall struct {
	ID                          uint8
	State                       VoiceCallState
	Type                        VoiceCallType
	Direction                   VoiceCallDirection
	Mode                        VoiceCallMode
	Multiparty                  bool
	ALS                         VoiceALS
	Number                      string
	NumberKnown                 bool
	Presentation                VoicePresentation
	PresentationKnown           bool
	CallerName                  string
	CallerNameKnown             bool
	CallerNamePresentation      VoicePresentation
	CallerNamePresentationKnown bool
	CallerNameCodingScheme      uint8
	CallerNameCodingSchemeKnown bool
	Privacy                     VoicePrivacy
	PrivacyKnown                bool
	EndReason                   VoiceCallEndReason
	EndReasonKnown              bool
	EndReasonText               []uint16
	SIPURI                      string
	SIPURIKnown                 bool
	SIPErrorCode                uint16
	SIPErrorCodeKnown           bool
	AudioAttributes             VoiceCallAttribute
	AudioAttributesKnown        bool
	VideoAttributes             VoiceCallAttribute
	VideoAttributesKnown        bool
	RTTMode                     VoiceRTTMode
	RTTModeKnown                bool
	Secure                      bool
	SecureKnown                 bool
	SRVCC                       bool
	SRVCCKnown                  bool
}

// VoiceCalls is a QMI Voice call table.
type VoiceCalls []VoiceCall

// VoiceCallEndReason is the modem-provided reason a call ended.
type VoiceCallEndReason uint16

// VoiceDialOptions controls optional fields of QMI Voice Dial Call.
type VoiceDialOptions struct {
	CallType          *VoiceCallType
	CLIR              *VoiceCLIR
	EmergencyCategory *uint8
	Service           *VoiceDialService
	AudioAttributes   *VoiceCallAttribute
	VideoAttributes   *VoiceCallAttribute
	Presentation      *VoiceIPPresentation
	CallPull          *bool
	CodecProfile      *uint8
	Secure            *bool
	RTTMode           *VoiceRTTMode
	OriginationNumber string
	Secondary         *bool
}

// VoiceAnswerOptions controls optional fields of QMI Voice Answer Call.
type VoiceAnswerOptions struct {
	CallType        *VoiceCallType
	AudioAttributes *VoiceCallAttribute
	VideoAttributes *VoiceCallAttribute
	Presentation    *VoiceIPPresentation
	Reject          bool
	RejectCause     *uint32
	SIPRejectCause  *uint16
	CodecProfile    *uint8
	RTTMode         *VoiceRTTMode
}

// VoiceIndicationConfig updates selected QMI Voice indication registrations.
// Nil fields are omitted so one caller does not overwrite unrelated settings.
type VoiceIndicationConfig struct {
	CallEvents                      *bool
	DTMFEvents                      *bool
	USSDEvents                      *bool
	SupplementaryNotificationEvents *bool
	SupplementaryResultEvents       *bool
	ModificationEvents              *bool
	HandoverEvents                  *bool
	SpeechEvents                    *bool
	PrivacyEvents                   *bool
	TTYEvents                       *bool
}

// VoiceManageOperation identifies an in-call supplementary operation.
type VoiceManageOperation uint8

const (
	VoiceManageReleaseHeldOrWaiting             VoiceManageOperation = 0x01
	VoiceManageReleaseActiveAcceptHeldOrWaiting VoiceManageOperation = 0x02
	VoiceManageHoldActiveAcceptWaitingOrHeld    VoiceManageOperation = 0x03
	VoiceManageHoldAllExceptSpecified           VoiceManageOperation = 0x04
	VoiceManageConference                       VoiceManageOperation = 0x05
	VoiceManageExplicitTransfer                 VoiceManageOperation = 0x06
	VoiceManageCCBSActivation                   VoiceManageOperation = 0x07
	VoiceManageEndAll                           VoiceManageOperation = 0x08
	VoiceManageReleaseSpecified                 VoiceManageOperation = 0x09
	VoiceManageLocalHold                        VoiceManageOperation = 0x0A
	VoiceManageLocalUnhold                      VoiceManageOperation = 0x0B
)

// VoiceManageRequest performs one in-call supplementary operation.
type VoiceManageRequest struct {
	Operation   VoiceManageOperation
	CallID      *uint8
	RejectCause *uint32
}

// VoiceDTMFOnLength selects a CDMA burst-DTMF pulse width.
type VoiceDTMFOnLength uint8

const (
	VoiceDTMFOn95ms VoiceDTMFOnLength = iota
	VoiceDTMFOn150ms
	VoiceDTMFOn200ms
	VoiceDTMFOn250ms
	VoiceDTMFOn300ms
	VoiceDTMFOn350ms
	VoiceDTMFOnSMS
)

// VoiceDTMFOffLength selects a CDMA burst-DTMF interdigit interval.
type VoiceDTMFOffLength uint8

const (
	VoiceDTMFOff60ms VoiceDTMFOffLength = iota
	VoiceDTMFOff100ms
	VoiceDTMFOff150ms
	VoiceDTMFOff200ms
)

// VoiceDTMFLengths configures a CDMA burst-DTMF sequence.
type VoiceDTMFLengths struct {
	On  VoiceDTMFOnLength
	Off VoiceDTMFOffLength
}

// VoiceDTMFEventType identifies a received or transmitted DTMF event.
type VoiceDTMFEventType uint8

const (
	VoiceDTMFEventReverseBurst    VoiceDTMFEventType = 0x00
	VoiceDTMFEventReverseStart    VoiceDTMFEventType = 0x01
	VoiceDTMFEventReverseStop     VoiceDTMFEventType = 0x03
	VoiceDTMFEventForwardBurst    VoiceDTMFEventType = 0x05
	VoiceDTMFEventForwardStart    VoiceDTMFEventType = 0x06
	VoiceDTMFEventForwardStop     VoiceDTMFEventType = 0x07
	VoiceDTMFEventIPIncomingStart VoiceDTMFEventType = 0x08
	VoiceDTMFEventIPIncomingStop  VoiceDTMFEventType = 0x09
)

// VoiceDTMFEvent contains one QMI Voice DTMF indication.
type VoiceDTMFEvent struct {
	CallID         uint8
	Type           VoiceDTMFEventType
	Digits         string
	OnLength       VoiceDTMFOnLength
	OnLengthKnown  bool
	OffLength      VoiceDTMFOffLength
	OffLengthKnown bool
	Volume         uint16
	VolumeKnown    bool
}

// VoiceUSSDEncoding identifies the coding scheme of a QMI USSD payload.
type VoiceUSSDEncoding uint8

const (
	VoiceUSSDEncodingASCII VoiceUSSDEncoding = 0x01
	VoiceUSSDEncoding8Bit  VoiceUSSDEncoding = 0x02
	VoiceUSSDEncodingUCS2  VoiceUSSDEncoding = 0x03
)

// VoiceUSSDData contains USSD bytes encoded according to Encoding.
type VoiceUSSDData struct {
	Encoding VoiceUSSDEncoding
	Data     []byte
}

// VoiceAlphaEncoding identifies the coding scheme of a network alpha identifier.
type VoiceAlphaEncoding uint8

const (
	VoiceAlphaEncodingGSM  VoiceAlphaEncoding = 0x01
	VoiceAlphaEncodingUCS2 VoiceAlphaEncoding = 0x02
)

// VoiceAlphaIdentifier contains network-provided display text.
type VoiceAlphaIdentifier struct {
	Encoding VoiceAlphaEncoding
	Data     []byte
}

// VoiceSupplementaryServiceType identifies a call-control supplementary result.
type VoiceSupplementaryServiceType uint8

const VoiceSupplementaryServiceUSSD VoiceSupplementaryServiceType = 0x07

// VoiceCallControlResultType identifies how SIM call control modified a USSD request.
type VoiceCallControlResultType uint8

const (
	VoiceCallControlResultVoice VoiceCallControlResultType = iota
	VoiceCallControlResultSupplementaryService
	VoiceCallControlResultUSSD
)

// VoiceUSSDResult contains optional network data returned synchronously by
// Originate USSD.
type VoiceUSSDResult struct {
	Data                                 VoiceUSSDData
	DataKnown                            bool
	UTF16                                []uint16
	FailureCause                         uint16
	FailureCauseKnown                    bool
	Alpha                                VoiceAlphaIdentifier
	AlphaKnown                           bool
	CallControlResult                    VoiceCallControlResultType
	CallControlResultKnown               bool
	CallID                               uint8
	CallIDKnown                          bool
	CallControlSupplementaryService      VoiceSupplementaryServiceType
	CallControlSupplementaryServiceKnown bool
	SIPErrorCode                         uint16
	SIPErrorCodeKnown                    bool
}

// VoiceUSSDAction reports whether the network expects another user response.
type VoiceUSSDAction uint8

const (
	VoiceUSSDActionNotRequired VoiceUSSDAction = 0x01
	VoiceUSSDActionRequired    VoiceUSSDAction = 0x02
)

// VoiceUSSDEvent is an unsolicited USSD notification or release.
type VoiceUSSDEvent struct {
	Released          bool
	Action            VoiceUSSDAction
	Data              VoiceUSSDData
	DataKnown         bool
	UTF16             []uint16
	FailureCauseText  []uint16
	SIPErrorCode      uint16
	SIPErrorCodeKnown bool
}
