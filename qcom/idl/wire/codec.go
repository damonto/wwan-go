// Package wire implements the operations used by generated QMI field lists.
// Each list is visited in IDL order for both encoding and decoding.
package wire

import (
	"errors"
	"fmt"
	"math"

	"github.com/damonto/wwan-go/qcom/tlv"
)

// DecodeResult reads the common aggregate outside a service message.
func DecodeResult(value []byte) (Response, error) {
	if len(value) != ResultSize {
		return Response{}, fmt.Errorf("QMI result length %d, want %d", len(value), ResultSize)
	}
	var result Response
	c := &Codec{decoding: true, data: value}
	ResponseFields(&result, c)
	return result, c.err
}

// Codec is scoped to one message. Aggregates share the enclosing TLV cursor.
type Codec struct {
	decoding       bool
	failedResponse bool
	values         tlv.TLVs
	input          [256]*tlv.TLV
	duplicate      [256]bool
	data           []byte
	size           int
	err            error
}

var errTooLarge = errors.New("QMI message exceeds 65535 bytes")

// Marshal visits the fields in the order declared by the service table.
func Marshal[T any](src *T, visit func(*T, *Codec)) (tlv.TLVs, error) {
	if src == nil {
		return nil, errors.New("nil QMI message")
	}
	c := new(Codec)
	visit(src, c)
	if c.err != nil {
		return nil, c.err
	}
	return c.values, nil
}

// Unmarshal replaces dst only after validating the complete message.
func Unmarshal[T any](dst *T, values tlv.TLVs, visit func(*T, *Codec)) error {
	if dst == nil {
		return errors.New("nil QMI message")
	}
	c := &Codec{decoding: true}
	for i := range values {
		t := &values[i]
		if int(t.Len) != len(t.Value) {
			return fmt.Errorf("TLV 0x%02X length mismatch", t.Type)
		}
		c.size += 3 + len(t.Value)
		if c.size > math.MaxUint16 {
			return errTooLarge
		}
		c.duplicate[t.Type] = c.input[t.Type] != nil
		c.input[t.Type] = t
	}
	var decoded T
	visit(&decoded, c)
	if c.err != nil {
		return c.err
	}
	for i, item := range c.input[:0x10] {
		if item != nil {
			return fmt.Errorf("unknown mandatory TLV 0x%02X", i)
		}
	}
	*dst = decoded
	return nil
}

// Response allows a failed response to omit other mandatory TLVs, as in
// qmi_idl_message_decode_v6. TLV 2 in a request is not a result.
func (c *Codec) Response() {
	if t := c.input[ResultTag]; t != nil {
		result, err := DecodeResult(t.Value)
		c.failedResponse = err == nil && result.Result != 0
	}
}

type element[T any] func(*T, *Codec)

func Optional[T any](c *Codec, tag byte, ptr **T, visit element[T]) {
	if c.err != nil {
		return
	}
	if c.decoding {
		if c.input[tag] == nil {
			return
		}
		*ptr = new(T)
	}
	if *ptr != nil {
		Required(c, tag, *ptr, visit)
	}
}

func Required[T any](c *Codec, tag byte, v *T, visit element[T]) {
	if c.err != nil {
		return
	}
	if c.decoding {
		t := c.input[tag]
		if t == nil {
			if !c.failedResponse {
				c.err = fmt.Errorf("missing TLV 0x%02X", tag)
			}
			return
		}
		if c.duplicate[tag] {
			c.err = fmt.Errorf("duplicate TLV 0x%02X", tag)
			return
		}
		c.input[tag] = nil
		c.data = t.Value
	} else {
		c.size += 3
		c.data = nil
	}
	visit(v, c)
	if c.err != nil {
		c.err = fmt.Errorf("TLV 0x%02X: %w", tag, c.err)
		return
	}
	if c.decoding {
		if len(c.data) != 0 {
			c.err = fmt.Errorf("TLV 0x%02X: %d trailing bytes", tag, len(c.data))
		}
		return
	}
	if c.size > math.MaxUint16 {
		c.err = errTooLarge
		return
	}
	c.values = append(c.values, tlv.TLV{Type: tag, Len: uint16(len(c.data)), Value: c.data})
}
