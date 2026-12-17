package qcom

import (
	"errors"
	"fmt"

	"github.com/damonto/wwan-go/qcom/idl/wds"
	"github.com/damonto/wwan-go/qcom/idl/wire"
	"github.com/damonto/wwan-go/qcom/tlv"
)

var (
	errNoResultTLV    = errors.New("no result TLV found")
	errShortResultTLV = errors.New("result TLV too short")
)

// ErrWDSIPv4Only reports that the network restricted a dual-stack WDS call to IPv4.
var ErrWDSIPv4Only = errors.New("WDS network allows IPv4 only")

// ErrWDSIPv6Only reports that the network restricted a dual-stack WDS call to IPv6.
var ErrWDSIPv6Only = errors.New("WDS network allows IPv6 only")

// QMIError represents QMI protocol errors as defined in libqmi
// These correspond to the "Error" field in QMI Result TLVs
type QMIError uint16

// WDSBindMuxDataPortError reports an error from the WDS mux binding command.
// Callers can use errors.As to distinguish bind compatibility failures from
// errors returned by later WDS operations.
type WDSBindMuxDataPortError struct {
	Err error
}

func (e *WDSBindMuxDataPortError) Error() string {
	return fmt.Sprintf("binding WDS mux data port: %v", e.Err)
}

func (e *WDSBindMuxDataPortError) Unwrap() error {
	return e.Err
}

var qmiErrorText = map[QMIError]string{
	QMIErrorNone:                        "no error",
	QMIErrorMalformedMessage:            "malformed message",
	QMIErrorNoMemory:                    "no memory",
	QMIErrorInternal:                    "internal error",
	QMIErrorAborted:                     "aborted",
	QMIErrorClientIDsExhausted:          "client IDs exhausted",
	QMIErrorUnabortableTransaction:      "unabortable transaction",
	QMIErrorInvalidClientID:             "invalid client ID",
	QMIErrorNoThresholdsProvided:        "no thresholds provided",
	QMIErrorInvalidHandle:               "invalid handle",
	QMIErrorInvalidProfile:              "invalid profile",
	QMIErrorInvalidPINID:                "invalid PIN ID",
	QMIErrorIncorrectPIN:                "incorrect PIN",
	QMIErrorNoNetworkFound:              "no network found",
	QMIErrorCallFailed:                  "call failed",
	QMIErrorOutOfCall:                   "out of call",
	QMIErrorNotProvisioned:              "not provisioned",
	QMIErrorMissingArgument:             "missing argument",
	QMIErrorArgumentTooLong:             "argument too long",
	QMIErrorInvalidTransactionID:        "invalid transaction ID",
	QMIErrorDeviceInUse:                 "device in use",
	QMIErrorNetworkUnsupported:          "network unsupported",
	QMIErrorDeviceUnsupported:           "device unsupported",
	QMIErrorNoEffect:                    "no effect",
	QMIErrorNoFreeProfile:               "no free profile",
	QMIErrorInvalidPDPType:              "invalid PDP type",
	QMIErrorInvalidTechnologyPreference: "invalid technology preference",
	QMIErrorInvalidProfileType:          "invalid profile type",
	QMIErrorInvalidServiceType:          "invalid service type",
	QMIErrorInvalidRegisterAction:       "invalid register action",
	QMIErrorInvalidPSAttachAction:       "invalid PS attach action",
	QMIErrorAuthenticationFailed:        "authentication failed",
	QMIErrorPINBlocked:                  "PIN blocked",
	QMIErrorPINAlwaysBlocked:            "PIN always blocked",
	QMIErrorUIMUninitialized:            "UIM uninitialized",
	QMIErrorMaximumQoSRequestsInUse:     "maximum QoS requests in use",
	QMIErrorIncorrectFlowFilter:         "incorrect flow filter",
	QMIErrorNetworkQoSUnaware:           "network QoS unaware",
	QMIErrorInvalidQoSID:                "invalid QoS ID",
	QMIErrorRequestedNumberUnsupported:  "requested number unsupported",
	QMIErrorInterfaceNotFound:           "interface not found",
	QMIErrorFlowSuspended:               "flow suspended",
	QMIErrorInvalidDataFormat:           "invalid data format",
	QMIErrorGeneralError:                "general error",
	QMIErrorUnknownError:                "unknown error",
	QMIErrorInvalidArgument:             "invalid argument",
	QMIErrorInvalidIndex:                "invalid index",
	QMIErrorNoEntry:                     "no entry",
	QMIErrorDeviceStorageFull:           "device storage full",
	QMIErrorDeviceNotReady:              "device not ready",
	QMIErrorNetworkNotReady:             "network not ready",
	QMIErrorWMSCauseCode:                "WMS cause code",
	QMIErrorWMSMessageNotSent:           "WMS message not sent",
	QMIErrorWMSMessageDeliveryFailure:   "WMS message delivery failure",
	QMIErrorWMSInvalidMessageID:         "WMS invalid message ID",
	QMIErrorWMSEncoding:                 "WMS encoding",
	QMIErrorAuthenticationLock:          "authentication lock",
	QMIErrorInvalidTransition:           "invalid transition",
	QMIErrorNotMcastInterface:           "not multicast interface",
	QMIErrorMaximumMcastRequestsInUse:   "maximum multicast requests in use",
	QMIErrorInvalidMcastHandle:          "invalid multicast handle",
	QMIErrorInvalidIPFamilyPreference:   "invalid IP family preference",
	QMIErrorSessionInactive:             "session inactive",
	QMIErrorSessionInvalid:              "session invalid",
	QMIErrorSessionOwnership:            "session ownership",
	QMIErrorInsufficientResources:       "insufficient resources",
	QMIErrorDisabled:                    "disabled",
	QMIErrorInvalidOperation:            "invalid operation",
	QMIErrorInvalidQMICommand:           "invalid QMI command",
	QMIErrorWMSTPDUType:                 "WMS TPDU type",
	QMIErrorWMSSMSCAddress:              "WMS SMSC address",
	QMIErrorInformationUnavailable:      "information unavailable",
	QMIErrorSegmentTooLong:              "segment too long",
	QMIErrorSegmentOrder:                "segment order",
	QMIErrorBundlingNotSupported:        "bundling not supported",
	QMIErrorOperationPartialFailure:     "operation partial failure",
	QMIErrorPolicyMismatch:              "policy mismatch",
	QMIErrorSIMFileNotFound:             "SIM file not found",
	QMIErrorExtendedInternal:            "extended internal error",
	QMIErrorAccessDenied:                "access denied",
	QMIErrorHardwareRestricted:          "hardware restricted",
	QMIErrorACKNotSent:                  "ACK not sent",
	QMIErrorInjectTimeout:               "inject timeout",
	QMIErrorIncompatibleState:           "incompatible state",
	QMIErrorFDNRestrict:                 "FDN restrict",
	QMIErrorSUPSFailureCase:             "SUPS failure case",
	QMIErrorNoRadio:                     "no radio",
	QMIErrorNotSupported:                "not supported",
	QMIErrorNoSubscription:              "no subscription",
	QMIErrorCardCallControlFailed:       "card call control failed",
	QMIErrorNetworkAborted:              "network aborted",
	QMIErrorMsgBlocked:                  "message blocked",
	QMIErrorInvalidSessionType:          "invalid session type",
	QMIErrorInvalidPbType:               "invalid phonebook type",
	QMIErrorNoSIM:                       "no SIM",
	QMIErrorPbNotReady:                  "phonebook not ready",
	QMIErrorPINRestriction:              "PIN restriction",
	QMIErrorPIN2Restriction:             "PIN2 restriction",
	QMIErrorPUKRestriction:              "PUK restriction",
	QMIErrorPUK2Restriction:             "PUK2 restriction",
	QMIErrorPbAccessRestricted:          "phonebook access restricted",
	QMIErrorPbDeleteInProgress:          "phonebook delete in progress",
	QMIErrorPbTextTooLong:               "phonebook text too long",
	QMIErrorPbNumberTooLong:             "phonebook number too long",
	QMIErrorPbHiddenKeyRestriction:      "phonebook hidden key restriction",
	QMIErrorPbNotAvailable:              "phonebook not available",
	QMIErrorDeviceMemoryError:           "device memory error",
	QMIErrorNoPermission:                "no permission",
	QMIErrorTooSoon:                     "too soon",
	QMIErrorTimeNotAcquired:             "time not acquired",
	QMIErrorOperationInProgress:         "operation in progress",
	QMIErrorFWWriteFailed:               "firmware write failed",
	QMIErrorFWInfoReadFailed:            "firmware info read failed",
	QMIErrorFWFileNotFound:              "firmware file not found",
	QMIErrorFWDirNotFound:               "firmware directory not found",
	QMIErrorFWAlreadyActivated:          "firmware already activated",
	QMIErrorFWCannotGenericImage:        "firmware cannot generic image",
	QMIErrorFWFileOpenFailed:            "firmware file open failed",
	QMIErrorFWUpdateDiscontinuousFrame:  "firmware update discontinuous frame",
	QMIErrorFWUpdateFailed:              "firmware update failed",
	QMIErrorCATEventRegistrationFailed:  "CAT event registration failed",
	QMIErrorCATInvalidTerminalResponse:  "CAT invalid terminal response",
	QMIErrorCATInvalidEnvelopeCommand:   "CAT invalid envelope command",
	QMIErrorCATEnvelopeCommandBusy:      "CAT envelope command busy",
	QMIErrorCATEnvelopeCommandFailed:    "CAT envelope command failed",
}

func (q QMIError) Error() string {
	if text, ok := qmiErrorText[q]; ok {
		return text
	}
	return fmt.Sprintf("QMI error %d", q)
}

// WDSStartNetworkError keeps modem call-end details attached to a QMI failure.
type WDSStartNetworkError struct {
	Err                     error
	CallEndReason           wds.CallEndReason
	HasCallEndReason        bool
	VerboseCallEndReason    WDSVerboseCallEndReason
	HasVerboseCallEndReason bool
}

func (e *WDSStartNetworkError) Error() string {
	if e == nil {
		return "<nil>"
	}

	msg := "start WDS network"
	if e.Err != nil {
		msg += ": " + e.Err.Error()
	}
	if e.HasCallEndReason {
		msg += fmt.Sprintf(": call end reason %s (%d)", e.CallEndReason, uint16(e.CallEndReason))
	}
	if e.HasVerboseCallEndReason {
		reason := e.VerboseCallEndReason
		msg += fmt.Sprintf(": verbose call end reason [%s] %s (%d,%d)",
			reason.Type,
			reason,
			uint16(reason.Type),
			reason.Reason,
		)
	}
	return msg
}

func (e *WDSStartNetworkError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// Is reports network address-family restrictions while preserving Err through Unwrap.
func (e *WDSStartNetworkError) Is(target error) bool {
	if e == nil || !e.HasVerboseCallEndReason || e.VerboseCallEndReason.Type != wds.VcerType3GPPSpecDefined {
		return false
	}
	switch target {
	case ErrWDSIPv4Only:
		return e.VerboseCallEndReason.Reason == wds.Vcer3GPPIPV4OnlyAllowed
	case ErrWDSIPv6Only:
		return e.VerboseCallEndReason.Reason == wds.Vcer3GPPIPV6OnlyAllowed
	default:
		return false
	}
}

func (r WDSVerboseCallEndReason) String() string {
	if text, ok := wdsVerboseCallEndReasonText[r]; ok {
		return text
	}
	return fmt.Sprintf("reason-%d", r.Reason)
}

var wdsVerboseCallEndReasonText = map[WDSVerboseCallEndReason]string{
	{Type: wds.VcerTypeInternal, Reason: wds.VcerInternalErrPDNIPv4CallDisallowed}:           "pdn-ipv4-call-disallowed",
	{Type: wds.VcerTypeInternal, Reason: wds.VcerInternalErrPDNIPv6CallDisallowed}:           "pdn-ipv6-call-disallowed",
	{Type: wds.VcerTypeInternal, Reason: wds.VcerInternalInternalCallAlreadyPresent}:         "call-already-present",
	{Type: wds.VcerTypeInternal, Reason: wds.VcerInternalIfaceInUse}:                         "interface-in-use",
	{Type: wds.VcerTypeInternal, Reason: wds.VcerInternalIfaceInUseCfgMatch}:                 "interface-in-use-config-match",
	{Type: wds.VcerType3GPPSpecDefined, Reason: wds.Vcer3GPPOperatorDeterminedBarring}:       "operator-determined-barring",
	{Type: wds.VcerType3GPPSpecDefined, Reason: wds.Vcer3GPPLlcSndcpFailure}:                 "llc-sndcp-failure",
	{Type: wds.VcerType3GPPSpecDefined, Reason: wds.Vcer3GPPInsufficientResources}:           "insufficient-resources",
	{Type: wds.VcerType3GPPSpecDefined, Reason: wds.Vcer3GPPUnknownAPN}:                      "unknown-apn",
	{Type: wds.VcerType3GPPSpecDefined, Reason: wds.Vcer3GPPUnknownPDP}:                      "unknown-pdp",
	{Type: wds.VcerType3GPPSpecDefined, Reason: wds.Vcer3GPPAuthFailed}:                      "authentication-failed",
	{Type: wds.VcerType3GPPSpecDefined, Reason: wds.Vcer3GPPGgsnReject}:                      "ggsn-reject",
	{Type: wds.VcerType3GPPSpecDefined, Reason: wds.Vcer3GPPActivationReject}:                "activation-reject",
	{Type: wds.VcerType3GPPSpecDefined, Reason: wds.Vcer3GPPOptionNotSupported}:              "option-not-supported",
	{Type: wds.VcerType3GPPSpecDefined, Reason: wds.Vcer3GPPOptionUnsubscribed}:              "option-unsubscribed",
	{Type: wds.VcerType3GPPSpecDefined, Reason: wds.Vcer3GPPOptionTempOoo}:                   "option-temporarily-out-of-order",
	{Type: wds.VcerType3GPPSpecDefined, Reason: wds.Vcer3GPPNsapiAlreadyUsed}:                "nsapi-already-used",
	{Type: wds.VcerType3GPPSpecDefined, Reason: wds.Vcer3GPPRegularDeactivation}:             "regular-deactivation",
	{Type: wds.VcerType3GPPSpecDefined, Reason: wds.Vcer3GPPQosNotAccepted}:                  "qos-not-accepted",
	{Type: wds.VcerType3GPPSpecDefined, Reason: wds.Vcer3GPPNetworkFailure}:                  "network-failure",
	{Type: wds.VcerType3GPPSpecDefined, Reason: wds.Vcer3GPPUMTSReactivationReq}:             "umts-reactivation-requested",
	{Type: wds.VcerType3GPPSpecDefined, Reason: wds.Vcer3GPPFeatureNotSupp}:                  "feature-not-supported",
	{Type: wds.VcerType3GPPSpecDefined, Reason: wds.Vcer3GPPTftSemanticError}:                "tft-semantic-error",
	{Type: wds.VcerType3GPPSpecDefined, Reason: wds.Vcer3GPPTftSytaxError}:                   "tft-syntax-error",
	{Type: wds.VcerType3GPPSpecDefined, Reason: wds.Vcer3GPPUnknownPDPContext}:               "unknown-pdp-context",
	{Type: wds.VcerType3GPPSpecDefined, Reason: wds.Vcer3GPPFilterSemanticError}:             "filter-semantic-error",
	{Type: wds.VcerType3GPPSpecDefined, Reason: wds.Vcer3GPPFilterSytaxError}:                "filter-syntax-error",
	{Type: wds.VcerType3GPPSpecDefined, Reason: wds.Vcer3GPPPDPWithoutActiveTft}:             "pdp-without-active-tft",
	{Type: wds.VcerType3GPPSpecDefined, Reason: wds.Vcer3GPPIPV4OnlyAllowed}:                 "pdn-type-ipv4-only-allowed",
	{Type: wds.VcerType3GPPSpecDefined, Reason: wds.Vcer3GPPIPV6OnlyAllowed}:                 "pdn-type-ipv6-only-allowed",
	{Type: wds.VcerType3GPPSpecDefined, Reason: wds.Vcer3GPPSingleAddrBearerOnly}:            "single-address-bearer-only",
	{Type: wds.VcerType3GPPSpecDefined, Reason: wds.Vcer3GPPInvalidTransactionID}:            "invalid-transaction-id",
	{Type: wds.VcerType3GPPSpecDefined, Reason: wds.Vcer3GPPMessageIncorrectSemantic}:        "message-incorrect-semantic",
	{Type: wds.VcerType3GPPSpecDefined, Reason: wds.Vcer3GPPInvalidMandatoryInfo}:            "invalid-mandatory-information",
	{Type: wds.VcerType3GPPSpecDefined, Reason: wds.Vcer3GPPMessageTypeUnsupported}:          "message-type-unsupported",
	{Type: wds.VcerType3GPPSpecDefined, Reason: wds.Vcer3GPPMsgTypeNoncompatibleState}:       "message-type-incompatible-state",
	{Type: wds.VcerType3GPPSpecDefined, Reason: wds.Vcer3GPPUnknownInfoElement}:              "unknown-information-element",
	{Type: wds.VcerType3GPPSpecDefined, Reason: wds.Vcer3GPPConditionalIeError}:              "conditional-information-error",
	{Type: wds.VcerType3GPPSpecDefined, Reason: wds.Vcer3GPPMsgAndProtocolStateUncompatible}: "message-protocol-state-mismatch",
	{Type: wds.VcerType3GPPSpecDefined, Reason: wds.Vcer3GPPProtocolError}:                   "protocol-error",
	{Type: wds.VcerType3GPPSpecDefined, Reason: wds.Vcer3GPPAPNTypeConflict}:                 "apn-type-conflict",
}

func ResultError(tlvs tlv.TLVs) error {
	item, ok := tlvs.Find(wire.ResultTag)
	if !ok {
		return errNoResultTLV
	}
	return ResultTLVError(item)
}

func ResultTLVError(item tlv.TLV) error {
	if len(item.Value) < wire.ResultSize {
		return fmt.Errorf("%w, expected %d bytes, got %d", errShortResultTLV, wire.ResultSize, len(item.Value))
	}
	result, err := wire.DecodeResult(item.Value)
	if err != nil {
		return err
	}
	if result.Result == uint16(QMIResultSuccess) {
		return nil
	}
	return QMIError(result.Error)
}
