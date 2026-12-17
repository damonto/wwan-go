package qcom

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/damonto/wwan-go/qcom/idl/nas"
	"github.com/damonto/wwan-go/qcom/tlv"
)

func TestNASIndicationRegistrationReferences(t *testing.T) {
	tests := []struct {
		name    string
		watch   startTestWatch
		tlvType byte
	}{
		{name: "system selection", watch: testWatch((*Client).NASWatchSystemSelection), tlvType: 0x10},
		{name: "operator name", watch: testWatch((*Client).NASWatchOperatorName), tlvType: 0x22},
		{name: "serving system", watch: testWatch((*Client).NASWatchServingSystem), tlvType: 0x13},
		{name: "network time", watch: testWatch((*Client).NASWatchNetworkTime), tlvType: 0x17},
		{name: "system info", watch: testWatch((*Client).NASWatchSystemInfo), tlvType: 0x18},
		{name: "signal info", watch: testWatch((*Client).NASWatchSignalInfo), tlvType: 0x19},
		{name: "error rate", watch: testWatch((*Client).NASWatchErrorRate), tlvType: 0x1A},
		{name: "current PLMN name", watch: testWatch((*Client).NASWatchCurrentPLMNName), tlvType: 0x1E},
		{name: "RF band info", watch: testWatch((*Client).NASWatchRFBandInfo), tlvType: 0x20},
		{name: "network reject", watch: testWatch((*Client).NASWatchNetworkReject), tlvType: 0x21},
		{name: "eDRX change", watch: testWatch((*Client).NASWatchEDRXParameters), tlvType: 0x35},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &watchTransport{}
			transport.fakeTransport = fakeTransport{t: t, calls: []transportCall{
				{
					check: func(req Request) {
						want := []byte{1}
						if tt.tlvType == 0x21 {
							want = []byte{1, 0}
						}
						assertTLV(t, req.TLVs, tt.tlvType, want)
					},
					resp: successResponse(nas.MessageIndicationRegister),
				},
				{
					check: func(req Request) {
						want := []byte{0}
						if tt.tlvType == 0x21 {
							want = []byte{0, 0}
						}
						assertTLV(t, req.TLVs, tt.tlvType, want)
					},
					resp: successResponse(nas.MessageIndicationRegister),
				},
			}}

			client := &Client{transport: transport, slot: 1, clientIDs: map[ServiceType]uint8{nas.Service: 7}}

			checkSharedWatch(t, client, transport, tt.watch)
		})
	}
}

func TestNASWatchServingSystemDecodesIndication(t *testing.T) {
	tests := []struct {
		name string
		tlvs tlv.TLVs
		want nas.ServingSystemIndication
	}{
		{name: "mandatory fields"},
		{
			name: "optional indication fields",
			tlvs: tlv.TLVs{
				tlv.Bytes(0x12, []byte{0xCC, 0x01, 1, 0, 0}),
				tlv.Bytes(0x1C, []byte{0xEA, 7, 9, 29, 10, 25, 0, 32}),
				tlv.Uint(0x1D, uint16(0x1234)), tlv.Uint(0x1E, uint32(0x12345678)),
				tlv.Uint(0x24, uint8(1)), tlv.Uint(0x25, uint16(0xABCD)),
				tlv.Uint(0x27, uint8(1)), tlv.Bytes(0x29, []byte{0xCC, 0x01, 1, 0, 1}),
				tlv.Uint(0x2B, uint32(3)),
			},
			want: nas.ServingSystemIndication{
				CurrentPLMN:         &nas.PLMNType{MobileCountryCode: 460, MobileNetworkCode: 1},
				MNCIncludesPCSDigit: &nas.MNCPCSDigitIncludeStatusType{MCC: 460, MNC: 1, MNCIncludesPCSDigit: 1},
				LAC:                 new(uint16(0x1234)),
				CellID:              new(uint32(0x12345678)),
				TAC:                 new(uint16(0xabcd)),
				NAS3GPPNwNameSource: new(nas.NwNameSourceNitz),
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			transport := &nasIndicationTransport{
				fakeTransport: fakeTransport{t: t, calls: []transportCall{
					{resp: successResponse(nas.MessageIndicationRegister)},
					{resp: successResponse(nas.MessageIndicationRegister)},
				}},
			}
			client := &Client{transport: transport, slot: 1, clientIDs: map[ServiceType]uint8{nas.Service: 7}}
			out, err := client.NASWatchServingSystem(ctx)
			if err != nil {
				t.Fatalf("NASWatchServingSystem() error = %v", err)
			}
			transport.emit(Indication{
				Service:   nas.Service,
				ClientID:  7,
				MessageID: nas.MessageGetServingSystem,
				TLVs:      tlv.TLVs{tlv.Bytes(0x01, []byte{1})},
			})
			transport.emit(Indication{
				Service: nas.Service, ClientID: 7, MessageID: nas.MessageGetServingSystem,
				TLVs: append(tlv.TLVs{tlv.Bytes(0x01, []byte{1, 1, 1, 2, 1, 8})}, tt.tlvs...),
			})
			select {
			case serving := <-out:
				checkServingIndication(t, serving, tt.want)
			case <-time.After(time.Second):
				t.Fatal("timed out waiting for serving-system indication")
			}
			cancel()
			transport.waitCalls(t, 2)
		})
	}
}

func TestNASWatchSystemInfoDecodesIndication(t *testing.T) {
	tests := []struct {
		name string
		tlvs tlv.TLVs
		want nas.SysInfoIndication
	}{
		{
			name: "LTE IMS voice",
			tlvs: tlv.TLVs{tlv.Uint(0x2A, uint8(1)), tlv.Uint(0x2B, uint32(1))},
			want: nas.SysInfoIndication{LTEIMSVoiceAvail: new(uint8(1)), LTEVoiceStatus: new(nas.LTEVoiceStatusEnumType(1))},
		},
		{
			name: "HDR and LTE SMS domains",
			tlvs: tlv.TLVs{tlv.Uint(0x38, uint32(2)), tlv.Uint(0x39, uint32(3))},
			want: nas.SysInfoIndication{HdrSMSStatus: new(nas.SMSStatusEnumType(2)), LTESMSStatus: new(nas.SMSStatusEnumType(3))},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			transport := &nasIndicationTransport{
				fakeTransport: fakeTransport{t: t, calls: []transportCall{
					{resp: successResponse(nas.MessageIndicationRegister)},
					{resp: successResponse(nas.MessageIndicationRegister)},
				}},
			}
			client := &Client{transport: transport, slot: 1, clientIDs: map[ServiceType]uint8{nas.Service: 7}}
			out, err := client.NASWatchSystemInfo(ctx)
			if err != nil {
				t.Fatalf("NASWatchSystemInfo() error = %v", err)
			}
			transport.emit(Indication{
				Service:   nas.Service,
				ClientID:  7,
				MessageID: nas.MessageSysInfo,
				TLVs:      tlv.TLVs{tlv.Bytes(0x14, []byte{1})},
			})
			transport.emit(Indication{Service: nas.Service, ClientID: 7, MessageID: nas.MessageSysInfo, TLVs: tt.tlvs})
			select {
			case got := <-out:
				if !reflect.DeepEqual(got, tt.want) {
					t.Fatalf("system info = %+v, want %+v", got, tt.want)
				}
			case <-time.After(time.Second):
				t.Fatal("timed out waiting for system-info indication")
			}
			cancel()
			transport.waitCalls(t, 2)
		})
	}
}

type nasIndicationTransport struct {
	fakeTransport
	indications chan Indication
	messageID   MessageID
}

func (t *nasIndicationTransport) emit(indication Indication) {
	t.indications <- indication
}

func (t *nasIndicationTransport) waitCalls(tb testing.TB, want int) {
	tb.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if t.callCount() >= want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	tb.Fatalf("Do() calls = %d, want at least %d", t.callCount(), want)
}

func (t *nasIndicationTransport) Indications(ctx context.Context, _ ServiceType, _ uint8, id MessageID) (<-chan Indication, error) {
	t.messageID = id
	t.indications = make(chan Indication, 4)
	go func() {
		<-ctx.Done()
		close(t.indications)
	}()
	return t.indications, nil
}
