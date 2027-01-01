package wds

import "github.com/damonto/wwan-go/internal/enumtext"

var ipFamilyPreferenceLabels = enumtext.New(map[IPFamilyPreference]string{
	0:                  "default",
	IPFamilyPrefNonIP:  "non-ip",
	IPFamilyPrefIPv4:   "ipv4",
	IPFamilyPrefIPv6:   "ipv6",
	IPFamilyPrefUnspec: "unspecified",
})

func (pref IPFamilyPreference) String() string { return ipFamilyPreferenceLabels.Format(pref) }

// MarshalText encodes an IP family label or its decimal code if unlabelled.
func (pref IPFamilyPreference) MarshalText() ([]byte, error) { return []byte(pref.String()), nil }

// UnmarshalText reads an IP family label or a signed 8-bit decimal code.
func (pref *IPFamilyPreference) UnmarshalText(text []byte) error {
	return ipFamilyPreferenceLabels.ParseCode(text, pref)
}

// The labels follow the QmiWdsCallEndReason names in libqmi 1.39.1.
var callEndReasonLabels = enumtext.New(map[CallEndReason]string{
	CerUnspecified:                     "generic-unspecified",
	CerClientEnd:                       "generic-client-end",
	CerNoSrv:                           "generic-no-service",
	CerFade:                            "generic-fade",
	CerRelNormal:                       "generic-release-normal",
	CerAccInProg:                       "generic-access-attempt-in-progress",
	CerAccFail:                         "generic-access-failure",
	CerRedirOrHandoff:                  "generic-redirection-or-handoff",
	CerCloseInProgress:                 "generic-close-in-progress",
	CerAuthFailed:                      "generic-authentication-failed",
	CerInternalCallEnd:                 "generic-internal-error",
	CerCDMALock:                        "cdma-lock",
	CerIntercept:                       "cdma-intercept",
	CerReorder:                         "cdma-reorder",
	CerRelSoRej:                        "cdma-release-so-reject",
	CerIncomCall:                       "cdma-incoming-call",
	CerAlertStop:                       "cdma-alert-stop",
	CerActivation:                      "cdma-activation",
	CerMaxAccessProbe:                  "cdma-max-access-probes",
	CerCcsNotSuppByBs:                  "cdma-ccs-not-supported-by-bs",
	CerNoResponseFromBs:                "cdma-no-response-from-bs",
	CerRejectedByBs:                    "cdma-rejected-by-bs",
	CerIncompatible:                    "cdma-incompatible",
	CerAlreadyInTc:                     "cdma-already-in-tc",
	CerUserCallOrigDuringGPS:           "cdma-user-call-originated-during-gps",
	CerUserCallOrigDuringSMS:           "cdma-user-call-originated-during-sms",
	CerNoCDMASrv:                       "cdma-no-service",
	CerConfFailed:                      "gsm-wcdma-conference-failed",
	CerIncomRej:                        "gsm-wcdma-incoming-rejected",
	CerNoGWSrv:                         "gsm-wcdma-no-service",
	CerNetworkEnd:                      "gsm-wcdma-network-end",
	CerLlcSndcpFailure:                 "gsm-wcdma-llc-sndcp-failure",
	CerInsufficientResources:           "gsm-wcdma-insufficient-resources",
	CerOptionTempOoo:                   "gsm-wcdma-option-temporarily-out-of-order",
	CerNsapiAlreadyUsed:                "gsm-wcdma-nsapi-already-used",
	CerRegularDeactivation:             "gsm-wcdma-regular-deactivation",
	CerNetworkFailure:                  "gsm-wcdma-network-failure",
	CerUMTSReattachReq:                 "gsm-wcdma-reattach-required",
	CerProtocolError:                   "gsm-wcdma-protocol-error",
	CerOperatorDeterminedBarring:       "gsm-wcdma-operator-determined-barring",
	CerUnknownAPN:                      "gsm-wcdma-unknown-apn",
	CerUnknownPDP:                      "gsm-wcdma-unknown-pdp",
	CerGgsnReject:                      "gsm-wcdma-ggsn-reject",
	CerActivationReject:                "gsm-wcdma-activation-reject",
	CerOptionNotSupp:                   "gsm-wcdma-option-not-supported",
	CerOptionUnsubscribed:              "gsm-wcdma-option-unsubscribed",
	CerQosNotAccepted:                  "gsm-wcdma-qos-not-accepted",
	CerTftSemanticError:                "gsm-wcdma-tft-semantic-error",
	CerTftSyntaxError:                  "gsm-wcdma-tft-syntax-error",
	CerUnknownPDPContext:               "gsm-wcdma-unknown-pdp-context",
	CerFilterSemanticError:             "gsm-wcdma-filter-semantic-error",
	CerFilterSyntaxError:               "gsm-wcdma-filter-syntax-error",
	CerPDPWithoutActiveTft:             "gsm-wcdma-pdp-without-active-tft",
	CerInvalidTransactionID:            "gsm-wcdma-invalid-transaction-id",
	CerMessageIncorrectSemantic:        "gsm-wcdma-message-incorrect-semantic",
	CerInvalidMandatoryInfo:            "gsm-wcdma-invalid-mandatory-info",
	CerMessageTypeUnsupported:          "gsm-wcdma-message-type-unsupported",
	CerMsgTypeNoncompatibleState:       "gsm-wcdma-message-type-noncompatible-state",
	CerUnknownInfoElement:              "gsm-wcdma-unknown-info-element",
	CerConditionalIeError:              "gsm-wcdma-conditional-ie-error",
	CerMsgAndProtocolStateUncompatible: "gsm-wcdma-message-and-protocol-state-uncompatible",
	CerAPNTypeConflict:                 "gsm-wcdma-apn-type-conflict",
	CerNoGPRSContext:                   "gsm-wcdma-no-gprs-context",
	CerFeatureNotSupported:             "gsm-wcdma-feature-not-supported",
	CerCdGenOrBusy:                     "evdo-connection-deny-general-or-busy",
	CerCdBillOrAuth:                    "evdo-connection-deny-billing-or-authentication-failure",
	CerChgHdr:                          "evdo-hdr-change",
	CerExitHdr:                         "evdo-hdr-exit",
	CerHdrNoSession:                    "evdo-hdr-no-session",
	CerHdrOrigDuringGPSFix:             "evdo-hdr-origination-during-gps-fix",
	CerHdrCsTimeout:                    "evdo-hdr-connection-setup-timeout",
	CerHdrReleasedByCm:                 "evdo-hdr-released-by-cm",
})

func (reason CallEndReason) String() string { return callEndReasonLabels.Format(reason) }

// MarshalText encodes a call end reason label or its decimal code if unlabelled.
func (reason CallEndReason) MarshalText() ([]byte, error) { return []byte(reason.String()), nil }

// UnmarshalText reads a call end reason label or a signed 16-bit decimal code.
func (reason *CallEndReason) UnmarshalText(text []byte) error {
	return callEndReasonLabels.ParseCode(text, reason)
}

var verboseReasonTypeLabels = enumtext.New(map[VerboseCallEndReasonTypeEnum]string{
	VcerTypeUnspecified:        "unspecified",
	VcerTypeMobileIP:           "mip",
	VcerTypeInternal:           "internal",
	VcerTypeCallManagerDefined: "cm",
	VcerType3GPPSpecDefined:    "3gpp",
	VcerTypePpp:                "ppp",
	VcerTypeEhrpd:              "ehrpd",
	VcerTypeIPv6:               "ipv6",
	VcerTypeHandoff:            "handoff",
})

func (kind VerboseCallEndReasonTypeEnum) String() string {
	return verboseReasonTypeLabels.Format(kind)
}

// MarshalText encodes a reason type label or its decimal code if unlabelled.
func (kind VerboseCallEndReasonTypeEnum) MarshalText() ([]byte, error) {
	return []byte(kind.String()), nil
}

// UnmarshalText reads a reason type label or a signed 16-bit decimal code.
func (kind *VerboseCallEndReasonTypeEnum) UnmarshalText(text []byte) error {
	return verboseReasonTypeLabels.ParseCode(text, kind)
}
