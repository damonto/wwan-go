// Package enumtext encodes modem and QMI enumeration labels.
package enumtext

import (
	"bytes"
	"fmt"
	"maps"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type integer interface {
	~uint8 | ~int8 | ~int16 | ~uint32
}

// Labels translates between enumeration values and canonical names.
type Labels[Enum integer] struct {
	byValue map[Enum]string
	byText  map[string]Enum
}

// New snapshots the declared UTF-8 labels. It panics on invalid UTF-8 or
// labels that conflict after trimming, case folding, or decimal decoding.
func New[Enum integer](names map[Enum]string) Labels[Enum] {
	byText := make(map[string]Enum, len(names))
	for value, name := range names {
		if !utf8.ValidString(name) {
			panic(fmt.Sprintf("enumtext: invalid UTF-8 in %T label %q", value, name))
		}
		label := strings.TrimSpace(name)
		key := strings.Map(foldRune, label)
		if _, exists := byText[key]; exists {
			panic(fmt.Sprintf("enumtext: duplicate %T label %q", value, name))
		}
		if number, err := strconv.ParseInt(label, 10, 64); err == nil && int64(Enum(number)) == number && number != int64(value) {
			panic(fmt.Sprintf("enumtext: %T label %q conflicts with code %d", value, name, number))
		}
		byText[key] = value
		byText[label] = value
	}
	return Labels[Enum]{byValue: maps.Clone(names), byText: byText}
}

// SimpleFold visits equivalent runes in increasing order and then wraps to
// the smallest one. Using that rune as the key matches strings.EqualFold.
func foldRune(current rune) rune {
	for {
		next := unicode.SimpleFold(current)
		if next <= current {
			return next
		}
		current = next
	}
}

// Format returns the label or the decimal value of an unlabelled code.
func (labels Labels[Enum]) Format(value Enum) string {
	if label, ok := labels.byValue[value]; ok {
		return label
	}
	return strconv.FormatInt(int64(value), 10)
}

// MarshalLabel encodes a value from a closed set of labels.
func (labels Labels[Enum]) MarshalLabel(value Enum) ([]byte, error) {
	if label, ok := labels.byValue[value]; ok {
		return []byte(label), nil
	}
	return nil, fmt.Errorf("invalid %T value %d", value, value)
}

// ParseLabel accepts a label in any letter case with optional surrounding whitespace.
func (labels Labels[Enum]) ParseLabel(text []byte, dst *Enum) error {
	if labels.setLabel(bytes.TrimSpace(text), dst) {
		return nil
	}
	return fmt.Errorf("unknown %T label %q", *dst, text)
}

// ParseCode also accepts decimal codes representable by the wire type.
func (labels Labels[Enum]) ParseCode(text []byte, dst *Enum) error {
	label := bytes.TrimSpace(text)
	if labels.setLabel(label, dst) {
		return nil
	}
	number, err := strconv.ParseInt(string(label), 10, 64)
	if err != nil {
		return fmt.Errorf("decoding %T: %w", *dst, err)
	}
	value := Enum(number)
	if int64(value) != number {
		return fmt.Errorf("decoding %T value %d: %w", value, number, strconv.ErrRange)
	}
	*dst = value
	return nil
}

func (labels Labels[Enum]) setLabel(text []byte, dst *Enum) bool {
	value, ok := labels.byText[string(text)]
	if !ok && utf8.Valid(text) {
		value, ok = labels.byText[strings.Map(foldRune, string(text))]
	}
	if ok {
		*dst = value
	}
	return ok
}
