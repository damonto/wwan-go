package qcom

import (
	"context"
	"encoding/binary"
	"reflect"
	"testing"
	"time"

	"github.com/damonto/wwan-go/qcom/idl/cat2"
	"github.com/damonto/wwan-go/qcom/idl/common"
	"github.com/damonto/wwan-go/qcom/idl/ctl"
	"github.com/damonto/wwan-go/qcom/idl/dms"
	"github.com/damonto/wwan-go/qcom/idl/pbm"
	"github.com/damonto/wwan-go/qcom/idl/qos"
	"github.com/damonto/wwan-go/qcom/idl/voice"
	"github.com/damonto/wwan-go/qcom/idl/wds"
	"github.com/damonto/wwan-go/qcom/tlv"
)

func TestServiceSupportedMessages(t *testing.T) {
	tests := []struct {
		name    string
		service ServiceType
	}{
		{name: "voice", service: voice.Service},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &fakeTransport{t: t, calls: []transportCall{{
				check: func(req Request) {
					if req.Service != tt.service || req.MessageID != dms.MessageGetSupportedMsgs {
						t.Fatalf("request = service 0x%02X message 0x%04X", req.Service, req.MessageID)
					}
					if len(req.TLVs) != 0 {
						t.Fatalf("TLVs = %+v, want empty", req.TLVs)
					}
				},
				resp: successResponse(dms.MessageGetSupportedMsgs, tlv.Bytes(0x10, supportedMessageMask(voice.MessageDialCall))),
			}}}
			client := &Client{transport: transport, slot: 1, clientIDs: map[ServiceType]uint8{tt.service: 7}}

			got, err := client.ServiceSupportedMessages(context.Background(), tt.service)
			if err != nil {
				t.Fatalf("ServiceSupportedMessages() error = %v", err)
			}
			if !got.Supports(voice.MessageDialCall) || got.Supports(voice.MessageEndCall) {
				t.Fatalf("supported mask = % X", got.Mask())
			}
		})
	}
}

func TestServiceVersions(t *testing.T) {
	tests := []struct {
		name string
		want []ctl.ServiceVersionType
	}{
		{
			name: "advertised services",
			want: []ctl.ServiceVersionType{
				{QMISvcType: uint8(dms.Service), MajorVer: 1, MinorVer: 2},
				{QMISvcType: uint8(wds.Service), MajorVer: 3, MinorVer: 4},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &fakeTransport{t: t, calls: []transportCall{{
				check: func(req Request) {
					if req.Service != ctl.Service || req.MessageID != ctl.MessageGetVersionInfo {
						t.Fatalf("request = service 0x%02X message 0x%04X", req.Service, req.MessageID)
					}
				},
				resp: successResponse(ctl.MessageGetVersionInfo, tlv.Bytes(0x01, encodeServiceVersions(tt.want...))),
			}}}
			client := &Client{transport: transport, slot: 1}
			got, err := client.ServiceVersions(context.Background())
			if err != nil {
				t.Fatalf("ServiceVersions() error = %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ServiceVersions() = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestServiceSupportedMessagesRejectsUndefinedServices(t *testing.T) {
	tests := []struct {
		name    string
		service ServiceType
	}{
		{name: "control", service: ctl.Service},
		{name: "QoS", service: qos.Service},
		{name: "PBM", service: pbm.Service},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := &Client{}
			if _, err := client.ServiceSupportedMessages(context.Background(), tt.service); err == nil {
				t.Fatal("ServiceSupportedMessages() error = nil, want error")
			}
		})
	}
}

func TestDecodeSupportedMessageMaskRejectsTruncation(t *testing.T) {
	tests := []struct {
		name  string
		value []byte
	}{
		{name: "short value", value: []byte{2, 0, 1}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var mask dms.GetSupportedMsgsResponse
			if err := mask.UnmarshalTLVs(withResultTLV(tlv.TLVs{tlv.Bytes(0x10, tt.value)})); err == nil {
				t.Fatal("UnmarshalBinary() error = nil, want error")
			}
		})
	}
}

func supportedMessageMask(id MessageID) []byte {
	mask := make([]byte, int(id)/8+1)
	mask[int(id)/8] |= 1 << uint(id%8)
	return append(binary.LittleEndian.AppendUint16(nil, uint16(len(mask))), mask...)
}

func TestServiceSupportedFields(t *testing.T) {
	payload := []byte{2, 3, 0xc0}
	tr := &fakeTransport{t: t, calls: []transportCall{{
		check: func(req Request) {
			if req.Service != cat2.Service || req.MessageID != 0x1f || req.ClientID != 5 {
				t.Fatalf("request = %+v", req)
			}
			assertTLV(t, req.TLVs, 1, []byte{0x34, 0x12})
		}, resp: successResponse(dms.MessageGetSupportedFields, tlv.Bytes(0x10, payload), tlv.Bytes(0x11, []byte{0}), tlv.Bytes(0x13, nil)),
	}}}
	c := &Client{transport: tr, clientIDs: map[ServiceType]uint8{cat2.Service: 5}}
	fields, err := c.ServiceSupportedFields(t.Context(), cat2.Service, 0x1234)
	if err != nil {
		t.Fatal(err)
	}
	clear(payload)
	if fields.Response == nil || len(fields.Response) != 0 || fields.Indication != nil {
		t.Fatalf("presence = %#v", fields)
	}
	for id := range 256 {
		want := id == 16 || id == 17 || id == 30 || id == 31
		if fields.Request.Supports(byte(id)) != want {
			t.Errorf("field %d, want %v", id, want)
		}
	}
	if _, err := c.ServiceSupportedFields(t.Context(), pbm.Service, 1); err == nil {
		t.Fatal("PBM capability query accepted")
	}
}

func TestSupportedFieldMaskLengths(t *testing.T) {
	for _, tt := range []struct {
		name  string
		value []byte
		valid bool
	}{
		{"missing prefix", nil, false}, {"truncated", []byte{2, 0}, false}, {"trailing", []byte{0, 1}, false},
		{"maximum", append([]byte{32}, make([]byte, 32)...), true}, {"too long", append([]byte{33}, make([]byte, 33)...), false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var fields common.GetSupportedFieldsResponse
			err := fields.UnmarshalTLVs(withResultTLV(tlv.TLVs{tlv.Bytes(0x12, tt.value)}))
			if (err == nil) != tt.valid {
				t.Fatalf("UnmarshalTLVs = %v", err)
			}
			if tt.valid {
				(*fields.IndicationFields)[29] = 0x80
				if !FieldMask(*fields.IndicationFields).Supports(0xff) {
					t.Error("missing last optional field")
				}
			}
		})
	}
}

func TestCTLWatchSync(t *testing.T) {
	tests := []struct {
		name string
	}{
		{name: "forwards synchronization event"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			transport := &fakeIndicationTransport{fakeTransport: fakeTransport{t: t}}
			client := &Client{transport: transport}

			events, err := client.CTLWatchSync(ctx)
			if err != nil {
				t.Fatalf("CTLWatchSync() error = %v", err)
			}
			transport.emit(Indication{Service: ctl.Service, MessageID: ctl.MessageSync})
			select {
			case <-events:
			case <-time.After(time.Second):
				t.Fatal("timed out waiting for CTL sync indication")
			}
		})
	}
}
