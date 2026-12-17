package idl_test

import (
	"bytes"
	"slices"
	"testing"

	"github.com/damonto/wwan-go/qcom"
	"github.com/damonto/wwan-go/qcom/idl/auth"
	"github.com/damonto/wwan-go/qcom/idl/ctl"
	"github.com/damonto/wwan-go/qcom/idl/nas"
	"github.com/damonto/wwan-go/qcom/idl/uim"
	"github.com/damonto/wwan-go/qcom/idl/wds"
	"github.com/damonto/wwan-go/qcom/idl/wms"
	"github.com/damonto/wwan-go/qcom/tlv"
)

func TestRequest(t *testing.T) {
	tests := []struct {
		name        string
		makeRequest func() (qcom.Request, error)
		service     qcom.ServiceType
		id          qcom.MessageID
		want        []byte
	}{
		{"lengthless EAP", func() (qcom.Request, error) {
			return qcom.NewRequest(&auth.SendEAPPacketRequest{EAPRequestPkt: []byte{1, 2, 0, 4}})
		}, 7, 0x21, []byte{1, 4, 0, 1, 2, 0, 4}},
		{"lengthless uint16", func() (qcom.Request, error) {
			return qcom.NewRequest(&ctl.ConfigPwrSaveSettingsRequest{
				PwrSaveDesc: ctl.PwrSaveDescType{PwrsaveState: 0x1234, QMIService: 3}, IndicationSet: &[]uint16{0x4321, 1},
			})
		}, 0, 0x29, []byte{1, 5, 0, 0x34, 0x12, 0, 0, 3, 0x11, 4, 0, 0x21, 0x43, 1, 0}},
		{"present empty array", func() (qcom.Request, error) { return qcom.NewRequest(&auth.StartEAPSessionRequest{UserID: &[]byte{}}) }, 7, 0x20, []byte{0x11, 1, 0, 0}},
		{"mandatory array and optional zero", func() (qcom.Request, error) {
			return qcom.NewRequest(&uim.SendAPDURequest{Slot: 1, APDU: []byte{0, 0xa4}, ChannelID: new(uint8)})
		}, 11, 0x3b, []byte{1, 1, 0, 1, 2, 4, 0, 2, 0, 0, 0xa4, 0x10, 1, 0, 0}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req, err := tt.makeRequest()
			if err != nil {
				t.Fatal(err)
			}
			b, err := req.TLVs.MarshalBinary()
			if err != nil || req.Service != tt.service || req.MessageID != tt.id || !bytes.Equal(b, tt.want) {
				t.Fatalf("request %+v, payload %x, error %v", req, b, err)
			}
		})
	}
}

func TestIDLLimits(t *testing.T) {
	if _, err := qcom.NewRequest((*auth.StartEAPSessionRequest)(nil)); err == nil {
		t.Fatal("accepted nil request")
	}
	if _, err := qcom.NewRequest(&auth.StartEAPSessionRequest{UserID: new(make([]byte, 256))}); err == nil {
		t.Fatal("accepted oversized identity")
	}
	if _, err := qcom.NewRequest(&uim.SendAPDURequest{APDU: make([]byte, 1024)}); err != nil {
		t.Fatal(err)
	}
	if _, err := qcom.NewRequest(&uim.SendAPDURequest{APDU: make([]byte, 1025)}); err == nil {
		t.Fatal("accepted oversized APDU")
	}
	valid := tlv.Bytes(1, []byte{1, 2, 3, 4, 5})
	for _, tt := range []struct {
		name   string
		values tlv.TLVs
	}{
		{"unknown mandatory", tlv.TLVs{valid, tlv.Bytes(3, nil)}},
		{"missing mandatory", nil},
		{"duplicate", tlv.TLVs{valid, valid}},
		{"partial uint16", tlv.TLVs{valid, tlv.Bytes(0x11, []byte{1})}},
		{"incorrect header", tlv.TLVs{{Type: 1, Value: valid.Value}}},
		{"trailing bytes", tlv.TLVs{tlv.Bytes(1, make([]byte, 6))}},
		{"message too large", tlv.TLVs{valid, tlv.Bytes(0xff, make([]byte, 65535))}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var m ctl.ConfigPwrSaveSettingsRequest
			m.PwrSaveDesc.QMIService = 7
			if err := m.UnmarshalTLVs(tt.values); err == nil || m.PwrSaveDesc.QMIService != 7 {
				t.Fatalf("got %+v, %v", m, err)
			}
		})
	}
}

func TestIDLAggregates(t *testing.T) {
	result := tlv.Bytes(2, make([]byte, 4))
	var msg wms.ListMessagesResponse
	if err := msg.UnmarshalTLVs(tlv.TLVs{tlv.Bytes(1, []byte{1, 0, 0, 0, 0x34, 0x12, 0, 0, 3}), result, tlv.Bytes(0xfe, nil)}); err != nil || len(msg.MessageTuple) != 1 || msg.MessageTuple[0].MessageIndex != 0x1234 || msg.MessageTuple[0].TagType != 3 {
		t.Fatalf("%+v, %v", msg, err)
	}
	for _, b := range [][]byte{{0xff, 0xff, 0xff, 0xff}, {1, 0, 0, 0, 1, 2, 3, 4}, {1, 0, 1, 0, 1, 2, 3, 4, 5}} {
		if err := msg.UnmarshalTLVs(tlv.TLVs{result, tlv.Bytes(1, b)}); err == nil {
			t.Fatalf("accepted %x", b)
		}
	}
	var status uim.GetCardStatusResponse
	var change uim.StatusChangeIndication
	ext := []byte{1, 0x34, 0x12, 0, 0}
	if err := status.UnmarshalTLVs(tlv.TLVs{result, tlv.Bytes(0x13, ext)}); err != nil {
		t.Fatal(err)
	}
	if err := change.UnmarshalTLVs(tlv.TLVs{tlv.Bytes(0x12, ext)}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(status.ExtendedCardStatus.IndexGW, []uint16{0x1234}) || !slices.Equal(change.ExtendedCardStatus.IndexGW, status.ExtendedCardStatus.IndexGW) {
		t.Fatal("extended status mismatch")
	}
	var req nas.PerformIncrementalNetworkScanRequest
	if err := req.UnmarshalTLVs(tlv.TLVs{tlv.Uint(0x11, uint32(1))}); err != nil || req.ScanType == nil || *req.ScanType != 1 || req.NetworkType != nil {
		t.Fatalf("scan %+v %v", req, err)
	}
}

func TestMessageTLVMethods(t *testing.T) {
	var req *uim.SendAPDURequest
	if _, err := req.MarshalTLVs(); err == nil {
		t.Fatal("nil request encoded")
	}
	if err := req.UnmarshalTLVs(nil); err == nil {
		t.Fatal("nil destination accepted")
	}

	raw := []byte{2, 0, 0x90, 0}
	fields := tlv.TLVs{tlv.Uint(2, uint32(0)), tlv.Bytes(0x10, raw)}
	var resp uim.SendAPDUResponse
	if err := resp.UnmarshalTLVs(fields); err != nil {
		t.Fatal(err)
	}
	clear(fields[1].Value)
	if resp.APDU == nil || !bytes.Equal(*resp.APDU, []byte{0x90, 0}) {
		t.Fatalf("decoded response aliases the input: %+v", resp)
	}
	if err := resp.UnmarshalTLVs(tlv.TLVs{tlv.Uint(2, uint32(0)), tlv.Bytes(0x10, []byte{3, 0, 0})}); err == nil {
		t.Fatal("accepted truncated APDU")
	}
	if resp.APDU == nil || !bytes.Equal(*resp.APDU, []byte{0x90, 0}) {
		t.Fatal("malformed response changed destination")
	}
	failure := tlv.TLVs{tlv.Bytes(2, []byte{1, 0, 0x34, 0xf2})}
	if err := resp.UnmarshalTLVs(failure); err != nil {
		t.Fatal(err)
	}
	if resp.Resp.Result != 1 || resp.Resp.Error != 0xf234 || resp.APDU != nil {
		t.Fatalf("unexpected replacement response: %+v", resp)
	}
	encoded, err := resp.MarshalTLVs()
	if err != nil || len(encoded) != 1 || encoded[0].Type != 2 || !bytes.Equal(encoded[0].Value, failure[0].Value) {
		t.Fatalf("encoded vendor error = %+v, %v", encoded, err)
	}
}

// Qualcomm WDS assigns 0x8020 and -1 to the same two-byte enum.
func TestSignedServiceOption(t *testing.T) {
	for _, tc := range []struct {
		name string
		wire []byte
		want wds.ServiceOption
	}{
		{"QC rate set 2", []byte{0x20, 0x80, 0}, wds.SoQcRateSet2},
		{"null", []byte{0xff, 0xff, 0}, wds.SoNull},
		{"unknown", []byte{0x34, 0x12, 0}, 0x1234},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var msg wds.GetPreDormancyCDMASettingsResponse
			values := tlv.TLVs{tlv.Uint(2, uint32(0)), tlv.Bytes(1, tc.wire)}
			if err := msg.UnmarshalTLVs(values); err != nil {
				t.Fatal(err)
			}
			if got := msg.PreDormancySettings.ServiceOption; got != tc.want {
				t.Fatalf("service option = %d, want %d", got, tc.want)
			}
			encoded, err := msg.MarshalTLVs()
			if err != nil {
				t.Fatal(err)
			}
			if got, ok := tlv.Value(encoded, 1); !ok || !bytes.Equal(got, tc.wire) {
				t.Fatalf("settings = %x, want %x", got, tc.wire)
			}
		})
	}
}
