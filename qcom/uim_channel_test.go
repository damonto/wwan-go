package qcom

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/damonto/wwan-go/qcom/idl/uim"
	"github.com/damonto/wwan-go/qcom/tlv"
)

const maxLogicalChannelSelectResponseLength = 1024

func TestClientLogicalChannelPrimitives(t *testing.T) {
	aid := []byte{0xA0, 0x00, 0x00, 0x00, 0x87, 0x10, 0x04}
	command := []byte{0x00, 0xA4, 0x04, 0x00, byte(len(aid))}
	command = append(command, aid...)

	transport := &fakeTransport{
		t: t,
		calls: []transportCall{
			{
				check: func(req Request) {
					if req.Service != uim.Service || req.ClientID != 7 || req.MessageID != uim.MessageOpenLogicalChannel {
						t.Fatalf("request = service %#x client %d message 0x%04X, want open logical channel", req.Service, req.ClientID, req.MessageID)
					}
					assertTLV(t, req.TLVs, 0x10, append([]byte{byte(len(aid))}, aid...))
					assertTLV(t, req.TLVs, 0x01, []byte{0x01})
				},
				resp: successResponse(uim.MessageOpenLogicalChannel, tlv.Bytes(0x10, []byte{0x03})),
			},
			{
				check: func(req Request) {
					if req.Service != uim.Service || req.ClientID != 7 || req.MessageID != uim.MessageSendAPDU {
						t.Fatalf("request = service %#x client %d message 0x%04X, want send APDU", req.Service, req.ClientID, req.MessageID)
					}
					assertTLV(t, req.TLVs, 0x10, []byte{0x03})
					assertTLV(t, req.TLVs, 0x02, encodeLengthPrefixed(command))
					assertTLV(t, req.TLVs, 0x01, []byte{0x01})
				},
				resp: successResponse(uim.MessageSendAPDU, tlv.Bytes(0x10, encodeLengthPrefixed([]byte{0x90, 0x00}))),
			},
			{
				check: func(req Request) {
					if req.Service != uim.Service || req.ClientID != 7 || req.MessageID != uim.MessageLogicalChannel {
						t.Fatalf("request = service %#x client %d message 0x%04X, want close logical channel", req.Service, req.ClientID, req.MessageID)
					}
					assertTLV(t, req.TLVs, 0x01, []byte{0x01})
					assertTLV(t, req.TLVs, 0x11, []byte{0x03})
				},
				resp: successResponse(uim.MessageLogicalChannel),
			},
		},
	}
	reader := &Client{
		transport: transport,
		slot:      2,
		clientIDs: map[ServiceType]uint8{uim.Service: 7},
	}

	channel, err := reader.OpenLogicalChannel(context.Background(), aid)
	if err != nil {
		t.Fatalf("OpenLogicalChannel() error = %v", err)
	}
	if channel != 3 {
		t.Fatalf("OpenLogicalChannel() = %d, want 3", channel)
	}

	got, err := reader.SendAPDU(context.Background(), channel, command)
	if err != nil {
		t.Fatalf("SendAPDU() error = %v", err)
	}
	if !bytes.Equal(got, []byte{0x90, 0x00}) {
		t.Fatalf("SendAPDU() = % X, want 90 00", got)
	}

	if err := reader.CloseLogicalChannel(context.Background(), channel); err != nil {
		t.Fatalf("CloseLogicalChannel() error = %v", err)
	}
	if transport.idx != len(transport.calls) {
		t.Fatalf("Do() calls = %d, want %d", transport.idx, len(transport.calls))
	}
}

func TestSlotActivationMapsLogicalChannelOperations(t *testing.T) {
	tests := []struct {
		name           string
		slotCount      uint8
		physicalSlot   uint8
		activeSlot     uint8
		logicalSlot    uint8
		switchNoEffect bool
		dualActive     bool
	}{
		{name: "single SIM", slotCount: 1, physicalSlot: 1, activeSlot: 1, logicalSlot: 1},
		{name: "dual SIM single standby", slotCount: 2, physicalSlot: 2, activeSlot: 2, logicalSlot: 1},
		{name: "switch physical slot", slotCount: 2, physicalSlot: 2, activeSlot: 1, logicalSlot: 1},
		{name: "switch logical slot 2", slotCount: 2, physicalSlot: 2, activeSlot: 1, logicalSlot: 2},
		{name: "switch already completed", slotCount: 2, physicalSlot: 2, activeSlot: 1, logicalSlot: 1, switchNoEffect: true},
		{name: "logical slot mapping", slotCount: 2, physicalSlot: 2, activeSlot: 2, logicalSlot: 2},
		{name: "dual active target mapping", slotCount: 2, physicalSlot: 2, activeSlot: 2, logicalSlot: 2, dualActive: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			initialStatus := encodeSlotStatusWithLogicalSlot(tt.slotCount, tt.activeSlot, tt.logicalSlot)
			if tt.dualActive {
				initialStatus = encodeDualActiveSlotStatus()
			}
			calls := []transportCall{{
				resp: successResponse(uim.MessageGetSlotsStatus, tlv.Bytes(0x10, initialStatus)),
			}}
			if tt.activeSlot != tt.physicalSlot {
				switchResponse := successResponse(uim.MessageSwitchSlot)
				if tt.switchNoEffect {
					switchResponse = errorResponse(uim.MessageSwitchSlot, QMIErrorNoEffect)
				}
				calls = append(calls,
					transportCall{
						check: func(req Request) {
							assertTLV(t, req.TLVs, 0x01, []byte{tt.logicalSlot})
							assertTLV(t, req.TLVs, 0x02, []byte{tt.physicalSlot, 0, 0, 0})
						},
						resp: switchResponse,
					},
					transportCall{
						resp: successResponse(uim.MessageGetSlotsStatus, tlv.Bytes(0x10, encodeSlotStatusWithLogicalSlot(tt.slotCount, tt.physicalSlot, tt.logicalSlot))),
					},
					transportCall{
						resp: successResponse(uim.MessageGetCardStatus, tlv.Bytes(0x10, encodeCardStatusForLogicalSlot(tt.logicalSlot, true))),
					},
				)
			}
			calls = append(calls,
				transportCall{
					check: func(req Request) {
						assertTLV(t, req.TLVs, 0x01, []byte{tt.logicalSlot})
					},
					resp: successResponse(uim.MessageOpenLogicalChannel, tlv.Bytes(0x10, []byte{3})),
				},
				transportCall{
					check: func(req Request) {
						assertTLV(t, req.TLVs, 0x01, []byte{tt.logicalSlot})
					},
					resp: successResponse(uim.MessageSendAPDU, tlv.Bytes(0x10, encodeLengthPrefixed([]byte{0x90, 0x00}))),
				},
				transportCall{
					check: func(req Request) {
						assertTLV(t, req.TLVs, 0x01, []byte{tt.logicalSlot})
					},
					resp: successResponse(uim.MessageLogicalChannel),
				},
			)
			transport := &fakeTransport{t: t, calls: calls}
			client := &Client{
				transport: transport,
				slot:      tt.physicalSlot,
				clientIDs: map[ServiceType]uint8{uim.Service: 7},
			}

			if err := client.ActivateSlot(context.Background()); err != nil {
				t.Fatalf("ActivateSlot() error = %v", err)
			}
			channel, err := client.OpenLogicalChannel(context.Background(), []byte{0xA0, 0x00})
			if err != nil {
				t.Fatalf("OpenLogicalChannel() error = %v", err)
			}
			if _, err := client.SendAPDU(context.Background(), channel, []byte{0x80, 0xE2}); err != nil {
				t.Fatalf("SendAPDU() error = %v", err)
			}
			if err := client.CloseLogicalChannel(context.Background(), channel); err != nil {
				t.Fatalf("CloseLogicalChannel() error = %v", err)
			}
			if transport.idx != len(transport.calls) {
				t.Fatalf("transport calls = %d, want %d", transport.idx, len(transport.calls))
			}
		})
	}
}

func encodeSlotStatusWithLogicalSlot(slotCount, activeSlot, logicalSlot uint8) []byte {
	status := encodeSlotStatus(activeSlot)
	const slotStatusSize = 10
	status[0] = slotCount
	status = status[:1+int(slotCount)*slotStatusSize]
	status[1+int(activeSlot-1)*slotStatusSize+8] = logicalSlot
	return status
}

func encodeInactiveSlotStatus(slotCount uint8) []byte {
	status := encodeSlotStatus(0)
	const slotStatusSize = 10
	status[0] = slotCount
	return status[:1+int(slotCount)*slotStatusSize]
}

func encodeDualActiveSlotStatus() []byte {
	status := encodeSlotStatusWithLogicalSlot(2, 1, 1)
	const slotStatusSize = 10
	secondSlot := 1 + slotStatusSize
	status[secondSlot+4] = byte(uim.PhysicalSlotStateActive)
	status[secondSlot+8] = 2
	return status
}

func encodeCardStatusForLogicalSlot(logicalSlot uint8, ready bool) []byte {
	value := make([]byte, 8, 64)
	value = append(value, logicalSlot)
	for slot := uint8(1); slot < logicalSlot; slot++ {
		value = append(value, make([]byte, 6)...)
	}
	value = append(value, byte(uim.CardStatePresent), 0, 0, 0, 0, 1)
	state := uim.AppStateDetected
	if ready {
		state = uim.AppStateReady
	}
	value = append(value, byte(uim.AppTypeUSIM), byte(state))
	value = append(value, make([]byte, 12)...)
	return value
}

func TestOpenLogicalChannelOmitsEmptyAID(t *testing.T) {
	tests := []struct {
		name string
	}{
		{name: "open master file"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &fakeTransport{t: t, calls: []transportCall{{
				check: func(req Request) {
					if _, ok := tlv.Value(req.TLVs, 0x10); ok {
						t.Fatal("OpenLogicalChannelWithConfig() includes an empty AID TLV")
					}
					assertTLV(t, req.TLVs, 0x01, []byte{1})
				},
				resp: successResponse(uim.MessageOpenLogicalChannel, tlv.Bytes(0x10, []byte{1})),
			}}}
			client := &Client{transport: transport, slot: 1, clientIDs: map[ServiceType]uint8{uim.Service: 7}}

			response, err := client.OpenLogicalChannelWithConfig(context.Background(), uim.OpenLogicalChannelRequest{})
			if err != nil {
				t.Fatalf("OpenLogicalChannelWithConfig() error = %v", err)
			}
			if response.Channel != 1 {
				t.Fatalf("OpenLogicalChannelWithConfig().Channel = %d, want 1", response.Channel)
			}
		})
	}
}

func TestUIMLogicalChannelOptions(t *testing.T) {
	tests := []struct {
		name string
	}{
		{name: "select response and procedure bytes"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fci := uim.FileControlInformationFci
			procedureBytes := uim.APDUSkipProcedureBytes
			transport := &fakeTransport{t: t, calls: []transportCall{
				{
					check: func(req Request) {
						assertTLV(t, req.TLVs, 0x11, []byte{byte(uim.FileControlInformationFci)})
					},
					resp: successResponse(
						uim.MessageOpenLogicalChannel,
						tlv.Bytes(0x10, []byte{3}),
						tlv.Bytes(0x11, []byte{0x90, 0x00}),
						tlv.Bytes(0x12, []byte{2, 0x62, 0x00}),
					),
				},
				{
					check: func(req Request) {
						assertTLV(t, req.TLVs, 0x11, []byte{byte(uim.APDUSkipProcedureBytes)})
					},
					resp: successResponse(uim.MessageSendAPDU, tlv.Bytes(0x10, encodeLengthPrefixed([]byte{0x90, 0x00}))),
				},
			}}
			client := &Client{transport: transport, slot: 1, clientIDs: map[ServiceType]uint8{uim.Service: 7}}

			opened, err := client.OpenLogicalChannelWithConfig(context.Background(), uim.OpenLogicalChannelRequest{
				AID:                    &[]byte{0xA0, 0x00},
				FileControlInformation: &fci,
			})
			if err != nil {
				t.Fatalf("OpenLogicalChannelWithConfig() error = %v", err)
			}
			if opened.Channel != 3 || !bytes.Equal(opened.SelectResponse, []byte{0x62, 0x00}) {
				t.Fatalf("OpenLogicalChannelWithConfig() = %+v", opened)
			}

			response, err := client.SendAPDUWithOptions(context.Background(), uim.SendAPDURequest{
				ChannelID:      &opened.Channel,
				APDU:           []byte{0x00, 0xA4},
				ProcedureBytes: &procedureBytes,
			})
			if err != nil {
				t.Fatalf("SendAPDUWithOptions() error = %v", err)
			}
			if !bytes.Equal(response, []byte{0x90, 0x00}) {
				t.Fatalf("SendAPDUWithOptions() = % X", response)
			}
		})
	}
}

func TestOpenLogicalChannelSelectResponse(t *testing.T) {
	longResponse := bytes.Repeat([]byte{0x62}, maxLogicalChannelSelectResponseLength)
	tests := []struct {
		name    string
		tlvs    tlv.TLVs
		want    []byte
		wantErr string
	}{
		{
			name: "long select response",
			tlvs: tlv.TLVs{tlv.Bytes(0x13, encodeLengthPrefixed(longResponse))},
			want: longResponse,
		},
		{
			name: "short response takes precedence",
			tlvs: tlv.TLVs{
				tlv.Bytes(0x12, []byte{2, 0x90, 0x00}),
				tlv.Bytes(0x13, encodeLengthPrefixed([]byte{0x62, 0x00})),
			},
			want: []byte{0x90, 0x00},
		},
		{
			name:    "long select response too large",
			tlvs:    tlv.TLVs{tlv.Bytes(0x13, encodeLengthPrefixed(bytes.Repeat([]byte{0x62}, maxLogicalChannelSelectResponseLength+1)))},
			wantErr: "exceeds",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			responseTLVs := append(tlv.TLVs{tlv.Bytes(0x10, []byte{3})}, tt.tlvs...)
			transport := &fakeTransport{t: t, calls: []transportCall{{
				resp: successResponse(uim.MessageOpenLogicalChannel, responseTLVs...),
			}}}
			client := &Client{transport: transport, slot: 1, clientIDs: map[ServiceType]uint8{uim.Service: 7}}

			got, err := client.OpenLogicalChannelWithConfig(context.Background(), uim.OpenLogicalChannelRequest{})
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("OpenLogicalChannelWithConfig() error = %v, want text %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("OpenLogicalChannelWithConfig() error = %v", err)
			}
			if !bytes.Equal(got.SelectResponse, tt.want) {
				t.Fatalf("SelectResponse = % X, want % X", got.SelectResponse, tt.want)
			}
		})
	}
}

func TestSendAPDURejectsLongResponse(t *testing.T) {
	reader := &Client{
		transport: &fakeTransport{
			t: t,
			calls: []transportCall{
				{
					resp: errorResponse(
						uim.MessageSendAPDU,
						QMIErrorInsufficientResources,
						tlv.Bytes(0x11, []byte{0x04, 0x00, 0x01, 0x00, 0x00, 0x00}),
					),
				},
			},
		},
		slot:      1,
		clientIDs: map[ServiceType]uint8{uim.Service: 7},
	}

	_, err := reader.SendAPDU(context.Background(), 1, []byte{0x00, 0xA4, 0x00, 0x00})
	if err == nil || !strings.Contains(err.Error(), "long response is not supported") {
		t.Fatalf("SendAPDU() error = %v, want long response error", err)
	}
}
