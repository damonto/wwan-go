package qcom

import (
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/damonto/wwan-go/qcom/tlv"
)

func validatePDCConfigurationType(configType PDCConfigurationType) error {
	switch configType {
	case PDCConfigurationPlatform, PDCConfigurationSoftware, PDCConfigurationDatabase:
		return nil
	default:
		return fmt.Errorf("configuration type 0x%X is unsupported", uint32(configType))
	}
}

// MarshalBinary encodes a QMI PDC configuration reference.
func (c PDCConfig) MarshalBinary() ([]byte, error) {
	if err := validatePDCConfigurationType(c.Type); err != nil {
		return nil, err
	}
	if len(c.ID) > pdcConfigIDMax {
		return nil, fmt.Errorf("configuration ID length %d exceeds %d", len(c.ID), pdcConfigIDMax)
	}
	value := binary.LittleEndian.AppendUint32(nil, uint32(c.Type))
	value = append(value, byte(len(c.ID)))
	value = append(value, c.ID...)
	return value, nil
}

// UnmarshalBinary decodes a QMI PDC configuration reference.
func (c *PDCConfig) UnmarshalBinary(value []byte) error {
	if len(value) < 5 {
		return errors.New("configuration type or ID length is truncated")
	}
	configType := PDCConfigurationType(binary.LittleEndian.Uint32(value[:4]))
	if err := validatePDCConfigurationType(configType); err != nil {
		return err
	}
	length := int(value[4])
	if length > pdcConfigIDMax {
		return fmt.Errorf("configuration ID length %d exceeds %d", length, pdcConfigIDMax)
	}
	if len(value) != 5+length {
		return fmt.Errorf("configuration value length %d, want %d", len(value), 5+length)
	}
	*c = PDCConfig{Type: configType, ID: slices.Clone(value[5:])}
	return nil
}

func decodePDCConfigList(value []byte) ([]PDCConfig, error) {
	if len(value) == 0 {
		return nil, errors.New("parsing QMI PDC configuration list: count is missing")
	}
	count := int(value[0])
	if count > pdcConfigListMax {
		return nil, fmt.Errorf("parsing QMI PDC configuration list: count %d exceeds %d", count, pdcConfigListMax)
	}
	configs := make([]PDCConfig, count)
	offset := 1
	for index := range count {
		if len(value)-offset < 5 {
			return nil, fmt.Errorf("parsing QMI PDC configuration list item %d: header is truncated", index)
		}
		length := int(value[offset+4])
		end := offset + 5 + length
		if end > len(value) {
			return nil, fmt.Errorf("parsing QMI PDC configuration list item %d: ID is truncated", index)
		}
		var config PDCConfig
		if err := config.UnmarshalBinary(value[offset:end]); err != nil {
			return nil, fmt.Errorf("parsing QMI PDC configuration list item %d: %w", index, err)
		}
		configs[index] = config
		offset = end
	}
	if offset != len(value) {
		return nil, fmt.Errorf("parsing QMI PDC configuration list: %d trailing bytes", len(value)-offset)
	}
	return configs, nil
}

// UnmarshalTLVs parses the common QMI PDC indication result and token.
func (r *PDCIndicationResult) UnmarshalTLVs(tlvs tlv.TLVs) error {
	*r = PDCIndicationResult{}
	value, ok := tlv.Value(tlvs, 0x01)
	if !ok {
		return errors.New("parsing QMI PDC indication: result TLV missing")
	}
	if len(value) != 2 {
		return fmt.Errorf("parsing QMI PDC indication: result TLV length %d, want 2", len(value))
	}
	r.Error = QMIError(binary.LittleEndian.Uint16(value))
	token, known, err := decodePDCIndicationToken(tlvs)
	if err != nil {
		return err
	}
	r.Token, r.TokenKnown = token, known
	return nil
}

func decodePDCIndicationToken(tlvs tlv.TLVs) (uint32, bool, error) {
	value, ok := tlv.Value(tlvs, 0x10)
	if !ok {
		return 0, false, nil
	}
	if len(value) != 4 {
		return 0, false, fmt.Errorf("parsing QMI PDC indication: token TLV length %d, want 4", len(value))
	}
	return binary.LittleEndian.Uint32(value), true, nil
}

func decodePDCUint32(value []byte) (uint32, error) {
	if len(value) != 4 {
		return 0, fmt.Errorf("uint32 TLV length %d, want 4", len(value))
	}
	return binary.LittleEndian.Uint32(value), nil
}

type pdcUTF16 string

func (t pdcUTF16) String() string {
	return string(t)
}

func (t pdcUTF16) MarshalBinary() ([]byte, error) {
	if !utf8.ValidString(string(t)) {
		return nil, errors.New("UTF-16 value is not valid UTF-8")
	}
	for _, r := range t {
		if r == 0 {
			return nil, errors.New("UTF-16 value contains a NUL character")
		}
	}
	codeUnits := utf16.Encode([]rune(t))
	if len(codeUnits) > pdcConfigPathMax {
		return nil, fmt.Errorf("UTF-16 value length %d exceeds %d", len(codeUnits), pdcConfigPathMax)
	}
	value := make([]byte, 0, len(codeUnits)*2)
	for _, codeUnit := range codeUnits {
		value = binary.LittleEndian.AppendUint16(value, codeUnit)
	}
	return value, nil
}

func (t *pdcUTF16) UnmarshalBinary(value []byte) error {
	if len(value)%2 != 0 {
		return fmt.Errorf("UTF-16 value has odd byte length %d", len(value))
	}
	count := len(value) / 2
	if count > pdcConfigPathMax {
		return fmt.Errorf("UTF-16 value length %d exceeds %d", count, pdcConfigPathMax)
	}
	codeUnits := make([]uint16, count)
	for index := range count {
		codeUnits[index] = binary.LittleEndian.Uint16(value[index*2 : index*2+2])
	}
	if len(codeUnits) > 0 && codeUnits[len(codeUnits)-1] == 0 {
		codeUnits = codeUnits[:len(codeUnits)-1]
	}
	for index := 0; index < len(codeUnits); index++ {
		codeUnit := codeUnits[index]
		if codeUnit == 0 {
			return errors.New("UTF-16 value contains an embedded NUL character")
		}
		switch {
		case codeUnit >= 0xd800 && codeUnit <= 0xdbff:
			if index+1 >= len(codeUnits) || codeUnits[index+1] < 0xdc00 || codeUnits[index+1] > 0xdfff {
				return fmt.Errorf("UTF-16 value contains an unpaired high surrogate at code unit %d", index)
			}
			index++
		case codeUnit >= 0xdc00 && codeUnit <= 0xdfff:
			return fmt.Errorf("UTF-16 value contains an unpaired low surrogate at code unit %d", index)
		}
	}
	*t = pdcUTF16(string(utf16.Decode(codeUnits)))
	return nil
}

func (t pdcUTF16) MarshalText() ([]byte, error) {
	if _, err := t.MarshalBinary(); err != nil {
		return nil, err
	}
	return []byte(t), nil
}

func (t *pdcUTF16) UnmarshalText(value []byte) error {
	if !utf8.Valid(value) {
		return errors.New("decoding UTF-16 text: value is not valid UTF-8")
	}
	decoded := pdcUTF16(string(value))
	if _, err := decoded.MarshalBinary(); err != nil {
		return err
	}
	*t = decoded
	return nil
}
