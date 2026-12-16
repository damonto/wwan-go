package qcom

import (
	"encoding/binary"
	"errors"
	"fmt"
	"slices"

	"github.com/damonto/wwan-go/qcom/tlv"
)

// MarshalBinary encodes QMI Voice USSD data.
func (d VoiceUSSDData) MarshalBinary() ([]byte, error) {
	if len(d.Data) == 0 {
		return nil, errors.New("USSD data is empty")
	}
	if len(d.Data) > voiceUSSDDataMax {
		return nil, fmt.Errorf("USSD data length %d exceeds %d", len(d.Data), voiceUSSDDataMax)
	}
	if d.Encoding < VoiceUSSDEncodingASCII || d.Encoding > VoiceUSSDEncodingUCS2 {
		return nil, fmt.Errorf("USSD encoding 0x%02X is invalid", d.Encoding)
	}
	value := []byte{byte(d.Encoding), byte(len(d.Data))}
	return append(value, d.Data...), nil
}

// UnmarshalBinary decodes QMI Voice USSD data.
func (d *VoiceUSSDData) UnmarshalBinary(value []byte) error {
	if len(value) < 2 {
		return errors.New("parsing QMI Voice USSD data: header is truncated")
	}
	encoding := VoiceUSSDEncoding(value[0])
	if encoding < VoiceUSSDEncodingASCII || encoding > VoiceUSSDEncodingUCS2 {
		return fmt.Errorf("parsing QMI Voice USSD data: encoding 0x%02X is invalid", value[0])
	}
	length := int(value[1])
	if length > voiceUSSDDataMax || len(value) != 2+length {
		return fmt.Errorf("parsing QMI Voice USSD data: value length %d, want %d", len(value), 2+length)
	}
	*d = VoiceUSSDData{Encoding: encoding, Data: slices.Clone(value[2:])}
	return nil
}

// UnmarshalTLVs decodes a QMI Voice USSD response.
func (r *VoiceUSSDResult) UnmarshalTLVs(tlvs tlv.TLVs) error {
	var result VoiceUSSDResult
	if value, ok := tlv.Value(tlvs, 0x10); ok {
		if len(value) != 2 {
			return fmt.Errorf("parsing QMI Voice USSD response: failure cause TLV length %d, want 2", len(value))
		}
		result.FailureCause = binary.LittleEndian.Uint16(value)
		result.FailureCauseKnown = true
	}
	if value, ok := tlv.Value(tlvs, 0x11); ok {
		if err := result.Alpha.UnmarshalBinary(value); err != nil {
			return fmt.Errorf("parsing QMI Voice USSD response: %w", err)
		}
		result.AlphaKnown = true
	}
	if value, ok := tlv.Value(tlvs, 0x12); ok {
		var data VoiceUSSDData
		if err := data.UnmarshalBinary(value); err != nil {
			return err
		}
		result.Data = data
		result.DataKnown = true
	}
	if value, ok := tlv.Value(tlvs, 0x13); ok {
		if len(value) != 1 {
			return fmt.Errorf("parsing QMI Voice USSD response: call-control result TLV length %d, want 1", len(value))
		}
		result.CallControlResult = VoiceCallControlResultType(value[0])
		result.CallControlResultKnown = true
	}
	if value, ok := tlv.Value(tlvs, 0x14); ok {
		if len(value) != 1 {
			return fmt.Errorf("parsing QMI Voice USSD response: call ID TLV length %d, want 1", len(value))
		}
		result.CallID = value[0]
		result.CallIDKnown = true
	}
	if value, ok := tlv.Value(tlvs, 0x15); ok {
		if len(value) != 1 {
			return fmt.Errorf("parsing QMI Voice USSD response: supplementary service TLV length %d, want 1", len(value))
		}
		result.CallControlSupplementaryService = VoiceSupplementaryServiceType(value[0])
		result.CallControlSupplementaryServiceKnown = true
	}
	if value, ok := tlv.Value(tlvs, 0x16); ok {
		utf16Value, err := decodeVoiceUint16Array(value, false)
		if err != nil {
			return fmt.Errorf("parsing QMI Voice USSD response: UTF-16 data: %w", err)
		}
		result.UTF16 = utf16Value
	}
	if value, ok := tlv.Value(tlvs, 0x18); ok {
		if len(value) != 2 {
			return fmt.Errorf("parsing QMI Voice USSD response: SIP error TLV length %d, want 2", len(value))
		}
		result.SIPErrorCode = binary.LittleEndian.Uint16(value)
		result.SIPErrorCodeKnown = true
	}
	*r = result
	return nil
}

// UnmarshalTLVs decodes a QMI Voice USSD indication.
func (e *VoiceUSSDEvent) UnmarshalTLVs(tlvs tlv.TLVs) error {
	value, ok := tlv.Value(tlvs, 0x01)
	if !ok || len(value) != 1 {
		return errors.New("parsing QMI Voice USSD indication: action TLV missing")
	}
	event := VoiceUSSDEvent{Action: VoiceUSSDAction(value[0])}
	if value, ok := tlv.Value(tlvs, 0x10); ok {
		var data VoiceUSSDData
		if err := data.UnmarshalBinary(value); err != nil {
			return err
		}
		event.Data = data
		event.DataKnown = true
	}
	if value, ok := tlv.Value(tlvs, 0x11); ok {
		utf16Value, err := decodeVoiceUint16Array(value, false)
		if err != nil {
			return fmt.Errorf("parsing QMI Voice USSD indication: UTF-16 data: %w", err)
		}
		event.UTF16 = utf16Value
	}
	if value, ok := tlv.Value(tlvs, 0x12); ok {
		failureText, err := decodeVoiceUint16Array(value, true)
		if err != nil {
			return fmt.Errorf("parsing QMI Voice USSD indication: failure text: %w", err)
		}
		event.FailureCauseText = failureText
	}
	if value, ok := tlv.Value(tlvs, 0x13); ok {
		if len(value) != 2 {
			return fmt.Errorf("parsing QMI Voice USSD indication: SIP error TLV length %d, want 2", len(value))
		}
		event.SIPErrorCode = binary.LittleEndian.Uint16(value)
		event.SIPErrorCodeKnown = true
	}
	*e = event
	return nil
}

func decodeVoiceUint16Array(value []byte, length16 bool) ([]uint16, error) {
	prefix := 1
	if length16 {
		prefix = 2
	}
	if len(value) < prefix {
		return nil, errors.New("length is truncated")
	}
	var count int
	if length16 {
		count = int(binary.LittleEndian.Uint16(value[:2]))
	} else {
		count = int(value[0])
	}
	value = value[prefix:]
	if len(value) != count*2 {
		return nil, fmt.Errorf("value length %d, want %d", len(value), count*2)
	}
	out := make([]uint16, count)
	for i := range count {
		out[i] = binary.LittleEndian.Uint16(value[i*2 : i*2+2])
	}
	return out, nil
}

func (a VoiceAlphaIdentifier) MarshalBinary() ([]byte, error) {
	if a.Encoding != VoiceAlphaEncodingGSM && a.Encoding != VoiceAlphaEncodingUCS2 {
		return nil, fmt.Errorf("alpha identifier encoding %d is unsupported", a.Encoding)
	}
	if len(a.Data) > 0xff {
		return nil, fmt.Errorf("alpha identifier length %d exceeds 255", len(a.Data))
	}
	return append([]byte{byte(a.Encoding), byte(len(a.Data))}, a.Data...), nil
}

func (a *VoiceAlphaIdentifier) UnmarshalBinary(value []byte) error {
	if len(value) < 2 {
		return errors.New("alpha identifier header is truncated")
	}
	encoding := VoiceAlphaEncoding(value[0])
	if encoding != VoiceAlphaEncodingGSM && encoding != VoiceAlphaEncodingUCS2 {
		return fmt.Errorf("alpha identifier encoding %d is unsupported", encoding)
	}
	length := int(value[1])
	if len(value) != 2+length {
		return fmt.Errorf("alpha identifier length %d, want %d", len(value), 2+length)
	}
	*a = VoiceAlphaIdentifier{Encoding: encoding, Data: slices.Clone(value[2:])}
	return nil
}
