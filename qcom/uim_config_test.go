package qcom

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/damonto/wwan-go/qcom/idl/uim"
	"github.com/damonto/wwan-go/qcom/tlv"
)

func TestUIMConfiguration(t *testing.T) {
	tests := []struct {
		name     string
		mask     uint32
		response tlv.TLVs
		want     uim.GetConfigurationResponse
	}{
		{
			name: "all supported fields",
			mask: uim.GetConfigurationAutomaticSelection |
				uim.GetConfigurationPersonalizationStatus |
				uim.GetConfigurationHaltSubscription,
			response: tlv.TLVs{
				tlv.Bytes(0x10, []byte{1}),
				tlv.Bytes(0x11, []byte{
					2,
					byte(uim.PersoFeatureGWNetwork), 3, 8,
					byte(uim.PersoFeatureGWServiceProvider), 4, 9,
				}),
				tlv.Bytes(0x12, []byte{0}),
				tlv.Bytes(0x13, []byte{
					2,
					1, byte(uim.PersoFeatureGWCorporate), 2, 7,
					0,
				}),
			},
			want: uim.GetConfigurationResponse{
				AutomaticSelection: new(uint8(1)), HaltSubscription: new(uint8(0)),
				PersonalizationStatus: &[]uim.PersonalizationStatusType{
					{Feature: uim.PersoFeatureGWNetwork, VerifyLeft: 3, UnblockLeft: 8},
					{Feature: uim.PersoFeatureGWServiceProvider, VerifyLeft: 4, UnblockLeft: 9},
				},
				ExtendedPersonalizationStatus: &[]uim.PersonalizationStatusOtherSlotsType{
					{
						PersonalizationStatus: []uim.PersonalizationStatusType{
							{
								Feature:     uim.PersoFeatureGWCorporate,
								VerifyLeft:  2,
								UnblockLeft: 7,
							},
						},
					},
					{PersonalizationStatus: []uim.PersonalizationStatusType{}},
				},
			},
		},
		{name: "request all with omitted mask"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &fakeTransport{t: t, calls: []transportCall{{
				check: func(req Request) {
					if req.Service != uim.Service || req.ClientID != 7 || req.MessageID != uim.MessageGetConfiguration {
						t.Fatalf("request = service 0x%02X client %d message 0x%04X", req.Service, req.ClientID, req.MessageID)
					}
					if tt.mask == 0 {
						if len(req.TLVs) != 0 {
							t.Fatalf("TLVs len = %d, want 0", len(req.TLVs))
						}
						return
					}
					assertTLV(t, req.TLVs, 0x10, binary.LittleEndian.AppendUint32(nil, uint32(tt.mask)))
				},
				resp: successResponse(uim.MessageGetConfiguration, tt.response...),
			}}}
			client := &Client{transport: transport, slot: 1, clientIDs: map[ServiceType]uint8{uim.Service: 7}}

			var req uim.GetConfigurationRequest
			if tt.mask != 0 {
				req.ConfigurationMask = &tt.mask
			}
			got, err := Call(context.Background(), client, &req)
			if err != nil {
				t.Fatalf("UIMConfiguration() error = %v", err)
			}
			if !reflect.DeepEqual(*got, tt.want) {
				t.Fatalf("UIMConfiguration() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestUIMConfigurationRejectsMalformedTLVs(t *testing.T) {
	tests := []struct {
		name  string
		typ   byte
		value []byte
	}{
		{name: "automatic selection", typ: 0x10, value: nil},
		{name: "personalization count missing", typ: 0x11, value: nil},
		{name: "personalization truncated", typ: 0x11, value: []byte{1, 0, 3}},
		{name: "personalization count too large", typ: 0x11, value: []byte{21}},
		{name: "halt subscription", typ: 0x12, value: []byte{0, 1}},
		{name: "other-slot count missing", typ: 0x13, value: nil},
		{name: "other-slot truncated", typ: 0x13, value: []byte{1, 1, 0}},
		{name: "other-slot trailing data", typ: 0x13, value: []byte{0, 1}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var config uim.GetConfigurationResponse
			if err := config.UnmarshalTLVs(withResultTLV(tlv.TLVs{tlv.Bytes(tt.typ, tt.value)})); err == nil {
				t.Fatal("UnmarshalTLVs() error = nil, want non-nil")
			}
		})
	}
}

func TestClientATR(t *testing.T) {
	tests := []struct {
		name    string
		resp    Response
		err     error
		want    []byte
		wantErr string
	}{
		{
			name: "success",
			resp: successResponse(uim.MessageGetATR, tlv.Bytes(0x10, []byte{
				0x03, 0x3B, 0x9F, 0x96,
			})),
			want: []byte{0x3B, 0x9F, 0x96},
		},
		{
			name: "missing ATR TLV",
			resp: successResponse(uim.MessageGetATR),
			want: nil,
		},
		{
			name: "truncated ATR",
			resp: successResponse(uim.MessageGetATR, tlv.Bytes(0x10, []byte{
				0x03, 0x3B,
			})),
			wantErr: "unexpected EOF",
		},
		{
			name:    "ATR trailing data",
			resp:    successResponse(uim.MessageGetATR, tlv.Bytes(0x10, []byte{0x01, 0x3B, 0x00})),
			wantErr: "trailing bytes",
		},
		{
			name:    "QMI failure",
			resp:    errorResponse(uim.MessageGetATR, QMIErrorNotSupported),
			wantErr: QMIErrorNotSupported.Error(),
		},
		{
			name:    "transport error",
			err:     errors.New("transport closed"),
			wantErr: "transport closed",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &fakeTransport{
				t: t,
				calls: []transportCall{
					{
						check: func(req Request) {
							if req.MessageID != uim.MessageGetATR {
								t.Fatalf("MessageID = 0x%04X, want 0x%04X", req.MessageID, uim.MessageGetATR)
							}
							assertRequestTimeout(t, req, DefaultRequestTimeout)
							assertTLV(t, req.TLVs, 0x01, []byte{0x02})
						},
						resp: tt.resp,
						err:  tt.err,
					},
				},
			}
			reader := &Client{
				transport: transport,
				slot:      2,
				clientIDs: map[ServiceType]uint8{uim.Service: 7},
			}

			r, err := Call(context.Background(), reader, &uim.GetATRRequest{Slot: uim.Slot(reader.Slot())})
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("ATR() error = %v, want text %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("ATR() error = %v", err)
			}
			got := optionalItems(r.ATRValue)
			if (r.ATRValue == nil) != (tt.want == nil) || !bytes.Equal(got, tt.want) {
				t.Fatalf("ATR() = % X, want % X", got, tt.want)
			}
		})
	}
}

func TestClientPowerPrimitives(t *testing.T) {
	tests := []struct {
		name    string
		run     func(context.Context, *Client) error
		check   func(*testing.T, Request)
		resp    Response
		wantErr string
	}{
		{
			name: "reset",
			run: func(ctx context.Context, r *Client) error {
				_, err := Call(ctx, r, &uim.ResetRequest{})
				return err
			},
			check: func(t *testing.T, req Request) {
				t.Helper()
				if req.MessageID != uim.MessageReset {
					t.Fatalf("MessageID = 0x%04X, want 0x%04X", req.MessageID, uim.MessageReset)
				}
				if len(req.TLVs) != 0 {
					t.Fatalf("TLVs = %+v, want empty", req.TLVs)
				}
			},
			resp: successResponse(uim.MessageReset),
		},
		{
			name: "power off sim",
			run: func(ctx context.Context, r *Client) error {
				return r.PowerOffSIM(ctx, 2)
			},
			check: func(t *testing.T, req Request) {
				t.Helper()
				if req.MessageID != uim.MessagePowerDown {
					t.Fatalf("MessageID = 0x%04X, want 0x%04X", req.MessageID, uim.MessagePowerDown)
				}
				assertTLV(t, req.TLVs, 0x01, []byte{0x02})
			},
			resp: successResponse(uim.MessagePowerDown),
		},
		{
			name: "power on sim",
			run: func(ctx context.Context, r *Client) error {
				return r.PowerOnSIM(ctx, uim.PowerUpRequest{Slot: 2})
			},
			check: func(t *testing.T, req Request) {
				t.Helper()
				if req.MessageID != uim.MessagePowerUp {
					t.Fatalf("MessageID = 0x%04X, want 0x%04X", req.MessageID, uim.MessagePowerUp)
				}
				assertTLV(t, req.TLVs, 0x01, []byte{0x02})
				if _, ok := tlv.Value(req.TLVs, 0x10); ok {
					t.Fatal("PowerOnSIM() includes ignore hot-swap TLV, want omitted")
				}
			},
			resp: successResponse(uim.MessagePowerUp),
		},
		{
			name: "power on sim ignoring hot-swap",
			run: func(ctx context.Context, r *Client) error {
				return r.PowerOnSIM(ctx, uim.PowerUpRequest{Slot: 2, IgnoreHotswapSwitch: new(uint8(1))})
			},
			check: func(t *testing.T, req Request) {
				t.Helper()
				if req.MessageID != uim.MessagePowerUp {
					t.Fatalf("MessageID = 0x%04X, want 0x%04X", req.MessageID, uim.MessagePowerUp)
				}
				assertTLV(t, req.TLVs, 0x01, []byte{0x02})
				assertTLV(t, req.TLVs, 0x10, []byte{0x01})
			},
			resp: successResponse(uim.MessagePowerUp),
		},
		{
			name: "power off sim rejects zero slot",
			run: func(ctx context.Context, r *Client) error {
				return r.PowerOffSIM(ctx, 0)
			},
			wantErr: "slot is zero",
		},
		{
			name: "power on sim rejects zero slot",
			run: func(ctx context.Context, r *Client) error {
				return r.PowerOnSIM(ctx, uim.PowerUpRequest{})
			},
			wantErr: "slot is zero",
		},
		{
			name: "change provisioning session",
			run: func(ctx context.Context, r *Client) error {
				_, err := Call(ctx, r, &uim.ChangeProvisioningSessionRequest{
					SessionChange: uim.SessionChangeType{SessionType: uim.SessionTypePrimaryGW, Activate: 1},
				})
				return err
			},
			check: func(t *testing.T, req Request) {
				t.Helper()
				if req.MessageID != uim.MessageChangeProvisioningSession {
					t.Fatalf("MessageID = 0x%04X, want 0x%04X", req.MessageID, uim.MessageChangeProvisioningSession)
				}
				assertTLV(t, req.TLVs, 0x01, []byte{byte(uim.SessionTypePrimaryGW), 0x01})
				if _, ok := tlv.Value(req.TLVs, 0x10); ok {
					t.Fatal("ChangeProvisioningSession() includes application information TLV, want omitted")
				}
			},
			resp: successResponse(uim.MessageChangeProvisioningSession),
		},
		{
			name: "change provisioning session with application information",
			run: func(ctx context.Context, r *Client) error {
				_, err := Call(ctx, r, &uim.ChangeProvisioningSessionRequest{SessionChange: uim.SessionChangeType{SessionType: uim.SessionTypePrimaryGW, Activate: 1},
					ApplicationInformation: &uim.ApplicationInformationType{Slot: 2, AID: []byte{0xA0, 0x00, 0x00, 0x00, 0x87, 0x10, 0x02}},
				})
				return err
			},
			check: func(t *testing.T, req Request) {
				t.Helper()
				if req.MessageID != uim.MessageChangeProvisioningSession {
					t.Fatalf("MessageID = 0x%04X, want 0x%04X", req.MessageID, uim.MessageChangeProvisioningSession)
				}
				assertTLV(t, req.TLVs, 0x01, []byte{byte(uim.SessionTypePrimaryGW), 0x01})
				assertTLV(t, req.TLVs, 0x10, []byte{0x02, 0x07, 0xA0, 0x00, 0x00, 0x00, 0x87, 0x10, 0x02})
			},
			resp: successResponse(uim.MessageChangeProvisioningSession),
		},
		{
			name: "change provisioning session rejects long aid",
			run: func(ctx context.Context, r *Client) error {
				_, err := Call(ctx, r, &uim.ChangeProvisioningSessionRequest{SessionChange: uim.SessionChangeType{SessionType: uim.SessionTypePrimaryGW, Activate: 1},
					ApplicationInformation: &uim.ApplicationInformationType{Slot: 2, AID: bytes.Repeat([]byte{0xA0}, uim.AIDMax+1)},
				})
				return err
			},
			wantErr: "exceeds",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &fakeTransport{t: t}
			if tt.check != nil {
				transport.calls = []transportCall{{
					check: func(req Request) {
						if req.Service != uim.Service || req.ClientID != 7 {
							t.Fatalf("request = service %#x client %d, want UIM client 7", req.Service, req.ClientID)
						}
						assertRequestTimeout(t, req, DefaultRequestTimeout)
						tt.check(t, req)
					},
					resp: tt.resp,
				}}
			}
			reader := &Client{
				transport: transport,
				slot:      1,
				clientIDs: map[ServiceType]uint8{uim.Service: 7},
			}

			err := tt.run(context.Background(), reader)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("%s error = %v, want text %q", tt.name, err, tt.wantErr)
				}
				if transport.idx != 0 {
					t.Fatalf("Do() calls = %d, want 0", transport.idx)
				}
				return
			}
			if err != nil {
				t.Fatalf("%s error = %v", tt.name, err)
			}
			if transport.idx != len(transport.calls) {
				t.Fatalf("Do() calls = %d, want %d", transport.idx, len(transport.calls))
			}
		})
	}
}
