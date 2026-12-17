package qcom

import (
	"bytes"
	"context"
	"encoding/binary"
	"strings"
	"testing"
	"time"

	"github.com/damonto/wwan-go/qcom/idl/cat2"
	"github.com/damonto/wwan-go/qcom/idl/ctl"
	"github.com/damonto/wwan-go/qcom/tlv"
)

func TestCATCommandUnmarshalTLVs(t *testing.T) {
	raw := []byte{0xD0, 0x09, 0x81, 0x03, 0x01, 0x40, 0x01, 0x82, 0x02, 0x81, 0x82}
	commandValue := append([]byte{4, 3, 2, 1, byte(len(raw)), 0}, raw...)

	tests := []struct {
		name          string
		tlvs          tlv.TLVs
		wantResponse  cat2.IndicationExpectedResponse
		responseKnown bool
		wantErr       bool
	}{
		{
			name: "terminal response",
			tlvs: tlv.TLVs{
				tlv.Uint(0x68, uint32(cat2.ExpectedResponseTr)),
				tlv.Bytes(0x66, commandValue),
			},
			wantResponse:  cat2.ExpectedResponseTr,
			responseKnown: true,
		},
		{
			name: "event confirmation with extra metadata",
			tlvs: tlv.TLVs{
				tlv.Bytes(0x66, commandValue),
				tlv.Uint(0x68, uint32(cat2.ExpectedResponseEventConf)),
				tlv.Bytes(0x69, []byte{3, 1, 0, 0, 0}),
			},
			wantResponse:  cat2.ExpectedResponseEventConf,
			responseKnown: true,
		},
		{
			name: "reserved metadata ignored",
			tlvs: tlv.TLVs{
				tlv.Bytes(0x66, commandValue),
				tlv.Uint(0x68, uint32(2)),
				tlv.Bytes(0x69, []byte{3, 2, 0, 0, 0}),
			},
		},
		{
			name:    "malformed response type",
			tlvs:    tlv.TLVs{tlv.Bytes(0x66, commandValue), tlv.Bytes(0x68, []byte{0})},
			wantErr: true,
		},
		{
			name:    "missing raw command",
			tlvs:    tlv.TLVs{tlv.Uint(0x68, uint32(cat2.ExpectedResponseTr))},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := decodeCATCommand(tt.tlvs)
			if (err != nil) != tt.wantErr {
				t.Fatalf("CATCommand.UnmarshalTLVs() error = %v, wantErr %t", err, tt.wantErr)
			}
			if tt.wantErr {
				return
			}
			if got.Ref != 0x01020304 || !bytes.Equal(got.Data, raw) {
				t.Fatalf("CATCommand.UnmarshalTLVs() command = %+v, want ref 0x01020304 data % X", got, raw)
			}
			if got.ExpectedResponse != tt.wantResponse || got.ExpectedResponseKnown != tt.responseKnown {
				t.Errorf("CATCommand.UnmarshalTLVs() response = %d, known %t; want %d, known %t", got.ExpectedResponse, got.ExpectedResponseKnown, tt.wantResponse, tt.responseKnown)
			}
		})
	}
}

func TestCATTerminalResponse(t *testing.T) {
	reader := &Client{
		transport: &fakeTransport{
			t: t,
			calls: []transportCall{{
				check: func(req Request) {
					if req.MessageID != cat2.MessageSendTr {
						t.Fatalf("messageID = 0x%04X, want 0x%04X", req.MessageID, cat2.MessageSendTr)
					}
					value, ok := tlv.Value(req.TLVs, 0x01)
					if !ok {
						t.Fatal("terminal response TLV missing")
					}
					want := binary.LittleEndian.AppendUint32(nil, 0xAABBCCDD)
					want = binary.LittleEndian.AppendUint16(want, 3)
					want = append(want, 0x81, 0x01, 0x00)
					if !bytes.Equal(value, want) {
						t.Fatalf("terminal response TLV = % X, want % X", value, want)
					}
					assertTLV(t, req.TLVs, 0x10, []byte{0x01})
				},
				resp: successResponse(cat2.MessageSendTr),
			}},
		},
		slot:       1,
		catService: cat2.Service,
		clientIDs:  map[ServiceType]uint8{cat2.Service: 7},
	}

	if err := NewCAT(reader).TerminalResponse(context.Background(), 0xAABBCCDD, []byte{0x81, 0x01, 0x00}); err != nil {
		t.Fatalf("TerminalResponse() error = %v", err)
	}
}

func TestCATTerminalResponseRejectsOversize(t *testing.T) {
	reader := &Client{
		transport:  &fakeTransport{t: t},
		slot:       1,
		catService: cat2.Service,
		clientIDs:  map[ServiceType]uint8{cat2.Service: 7},
	}

	if err := NewCAT(reader).TerminalResponse(context.Background(), 1, bytes.Repeat([]byte{0xAA}, cat2.TerminalResponseMaxLength+1)); err == nil {
		t.Fatal("TerminalResponse() error = nil, want non-nil")
	}
}

func TestCATEventConfirmation(t *testing.T) {
	yes := true
	no := false
	tests := []struct {
		name         string
		confirmation CATEventConfirmation
		wantTLVs     map[byte][]byte
	}{
		{
			name: "user and icon confirmation",
			confirmation: CATEventConfirmation{
				UserConfirmed: &yes,
				IconDisplayed: &no,
			},
			wantTLVs: map[byte][]byte{
				0x10: {0x01},
				0x11: {0x00},
				0x12: {0x01},
			},
		},
		{
			name: "icon confirmation only",
			confirmation: CATEventConfirmation{
				IconDisplayed: &no,
			},
			wantTLVs: map[byte][]byte{
				0x11: {0x00},
				0x12: {0x01},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &fakeTransport{t: t, calls: []transportCall{{
				check: func(req Request) {
					if req.MessageID != cat2.MessageEventConfirmation {
						t.Fatalf("messageID = 0x%04X, want 0x%04X", req.MessageID, cat2.MessageEventConfirmation)
					}
					for tag, want := range tt.wantTLVs {
						assertTLV(t, req.TLVs, tag, want)
					}
				},
				resp: successResponse(cat2.MessageEventConfirmation),
			}}}
			reader := &Client{
				transport:  transport,
				slot:       1,
				catService: cat2.Service,
				clientIDs:  map[ServiceType]uint8{cat2.Service: 7},
			}

			if err := NewCAT(reader).EventConfirmation(context.Background(), tt.confirmation); err != nil {
				t.Fatalf("EventConfirmation() error = %v", err)
			}
			if got := transport.callCount(); got != 1 {
				t.Fatalf("Do() calls = %d, want 1", got)
			}
		})
	}
}

func TestCATConfiguration(t *testing.T) {
	tests := []struct {
		name string
		resp Response
		want CATConfiguration
	}{
		{
			name: "mode only",
			resp: successResponse(cat2.MessageGetConfiguration,
				tlv.Bytes(0x10, []byte{byte(cat2.ConfigModeGobi)}),
			),
			want: CATConfiguration{Mode: cat2.ConfigModeGobi},
		},
		{
			name: "custom profile",
			resp: successResponse(cat2.MessageGetConfiguration,
				tlv.Bytes(0x10, []byte{byte(cat2.ConfigModeCustomRaw)}),
				tlv.Bytes(0x11, []byte{0x02, 0x11, 0x22}),
			),
			want: CATConfiguration{Mode: cat2.ConfigModeCustomRaw, CustomProfile: []byte{0x11, 0x22}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reader := &Client{
				transport: &fakeTransport{
					t: t,
					calls: []transportCall{{
						check: func(req Request) {
							if req.MessageID != cat2.MessageGetConfiguration {
								t.Fatalf("messageID = 0x%04X, want 0x%04X", req.MessageID, cat2.MessageGetConfiguration)
							}
						},
						resp: tt.resp,
					}},
				},
				slot:       1,
				catService: cat2.Service,
				clientIDs:  map[ServiceType]uint8{cat2.Service: 7},
			}

			got, err := NewCAT(reader).Configuration(context.Background())
			if err != nil {
				t.Fatalf("Configuration() error = %v", err)
			}
			if got.Mode != tt.want.Mode || !bytes.Equal(got.CustomProfile, tt.want.CustomProfile) {
				t.Fatalf("Configuration() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestCATSetConfiguration(t *testing.T) {
	tests := []struct {
		name   string
		config CATConfiguration
		want   []byte
	}{
		{
			name:   "mode only",
			config: CATConfiguration{Mode: cat2.ConfigModeGobi},
		},
		{
			name:   "custom profile",
			config: CATConfiguration{Mode: cat2.ConfigModeCustomRaw, CustomProfile: []byte{0x11, 0x22}},
			want:   []byte{0x02, 0x11, 0x22},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reader := &Client{
				transport: &fakeTransport{
					t: t,
					calls: []transportCall{{
						check: func(req Request) {
							if req.MessageID != cat2.MessageSetConfiguration {
								t.Fatalf("messageID = 0x%04X, want 0x%04X", req.MessageID, cat2.MessageSetConfiguration)
							}
							assertTLV(t, req.TLVs, 0x01, []byte{byte(tt.config.Mode)})
							value, ok := tlv.Value(req.TLVs, 0x10)
							if !bytes.Equal(value, tt.want) || ok != (tt.want != nil) {
								t.Fatalf("custom profile TLV = % X, present %v; want % X", value, ok, tt.want)
							}
						},
						resp: successResponse(cat2.MessageSetConfiguration),
					}},
				},
				slot:       1,
				catService: cat2.Service,
				clientIDs:  map[ServiceType]uint8{cat2.Service: 7},
			}

			if err := NewCAT(reader).SetConfiguration(context.Background(), tt.config); err != nil {
				t.Fatalf("SetConfiguration() error = %v", err)
			}
		})
	}
}

func TestCATSetConfigurationProfileLimit(t *testing.T) {
	tests := []struct {
		name    string
		length  int
		wantErr bool
	}{
		{
			name:   "maximum profile",
			length: cat2.TerminalProfileMaxLength,
		},
		{
			name:    "profile too long",
			length:  cat2.TerminalProfileMaxLength + 1,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &fakeTransport{t: t}
			if !tt.wantErr {
				transport.calls = []transportCall{{resp: successResponse(cat2.MessageSetConfiguration)}}
			}
			client := &Client{
				transport:  transport,
				slot:       1,
				catService: cat2.Service,
				clientIDs:  map[ServiceType]uint8{cat2.Service: 7},
			}

			err := NewCAT(client).SetConfiguration(context.Background(), CATConfiguration{
				Mode:          cat2.ConfigModeCustomRaw,
				CustomProfile: bytes.Repeat([]byte{0xFF}, tt.length),
			})
			if (err != nil) != tt.wantErr {
				t.Fatalf("SetConfiguration() error = %v, wantErr %t", err, tt.wantErr)
			}
			wantCalls := 1
			if tt.wantErr {
				wantCalls = 0
			}
			if got := transport.callCount(); got != wantCalls {
				t.Fatalf("Do() calls = %d, want %d", got, wantCalls)
			}
		})
	}
}

func TestCATEnvelope(t *testing.T) {
	envelope := []byte{0xD3, 0x07, 0x82, 0x02, 0x01, 0x81, 0x90, 0x01, 0x02}
	reader := &Client{
		transport: &fakeTransport{
			t: t,
			calls: []transportCall{{
				check: func(req Request) {
					if req.MessageID != cat2.MessageSendEnvelopeCmd {
						t.Fatalf("messageID = 0x%04X, want 0x%04X", req.MessageID, cat2.MessageSendEnvelopeCmd)
					}
					value := binary.LittleEndian.AppendUint16(nil, 0x01)
					value = binary.LittleEndian.AppendUint16(value, uint16(len(envelope)))
					value = append(value, envelope...)
					assertTLV(t, req.TLVs, 0x01, value)
					assertTLV(t, req.TLVs, 0x10, []byte{0x01})
				},
				resp: successResponse(cat2.MessageSendEnvelopeCmd, tlv.Bytes(0x10, []byte{0x90, 0x00, 0x01, 0xAA})),
			}},
		},
		slot:       1,
		catService: cat2.Service,
		clientIDs:  map[ServiceType]uint8{cat2.Service: 7},
	}

	got, err := NewCAT(reader).Envelope(context.Background(), envelope, 0x01)
	if err != nil {
		t.Fatalf("Envelope() error = %v", err)
	}
	if got.SW1 != 0x90 || got.SW2 != 0x00 || !bytes.Equal(got.Data, []byte{0xAA}) {
		t.Fatalf("Envelope() = %+v, want 9000 AA", got)
	}
}

func TestCATTerminalProfile(t *testing.T) {
	reader := &Client{
		transport: &fakeTransport{
			t: t,
			calls: []transportCall{{
				check: func(req Request) {
					if req.MessageID != cat2.MessageGetTerminalProfile {
						t.Fatalf("messageID = 0x%04X, want 0x%04X", req.MessageID, cat2.MessageGetTerminalProfile)
					}
					assertTLV(t, req.TLVs, 0x10, []byte{0x02})
				},
				resp: successResponse(cat2.MessageGetTerminalProfile, tlv.Bytes(0x10, []byte{0x02, 0xAA, 0x55})),
			}},
		},
		slot:       2,
		catService: cat2.Service,
		clientIDs:  map[ServiceType]uint8{cat2.Service: 7},
	}

	got, err := NewCAT(reader).TerminalProfile(context.Background())
	if err != nil {
		t.Fatalf("TerminalProfile() error = %v", err)
	}
	if !bytes.Equal(got, []byte{0xAA, 0x55}) {
		t.Fatalf("TerminalProfile() = % X, want AA 55", got)
	}
}

func TestCATTerminalProfileRejectsMalformedTLV(t *testing.T) {
	tests := []struct {
		name  string
		value []byte
	}{
		{name: "truncated data", value: []byte{2, 0xAA}},
		{name: "trailing data", value: []byte{1, 0xAA, 0x00}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reader := &Client{
				transport: &fakeTransport{t: t, calls: []transportCall{{
					resp: successResponse(cat2.MessageGetTerminalProfile, tlv.Bytes(0x10, tt.value)),
				}}},
				slot:       1,
				catService: cat2.Service,
				clientIDs:  map[ServiceType]uint8{cat2.Service: 7},
			}
			if _, err := NewCAT(reader).TerminalProfile(context.Background()); err == nil {
				t.Fatal("TerminalProfile() error = nil, want non-nil")
			}
		})
	}
}

func TestCATCachedProactiveCommand(t *testing.T) {
	raw := []byte{0xD0, 0x09, 0x81, 0x03, 0x01, 0x25, 0x00, 0x82, 0x02, 0x81, 0x82}
	value := append([]byte{4, 3, 2, 1, byte(len(raw)), 0}, raw...)

	tests := []struct {
		name      string
		commandID cat2.CachedCommandID
		response  Response
		wantErr   bool
	}{
		{
			name:      "setup menu",
			commandID: cat2.CachedCommandIDSetupMenu,
			response:  successResponse(cat2.MessageGetCachedProactiveCmd, tlv.Bytes(0x10, value)),
		},
		{
			name:      "setup event list",
			commandID: cat2.CachedCommandIDSetupEventList,
			response:  successResponse(cat2.MessageGetCachedProactiveCmd, tlv.Bytes(0x11, value)),
		},
		{
			name:      "setup idle mode text",
			commandID: cat2.CachedCommandIDSetupIdleText,
			response:  successResponse(cat2.MessageGetCachedProactiveCmd, tlv.Bytes(0x12, value)),
		},
		{
			name:      "missing command",
			commandID: cat2.CachedCommandIDSetupMenu,
			response:  successResponse(cat2.MessageGetCachedProactiveCmd),
			wantErr:   true,
		},
		{
			name:      "invalid command ID",
			commandID: 4,
			wantErr:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &fakeTransport{t: t}
			if tt.commandID <= cat2.CachedCommandIDSetupIdleText {
				transport.calls = []transportCall{{
					check: func(req Request) {
						if req.MessageID != cat2.MessageGetCachedProactiveCmd {
							t.Fatalf("messageID = 0x%04X, want 0x%04X", req.MessageID, cat2.MessageGetCachedProactiveCmd)
						}
						assertTLV(t, req.TLVs, 0x01, binary.LittleEndian.AppendUint32(nil, uint32(tt.commandID)))
						assertTLV(t, req.TLVs, 0x10, []byte{0x01})
					},
					resp: tt.response,
				}}
			}
			client := &Client{
				transport:  transport,
				slot:       1,
				catService: cat2.Service,
				clientIDs:  map[ServiceType]uint8{cat2.Service: 7},
			}

			got, err := NewCAT(client).CachedProactiveCommand(context.Background(), tt.commandID)
			if (err != nil) != tt.wantErr {
				t.Fatalf("CachedProactiveCommand() error = %v, wantErr %t", err, tt.wantErr)
			}
			if tt.wantErr {
				return
			}
			if got.Ref != 0x01020304 || !bytes.Equal(got.Data, raw) {
				t.Fatalf("CachedProactiveCommand() = %+v, want ref 0x01020304 data % X", got, raw)
			}
		})
	}
}

func TestEventReportErrorMaskRejectsMalformedTLV(t *testing.T) {
	tests := []struct {
		name  string
		value []byte
	}{
		{name: "truncated", value: make([]byte, 3)},
		{name: "trailing byte", value: make([]byte, 5)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := checkEventReportRegistration(withResultTLV(tlv.TLVs{tlv.Bytes(0x10, tt.value)}), 1, 0)
			if err == nil {
				t.Fatal("eventReportErrorMask() error = nil, want non-nil")
			}
		})
	}
}

func TestCATCommandsDecodeRawIndication(t *testing.T) {
	raw := []byte{0xD0, 0x0E, 0x81, 0x03, 0x01, 0x21, 0x00, 0x82, 0x02, 0x81, 0x02, 0x8D, 0x03, 0x04, 'H', 'i'}
	transport := &fakeIndicationTransport{
		fakeTransport: fakeTransport{
			t: t,
			calls: []transportCall{
				{
					check: func(req Request) {
						if req.MessageID != cat2.MessageSetEventReport {
							t.Fatalf("messageID = 0x%04X, want 0x%04X", req.MessageID, cat2.MessageSetEventReport)
						}
						assertTLV(t, req.TLVs, 0x10, []byte{0x01, 0x00, 0x00, 0x00})
						assertTLV(t, req.TLVs, 0x12, []byte{0x01})
					},
					resp: successResponse(cat2.MessageSetEventReport),
				},
				{
					check: func(req Request) {
						if req.MessageID != ctl.MessageReleaseClientID {
							t.Fatalf("messageID = 0x%04X, want 0x%04X", req.MessageID, ctl.MessageReleaseClientID)
						}
						assertTLV(t, req.TLVs, 0x01, []byte{byte(cat2.Service), 7})
					},
					resp: successResponse(ctl.MessageReleaseClientID),
				},
			},
		},
	}
	reader := &Client{
		transport:  transport,
		slot:       1,
		catService: cat2.Service,
		clientIDs:  map[ServiceType]uint8{cat2.Service: 7},
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	commands, err := NewCAT(reader).Commands(ctx, 1, 0)
	if err != nil {
		t.Fatalf("Commands() error = %v", err)
	}

	value := binary.LittleEndian.AppendUint32(nil, 0x01020304)
	value = binary.LittleEndian.AppendUint16(value, uint16(len(raw)))
	value = append(value, raw...)
	transport.emit(Indication{TLVs: tlv.TLVs{tlv.Bytes(0x10, value)}})

	select {
	case got := <-commands:
		if got.Ref != 0x01020304 {
			t.Fatalf("ref = 0x%08X, want 0x01020304", got.Ref)
		}
		if !bytes.Equal(got.Data, raw) {
			t.Fatalf("command data = % X, want % X", got.Data, raw)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for command")
	}
	cancel()
	transport.waitCalls(t, 2)
}

func TestCATCommandsRejectsRegistrationErrorMask(t *testing.T) {
	tests := []struct {
		name string
		raw  uint32
		full uint32
		resp Response
		want string
	}{
		{
			name: "raw",
			raw:  0x01,
			resp: successResponse(cat2.MessageSetEventReport, tlv.Uint(0x10, uint32(0x01))),
			want: "registering QMI CAT events: raw mask 0x00000001 already registered by another control point",
		},
		{
			name: "full function",
			raw:  0x20,
			full: 0x01,
			resp: successResponse(cat2.MessageSetEventReport, tlv.Uint(0x12, uint32(0x01))),
			want: "registering QMI CAT events: full-function mask 0x00000001 was not enabled",
		},
		{
			name: "failed result with raw mask",
			raw:  0x02,
			resp: errorResponse(cat2.MessageSetEventReport, QMIErrorInvalidOperation, tlv.Uint(0x10, uint32(0x02))),
			want: "registering QMI CAT events: raw mask 0x00000002 already registered by another control point",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reader := &Client{
				transport: &fakeIndicationTransport{
					fakeTransport: fakeTransport{
						t: t,
						calls: []transportCall{{
							check: func(req Request) {
								if req.MessageID != cat2.MessageSetEventReport {
									t.Fatalf("messageID = 0x%04X, want 0x%04X", req.MessageID, cat2.MessageSetEventReport)
								}
							},
							resp: tt.resp,
						}, {
							check: func(req Request) {
								if req.MessageID != ctl.MessageReleaseClientID {
									t.Fatalf("messageID = 0x%04X, want 0x%04X", req.MessageID, ctl.MessageReleaseClientID)
								}
							},
							resp: successResponse(ctl.MessageReleaseClientID),
						}},
					},
				},
				slot:       1,
				catService: cat2.Service,
				clientIDs:  map[ServiceType]uint8{cat2.Service: 7},
			}

			_, err := NewCAT(reader).Commands(context.Background(), tt.raw, tt.full)
			if err == nil {
				t.Fatal("Commands() error = nil, want non-nil")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Commands() error = %q, want containing %q", err, tt.want)
			}
		})
	}
}

func TestDecodeCATCommandIgnoresGobiSetupEventListIndication(t *testing.T) {
	_, err := decodeCATCommand(tlv.TLVs{
		tlv.Uint(0x16, uint32(0x0F)),
	})
	if err == nil {
		t.Fatal("CATCommand.UnmarshalTLVs() error = nil, want non-nil")
	}
}
