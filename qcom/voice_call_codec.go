package qcom

import (
	"encoding/binary"
	"errors"
	"fmt"
	"unicode/utf16"

	"github.com/damonto/wwan-go/qcom/tlv"
)

// UnmarshalTLVs parses a Get All Call Info response.
func (c *VoiceCalls) UnmarshalTLVs(tlvs tlv.TLVs) error {
	return c.unmarshalTLVs(tlvs, 0x10, 0x11)
}

func (c *VoiceCalls) unmarshalTLVs(tlvs tlv.TLVs, callsTLV, numbersTLV byte) error {
	value, ok := tlv.Value(tlvs, callsTLV)
	if !ok {
		*c = nil
		return nil
	}
	if len(value) < 1 {
		return errors.New("parsing QMI Voice calls: call count is missing")
	}
	count := int(value[0])
	want := 1 + count*7
	if count > voiceCallInfoMax || len(value) != want {
		return fmt.Errorf("parsing QMI Voice calls: call table length %d, want %d", len(value), want)
	}
	calls := make(VoiceCalls, 0, count)
	byID := make(map[uint8]int, count)
	for i := range count {
		offset := 1 + i*7
		call := VoiceCall{
			ID:         value[offset],
			State:      VoiceCallState(value[offset+1]),
			Type:       VoiceCallType(value[offset+2]),
			Direction:  VoiceCallDirection(value[offset+3]),
			Mode:       VoiceCallMode(value[offset+4]),
			Multiparty: value[offset+5] == 1,
			ALS:        VoiceALS(value[offset+6]),
		}
		byID[call.ID] = len(calls)
		calls = append(calls, call)
	}

	numbers, ok := tlv.Value(tlvs, numbersTLV)
	if ok {
		if len(numbers) < 1 {
			return errors.New("parsing QMI Voice calls: remote number count is missing")
		}
		numberCount := int(numbers[0])
		if numberCount > voiceCallInfoMax {
			return errors.New("parsing QMI Voice calls: remote number count exceeds protocol maximum")
		}
		numbers = numbers[1:]
		for range numberCount {
			if len(numbers) < 3 {
				return errors.New("parsing QMI Voice calls: remote number header is truncated")
			}
			callID := numbers[0]
			presentation := VoicePresentation(numbers[1])
			length := int(numbers[2])
			numbers = numbers[3:]
			if length > voiceNumberMax || len(numbers) < length {
				return errors.New("parsing QMI Voice calls: remote number data is truncated")
			}
			if index, found := byID[callID]; found {
				calls[index].Presentation = presentation
				calls[index].PresentationKnown = true
				calls[index].Number = string(numbers[:length])
				calls[index].NumberKnown = true
			}
			numbers = numbers[length:]
		}
		if len(numbers) != 0 {
			return errors.New("parsing QMI Voice calls: remote numbers contain trailing data")
		}
	}
	detailTLVs := voiceCallDetailTLVs{
		name:      0x12,
		endReason: 0x18,
		audio:     0x1F,
		video:     0x20,
		sipURI:    0x22,
		ipName:    0x27,
		endText:   0x28,
		sipError:  0x2A,
		rtt:       0x2E,
	}
	if callsTLV == 0x01 {
		detailTLVs = voiceCallDetailTLVs{
			name:      0x11,
			endReason: 0x14,
			audio:     0x1B,
			video:     0x1C,
			sipURI:    0x1E,
			ipName:    0x2D,
			endText:   0x2E,
			namePI:    0x2F,
			secure:    0x32,
			sipError:  0x33,
			rtt:       0x38,
		}
	}
	if err := calls.unmarshalDetails(tlvs, byID, detailTLVs); err != nil {
		return err
	}
	*c = calls
	return nil
}

// UnmarshalTLVs parses a Get Call Info response.
func (c *VoiceCall) UnmarshalTLVs(tlvs tlv.TLVs) error {
	value, ok := tlv.Value(tlvs, 0x10)
	if !ok || len(value) != 5 {
		return errors.New("parsing QMI Voice call info: call TLV missing or malformed")
	}
	call := VoiceCall{
		ID:        value[0],
		State:     VoiceCallState(value[1]),
		Type:      VoiceCallType(value[2]),
		Direction: VoiceCallDirection(value[3]),
		Mode:      VoiceCallMode(value[4]),
	}
	if value, ok := tlv.Value(tlvs, 0x11); ok {
		if len(value) < 2 {
			return errors.New("parsing QMI Voice call info: remote number header is truncated")
		}
		length := int(value[1])
		if length > voiceNumberMax || len(value) != 2+length {
			return errors.New("parsing QMI Voice call info: remote number is truncated")
		}
		call.Presentation = VoicePresentation(value[0])
		call.PresentationKnown = true
		call.Number = string(value[2:])
		call.NumberKnown = true
	}
	if value, ok := tlv.Value(tlvs, 0x13); ok {
		if len(value) != 1 {
			return fmt.Errorf("parsing QMI Voice call privacy: TLV length %d, want 1", len(value))
		}
		call.Privacy = VoicePrivacy(value[0])
		call.PrivacyKnown = true
	}
	if value, ok := tlv.Value(tlvs, 0x15); ok {
		if err := decodeVoiceSingleCallerName(value, &call); err != nil {
			return fmt.Errorf("parsing QMI Voice call name: %w", err)
		}
	}
	attributeFields := []struct {
		kind  byte
		apply func(VoiceCallAttribute)
	}{
		{kind: 0x1C, apply: func(value VoiceCallAttribute) {
			call.AudioAttributes = value
			call.AudioAttributesKnown = true
		}},
		{kind: 0x1D, apply: func(value VoiceCallAttribute) {
			call.VideoAttributes = value
			call.VideoAttributesKnown = true
		}},
	}
	for _, field := range attributeFields {
		if value, ok := tlv.Value(tlvs, field.kind); ok {
			if len(value) != 8 {
				return fmt.Errorf("parsing QMI Voice call attributes: TLV 0x%02X length %d, want 8", field.kind, len(value))
			}
			field.apply(VoiceCallAttribute(binary.LittleEndian.Uint64(value)))
		}
	}
	if value, ok := tlv.Value(tlvs, 0x1F); ok {
		if len(value) > voiceSIPURIMax {
			return fmt.Errorf("parsing QMI Voice call SIP URI: length %d exceeds %d", len(value), voiceSIPURIMax)
		}
		call.SIPURI = string(value)
		call.SIPURIKnown = true
	}
	if value, ok := tlv.Value(tlvs, 0x20); ok {
		if len(value) != 1 {
			return fmt.Errorf("parsing QMI Voice call SRVCC state: TLV length %d, want 1", len(value))
		}
		call.SRVCC = value[0] != 0
		call.SRVCCKnown = true
	}
	if value, ok := tlv.Value(tlvs, 0x23); ok {
		name, err := decodeVoiceUint16Array(value, false)
		if err != nil {
			return fmt.Errorf("parsing QMI Voice IP caller name: %w", err)
		}
		call.CallerName = string(utf16.Decode(name))
		call.CallerNameKnown = true
		call.CallerNameCodingSchemeKnown = true
	}
	if value, ok := tlv.Value(tlvs, 0x24); ok {
		text, err := decodeVoiceUint16Array(value, false)
		if err != nil {
			return fmt.Errorf("parsing QMI Voice call end reason text: %w", err)
		}
		call.EndReasonText = text
	}
	if value, ok := tlv.Value(tlvs, 0x26); ok {
		if len(value) != 2 {
			return fmt.Errorf("parsing QMI Voice call SIP error: TLV length %d, want 2", len(value))
		}
		call.SIPErrorCode = binary.LittleEndian.Uint16(value)
		call.SIPErrorCodeKnown = true
	}
	if value, ok := tlv.Value(tlvs, 0x28); ok {
		if len(value) != 4 {
			return fmt.Errorf("parsing QMI Voice call RTT mode: TLV length %d, want 4", len(value))
		}
		call.RTTMode = VoiceRTTMode(binary.LittleEndian.Uint32(value))
		call.RTTModeKnown = true
	}
	*c = call
	return nil
}

type voiceCallDetailTLVs struct {
	name      byte
	endReason byte
	audio     byte
	video     byte
	sipURI    byte
	ipName    byte
	endText   byte
	namePI    byte
	secure    byte
	sipError  byte
	rtt       byte
}

func (c VoiceCalls) unmarshalDetails(tlvs tlv.TLVs, byID map[uint8]int, kinds voiceCallDetailTLVs) error {
	if value, ok := tlv.Value(tlvs, kinds.name); ok {
		if err := applyVoiceCallerNames(value, c, byID); err != nil {
			return fmt.Errorf("parsing QMI Voice caller names: %w", err)
		}
	}
	if value, ok := tlv.Value(tlvs, kinds.endReason); ok {
		if err := applyVoiceCallRecords(value, 3, c, byID, func(call *VoiceCall, record []byte) {
			call.EndReason = VoiceCallEndReason(binary.LittleEndian.Uint16(record[1:]))
			call.EndReasonKnown = true
		}); err != nil {
			return fmt.Errorf("parsing QMI Voice call end reasons: %w", err)
		}
	}
	attributeFields := []struct {
		kind  byte
		apply func(*VoiceCall, VoiceCallAttribute)
	}{
		{kind: kinds.audio, apply: func(call *VoiceCall, value VoiceCallAttribute) {
			call.AudioAttributes = value
			call.AudioAttributesKnown = true
		}},
		{kind: kinds.video, apply: func(call *VoiceCall, value VoiceCallAttribute) {
			call.VideoAttributes = value
			call.VideoAttributesKnown = true
		}},
	}
	for _, field := range attributeFields {
		if value, ok := tlv.Value(tlvs, field.kind); ok {
			if err := applyVoiceCallRecords(value, 9, c, byID, func(call *VoiceCall, record []byte) {
				field.apply(call, VoiceCallAttribute(binary.LittleEndian.Uint64(record[1:])))
			}); err != nil {
				return fmt.Errorf("parsing QMI Voice call attributes TLV 0x%02X: %w", field.kind, err)
			}
		}
	}
	if value, ok := tlv.Value(tlvs, kinds.sipURI); ok {
		if err := applyVoiceCallStrings(value, voiceSIPURIMax, c, byID, func(call *VoiceCall, value string) {
			call.SIPURI = value
			call.SIPURIKnown = true
		}); err != nil {
			return fmt.Errorf("parsing QMI Voice call SIP URIs: %w", err)
		}
	}
	if value, ok := tlv.Value(tlvs, kinds.ipName); ok {
		if err := applyVoiceCallUTF16(value, 128, c, byID, func(call *VoiceCall, value []uint16) {
			call.CallerName = string(utf16.Decode(value))
			call.CallerNameKnown = true
		}); err != nil {
			return fmt.Errorf("parsing QMI Voice IP caller names: %w", err)
		}
	}
	if kinds.namePI != 0 {
		if value, ok := tlv.Value(tlvs, kinds.namePI); ok {
			if err := applyVoiceCallRecords(value, 2, c, byID, func(call *VoiceCall, record []byte) {
				call.CallerNamePresentation = VoicePresentation(record[1])
				call.CallerNamePresentationKnown = true
			}); err != nil {
				return fmt.Errorf("parsing QMI Voice caller name presentations: %w", err)
			}
		}
	}
	if value, ok := tlv.Value(tlvs, kinds.endText); ok {
		if err := applyVoiceCallUTF16(value, 128, c, byID, func(call *VoiceCall, value []uint16) {
			call.EndReasonText = value
		}); err != nil {
			return fmt.Errorf("parsing QMI Voice call end reason text: %w", err)
		}
	}
	if kinds.secure != 0 {
		if value, ok := tlv.Value(tlvs, kinds.secure); ok {
			if err := applyVoiceCallRecords(value, 2, c, byID, func(call *VoiceCall, record []byte) {
				call.Secure = record[1] == 1
				call.SecureKnown = true
			}); err != nil {
				return fmt.Errorf("parsing QMI Voice secure calls: %w", err)
			}
		}
	}
	if value, ok := tlv.Value(tlvs, kinds.sipError); ok {
		if err := applyVoiceCallRecords(value, 3, c, byID, func(call *VoiceCall, record []byte) {
			call.SIPErrorCode = binary.LittleEndian.Uint16(record[1:])
			call.SIPErrorCodeKnown = true
		}); err != nil {
			return fmt.Errorf("parsing QMI Voice call SIP errors: %w", err)
		}
	}
	if value, ok := tlv.Value(tlvs, kinds.rtt); ok {
		if err := applyVoiceCallRecords(value, 5, c, byID, func(call *VoiceCall, record []byte) {
			call.RTTMode = VoiceRTTMode(binary.LittleEndian.Uint32(record[1:]))
			call.RTTModeKnown = true
		}); err != nil {
			return fmt.Errorf("parsing QMI Voice call RTT modes: %w", err)
		}
	}
	return nil
}

func applyVoiceCallRecords(value []byte, recordSize int, calls []VoiceCall, byID map[uint8]int, apply func(*VoiceCall, []byte)) error {
	if len(value) < 1 {
		return errors.New("record count is missing")
	}
	count := int(value[0])
	value = value[1:]
	if count > voiceCallInfoMax || len(value) != count*recordSize {
		return errors.New("records are truncated")
	}
	for range count {
		record := value[:recordSize]
		if index, ok := byID[record[0]]; ok {
			apply(&calls[index], record)
		}
		value = value[recordSize:]
	}
	return nil
}

func applyVoiceCallStrings(value []byte, maxLength int, calls []VoiceCall, byID map[uint8]int, apply func(*VoiceCall, string)) error {
	if len(value) < 1 {
		return errors.New("record count is missing")
	}
	count := int(value[0])
	value = value[1:]
	if count > voiceCallInfoMax {
		return errors.New("record count exceeds protocol maximum")
	}
	for range count {
		if len(value) < 2 {
			return errors.New("record header is truncated")
		}
		callID := value[0]
		length := int(value[1])
		value = value[2:]
		if length > maxLength || len(value) < length {
			return errors.New("record value is truncated")
		}
		if index, ok := byID[callID]; ok {
			apply(&calls[index], string(value[:length]))
		}
		value = value[length:]
	}
	if len(value) != 0 {
		return errors.New("records contain trailing data")
	}
	return nil
}

func applyVoiceCallUTF16(value []byte, maxLength int, calls []VoiceCall, byID map[uint8]int, apply func(*VoiceCall, []uint16)) error {
	if len(value) < 1 {
		return errors.New("record count is missing")
	}
	count := int(value[0])
	value = value[1:]
	if count > voiceCallInfoMax {
		return errors.New("record count exceeds protocol maximum")
	}
	for range count {
		if len(value) < 2 {
			return errors.New("record header is truncated")
		}
		callID := value[0]
		length := int(value[1])
		value = value[2:]
		if length > maxLength || len(value) < length*2 {
			return errors.New("record value is truncated")
		}
		text := make([]uint16, length)
		for i := range length {
			text[i] = binary.LittleEndian.Uint16(value[i*2:])
		}
		if index, ok := byID[callID]; ok {
			apply(&calls[index], text)
		}
		value = value[length*2:]
	}
	if len(value) != 0 {
		return errors.New("records contain trailing data")
	}
	return nil
}

func applyVoiceCallerNames(value []byte, calls []VoiceCall, byID map[uint8]int) error {
	if len(value) < 1 {
		return errors.New("record count is missing")
	}
	count := int(value[0])
	value = value[1:]
	if count > voiceCallInfoMax {
		return errors.New("record count exceeds protocol maximum")
	}
	for range count {
		if len(value) < 4 {
			return errors.New("record header is truncated")
		}
		callID := value[0]
		presentation := VoicePresentation(value[1])
		codingScheme := value[2]
		length := int(value[3])
		value = value[4:]
		if length > 182 || len(value) < length {
			return errors.New("record value is truncated")
		}
		if index, ok := byID[callID]; ok {
			call := &calls[index]
			call.CallerName = string(value[:length])
			call.CallerNameKnown = true
			call.CallerNamePresentation = presentation
			call.CallerNamePresentationKnown = true
			call.CallerNameCodingScheme = codingScheme
			call.CallerNameCodingSchemeKnown = true
		}
		value = value[length:]
	}
	if len(value) != 0 {
		return errors.New("records contain trailing data")
	}
	return nil
}

func decodeVoiceSingleCallerName(value []byte, call *VoiceCall) error {
	if len(value) < 3 {
		return errors.New("record header is truncated")
	}
	length := int(value[2])
	if length > 182 || len(value) != 3+length {
		return errors.New("record value is truncated")
	}
	call.CallerNamePresentation = VoicePresentation(value[0])
	call.CallerNamePresentationKnown = true
	call.CallerNameCodingScheme = value[1]
	call.CallerNameCodingSchemeKnown = true
	call.CallerName = string(value[3:])
	call.CallerNameKnown = true
	return nil
}
