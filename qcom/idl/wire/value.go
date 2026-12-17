package wire

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"
)

func (c *Codec) take(n int) []byte {
	if c.err != nil {
		return nil
	}
	if c.decoding {
		if n > len(c.data) {
			c.err = io.ErrUnexpectedEOF
			return nil
		}
		b := c.data[:n]
		c.data = c.data[n:]
		return b
	}
	if n > math.MaxUint16-c.size {
		c.err = errTooLarge
		return nil
	}
	c.size += n
	start := len(c.data)
	c.data = append(c.data, make([]byte, n)...)
	return c.data[start:]
}

func (c *Codec) number(n int, v uint64) uint64 {
	b := c.take(n)
	if c.err != nil {
		return 0
	}
	if c.decoding {
		switch n {
		case 1:
			return uint64(b[0])
		case 2:
			return uint64(binary.LittleEndian.Uint16(b))
		case 4:
			return uint64(binary.LittleEndian.Uint32(b))
		case 8:
			return binary.LittleEndian.Uint64(b)
		}
	} else {
		switch n {
		case 1:
			b[0] = byte(v)
		case 2:
			binary.LittleEndian.PutUint16(b, uint16(v))
		case 4:
			binary.LittleEndian.PutUint32(b, uint32(v))
		case 8:
			binary.LittleEndian.PutUint64(b, v)
		}
	}
	return v
}

func Uint8[T ~uint8](v *T, c *Codec) {
	if x := c.number(1, uint64(*v)); c.decoding {
		*v = T(x)
	}
}

func Uint16[T ~uint16](v *T, c *Codec) {
	if x := c.number(2, uint64(*v)); c.decoding {
		*v = T(x)
	}
}

func Uint32[T ~uint32](v *T, c *Codec) {
	if x := c.number(4, uint64(*v)); c.decoding {
		*v = T(x)
	}
}

func Uint64[T ~uint64](v *T, c *Codec) {
	if x := c.number(8, uint64(*v)); c.decoding {
		*v = T(x)
	}
}

func Int8[T ~int8](v *T, c *Codec) {
	if x := c.number(1, uint64(*v)); c.decoding {
		*v = T(x)
	}
}

func Int16[T ~int16](v *T, c *Codec) {
	if x := c.number(2, uint64(*v)); c.decoding {
		*v = T(x)
	}
}

func Int32[T ~int32](v *T, c *Codec) {
	if x := c.number(4, uint64(*v)); c.decoding {
		*v = T(x)
	}
}

func Float32(v *float32, c *Codec) {
	if x := c.number(4, uint64(math.Float32bits(*v))); c.decoding {
		*v = math.Float32frombits(uint32(x))
	}
}

func Float64(v *float64, c *Codec) {
	if x := c.number(8, math.Float64bits(*v)); c.decoding {
		*v = math.Float64frombits(x)
	}
}

// A negative width means there is no count prefix. Its magnitude is the
// element width, so the count can be recovered from the TLV length.
func (c *Codec) count(width, limit, length int) int {
	n := uint64(length)
	if width < 0 {
		if c.decoding {
			if len(c.data)%(-width) != 0 {
				c.err = errors.New("partial array element")
				return 0
			}
			n = uint64(len(c.data) / (-width))
		}
	} else {
		n = c.number(width, n)
	}
	if c.err != nil {
		return 0
	}
	if n > uint64(limit) {
		c.err = fmt.Errorf("length %d exceeds %d", n, limit)
		return 0
	}
	// Every IDL element occupies at least one byte, including nested arrays.
	if c.decoding && n > uint64(len(c.data)) {
		c.err = io.ErrUnexpectedEOF
		return 0
	}
	return int(n)
}

func Length16(c *Codec, n, limit int) int { return c.count(2, limit, n) }

func Bytes(v *[]byte, c *Codec, n int) {
	b := c.take(n)
	if c.decoding {
		*v = slices.Clone(b)
	} else {
		copy(b, *v)
	}
}

func String(width, limit int) element[string] {
	return func(v *string, c *Codec) {
		n := c.count(width, limit, len(*v))
		b := c.take(n)
		if c.err != nil {
			return
		}
		if c.decoding {
			*v = string(b)
		} else {
			copy(b, *v)
		}
		if strings.IndexByte(*v, 0) >= 0 {
			c.err = errors.New("embedded NUL in QMI string")
		}
	}
}

func ByteArray(width, limit int) element[[]byte] {
	return func(v *[]byte, c *Codec) {
		n := c.count(width, limit, len(*v))
		if c.err == nil {
			Bytes(v, c, n)
		}
	}
}

func Array[T any](width, limit int, visit element[T]) element[[]T] {
	return func(v *[]T, c *Codec) {
		n := c.count(width, limit, len(*v))
		if c.err != nil {
			return
		}
		if c.decoding {
			*v = make([]T, n)
		}
		Elements(*v, c, visit)
	}
}

func Elements[T any](v []T, c *Codec, visit element[T]) {
	for i := range v {
		if c.err != nil {
			return
		}
		visit(&v[i], c)
	}
}
