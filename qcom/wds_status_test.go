package qcom

import (
	"context"
	"errors"
	"net"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/damonto/wwan-go/qcom/idl/ctl"
	"github.com/damonto/wwan-go/qcom/idl/wds"
	"github.com/damonto/wwan-go/qcom/tlv"
)

func TestStatusRequest(t *testing.T) {
	req, err := NewRequest(&wds.GetPktSrvcStatusRequest{IPConfigReqMask: new(uint32(1))})
	if err != nil {
		t.Fatal(err)
	}
	assertTLV(t, req.TLVs, 0x10, []byte{1, 0, 0, 0})
}

func TestDecodeWDSPacketServiceStatus(t *testing.T) {
	tests := []struct {
		name       string
		indication bool
		tlvs       tlv.TLVs
		check      func(*testing.T, WDSPacketServiceStatus)
	}{
		{
			name: "query response",
			tlvs: tlv.TLVs{
				tlv.Bytes(0x01, []byte{byte(wds.ConnectionStatusConnected)}),
				tlv.Bytes(0x10, []byte{byte(wds.IPFamilyPrefIPv4)}),
				tlv.Bytes(0x11, []byte{1, 0, 168, 192}),
				tlv.Bytes(0x16, []byte{8, 8, 8, 8}),
				tlv.Uint(0x1A, uint32(1500)),
			},
			check: func(t *testing.T, status WDSPacketServiceStatus) {
				if status.ConnectionStatus != wds.ConnectionStatusConnected || status.Runtime.IPFamily != wds.IPFamilyIPv4 {
					t.Fatalf("status = %+v", status)
				}
				if !status.Runtime.LocalIPv4.Equal(net.IPv4(192, 168, 0, 1)) || len(status.Runtime.DNS) != 1 || status.Runtime.MTU != 1500 {
					t.Fatalf("runtime = %+v", status.Runtime)
				}
			},
		},
		{
			name:       "status indication",
			indication: true,
			tlvs: tlv.TLVs{
				tlv.Bytes(0x01, []byte{byte(wds.ConnectionStatusDisconnected), 1}),
				tlv.Uint(0x10, uint16(36)),
				tlv.Bytes(0x11, []byte{3, 0, 33, 0}),
				tlv.Uint(0x13, uint16(0x8880)),
				tlv.Uint(0x16, uint32(wds.MaskReqSettingsDNSAddr)),
			},
			check: func(t *testing.T, status WDSPacketServiceStatus) {
				if status.ConnectionStatus != wds.ConnectionStatusDisconnected || !status.ReconfigurationRequired {
					t.Fatalf("status = %+v", status)
				}
				if !status.CallEndReasonKnown || !status.VerboseCallEndReasonKnown || status.Technology != wds.TechnologyNameEpc {
					t.Fatalf("optional status fields = %+v", status)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, err := decodePacketStatusForTest(tt.tlvs, tt.indication)
			if err != nil {
				t.Fatalf("UnmarshalTLVs() error = %v", err)
			}
			tt.check(t, status)
		})
	}
}

func TestDecodeWDSPacketServiceStatusRejectsMalformedTLVs(t *testing.T) {
	tests := []struct {
		name       string
		indication bool
		tlvs       tlv.TLVs
	}{
		{name: "query status truncated", tlvs: tlv.TLVs{tlv.Bytes(0x01, nil)}},
		{name: "query status trailing", tlvs: tlv.TLVs{tlv.Bytes(0x01, []byte{1, 0})}},
		{name: "query family trailing", tlvs: tlv.TLVs{tlv.Bytes(0x01, []byte{1}), tlv.Bytes(0x10, []byte{4, 0})}},
		{name: "query IPv4 trailing", tlvs: tlv.TLVs{tlv.Bytes(0x01, []byte{1}), tlv.Bytes(0x11, make([]byte, 5))}},
		{name: "query IPv6 trailing", tlvs: tlv.TLVs{tlv.Bytes(0x01, []byte{1}), tlv.Bytes(0x12, make([]byte, 18))}},
		{name: "query IPv4 DNS trailing", tlvs: tlv.TLVs{tlv.Bytes(0x01, []byte{1}), tlv.Bytes(0x16, make([]byte, 5))}},
		{name: "query IPv6 DNS trailing", tlvs: tlv.TLVs{tlv.Bytes(0x01, []byte{1}), tlv.Bytes(0x18, make([]byte, 17))}},
		{name: "query MTU trailing", tlvs: tlv.TLVs{tlv.Bytes(0x01, []byte{1}), tlv.Bytes(0x1A, make([]byte, 5))}},
		{name: "indication status trailing", indication: true, tlvs: tlv.TLVs{tlv.Bytes(0x01, make([]byte, 3))}},
		{
			name:       "indication reason trailing",
			indication: true,
			tlvs: tlv.TLVs{
				tlv.Bytes(0x01, make([]byte, 2)),
				tlv.Bytes(0x10, make([]byte, 3)),
			},
		},
		{
			name:       "indication verbose reason trailing",
			indication: true,
			tlvs: tlv.TLVs{
				tlv.Bytes(0x01, make([]byte, 2)),
				tlv.Bytes(0x11, make([]byte, 5)),
			},
		},
		{
			name:       "indication family trailing",
			indication: true,
			tlvs: tlv.TLVs{
				tlv.Bytes(0x01, make([]byte, 2)),
				tlv.Bytes(0x12, make([]byte, 2)),
			},
		},
		{
			name:       "indication technology trailing",
			indication: true,
			tlvs: tlv.TLVs{
				tlv.Bytes(0x01, make([]byte, 2)),
				tlv.Bytes(0x13, make([]byte, 3)),
			},
		},
		{
			name:       "indication bearer ID trailing",
			indication: true,
			tlvs: tlv.TLVs{
				tlv.Bytes(0x01, make([]byte, 2)),
				tlv.Bytes(0x14, make([]byte, 2)),
			},
		},
		{
			name:       "indication XLAT trailing",
			indication: true,
			tlvs: tlv.TLVs{
				tlv.Bytes(0x01, make([]byte, 2)),
				tlv.Bytes(0x15, make([]byte, 2)),
			},
		},
		{
			name:       "indication changed mask trailing",
			indication: true,
			tlvs: tlv.TLVs{
				tlv.Bytes(0x01, make([]byte, 2)),
				tlv.Bytes(0x16, make([]byte, 5)),
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := decodePacketStatusForTest(tt.tlvs, tt.indication)
			if err == nil {
				t.Fatal("UnmarshalTLVs() error = nil, want non-nil")
			}
		})
	}
}

func TestPDNSessionWatchStatus(t *testing.T) {
	tests := []struct {
		name string
	}{
		{name: "initial state and disconnect"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			transport := &wdsStatusIndicationTransport{
				fakeTransport: fakeTransport{t: t, calls: []transportCall{
					{
						check: func(req Request) {
							assertTLV(t, req.TLVs, 0x11, []byte{0})
							assertTLV(t, req.TLVs, 0x12, []byte{1})
						},
						resp: successResponse(wds.MessageIndicationRegister),
					},
					{
						resp: successResponse(wds.MessageGetPktSrvcStatus,
							tlv.Bytes(0x01, []byte{byte(wds.ConnectionStatusConnected)}),
						),
					},
					{
						resp: successResponse(wds.MessageGetRuntimeSettings,
							tlv.Bytes(0x1E, []byte{2, 0, 0, 10}),
							tlv.Uint(0x29, uint32(1500)),
							tlv.Bytes(0x2B, []byte{byte(wds.IPFamilyIPv4)}),
						),
					},
					{
						check: func(req Request) {
							assertTLV(t, req.TLVs, 0x11, []byte{1})
							assertTLV(t, req.TLVs, 0x12, []byte{0})
						},
						resp: successResponse(wds.MessageIndicationRegister),
					},
				}},
			}
			client := &Client{transport: transport, slot: 1}
			session := &PDNSession{
				client:            client,
				timeout:           time.Second,
				wdsClientID:       7,
				wdsClientReady:    true,
				requestedSettings: WDSRuntimeRequestedNetworkSettings,
				done:              make(chan struct{}),
			}

			events, err := session.WatchStatus(ctx)
			if err != nil {
				t.Fatalf("WatchStatus() error = %v", err)
			}
			select {
			case event := <-events:
				if event.RefreshError != nil || event.Status.ConnectionStatus != wds.ConnectionStatusConnected || !event.Status.Runtime.LocalIPv4.Equal(net.IPv4(10, 0, 0, 2)) {
					t.Fatalf("initial event = %+v", event)
				}
			case <-time.After(time.Second):
				t.Fatal("timed out waiting for initial status")
			}

			transport.emit(wds.MessageGetPktSrvcStatus, Indication{
				Service:   wds.Service,
				ClientID:  7,
				MessageID: wds.MessageGetPktSrvcStatus,
				TLVs:      tlv.TLVs{tlv.Bytes(0x01, []byte{byte(wds.ConnectionStatusDisconnected), 0})},
			})
			select {
			case event := <-events:
				if event.Status.ConnectionStatus != wds.ConnectionStatusDisconnected {
					t.Fatalf("disconnect event = %+v", event)
				}
			case <-time.After(time.Second):
				t.Fatal("timed out waiting for disconnect status")
			}
			if info := session.Info(); info.PacketDataReady || len(info.LocalIPv4) != 0 {
				t.Fatalf("Info() after disconnect = %+v", info)
			}

			cancel()
			transport.waitCalls(t, 4)
		})
	}
}

type wdsStatusIndicationTransport struct {
	fakeTransport

	mu       sync.Mutex
	channels map[MessageID]chan Indication
}

func (t *wdsStatusIndicationTransport) emit(id MessageID, ind Indication) {
	t.mu.Lock()
	ch := t.channels[id]
	t.mu.Unlock()
	ch <- ind
}

func (t *wdsStatusIndicationTransport) waitCalls(tb testing.TB, want int) {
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

type blockingWDSRegistration struct {
	wdsStatusIndicationTransport
	started chan struct{}
}

func TestPDNSessionCloseCancelsWatchSetup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		transport := &blockingWDSRegistration{started: make(chan struct{})}
		s := &PDNSession{client: &Client{transport: transport, slot: 1}, wdsClientReady: true, wdsClientID: 7, done: make(chan struct{})}
		result := make(chan error, 1)
		go func() {
			_, err := s.WatchStatus(t.Context())
			result <- err
		}()
		<-transport.started
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		if err := <-result; !errors.Is(err, context.Canceled) {
			t.Fatalf("watch setup: %v", err)
		}
	})
}

func TestPDNSessionCloseWithActiveWatch(t *testing.T) {
	for _, tt := range []struct {
		name   string
		ownsID bool
		want   MessageID
	}{
		{name: "dedicated client is released", ownsID: true, want: ctl.MessageReleaseClientID},
		{name: "transport client is deregistered", want: wds.MessageIndicationRegister},
	} {
		t.Run(tt.name, func(t *testing.T) {
			transport := &wdsStatusIndicationTransport{fakeTransport: fakeTransport{t: t, calls: []transportCall{
				{resp: successResponse(wds.MessageIndicationRegister)},
				{resp: successResponse(wds.MessageGetPktSrvcStatus, tlv.Bytes(0x01, []byte{byte(wds.ConnectionStatusDisconnected)}))},
				{check: func(req Request) {
					if req.MessageID != tt.want {
						t.Fatalf("cleanup message = %x, want %x", req.MessageID, tt.want)
					}
					if tt.ownsID {
						assertTLV(t, req.TLVs, 0x01, []byte{byte(wds.Service), 7})
					} else {
						assertTLV(t, req.TLVs, 0x11, []byte{1})
						assertTLV(t, req.TLVs, 0x12, []byte{0})
					}
				}, resp: successResponse(tt.want)},
			}}}
			s := &PDNSession{
				client:           &Client{transport: transport, slot: 1},
				wdsClientID:      7,
				wdsClientReady:   true,
				releaseWDSClient: tt.ownsID,
				done:             make(chan struct{}),
			}
			events, err := s.WatchStatus(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := <-events; !ok {
				t.Fatal("no initial status")
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			if _, ok := <-events; ok {
				t.Fatal("unexpected event after close")
			}
			if transport.callCount() != 3 {
				t.Fatalf("got %d requests, want 3", transport.callCount())
			}
		})
	}
}

func (t *wdsStatusIndicationTransport) Indications(ctx context.Context, _ ServiceType, _ uint8, id MessageID) (<-chan Indication, error) {
	ch := make(chan Indication, 4)
	t.mu.Lock()
	if t.channels == nil {
		t.channels = make(map[MessageID]chan Indication)
	}
	t.channels[id] = ch
	t.mu.Unlock()
	go func() {
		<-ctx.Done()
		close(ch)
	}()
	return ch, nil
}

func (t *blockingWDSRegistration) Do(ctx context.Context, req Request) (Response, error) {
	if req.MessageID != wds.MessageIndicationRegister {
		return Response{}, errors.New("unexpected WDS request")
	}
	close(t.started)
	<-ctx.Done()
	return Response{}, ctx.Err()
}

func decodePacketStatusForTest(fields tlv.TLVs, indication bool) (WDSPacketServiceStatus, error) {
	if indication {
		var raw wds.PktSrvcStatusIndication
		if err := raw.UnmarshalTLVs(fields); err != nil {
			return WDSPacketServiceStatus{}, err
		}
		return packetStatus(&raw)
	}
	var raw wds.GetPktSrvcStatusResponse
	if err := raw.UnmarshalTLVs(withResultTLV(fields)); err != nil {
		return WDSPacketServiceStatus{}, err
	}
	return packetStatusResponse(&raw)
}
