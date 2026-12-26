//go:build linux

package controlproxy

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"unicode/utf16"

	"github.com/damonto/wwan-go/mbim"
)

const mbimMaxMessage = 2 << 20

var little = binary.LittleEndian

type mbimFrame []byte

func (f mbimFrame) kind() mbim.MessageType { return mbim.MessageType(little.Uint32(f)) }
func (f mbimFrame) tid() uint32            { return little.Uint32(f[8:]) }
func (f mbimFrame) service() [16]byte      { return [16]byte(f[20:36]) }
func (f mbimFrame) cid() uint32            { return little.Uint32(f[36:]) }

// commandData returns the information buffer from a validated COMMAND or COMMAND_DONE.
func (f mbimFrame) commandData() []byte { return f[48 : 48+little.Uint32(f[44:])] }

func readMBIMMessage(r io.Reader, parts mbimFragments) (mbimFrame, error) {
	for {
		f, err := readMBIMFrame(r)
		if err == io.EOF && len(parts) != 0 {
			return nil, io.ErrUnexpectedEOF
		}
		if err != nil {
			return nil, err
		}
		msg, err := parts.collect(f)
		if err != nil || msg != nil {
			return msg, err
		}
	}
}

func readMBIMFrame(r io.Reader) (mbimFrame, error) {
	var header [12]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return nil, err
	}
	n := little.Uint32(header[4:])
	if n < 12 || n > mbimMaxMessage {
		return nil, fmt.Errorf("invalid MBIM frame length %d", n)
	}
	f := make(mbimFrame, n)
	copy(f, header[:])
	_, err := io.ReadFull(r, f[12:])
	if err == io.EOF {
		err = io.ErrUnexpectedEOF
	}
	return f, err
}

func mbimHeader(kind mbim.MessageType, tid uint32, n int) mbimFrame {
	f := make(mbimFrame, n)
	little.PutUint32(f, uint32(kind))
	little.PutUint32(f[4:], uint32(n))
	little.PutUint32(f[8:], tid)
	return f
}

func mbimDone(kind mbim.MessageType, tid, status uint32) mbimFrame {
	f := mbimHeader(kind, tid, 16)
	little.PutUint32(f[12:], status)
	return f
}

func (f mbimFrame) reply(status mbim.Status, data []byte) mbimFrame {
	out := mbimHeader(mbim.MessageTypeCommandDone, f.tid(), 48+len(data))
	little.PutUint32(out[12:], 1)
	copy(out[20:40], f[20:40])
	little.PutUint32(out[40:], uint32(status))
	little.PutUint32(out[44:], uint32(len(data)))
	copy(out[48:], data)
	return out
}

func (f mbimFrame) proxyConfiguration() (mbim.ProxyConfigRequest, error) {
	if len(f) < 60 || f.kind() != mbim.MessageTypeCommand || f.service() != mbim.ServiceMbimProxyControl || f.cid() != mbim.CIDProxyControlConfiguration || little.Uint32(f[40:]) != uint32(mbim.CommandTypeSet) {
		return mbim.ProxyConfigRequest{}, errors.New("expected MBIM proxy configuration")
	}
	data := f.commandData()
	if len(data) < 12 {
		return mbim.ProxyConfigRequest{}, errors.New("truncated MBIM proxy configuration")
	}
	off, n := little.Uint32(data), little.Uint32(data[4:])
	if off < 12 || n == 0 || n%2 != 0 || uint64(off)+uint64(n) > uint64(len(data)) {
		return mbim.ProxyConfigRequest{}, errors.New("invalid MBIM proxy device path")
	}
	u := make([]uint16, n/2)
	for i := range u {
		u[i] = little.Uint16(data[int(off)+2*i:])
	}
	timeout := little.Uint32(data[8:])
	if timeout == 0 {
		return mbim.ProxyConfigRequest{}, errors.New("invalid MBIM proxy open timeout")
	}
	return mbim.ProxyConfigRequest{DevicePath: string(utf16.Decode(u)), Timeout: timeout}, nil
}

type mbimFragmentKey struct {
	kind mbim.MessageType
	tid  uint32
}
type mbimFragments map[mbimFragmentKey]mbimFrame

// collect reconstructs a logical message before interpreting service headers.
func (parts mbimFragments) collect(f mbimFrame) (mbimFrame, error) {
	switch f.kind() {
	case mbim.MessageTypeCommand, mbim.MessageTypeCommandDone, mbim.MessageTypeIndicateStatus:
	default:
		return f, nil
	}
	if len(f) <= 20 {
		return nil, errors.New("truncated MBIM fragment")
	}
	total, index := little.Uint32(f[12:]), little.Uint32(f[16:])
	if total == 0 || index >= total {
		return nil, errors.New("invalid MBIM fragment index")
	}
	key := mbimFragmentKey{f.kind(), f.tid()}
	if index == 0 {
		if _, exists := parts[key]; exists {
			return nil, errors.New("overlapping MBIM fragments")
		}
		if total > 1 {
			if len(parts) >= 16 {
				return nil, errors.New("too many incomplete MBIM messages")
			}
			parts[key] = f
			return nil, nil
		}
	} else {
		prev := parts[key]
		if prev == nil || little.Uint32(prev[12:]) != total || little.Uint32(prev[16:])+1 != index || len(prev)+len(f)-20 > mbimMaxMessage {
			return nil, errors.New("invalid MBIM fragment sequence")
		}
		f = append(prev, f[20:]...)
		little.PutUint32(f[16:], index)
		if index < total-1 {
			parts[key] = f
			return nil, nil
		}
		delete(parts, key)
		little.PutUint32(f[4:], uint32(len(f)))
		little.PutUint32(f[12:], 1)
		little.PutUint32(f[16:], 0)
	}
	header := 48
	if f.kind() == mbim.MessageTypeIndicateStatus {
		header = 44
	}
	if len(f) < header || uint64(little.Uint32(f[header-4:])) > uint64(len(f)-header) {
		return nil, errors.New("invalid MBIM command payload length")
	}
	return f, nil
}

func writeMBIMFrames(w io.Writer, f mbimFrame, limit int) error {
	if len(f) <= limit {
		return writeMBIMFrame(w, f)
	}
	if limit < 64 || len(f) < 20 {
		return errors.New("invalid MBIM transfer size")
	}
	payload := f[20:]
	perFragment := limit - 20
	total := (len(payload) + perFragment - 1) / perFragment
	for index := 0; len(payload) > 0; index++ {
		n := min(perFragment, len(payload))
		part := mbimHeader(f.kind(), f.tid(), 20+n)
		little.PutUint32(part[12:], uint32(total))
		little.PutUint32(part[16:], uint32(index))
		copy(part[20:], payload[:n])
		if err := writeMBIMFrame(w, part); err != nil {
			return err
		}
		payload = payload[n:]
	}
	return nil
}

func writeMBIMFrame(w io.Writer, b []byte) error {
	n, err := w.Write(b)
	if err == nil && n != len(b) {
		return io.ErrShortWrite
	}
	return err
}
