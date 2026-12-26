//go:build linux

package controlproxy

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"

	"github.com/damonto/wwan-go/qcom"
	"github.com/damonto/wwan-go/qcom/idl/ctl"
	"github.com/damonto/wwan-go/qcom/qmi"
	"github.com/damonto/wwan-go/qcom/tlv"
)

// qmiFrame owns the original wire bytes, including any vendor-specific TLVs.
type qmiFrame []byte

func readQMIFrame(r io.Reader) (qmiFrame, error) {
	data, err := qmi.ReadFrame(r)
	if err != nil {
		return nil, err
	}
	if len(data) < qcom.QMUXHeaderLength || data[0] != qcom.QMUXIfType {
		return nil, errors.New("invalid QMUX header")
	}
	f := qmiFrame(data)
	header := qcom.QMUXHeaderLength + qcom.QMIServiceHeaderLength
	if f.control() {
		header = qcom.QMUXHeaderLength + qcom.QMIControlHeaderLength
	}
	if len(f) < header || int(binary.LittleEndian.Uint16(f[header-2:])) != len(f)-header {
		return nil, errors.New("invalid QMI message length")
	}
	return f, nil
}

type qmiAddress struct {
	service byte
	cid     byte
}

func (f qmiFrame) address() qmiAddress { return qmiAddress{f[4], f[5]} }

func (f qmiFrame) control() bool { return f[4] == ctl.Service }

func (f qmiFrame) transaction() uint16 {
	if f.control() {
		return uint16(f[7])
	}
	return binary.LittleEndian.Uint16(f[7:9])
}

func (f qmiFrame) setTransaction(id uint16) {
	if f.control() {
		f[7] = byte(id)
		return
	}
	binary.LittleEndian.PutUint16(f[7:9], id)
}

func (f qmiFrame) message() uint16 {
	if f.control() {
		return binary.LittleEndian.Uint16(f[8:10])
	}
	return binary.LittleEndian.Uint16(f[9:11])
}

func (f qmiFrame) isRequest() bool { return f[3] == 0 && f[6] == 0 }

func (f qmiFrame) isResponse() bool {
	if f.control() {
		return f[6] == 1
	}
	return f[6] == byte(qcom.MessageTypeResponse)
}

func (f qmiFrame) isIndication() bool {
	if f.control() {
		return f[6] == 2
	}
	return f[6] == byte(qcom.MessageTypeIndication)
}

func (f qmiFrame) controlTLVs() (tlv.TLVs, error) {
	var values tlv.TLVs
	err := values.UnmarshalBinary(f[qcom.QMUXHeaderLength+qcom.QMIControlHeaderLength:])
	return values, err
}

func (f qmiFrame) openPath() (string, error) {
	if !f.isRequest() || !f.control() || f[5] != 0 || f.message() != ctl.MessageInternalProxyOpen {
		return "", errors.New("expected QMI CTL internal proxy open")
	}
	values, err := f.controlTLVs()
	if err != nil {
		return "", err
	}
	var req ctl.InternalProxyOpenRequest
	if err := req.UnmarshalTLVs(values); err != nil {
		return "", fmt.Errorf("decode QMI proxy open: %w", err)
	}
	return req.DevicePath, nil
}

func (f qmiFrame) result(code qcom.QMIError) qmiFrame {
	header := qcom.QMUXHeaderLength + qcom.QMIServiceHeaderLength
	if f.control() {
		header--
	}
	// Standard result TLV: type, length, result, and protocol error.
	resp := make(qmiFrame, header+7)
	copy(resp, f[:header])
	binary.LittleEndian.PutUint16(resp[1:3], uint16(len(resp)-1))
	resp[3] = 0x80
	resp[6] = byte(qcom.MessageTypeResponse)
	if f.control() {
		resp[6] = 1
	}
	binary.LittleEndian.PutUint16(resp[header-2:], 7)
	resp[header] = 2
	binary.LittleEndian.PutUint16(resp[header+1:], 4)
	if code != qcom.QMIErrorNone {
		resp[header+3] = 1
	}
	binary.LittleEndian.PutUint16(resp[header+5:], uint16(code))
	return resp
}

func (f qmiFrame) cidTLV(requireSuccess bool) (qmiAddress, bool) {
	values, err := f.controlTLVs()
	if err != nil || (requireSuccess && qcom.ResultError(values) != nil) {
		return qmiAddress{}, false
	}
	addr, ok := values.Find(1)
	if !ok || len(addr.Value) != 2 || addr.Value[0] == ctl.Service || addr.Value[1] == 0xff {
		return qmiAddress{}, false
	}
	return qmiAddress{addr.Value[0], addr.Value[1]}, true
}
