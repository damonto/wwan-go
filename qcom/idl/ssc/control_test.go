package ssc_test

import (
	"bytes"
	"encoding/binary"
	"reflect"
	"testing"

	"github.com/damonto/wwan-go/qcom/idl/ssc"
	"github.com/damonto/wwan-go/qcom/tlv"
)

func TestSSCControlRequest(t *testing.T) {
	small := uint8(ssc.ReportTypeSmall)
	tests := []struct {
		name       string
		data       []byte
		reportType *uint8
		wantReport bool
		wantError  bool
	}{
		{name: "data only", data: []byte{1, 2, 3}},
		{name: "small reports", data: []byte{4, 5}, reportType: &small, wantReport: true},
		{name: "data too large", data: make([]byte, 65536), wantError: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := ssc.ControlRequest{Data: tt.data, ReportType: tt.reportType}
			fields, err := req.MarshalTLVs()
			if (err != nil) != tt.wantError {
				t.Fatalf("Request() error = %v, wantError %v", err, tt.wantError)
			}
			if tt.wantError {
				return
			}
			if service, id, _ := req.QMICommand(); service != ssc.Service || id != ssc.MessageControl {
				t.Fatalf("Request() = %+v, want SSC Control", req)
			}
			wantData := binary.LittleEndian.AppendUint16(nil, uint16(len(tt.data)))
			wantData = append(wantData, tt.data...)
			if v, ok := tlv.Value(fields, 1); !ok || !bytes.Equal(v, wantData) {
				t.Fatalf("data=%x, want %x", v, wantData)
			}
			_, gotReport := tlv.Value(fields, 0x10)
			if gotReport != tt.wantReport {
				t.Fatalf("Report Type present = %v, want %v", gotReport, tt.wantReport)
			}
		})
	}
}

func TestSSCControlResponseUnmarshalTLVs(t *testing.T) {
	clientID := binary.LittleEndian.AppendUint64(nil, 0x0102030405060708)
	tests := []struct {
		name      string
		tlvs      tlv.TLVs
		want      ssc.ControlResponse
		wantError bool
	}{
		{
			name: "all fields",
			tlvs: tlv.TLVs{tlv.Bytes(0x10, clientID), tlv.Uint(0x11, uint32(9))},
			want: ssc.ControlResponse{ClientID: new(uint64(0x0102030405060708)), Response: new(uint32(9))},
		},
		{name: "optional fields absent"},
		{name: "client ID truncated", tlvs: tlv.TLVs{tlv.Bytes(0x10, make([]byte, 7))}, wantError: true},
		{name: "client ID trailing byte", tlvs: tlv.TLVs{tlv.Bytes(0x10, make([]byte, 9))}, wantError: true},
		{name: "response truncated", tlvs: tlv.TLVs{tlv.Bytes(0x11, make([]byte, 3))}, wantError: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got ssc.ControlResponse
			err := got.UnmarshalTLVs(append(tlv.TLVs{tlv.Uint(2, uint32(0))}, tt.tlvs...))
			if (err != nil) != tt.wantError {
				t.Fatalf("UnmarshalTLVs() error = %v, wantError %v", err, tt.wantError)
			}
			if err == nil && !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("UnmarshalTLVs() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestSSCReportUnmarshalTLVs(t *testing.T) {
	data := binary.LittleEndian.AppendUint16(nil, 3)
	data = append(data, 1, 2, 3)
	clientID := binary.LittleEndian.AppendUint64(nil, 7)
	tests := []struct {
		name      string
		tlvs      tlv.TLVs
		want      ssc.ReportSmallIndication
		wantError bool
	}{
		{
			name: "report",
			tlvs: tlv.TLVs{tlv.Bytes(0x01, clientID), tlv.Bytes(0x02, data)},
			want: ssc.ReportSmallIndication{ClientID: 7, Data: []byte{1, 2, 3}},
		},
		{name: "client ID missing", tlvs: tlv.TLVs{tlv.Bytes(0x02, data)}, wantError: true},
		{name: "client ID trailing byte", tlvs: tlv.TLVs{tlv.Bytes(0x01, make([]byte, 9)), tlv.Bytes(0x02, data)}, wantError: true},
		{name: "data missing", tlvs: tlv.TLVs{tlv.Bytes(0x01, clientID)}, wantError: true},
		{name: "data count mismatch", tlvs: tlv.TLVs{tlv.Bytes(0x01, clientID), tlv.Bytes(0x02, []byte{3, 0, 1, 2})}, wantError: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got ssc.ReportSmallIndication
			err := got.UnmarshalTLVs(tt.tlvs)
			if (err != nil) != tt.wantError {
				t.Fatalf("UnmarshalTLVs() error = %v, wantError %v", err, tt.wantError)
			}
			if err == nil && !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("UnmarshalTLVs() = %+v, want %+v", got, tt.want)
			}
		})
	}
}
