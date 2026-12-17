package qcom

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/damonto/wwan-go/qcom/idl/pdc"
	"github.com/damonto/wwan-go/qcom/tlv"
)

func TestClientPDCManagementOperations(t *testing.T) {
	subscription := uint32(2)
	tests := []struct {
		name    string
		message MessageID
		call    func(context.Context, *Client) error
		check   func(*testing.T, Request)
		resp    Response
		ind     tlv.TLVs
	}{
		{
			name:    "reset",
			message: pdc.MessageReset,
			call: func(ctx context.Context, c *Client) error {
				_, err := Call(ctx, c, &pdc.ResetRequest{})
				return err
			},
			check: func(t *testing.T, req Request) {
				if len(req.TLVs) != 0 {
					t.Fatalf("TLVs len = %d, want 0", len(req.TLVs))
				}
			},
			resp: successResponse(pdc.MessageReset),
		},
		{
			name:    "delete configuration",
			message: pdc.MessageDeleteConfig,
			call: func(ctx context.Context, c *Client) error {
				return c.PDCDeleteConfiguration(ctx, pdc.ConfigInfoReqType{ConfigType: pdc.ConfigTypeModemSw, ConfigID: []byte("id")})
			},
			check: func(t *testing.T, req Request) {
				assertTLV(t, req.TLVs, 0x11, []byte{2, 'i', 'd'})
			},
			resp: successResponse(pdc.MessageDeleteConfig),
			ind:  pdcIndicationTLVs(QMIErrorNone, 1),
		},
		{
			name:    "configuration limits",
			message: pdc.MessageGetConfigLimits,
			call: func(ctx context.Context, c *Client) error {
				got, err := CallPDC(ctx, c, &pdc.GetConfigLimitsRequest{ConfigType: pdc.ConfigTypeModemSw})
				if err == nil && (got.MaxConfigSize == nil || *got.MaxConfigSize != 8192 || got.CurrConfigSize == nil || *got.CurrConfigSize != 1024) {
					t.Fatalf("limits = %+v", got)
				}
				return err
			},
			check: func(t *testing.T, req Request) {
				assertTLV(t, req.TLVs, 0x01, []byte{1, 0, 0, 0})
			},
			resp: successResponse(pdc.MessageGetConfigLimits),
			ind: append(pdcIndicationTLVs(QMIErrorNone, 1),
				tlv.Bytes(0x11, binary.LittleEndian.AppendUint64(nil, 8192)),
				tlv.Bytes(0x12, binary.LittleEndian.AppendUint64(nil, 1024)),
			),
		},
		{
			name:    "default configuration info",
			message: pdc.MessageGetDefaultConfigInfo,
			call: func(ctx context.Context, c *Client) error {
				got, err := CallPDC(ctx, c, &pdc.GetDefaultConfigInfoRequest{ConfigType: pdc.ConfigTypeModemPlatform})
				if err == nil && (got.ConfigVersion == nil || *got.ConfigVersion != 3 || got.ConfigDesc == nil || string(*got.ConfigDesc) != "base") {
					t.Fatalf("info = %+v", got)
				}
				return err
			},
			check: func(t *testing.T, req Request) {
				assertTLV(t, req.TLVs, 0x01, []byte{0, 0, 0, 0})
			},
			resp: successResponse(pdc.MessageGetDefaultConfigInfo),
			ind: append(pdcIndicationTLVs(QMIErrorNone, 1),
				tlv.Uint(0x11, uint32(3)),
				tlv.Bytes(0x13, []byte{4, 'b', 'a', 's', 'e'}),
			),
		},
		{
			name:    "deactivate configuration",
			message: pdc.MessageDeactivateConfig,
			call: func(ctx context.Context, c *Client) error {
				_, err := CallPDC(ctx, c, &pdc.DeactivateConfigRequest{ConfigType: pdc.ConfigTypeModemSw, SubscriptionID: &subscription})
				return err
			},
			check: func(t *testing.T, req Request) {
				assertTLV(t, req.TLVs, 0x11, []byte{2, 0, 0, 0})
			},
			resp: successResponse(pdc.MessageDeactivateConfig),
			ind:  pdcIndicationTLVs(QMIErrorNone, 1),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			call := pdcTransportCall{
				check: func(req Request) {
					if req.Service != pdc.Service || req.ClientID != 7 || req.MessageID != tt.message {
						t.Fatalf("request = %+v", req)
					}
					tt.check(t, req)
				},
				resp: tt.resp,
			}
			if tt.ind != nil {
				call.indications = []Indication{{Service: pdc.Service, ClientID: 7, MessageID: tt.message, TLVs: tt.ind}}
			}
			transport := &pdcTestTransport{t: t, calls: []pdcTransportCall{call}}
			client := &Client{transport: transport, clientIDs: map[ServiceType]uint8{pdc.Service: 7}}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			if err := tt.call(ctx, client); err != nil {
				t.Fatalf("call() error = %v", err)
			}
		})
	}
}

func TestClientPDCLoadConfiguration(t *testing.T) {
	data := []byte(strings.Repeat("a", pdcLoadChunkSize) + "xyz")
	tests := []struct {
		name string
	}{
		{name: "two frames"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			storage := pdc.StorageRemote
			transport := &pdcTestTransport{t: t, calls: []pdcTransportCall{
				{
					check: func(req Request) {
						if req.MessageID != pdc.MessageLoadConfig {
							t.Fatalf("MessageID = 0x%04X", req.MessageID)
						}
						value, ok := tlv.Value(req.TLVs, 0x01)
						if !ok || len(value) != 4+1+2+4+2+pdcLoadChunkSize {
							t.Fatalf("frame length = %d", len(value))
						}
						if binary.LittleEndian.Uint16(value[11:13]) != pdcLoadChunkSize || !bytes.Equal(value[13:], data[:pdcLoadChunkSize]) {
							t.Fatal("first frame data mismatch")
						}
						assertTLV(t, req.TLVs, 0x10, []byte{1, 0, 0, 0})
						assertTLV(t, req.TLVs, 0x11, []byte{1, 0, 0, 0})
					},
					resp: successResponse(pdc.MessageLoadConfig, tlv.Uint(0x10, uint8(0))),
					indications: []Indication{{MessageID: pdc.MessageLoadConfig, TLVs: append(
						pdcIndicationTLVs(QMIErrorNone, 1),
						tlv.Uint(0x11, uint32(pdcLoadChunkSize)),
						tlv.Uint(0x12, uint32(3)),
					)}},
				},
				{
					check: func(req Request) {
						value, ok := tlv.Value(req.TLVs, 0x01)
						if !ok || binary.LittleEndian.Uint16(value[11:13]) != 3 || !bytes.Equal(value[13:], []byte("xyz")) {
							t.Fatalf("second frame = % X", value)
						}
						assertTLV(t, req.TLVs, 0x10, []byte{2, 0, 0, 0})
					},
					resp: successResponse(pdc.MessageLoadConfig),
					indications: []Indication{{MessageID: pdc.MessageLoadConfig, TLVs: append(
						pdcIndicationTLVs(QMIErrorNone, 2),
						tlv.Uint(0x11, uint32(len(data))),
						tlv.Uint(0x12, uint32(0)),
					)}},
				},
			}}
			client := &Client{transport: transport, clientIDs: map[ServiceType]uint8{pdc.Service: 7}}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			err := client.PDCLoadConfiguration(ctx, PDCConfigLoad{
				Config: pdc.ConfigInfoReqType{ConfigType: pdc.ConfigTypeModemSw, ConfigID: []byte("id")},
				Data:   data, Storage: &storage,
			})
			if err != nil {
				t.Fatalf("PDCLoadConfiguration() error = %v", err)
			}
			if got := transport.callCount(); got != 2 {
				t.Fatalf("Do() calls = %d, want 2", got)
			}
		})
	}
}

func TestClientPDCLoadConfigurationErrors(t *testing.T) {
	tests := []struct {
		name    string
		load    PDCConfigLoad
		calls   []pdcTransportCall
		wantErr string
	}{
		{
			name:    "empty data",
			load:    PDCConfigLoad{Config: pdc.ConfigInfoReqType{ConfigType: pdc.ConfigTypeModemSw, ConfigID: []byte("id")}},
			wantErr: "data is empty",
		},
		{
			name:    "response frame reset",
			load:    PDCConfigLoad{Config: pdc.ConfigInfoReqType{ConfigType: pdc.ConfigTypeModemSw, ConfigID: []byte("id")}, Data: []byte{1}},
			calls:   []pdcTransportCall{{resp: successResponse(pdc.MessageLoadConfig, tlv.Uint(0x10, uint8(1)))}},
			wantErr: "reset accumulated",
		},
		{
			name: "remaining size missing",
			load: PDCConfigLoad{Config: pdc.ConfigInfoReqType{ConfigType: pdc.ConfigTypeModemSw, ConfigID: []byte("id")}, Data: []byte{1}},
			calls: []pdcTransportCall{{
				resp:        successResponse(pdc.MessageLoadConfig),
				indications: []Indication{{MessageID: pdc.MessageLoadConfig, TLVs: pdcIndicationTLVs(QMIErrorNone, 1)}},
			}},
			wantErr: "remaining configuration size is missing",
		},
		{
			name: "received size mismatch",
			load: PDCConfigLoad{Config: pdc.ConfigInfoReqType{ConfigType: pdc.ConfigTypeModemSw, ConfigID: []byte("id")}, Data: []byte{1}},
			calls: []pdcTransportCall{{
				resp: successResponse(pdc.MessageLoadConfig),
				indications: []Indication{{MessageID: pdc.MessageLoadConfig, TLVs: append(
					pdcIndicationTLVs(QMIErrorNone, 1),
					tlv.Uint(0x11, uint32(0)),
					tlv.Uint(0x12, uint32(0)),
				)}},
			}},
			wantErr: "received configuration size",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &pdcTestTransport{t: t, calls: tt.calls}
			client := &Client{transport: transport, clientIDs: map[ServiceType]uint8{pdc.Service: 7}}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			err := client.PDCLoadConfiguration(ctx, tt.load)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("PDCLoadConfiguration() error = %v, want text %q", err, tt.wantErr)
			}
		})
	}
}

func TestClientPDCManagementIndicationError(t *testing.T) {
	tests := []struct {
		name string
	}{
		{name: "delete indication error"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &pdcTestTransport{t: t, calls: []pdcTransportCall{{
				resp:        successResponse(pdc.MessageDeleteConfig),
				indications: []Indication{{MessageID: pdc.MessageDeleteConfig, TLVs: pdcIndicationTLVs(QMIErrorInternal, 1)}},
			}}}
			client := &Client{transport: transport, clientIDs: map[ServiceType]uint8{pdc.Service: 7}}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			err := client.PDCDeleteConfiguration(ctx, pdc.ConfigInfoReqType{ConfigType: pdc.ConfigTypeModemSw, ConfigID: []byte("id")})
			if !errors.Is(err, QMIErrorInternal) {
				t.Fatalf("PDCDeleteConfiguration() error = %v, want %v", err, QMIErrorInternal)
			}
		})
	}
}

func TestClientPDCDeleteConfigurationValidation(t *testing.T) {
	tests := []struct {
		name   string
		config pdc.ConfigInfoReqType
	}{
		{name: "empty ID", config: pdc.ConfigInfoReqType{ConfigType: pdc.ConfigTypeModemSw}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := &Client{}
			if err := client.PDCDeleteConfiguration(context.Background(), tt.config); err == nil {
				t.Fatal("PDCDeleteConfiguration() error = nil, want non-nil")
			}
		})
	}
}
