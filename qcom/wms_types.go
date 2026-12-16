package qcom

import (
	"encoding/binary"
	"fmt"
)

// WMSStorage identifies a modem SMS store.
type WMSStorage uint8

const (
	WMSStorageUIM WMSStorage = iota
	WMSStorageNV
)

// WMSMessageFormat identifies the over-the-air representation of an SMS.
type WMSMessageFormat uint8

const (
	WMSMessageFormatCDMA           WMSMessageFormat = 0x00
	WMSMessageFormatGWPointToPoint WMSMessageFormat = 0x06
	WMSMessageFormatGWBroadcast    WMSMessageFormat = 0x07
	WMSMessageFormatMWI            WMSMessageFormat = 0x08
)

// WMSMessageMode selects the CDMA or 3GPP messaging domain.
type WMSMessageMode uint8

const (
	WMSMessageModeCDMA WMSMessageMode = iota
	WMSMessageModeGW
)

// WMSTag describes the read and delivery state of a stored SMS.
type WMSTag uint8

const (
	WMSTagMTRead WMSTag = iota
	WMSTagMTNotRead
	WMSTagMOSent
	WMSTagMONotSent
)

// WMSMessageProtocol identifies the network protocol used for an SMS ACK.
type WMSMessageProtocol uint8

const (
	WMSMessageProtocolCDMA WMSMessageProtocol = iota
	WMSMessageProtocolWCDMA
)

// WMSACKIndicator reports whether a transfer-route SMS requires an ACK.
type WMSACKIndicator uint8

const (
	WMSACKRequired WMSACKIndicator = iota
	WMSACKNotRequired
)

// WMSCDMAServiceOption selects the CDMA service option used for SMS delivery.
type WMSCDMAServiceOption uint8

const (
	WMSCDMAServiceOptionAuto WMSCDMAServiceOption = 0x00
	WMSCDMAServiceOption6    WMSCDMAServiceOption = 0x06
	WMSCDMAServiceOption14   WMSCDMAServiceOption = 0x0E
)

// WMSCDMAForceOnDC controls forced CDMA SMS delivery on a dedicated channel.
type WMSCDMAForceOnDC struct {
	Force         bool
	ServiceOption WMSCDMAServiceOption
}

// MarshalBinary encodes the force-on-dedicated-channel aggregate.
func (f WMSCDMAForceOnDC) MarshalBinary() ([]byte, error) {
	return []byte{boolByte(f.Force), byte(f.ServiceOption)}, nil
}

// UnmarshalBinary decodes the force-on-dedicated-channel aggregate.
func (f *WMSCDMAForceOnDC) UnmarshalBinary(value []byte) error {
	if len(value) != 2 {
		return fmt.Errorf("CDMA force-on-DC length %d, want 2", len(value))
	}
	*f = WMSCDMAForceOnDC{
		Force:         value[0] != 0,
		ServiceOption: WMSCDMAServiceOption(value[1]),
	}
	return nil
}

// WMSGSMCauseInfo contains the RP and TP causes returned by a 3GPP network.
type WMSGSMCauseInfo struct {
	RPCause uint16
	TPCause uint8
}

func (c WMSGSMCauseInfo) MarshalBinary() ([]byte, error) {
	value := binary.LittleEndian.AppendUint16(nil, c.RPCause)
	return append(value, c.TPCause), nil
}

func (c *WMSGSMCauseInfo) UnmarshalBinary(value []byte) error {
	if len(value) != 3 {
		return fmt.Errorf("GSM cause length %d, want 3", len(value))
	}
	*c = WMSGSMCauseInfo{RPCause: binary.LittleEndian.Uint16(value[:2]), TPCause: value[2]}
	return nil
}

// WMSDeliveryFailureType classifies a temporary or permanent send failure.
type WMSDeliveryFailureType uint8

const (
	WMSDeliveryFailureTemporary WMSDeliveryFailureType = iota
	WMSDeliveryFailurePermanent
)

// WMSDeliveryFailureCause identifies the condition that blocked SMS delivery.
type WMSDeliveryFailureCause uint8

const (
	WMSDeliveryBlockedByCallControl WMSDeliveryFailureCause = iota
	WMSDeliveryBlockedByVoiceOrDataCall
)

// WMSRejectCause contains a lower-layer reject type and cause value.
type WMSRejectCause struct {
	Type  uint32
	Value uint8
}

func (c WMSRejectCause) MarshalBinary() ([]byte, error) {
	value := binary.LittleEndian.AppendUint32(nil, c.Type)
	return append(value, c.Value), nil
}

func (c *WMSRejectCause) UnmarshalBinary(value []byte) error {
	if len(value) != 5 {
		return fmt.Errorf("reject cause length %d, want 5", len(value))
	}
	*c = WMSRejectCause{Type: binary.LittleEndian.Uint32(value[:4]), Value: value[4]}
	return nil
}

// WMSACK3GPP2Failure contains the CDMA failure information sent in a negative ACK.
type WMSACK3GPP2Failure struct {
	ErrorClass uint8
	CauseCode  uint8
}

// MarshalBinary encodes a CDMA negative-ACK failure.
func (f WMSACK3GPP2Failure) MarshalBinary() ([]byte, error) {
	return []byte{f.ErrorClass, f.CauseCode}, nil
}

// UnmarshalBinary decodes a CDMA negative-ACK failure.
func (f *WMSACK3GPP2Failure) UnmarshalBinary(value []byte) error {
	if len(value) != 2 {
		return fmt.Errorf("3GPP2 ACK failure length %d, want 2", len(value))
	}
	*f = WMSACK3GPP2Failure{ErrorClass: value[0], CauseCode: value[1]}
	return nil
}

// WMSACK3GPPFailure contains the GSM/UMTS failure information sent in a negative ACK.
type WMSACK3GPPFailure struct {
	RPCause uint8
	TPCause uint8
}

// MarshalBinary encodes a 3GPP negative-ACK failure.
func (f WMSACK3GPPFailure) MarshalBinary() ([]byte, error) {
	return []byte{f.RPCause, f.TPCause}, nil
}

// UnmarshalBinary decodes a 3GPP negative-ACK failure.
func (f *WMSACK3GPPFailure) UnmarshalBinary(value []byte) error {
	if len(value) != 2 {
		return fmt.Errorf("3GPP ACK failure length %d, want 2", len(value))
	}
	*f = WMSACK3GPPFailure{RPCause: value[0], TPCause: value[1]}
	return nil
}

// WMSACKFailureCause explains why the modem could not deliver a network ACK.
type WMSACKFailureCause uint8

const (
	WMSACKFailureNoNetworkResponse WMSACKFailureCause = iota
	WMSACKFailureNetworkReleasedLink
	WMSACKFailureNotSent
)

// WMSACKError preserves the QMI error and the optional modem ACK failure cause.
type WMSACKError struct {
	Err               error
	FailureCause      WMSACKFailureCause
	FailureCauseKnown bool
}

func (e *WMSACKError) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.FailureCauseKnown {
		return fmt.Sprintf("%v: ACK failure cause %d", e.Err, e.FailureCause)
	}
	return e.Err.Error()
}

func (e *WMSACKError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// WMSMessageReference identifies one SMS stored by the modem.
type WMSMessageReference struct {
	Storage WMSStorage
	Index   uint32
}

// MarshalBinary encodes a modem SMS storage reference.
func (r WMSMessageReference) MarshalBinary() ([]byte, error) {
	value := []byte{byte(r.Storage)}
	return binary.LittleEndian.AppendUint32(value, r.Index), nil
}

// UnmarshalBinary decodes a modem SMS storage reference.
func (r *WMSMessageReference) UnmarshalBinary(value []byte) error {
	if len(value) != 5 {
		return fmt.Errorf("WMS message reference length %d, want 5", len(value))
	}
	*r = WMSMessageReference{
		Storage: WMSStorage(value[0]),
		Index:   binary.LittleEndian.Uint32(value[1:5]),
	}
	return nil
}

// WMSRawMessage contains a raw CDMA or 3GPP SMS PDU.
type WMSRawMessage struct {
	Tag    WMSTag
	Format WMSMessageFormat
	Data   []byte
}

// WMSSendOptions controls optional WMS Raw Send fields.
type WMSSendOptions struct {
	ForceOnDC      *WMSCDMAForceOnDC
	SMSOnIMS       *bool
	FollowOnDC     bool
	LinkTimer      *uint8
	RetryMessageID *uint32
	CommandTPDU    *bool
}

// WMSSendResult contains the modem-assigned message ID and optional rejection
// details returned by WMS Raw Send.
type WMSSendResult struct {
	MessageID            uint16
	MessageIDKnown       bool
	CauseCode            uint16
	CauseCodeKnown       bool
	ErrorClass           uint8
	ErrorClassKnown      bool
	GSMCause             WMSGSMCauseInfo
	GSMCauseKnown        bool
	DeliveryFailure      WMSDeliveryFailureType
	DeliveryFailureKnown bool
	DeliveryCause        WMSDeliveryFailureCause
	DeliveryCauseKnown   bool
	CallControlAlphaID   []byte
	CallControlKnown     bool
	RejectCause          WMSRejectCause
	RejectCauseKnown     bool
	IMSRejectCause       uint16
	IMSRejectCauseKnown  bool
}

// WMSWriteRequest stores one raw SMS on the UIM or in modem NV storage.
type WMSWriteRequest struct {
	Storage WMSStorage
	Format  WMSMessageFormat
	Data    []byte
	Tag     *WMSTag
}

// WMSReadRequest selects one stored raw SMS.
type WMSReadRequest struct {
	Reference   WMSMessageReference
	MessageMode *WMSMessageMode
	SMSOnIMS    *bool
}

// WMSDeleteRequest deletes one or more stored messages. A nil Index deletes
// every message matching the remaining selectors.
type WMSDeleteRequest struct {
	Storage     WMSStorage
	Index       *uint32
	Tag         *WMSTag
	MessageMode *WMSMessageMode
}

// WMSListRequest selects messages in one modem store.
type WMSListRequest struct {
	Storage     WMSStorage
	Tag         *WMSTag
	MessageMode *WMSMessageMode
}

// WMSListedMessage is one entry returned by WMS List Messages.
type WMSListedMessage struct {
	Reference WMSMessageReference
	Tag       WMSTag
}

// WMSEventReportConfig selects WMS event-report indications. Nil fields are
// omitted so callers can update only the settings they own.
type WMSEventReportConfig struct {
	MTMessages       *bool
	CallControlInfo  *bool
	MessageWaiting   *bool
	LowerLayerErrors *bool
}

// WMSACKRequest acknowledges a transfer-route SMS.
type WMSACKRequest struct {
	TransactionID uint32
	Protocol      WMSMessageProtocol
	Success       bool
	Failure3GPP2  *WMSACK3GPP2Failure
	Failure3GPP   *WMSACK3GPPFailure
	SMSOnIMS      *bool
}

type wmsACKInfo struct {
	TransactionID uint32
	Protocol      WMSMessageProtocol
	Success       bool
}

func (ack wmsACKInfo) MarshalBinary() ([]byte, error) {
	value := binary.LittleEndian.AppendUint32(nil, ack.TransactionID)
	return append(value, byte(ack.Protocol), boolByte(ack.Success)), nil
}

func (ack *wmsACKInfo) UnmarshalBinary(value []byte) error {
	if len(value) != 6 {
		return fmt.Errorf("WMS ACK info length %d, want 6", len(value))
	}
	*ack = wmsACKInfo{
		TransactionID: binary.LittleEndian.Uint32(value[:4]),
		Protocol:      WMSMessageProtocol(value[4]),
		Success:       value[5] != 0,
	}
	return nil
}

// WMSETWSNotificationType identifies an ETWS primary or secondary notification.
type WMSETWSNotificationType uint8

const (
	WMSETWSNotificationPrimary WMSETWSNotificationType = iota
	WMSETWSNotificationSecondaryGSM
	WMSETWSNotificationSecondaryUMTS
)

// WMSPLMN identifies the network associated with an ETWS notification.
type WMSPLMN struct {
	MCC uint16
	MNC uint16
}

// WMSIncomingMessage is delivered for WMS Event Report MT-message events.
// Stored messages are read before delivery; ReadError preserves the original
// storage reference when the follow-up read fails.
type WMSIncomingMessage struct {
	Stored            bool
	Reference         WMSMessageReference
	Tag               WMSTag
	Format            WMSMessageFormat
	Data              []byte
	ACKIndicator      WMSACKIndicator
	ACKIndicatorKnown bool
	TransactionID     uint32
	SMSOnIMS          bool
	SMSOnIMSKnown     bool
	MessageMode       WMSMessageMode
	MessageModeKnown  bool
	ETWSNotification  WMSETWSNotificationType
	ETWSData          []byte
	ETWSKnown         bool
	ETWSPLMN          WMSPLMN
	ETWSPLMNKnown     bool
	SMSCAddress       string
	SMSCAddressKnown  bool
	ReadError         error
}

// WMSSMSCAddress is the SMS service-center address configured in EF-SMSP.
type WMSSMSCAddress struct {
	Type   string
	Digits string
}
