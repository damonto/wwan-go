package qcom

import (
	"encoding/binary"
	"errors"
	"fmt"
	"slices"

	"github.com/damonto/wwan-go/qcom/tlv"
)

func encodeWMSRawMessage(format WMSMessageFormat, data []byte) ([]byte, error) {
	if len(data) > wmsMessageLengthMax {
		return nil, fmt.Errorf("encoding QMI WMS raw message: data length %d exceeds %d", len(data), wmsMessageLengthMax)
	}
	value := []byte{byte(format)}
	value = binary.LittleEndian.AppendUint16(value, uint16(len(data)))
	return append(value, data...), nil
}

func encodeWMSStoredRawMessage(storage WMSStorage, format WMSMessageFormat, data []byte) ([]byte, error) {
	raw, err := encodeWMSRawMessage(format, data)
	if err != nil {
		return nil, err
	}
	return append([]byte{byte(storage)}, raw...), nil
}

// MarshalBinary encodes the raw-message aggregate returned by QMI WMS.
func (m WMSRawMessage) MarshalBinary() ([]byte, error) {
	if len(m.Data) > wmsMessageLengthMax {
		return nil, fmt.Errorf("encoding QMI WMS raw message: data length %d exceeds %d", len(m.Data), wmsMessageLengthMax)
	}
	value := []byte{byte(m.Tag), byte(m.Format)}
	value = binary.LittleEndian.AppendUint16(value, uint16(len(m.Data)))
	return append(value, m.Data...), nil
}

// UnmarshalBinary decodes the raw-message aggregate returned by QMI WMS.
func (m *WMSRawMessage) UnmarshalBinary(value []byte) error {
	*m = WMSRawMessage{}
	if len(value) < 4 {
		return errors.New("parsing QMI WMS raw message: value is truncated")
	}
	length := int(binary.LittleEndian.Uint16(value[2:4]))
	if len(value) != 4+length {
		return fmt.Errorf("parsing QMI WMS raw message: value length %d, want %d", len(value), 4+length)
	}
	*m = WMSRawMessage{
		Tag:    WMSTag(value[0]),
		Format: WMSMessageFormat(value[1]),
		Data:   slices.Clone(value[4 : 4+length]),
	}
	return nil
}

func (r *WMSSendResult) unmarshalRawSendTLVs(tlvs tlv.TLVs) error {
	var result WMSSendResult
	if value, ok := tlv.Value(tlvs, 0x01); ok {
		if len(value) != 2 {
			return fmt.Errorf("parsing QMI WMS raw send response: message ID TLV length %d, want 2", len(value))
		}
		result.MessageID = binary.LittleEndian.Uint16(value)
		result.MessageIDKnown = true
	}
	if value, ok := tlv.Value(tlvs, 0x10); ok {
		if len(value) != 2 {
			return fmt.Errorf("parsing QMI WMS raw send response: CDMA cause TLV length %d, want 2", len(value))
		}
		result.CauseCode = binary.LittleEndian.Uint16(value)
		result.CauseCodeKnown = true
	}
	if value, ok := tlv.Value(tlvs, 0x11); ok {
		if len(value) != 1 {
			return fmt.Errorf("parsing QMI WMS raw send response: CDMA error class TLV length %d, want 1", len(value))
		}
		result.ErrorClass = value[0]
		result.ErrorClassKnown = true
	}
	if value, ok := tlv.Value(tlvs, 0x12); ok {
		if err := result.GSMCause.UnmarshalBinary(value); err != nil {
			return fmt.Errorf("parsing QMI WMS raw send response: %w", err)
		}
		result.GSMCauseKnown = true
	}
	if value, ok := tlv.Value(tlvs, 0x13); ok {
		if len(value) != 1 {
			return fmt.Errorf("parsing QMI WMS raw send response: delivery failure TLV length %d, want 1", len(value))
		}
		result.DeliveryFailure = WMSDeliveryFailureType(value[0])
		result.DeliveryFailureKnown = true
	}
	if value, ok := tlv.Value(tlvs, 0x14); ok {
		if err := decodeWMSDeliveryCause(&result, value); err != nil {
			return fmt.Errorf("parsing QMI WMS raw send response: %w", err)
		}
	}
	if value, ok := tlv.Value(tlvs, 0x15); ok {
		if err := decodeWMSCallControl(&result, value); err != nil {
			return fmt.Errorf("parsing QMI WMS raw send response: %w", err)
		}
	}
	if value, ok := tlv.Value(tlvs, 0x16); ok {
		if err := result.RejectCause.UnmarshalBinary(value); err != nil {
			return fmt.Errorf("parsing QMI WMS raw send response: %w", err)
		}
		result.RejectCauseKnown = true
	}
	if value, ok := tlv.Value(tlvs, 0x17); ok {
		if len(value) != 2 {
			return fmt.Errorf("parsing QMI WMS raw send response: IMS reject cause TLV length %d, want 2", len(value))
		}
		result.IMSRejectCause = binary.LittleEndian.Uint16(value)
		result.IMSRejectCauseKnown = true
	}
	*r = result
	return nil
}

type wmsRawSendResponse struct {
	Result WMSSendResult
}

func (r *wmsRawSendResponse) UnmarshalTLVs(tlvs tlv.TLVs) error {
	var result WMSSendResult
	if err := result.unmarshalRawSendTLVs(tlvs); err != nil {
		return err
	}
	*r = wmsRawSendResponse{Result: result}
	return nil
}

func decodeWMSDeliveryCause(result *WMSSendResult, value []byte) error {
	if len(value) != 1 {
		return fmt.Errorf("delivery failure cause TLV length %d, want 1", len(value))
	}
	cause := WMSDeliveryFailureCause(value[0])
	if cause > WMSDeliveryBlockedByVoiceOrDataCall {
		return fmt.Errorf("delivery failure cause %d is out of range", cause)
	}
	result.DeliveryCause = cause
	result.DeliveryCauseKnown = true
	return nil
}

func decodeWMSCallControl(result *WMSSendResult, value []byte) error {
	if len(value) == 0 {
		return errors.New("call-control alpha ID length is missing")
	}
	length := int(value[0])
	if len(value) != 1+length {
		return fmt.Errorf("call-control alpha ID value length %d, want %d", len(value), 1+length)
	}
	result.CallControlAlphaID = slices.Clone(value[1:])
	result.CallControlKnown = true
	return nil
}

func decodeWMSMessageList(storage WMSStorage, value []byte) ([]WMSListedMessage, error) {
	if len(value) < 4 {
		return nil, errors.New("parsing QMI WMS message list: count is truncated")
	}
	count := int(binary.LittleEndian.Uint32(value[:4]))
	value = value[4:]
	if len(value) != count*5 {
		return nil, fmt.Errorf("parsing QMI WMS message list: value length %d, want %d", len(value), count*5)
	}
	messages := make([]WMSListedMessage, 0, count)
	for i := range count {
		offset := i * 5
		messages = append(messages, WMSListedMessage{
			Reference: WMSMessageReference{
				Storage: storage,
				Index:   binary.LittleEndian.Uint32(value[offset : offset+4]),
			},
			Tag: WMSTag(value[offset+4]),
		})
	}
	return messages, nil
}

// UnmarshalTLVs parses a WMS event-report MT or ETWS message.
func (m *WMSIncomingMessage) UnmarshalTLVs(tlvs tlv.TLVs) error {
	*m = WMSIncomingMessage{}
	message := WMSIncomingMessage{}
	found := false
	// Transfer-route messages carry the ACK context. Prefer that TLV if a
	// modem includes both message variants in one indication.
	if value, ok := tlv.Value(tlvs, 0x11); ok {
		if len(value) < 8 {
			return errors.New("parsing QMI WMS transfer message: header is truncated")
		}
		length := int(binary.LittleEndian.Uint16(value[6:8]))
		if len(value) != 8+length {
			return fmt.Errorf("parsing QMI WMS transfer message: value length %d, want %d", len(value), 8+length)
		}
		found = true
		message.ACKIndicator = WMSACKIndicator(value[0])
		message.ACKIndicatorKnown = true
		message.TransactionID = binary.LittleEndian.Uint32(value[1:5])
		message.Format = WMSMessageFormat(value[5])
		message.Data = slices.Clone(value[8 : 8+length])
	} else if value, ok := tlv.Value(tlvs, 0x10); ok {
		if err := message.Reference.UnmarshalBinary(value); err != nil {
			return fmt.Errorf("parsing QMI WMS MT message: %w", err)
		}
		found = true
		message.Stored = true
	}
	if value, ok := tlv.Value(tlvs, 0x12); ok {
		if len(value) != 1 {
			return fmt.Errorf("parsing QMI WMS event report: message mode TLV length %d, want 1", len(value))
		}
		message.MessageMode = WMSMessageMode(value[0])
		message.MessageModeKnown = true
	}
	if value, ok := tlv.Value(tlvs, 0x13); ok {
		if len(value) < 3 {
			return errors.New("parsing QMI WMS ETWS message: header is truncated")
		}
		length := int(binary.LittleEndian.Uint16(value[1:3]))
		if len(value) != 3+length {
			return fmt.Errorf("parsing QMI WMS ETWS message: value length %d, want %d", len(value), 3+length)
		}
		found = true
		message.ETWSNotification = WMSETWSNotificationType(value[0])
		message.ETWSData = slices.Clone(value[3:])
		message.ETWSKnown = true
	}
	if value, ok := tlv.Value(tlvs, 0x14); ok {
		if len(value) != 4 {
			return fmt.Errorf("parsing QMI WMS ETWS PLMN: TLV length %d, want 4", len(value))
		}
		message.ETWSPLMN = WMSPLMN{
			MCC: binary.LittleEndian.Uint16(value[:2]),
			MNC: binary.LittleEndian.Uint16(value[2:]),
		}
		message.ETWSPLMNKnown = true
	}
	if value, ok := tlv.Value(tlvs, 0x15); ok {
		message.SMSCAddress = string(value)
		message.SMSCAddressKnown = true
	}
	if value, ok := tlv.Value(tlvs, 0x16); ok {
		if len(value) != 1 {
			return fmt.Errorf("parsing QMI WMS event report: SMS on IMS TLV length %d, want 1", len(value))
		}
		message.SMSOnIMS = value[0] == 1
		message.SMSOnIMSKnown = true
	}
	if !found {
		return errors.New("parsing QMI WMS event report: MT or ETWS message TLV missing")
	}
	*m = message
	return nil
}

func (a WMSSMSCAddress) MarshalBinary() ([]byte, error) {
	if len(a.Type) != 3 {
		return nil, fmt.Errorf("SMSC address type length %d, want 3", len(a.Type))
	}
	if len(a.Digits) > 0xff {
		return nil, fmt.Errorf("SMSC address digit length %d exceeds 255", len(a.Digits))
	}
	value := append([]byte(a.Type), byte(len(a.Digits)))
	return append(value, a.Digits...), nil
}

func (a *WMSSMSCAddress) UnmarshalBinary(value []byte) error {
	if len(value) < 4 {
		return errors.New("SMSC address is truncated")
	}
	length := int(value[3])
	if len(value) != 4+length {
		return fmt.Errorf("SMSC address length %d, want %d", len(value), 4+length)
	}
	*a = WMSSMSCAddress{
		Type:   string(value[:3]),
		Digits: string(value[4 : 4+length]),
	}
	return nil
}
