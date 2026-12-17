package qcom

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/damonto/wwan-go/qcom/idl/pdc"
	"github.com/damonto/wwan-go/qcom/tlv"
)

func TestClientPDCOperations(t *testing.T) {
	configType := pdc.ConfigTypeModemSw
	tests := []struct {
		name    string
		calls   []pdcTransportCall
		run     func(context.Context, *Client) error
		wantErr error
	}{
		{
			name: "selected configuration filters token",
			calls: []pdcTransportCall{{
				check: func(req Request) {
					if req.Service != pdc.Service || req.ClientID != 7 || req.MessageID != pdc.MessageGetSelectedConfig {
						t.Fatalf("request = %+v", req)
					}
					assertTLV(t, req.TLVs, 0x10, []byte{1, 0, 0, 0})
				},
				resp: successResponse(pdc.MessageGetSelectedConfig),
				indications: []Indication{
					{MessageID: pdc.MessageGetSelectedConfig, TLVs: pdcIndicationTLVs(QMIErrorNone, 9)},
					{MessageID: pdc.MessageGetSelectedConfig, TLVs: append(pdcIndicationTLVs(QMIErrorNone, 1), tlv.Bytes(0x11, []byte{2, 'a', '1'}))},
				},
			}},
			run: func(ctx context.Context, client *Client) error {
				got, err := CallPDC(ctx, client, &pdc.GetSelectedConfigRequest{ConfigType: pdc.ConfigTypeModemSw})
				if err == nil && (got.ActiveConfigID == nil || !slices.Equal(*got.ActiveConfigID, []byte("a1"))) {
					t.Fatalf("selected = %+v", got)
				}
				return err
			},
		},
		{
			name: "select configuration",
			calls: []pdcTransportCall{{
				check: func(req Request) {
					if req.MessageID != pdc.MessageSetSelectedConfig {
						t.Fatalf("MessageID = 0x%04X", req.MessageID)
					}
					assertTLV(t, req.TLVs, 0x01, []byte{1, 0, 0, 0, 2, 'i', 'd'})
				},
				resp:        successResponse(pdc.MessageSetSelectedConfig),
				indications: []Indication{{MessageID: pdc.MessageSetSelectedConfig, TLVs: pdcIndicationTLVs(QMIErrorNone, 1)}},
			}},
			run: func(ctx context.Context, client *Client) error {
				_, err := CallPDC(ctx, client, &pdc.SetSelectedConfigRequest{
					NewConfigInfo: pdc.ConfigInfoReqType{ConfigType: pdc.ConfigTypeModemSw, ConfigID: []byte("id")},
				})
				return err
			},
		},
		{
			name: "activate configuration",
			calls: []pdcTransportCall{{
				check: func(req Request) {
					if req.MessageID != pdc.MessageActivateConfig {
						t.Fatalf("MessageID = 0x%04X", req.MessageID)
					}
					assertTLV(t, req.TLVs, 0x01, []byte{1, 0, 0, 0})
				},
				resp:        successResponse(pdc.MessageActivateConfig),
				indications: []Indication{{MessageID: pdc.MessageActivateConfig, TLVs: pdcIndicationTLVs(QMIErrorNone, 1)}},
			}},
			run: func(ctx context.Context, client *Client) error {
				_, err := CallPDC(ctx, client, &pdc.ActivateConfigRequest{ConfigType: pdc.ConfigTypeModemSw})
				return err
			},
		},
		{
			name: "configuration info",
			calls: []pdcTransportCall{{
				check: func(req Request) {
					if req.MessageID != pdc.MessageGetConfigInfo {
						t.Fatalf("MessageID = 0x%04X", req.MessageID)
					}
				},
				resp: successResponse(pdc.MessageGetConfigInfo),
				indications: []Indication{{MessageID: pdc.MessageGetConfigInfo, TLVs: append(
					pdcIndicationTLVs(QMIErrorNone, 1),
					tlv.Uint(0x11, uint32(42)),
					tlv.Bytes(0x12, []byte{3, 'm', 'b', 'n'}),
				)}},
			}},
			run: func(ctx context.Context, client *Client) error {
				got, err := CallPDC(ctx, client, &pdc.GetConfigInfoRequest{
					NewConfigInfo: pdc.ConfigInfoReqType{
						ConfigType: pdc.ConfigTypeModemSw,
						ConfigID:   []byte("id"),
					},
				})
				if err == nil && (got.ConfigSize == nil || *got.ConfigSize != 42 || got.ConfigDesc == nil || string(*got.ConfigDesc) != "mbn") {
					t.Fatalf("info = %+v", got)
				}
				return err
			},
		},
		{
			name: "configuration list frames",
			calls: []pdcTransportCall{{
				check: func(req Request) {
					if req.MessageID != pdc.MessageListConfigs {
						t.Fatalf("MessageID = 0x%04X", req.MessageID)
					}
					assertTLV(t, req.TLVs, 0x11, []byte{1, 0, 0, 0})
					assertTLV(t, req.TLVs, 0x12, []byte{1})
					if len(req.TLVs) != 3 {
						t.Fatalf("TLVs len = %d, want 3", len(req.TLVs))
					}
				},
				resp: successResponse(pdc.MessageListConfigs),
				indications: []Indication{
					{MessageID: pdc.MessageListConfigs, TLVs: append(
						pdcIndicationTLVs(QMIErrorNone, 1),
						tlv.Bytes(0x11, []byte{1, 1, 0, 0, 0, 1, 'a'}),
						tlv.Uint(0x12, uint8(1)),
					)},
					{MessageID: pdc.MessageListConfigs, TLVs: append(
						pdcIndicationTLVs(QMIErrorNone, 1),
						tlv.Bytes(0x11, []byte{1, 1, 0, 0, 0, 1, 'b'}),
						tlv.Uint(0x12, uint8(0)),
					)},
				},
			}},
			run: func(ctx context.Context, client *Client) error {
				got, err := client.PDCConfigurations(ctx, configType)
				if err == nil {
					want := []pdc.ConfigInfoRespType{
						{ConfigType: pdc.ConfigTypeModemSw, ConfigID: []byte("a")},
						{ConfigType: pdc.ConfigTypeModemSw, ConfigID: []byte("b")},
					}
					if !reflect.DeepEqual(got, want) {
						t.Fatalf("configurations = %+v, want %+v", got, want)
					}
				}
				return err
			},
		},
		{
			name: "indication error",
			calls: []pdcTransportCall{{
				resp:        successResponse(pdc.MessageSetSelectedConfig),
				indications: []Indication{{MessageID: pdc.MessageSetSelectedConfig, TLVs: pdcIndicationTLVs(QMIErrorInternal, 1)}},
			}},
			run: func(ctx context.Context, client *Client) error {
				_, err := CallPDC(ctx, client, &pdc.SetSelectedConfigRequest{
					NewConfigInfo: pdc.ConfigInfoReqType{ConfigType: pdc.ConfigTypeModemSw, ConfigID: []byte("id")},
				})
				return err
			},
			wantErr: QMIErrorInternal,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &pdcTestTransport{t: t, calls: tt.calls}
			client := &Client{transport: transport, clientIDs: map[ServiceType]uint8{pdc.Service: 7}}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			err := tt.run(ctx, client)
			switch {
			case tt.wantErr != nil:
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("operation error = %v, want %v", err, tt.wantErr)
				}
			case err != nil:
				t.Fatalf("operation error = %v", err)
			}
			if got := transport.callCount(); got != len(tt.calls) {
				t.Fatalf("Do() calls = %d, want %d", got, len(tt.calls))
			}
		})
	}
}

func TestPDCWatchRefresh(t *testing.T) {
	tests := []struct {
		name string
	}{
		{name: "register event and unregister"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &pdcTestTransport{t: t, calls: []pdcTransportCall{
				{
					check: func(req Request) {
						if req.MessageID != pdc.MessageIndicationRegister || len(req.TLVs) != 2 {
							t.Fatalf("register request = %+v", req)
						}
						assertTLV(t, req.TLVs, 0x10, []byte{0})
						assertTLV(t, req.TLVs, 0x11, []byte{1})
					},
					resp: successResponse(pdc.MessageIndicationRegister),
				},
				{
					check: func(req Request) {
						assertTLV(t, req.TLVs, 0x10, []byte{0})
						assertTLV(t, req.TLVs, 0x11, []byte{0})
					},
					resp: successResponse(pdc.MessageIndicationRegister),
				},
			}}
			client := &Client{transport: transport, clientIDs: map[ServiceType]uint8{pdc.Service: 7}}
			ctx, cancel := context.WithCancel(context.Background())
			events, err := client.PDCWatchRefresh(ctx)
			if err != nil {
				cancel()
				t.Fatalf("PDCWatchRefresh() error = %v", err)
			}
			transport.emit(Indication{Service: pdc.Service, ClientID: 7, MessageID: pdc.MessageRefresh, TLVs: tlv.TLVs{
				tlv.Uint(0x01, uint32(pdc.EventClientRefresh)),
				tlv.Uint(0x10, uint32(2)),
			}})
			select {
			case event := <-events:
				if event.RefreshEvent != pdc.EventClientRefresh || event.SubscriptionID == nil || *event.SubscriptionID != 2 {
					t.Fatalf("event = %+v", event)
				}
			case <-time.After(time.Second):
				t.Fatal("timed out waiting for refresh event")
			}
			cancel()
			transport.waitCalls(t, 2)
		})
	}
}

func TestPDCWatchConfigChanges(t *testing.T) {
	tests := []struct {
		name string
	}{
		{name: "register change and unregister"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &pdcTestTransport{t: t, calls: []pdcTransportCall{
				{
					check: func(req Request) {
						assertTLV(t, req.TLVs, 0x10, []byte{1})
						assertTLV(t, req.TLVs, 0x11, []byte{0})
					},
					resp: successResponse(pdc.MessageIndicationRegister),
				},
				{
					check: func(req Request) {
						assertTLV(t, req.TLVs, 0x10, []byte{0})
						assertTLV(t, req.TLVs, 0x11, []byte{0})
					},
					resp: successResponse(pdc.MessageIndicationRegister),
				},
			}}
			client := &Client{transport: transport, clientIDs: map[ServiceType]uint8{pdc.Service: 7}}
			ctx, cancel := context.WithCancel(context.Background())
			configs, err := client.PDCWatchConfigChanges(ctx)
			if err != nil {
				cancel()
				t.Fatalf("PDCWatchConfigChanges() error = %v", err)
			}
			transport.emit(Indication{Service: pdc.Service, ClientID: 7, MessageID: pdc.MessageConfigChange, TLVs: tlv.TLVs{
				tlv.Bytes(0x01, []byte{1, 0, 0, 0, 2, 'i', 'd'}),
			}})
			select {
			case config := <-configs:
				if config.ConfigType != pdc.ConfigTypeModemSw || !slices.Equal(config.ConfigID, []byte("id")) {
					t.Fatalf("config = %+v", config)
				}
			case <-time.After(time.Second):
				t.Fatal("timed out waiting for configuration change")
			}
			cancel()
			transport.waitCalls(t, 2)
		})
	}
}

func pdcIndicationTLVs(qmiErr QMIError, token uint32) tlv.TLVs {
	return tlv.TLVs{
		tlv.Uint(0x01, uint16(qmiErr)),
		tlv.Uint(0x10, token),
	}
}

type pdcTransportCall struct {
	check       func(Request)
	resp        Response
	err         error
	indications []Indication
}

type pdcTestTransport struct {
	mu       sync.Mutex
	t        testing.TB
	calls    []pdcTransportCall
	index    int
	channels map[MessageID][]chan Indication
}

func (t *pdcTestTransport) emit(indication Indication) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, ch := range t.channels[indication.MessageID] {
		ch <- indication
	}
}

func (t *pdcTestTransport) callCount() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.index
}

func (t *pdcTestTransport) waitCalls(tb testing.TB, want int) {
	tb.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if t.callCount() >= want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	tb.Fatalf("Do() calls = %d, want %d", t.callCount(), want)
}
func (t *pdcTestTransport) Do(_ context.Context, req Request) (Response, error) {
	t.t.Helper()
	t.mu.Lock()
	if t.index >= len(t.calls) {
		t.mu.Unlock()
		t.t.Fatalf("Do() got unexpected request: %+v", req)
	}
	call := t.calls[t.index]
	t.index++
	t.mu.Unlock()
	if call.check != nil {
		call.check(req)
	}
	for _, indication := range call.indications {
		t.emit(indication)
	}
	return call.resp, call.err
}
func (t *pdcTestTransport) Indications(ctx context.Context, _ ServiceType, _ uint8, id MessageID) (<-chan Indication, error) {
	ch := make(chan Indication, 8)
	t.mu.Lock()
	if t.channels == nil {
		t.channels = make(map[MessageID][]chan Indication)
	}
	t.channels[id] = append(t.channels[id], ch)
	t.mu.Unlock()
	go func() {
		<-ctx.Done()
		t.mu.Lock()
		channels := t.channels[id]
		for index, candidate := range channels {
			if candidate == ch {
				t.channels[id] = slices.Delete(channels, index, index+1)
				break
			}
		}
		close(ch)
		t.mu.Unlock()
	}()
	return ch, nil
}
func (t *pdcTestTransport) Close() error {
	return nil
}
