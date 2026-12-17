package qcom

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/damonto/wwan-go/qcom/idl/wms"
	"github.com/damonto/wwan-go/qcom/tlv"
)

func TestWMSWriteRawRejectsMalformedStorageIndex(t *testing.T) {
	tests := []struct {
		name  string
		value []byte
	}{
		{name: "truncated", value: make([]byte, 3)},
		{name: "trailing byte", value: make([]byte, 5)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &fakeTransport{t: t, calls: []transportCall{{
				resp: successResponse(wms.MessageRawWrite, tlv.Bytes(0x01, tt.value)),
			}}}
			client := &Client{transport: transport, clientIDs: map[ServiceType]uint8{wms.Service: 7}}
			_, err := Call(context.Background(), client, &wms.RawWriteRequest{
				RawMessageWriteData: wms.RawMessageWriteDataType{
					StorageType: wms.StorageTypeNv,
					Format:      wms.MessageFormatCDMA,
					RawMessage:  []byte{1},
				},
			})
			if err == nil {
				t.Fatal("WMSWriteRaw() error = nil, want non-nil")
			}
		})
	}
}

func TestWMSAcknowledgeFailure(t *testing.T) {
	tests := []struct {
		name      string
		response  Response
		wantTyped bool
	}{
		{
			name: "network released link",
			response: errorResponse(
				wms.MessageSendACK,
				QMIErrorACKNotSent,
				tlv.Bytes(0x10, []byte{byte(wms.ACKFailureNetworkReleasedLink)}),
			),
			wantTyped: true,
		},
		{
			name:      "malformed failure cause",
			response:  errorResponse(wms.MessageSendACK, QMIErrorACKNotSent, tlv.Bytes(0x10, []byte{0, 1})),
			wantTyped: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &fakeTransport{t: t, calls: []transportCall{{resp: tt.response}}}
			client := &Client{transport: transport, clientIDs: map[ServiceType]uint8{wms.Service: 7}}
			err := client.WMSAcknowledge(context.Background(), wms.SendACKRequest{})
			if err == nil {
				t.Fatal("WMSAcknowledge() error = nil, want non-nil")
			}
			var ackErr *WMSACKError
			if errors.As(err, &ackErr) != tt.wantTyped {
				t.Fatalf("errors.As(WMSACKError) = %t, want %t; error = %v", ackErr != nil, tt.wantTyped, err)
			}
			if tt.wantTyped {
				if !errors.Is(err, QMIErrorACKNotSent) || !ackErr.FailureCauseKnown || ackErr.FailureCause != wms.ACKFailureNetworkReleasedLink {
					t.Fatalf("WMSAcknowledge() error = %#v", ackErr)
				}
			}
		})
	}
}

func TestWMSDecodeIncomingMetadata(t *testing.T) {
	tests := []struct {
		name  string
		tlvs  tlv.TLVs
		check func(*testing.T, WMSIncomingMessage)
	}{
		{
			name: "transfer metadata",
			tlvs: tlv.TLVs{
				tlv.Bytes(0x11, []byte{0, 1, 0, 0, 0, 6, 1, 0, 0xAA}),
				tlv.Bytes(0x12, []byte{byte(wms.MessageModeGW)}),
				tlv.Bytes(0x15, append([]byte{8}, "+8613800"...)),
			},
			check: func(t *testing.T, got WMSIncomingMessage) {
				if !got.MessageModeKnown || got.MessageMode != wms.MessageModeGW || !got.SMSCAddressKnown || got.SMSCAddress != "+8613800" {
					t.Fatalf("incoming metadata = %+v", got)
				}
			},
		},
		{
			name: "ETWS only",
			tlvs: tlv.TLVs{
				tlv.Bytes(0x13, []byte{byte(wms.EtwsNotificationTypePrimary), 2, 0, 0xAA, 0xBB}),
				tlv.Bytes(0x14, []byte{0xCC, 0x01, 0x01, 0x00}),
			},
			check: func(t *testing.T, got WMSIncomingMessage) {
				if !got.ETWSKnown || got.ETWSNotification != wms.EtwsNotificationTypePrimary || !bytes.Equal(got.ETWSData, []byte{0xAA, 0xBB}) {
					t.Fatalf("ETWS message = %+v", got)
				}
				if !got.ETWSPLMNKnown || got.ETWSPLMN != (wms.EtwsPLMNInfoType{MobileCountryCode: 460, MobileNetworkCode: 1}) {
					t.Fatalf("ETWS PLMN = %+v", got)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := decodeIncomingSMS(tt.tlvs)
			if err != nil {
				t.Fatalf("UnmarshalTLVs() error = %v", err)
			}
			tt.check(t, got)
		})
	}
}

func TestWMSDecodeIncomingVariants(t *testing.T) {
	stored, err := decodeIncomingSMS(tlv.TLVs{
		tlv.Bytes(0x10, []byte{byte(wms.StorageTypeNv), 1, 0, 0, 0}),
		tlv.Bytes(0x16, []byte{1}),
	})
	if err != nil {
		t.Fatalf("stored decode error = %v", err)
	}
	if !stored.Stored || stored.ACKIndicatorKnown || stored.Reference != (wms.MessageMemoryStorageIdentificationType{StorageType: wms.StorageTypeNv, StorageIndex: 1}) || !stored.SMSOnIMS || !stored.SMSOnIMSKnown {
		t.Fatalf("stored = %+v", stored)
	}

	transferValue := []byte{byte(wms.ACKIndicatorSendACK), 1, 0, 0, 0, byte(wms.MessageFormatGWPp), 2, 0, 0xAA, 0xBB}
	transfer, err := decodeIncomingSMS(tlv.TLVs{tlv.Bytes(0x11, transferValue)})
	if err != nil {
		t.Fatalf("transfer decode error = %v", err)
	}
	if transfer.Stored || !transfer.ACKIndicatorKnown || transfer.ACKIndicator != wms.ACKIndicatorSendACK || transfer.TransactionID != 1 || !bytes.Equal(transfer.Data, []byte{0xAA, 0xBB}) {
		t.Fatalf("transfer = %+v", transfer)
	}
}

func TestWMSDecodeIncomingPrefersTransferRoute(t *testing.T) {
	message, err := decodeIncomingSMS(tlv.TLVs{
		tlv.Bytes(0x10, []byte{byte(wms.StorageTypeNv), 1, 0, 0, 0}),
		tlv.Bytes(0x11, []byte{byte(wms.ACKIndicatorSendACK), 2, 0, 0, 0, byte(wms.MessageFormatGWPp), 1, 0, 0xAA}),
	})
	if err != nil {
		t.Fatalf("decode error = %v", err)
	}
	if message.Stored || !message.ACKIndicatorKnown || message.TransactionID != 2 || !bytes.Equal(message.Data, []byte{0xAA}) {
		t.Fatalf("message = %+v", message)
	}
}

func TestWMSWatchIncomingReadsStoredMessages(t *testing.T) {
	tests := []struct {
		name             string
		messageModeKnown bool
		messageMode      wms.MessageMode
		smsOnIMSKnown    bool
		smsOnIMS         bool
		wantMode         wms.MessageMode
		wantFormat       wms.MessageFormat
	}{
		{
			name:       "default to GW message mode",
			wantMode:   wms.MessageModeGW,
			wantFormat: wms.MessageFormatGWPp,
		},
		{
			name:             "preserve indication metadata",
			messageModeKnown: true,
			messageMode:      wms.MessageModeCDMA,
			smsOnIMSKnown:    true,
			smsOnIMS:         true,
			wantMode:         wms.MessageModeCDMA,
			wantFormat:       wms.MessageFormatCDMA,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			t.Cleanup(cancel)
			transport := &wmsIndicationTransport{
				fakeTransport: fakeTransport{
					t: t,
					calls: []transportCall{
						{resp: successResponse(wms.MessageSetEventReport)},
						{
							check: func(req Request) {
								if req.MessageID != wms.MessageRawRead {
									t.Fatalf("read MessageID = 0x%04X, want raw read", req.MessageID)
								}
								assertTLV(t, req.TLVs, 0x01, []byte{byte(wms.StorageTypeNv), 3, 0, 0, 0})
								assertTLV(t, req.TLVs, 0x10, []byte{byte(tt.wantMode)})
								ims, hasIMS := tlv.Value(req.TLVs, 0x11)
								if !tt.smsOnIMSKnown {
									if hasIMS {
										t.Fatalf("SMS on IMS TLV = % X, want omitted", ims)
									}
								} else {
									assertTLV(t, req.TLVs, 0x11, []byte{boolByte(tt.smsOnIMS)})
								}
							},
							resp: successResponse(wms.MessageRawRead, tlv.Bytes(0x01, []byte{byte(wms.TagTypeMtNotRead), byte(tt.wantFormat), 2, 0, 0x01, 0x02})),
						},
						{resp: successResponse(wms.MessageSetEventReport)},
					},
				},
			}
			client := &Client{transport: transport, slot: 1, clientIDs: map[ServiceType]uint8{wms.Service: 7}}
			out, err := client.WMSWatchIncoming(ctx)
			if err != nil {
				cancel()
				t.Fatalf("WMSWatchIncoming() error = %v", err)
			}

			indicationTLVs := tlv.TLVs{tlv.Bytes(0x10, []byte{byte(wms.StorageTypeNv), 3, 0, 0, 0})}
			if tt.messageModeKnown {
				indicationTLVs = append(indicationTLVs, tlv.Uint(0x12, uint8(tt.messageMode)))
			}
			if tt.smsOnIMSKnown {
				indicationTLVs = append(indicationTLVs, tlv.Uint(0x16, boolByte(tt.smsOnIMS)))
			}
			transport.emit(Indication{
				Service:   wms.Service,
				ClientID:  7,
				MessageID: wms.MessageSetEventReport,
				TLVs:      indicationTLVs,
			})

			select {
			case got := <-out:
				if !got.Stored || got.Reference.StorageIndex != 3 || got.Tag != wms.TagTypeMtNotRead || got.Format != tt.wantFormat || !bytes.Equal(got.Data, []byte{1, 2}) {
					t.Fatalf("incoming = %+v", got)
				}
			case <-time.After(time.Second):
				t.Fatal("timed out waiting for WMS incoming message")
			}
			cancel()
			transport.waitCalls(t, 3)
		})
	}
}

func TestWMSIndicationRegistrationReferences(t *testing.T) {
	tests := []struct {
		name      string
		watch     startTestWatch
		messageID MessageID
		tlvType   byte
	}{
		{name: "mobile terminated messages", watch: testWatch((*Client).WMSWatchIncoming), messageID: wms.MessageSetEventReport, tlvType: 0x10},
		{name: "transport layer", watch: testWatch((*Client).WMSWatchTransportLayer), messageID: wms.MessageIndicationRegister, tlvType: 0x10},
		{name: "transport network", watch: testWatch((*Client).WMSWatchTransportNetwork), messageID: wms.MessageIndicationRegister, tlvType: 0x11},
		{name: "service ready", watch: testWatch((*Client).WMSWatchServiceReady), messageID: wms.MessageIndicationRegister, tlvType: 0x13},
		{name: "SMSC address", watch: testWatch((*Client).WMSWatchSMSCAddress), messageID: wms.MessageIndicationRegister, tlvType: 0x17},
		{name: "memory full", watch: testWatch((*Client).WMSWatchMemoryFull), messageID: wms.MessageIndicationRegister, tlvType: 0x18},
		{name: "message waiting", watch: testWatch((*Client).WMSWatchMessageWaiting), messageID: wms.MessageSetEventReport, tlvType: 0x12},
		{name: "call status", watch: testWatch((*Client).WMSWatchCallStatus), messageID: wms.MessageIndicationRegister, tlvType: 0x12},
		{name: "broadcast config", watch: testWatch((*Client).WMSWatchBroadcastConfig), messageID: wms.MessageIndicationRegister, tlvType: 0x14},
		{name: "transport MWI", watch: testWatch((*Client).WMSWatchTransportMWI), messageID: wms.MessageIndicationRegister, tlvType: 0x15},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &watchTransport{}
			transport.fakeTransport = fakeTransport{t: t, calls: []transportCall{
				{
					check: func(req Request) {
						if req.MessageID != tt.messageID {
							t.Fatalf("register MessageID = 0x%04X, want 0x%04X", req.MessageID, tt.messageID)
						}
						assertTLV(t, req.TLVs, tt.tlvType, []byte{1})
					},
					resp: successResponse(tt.messageID),
				},
				{
					check: func(req Request) {
						if req.MessageID != tt.messageID {
							t.Fatalf("unregister MessageID = 0x%04X, want 0x%04X", req.MessageID, tt.messageID)
						}
						assertTLV(t, req.TLVs, tt.tlvType, []byte{0})
					},
					resp: successResponse(tt.messageID),
				},
			}}

			client := &Client{transport: transport, slot: 1, clientIDs: map[ServiceType]uint8{wms.Service: 7}}

			checkSharedWatch(t, client, transport, tt.watch)
		})
	}
}

type wmsIndicationTransport struct {
	fakeTransport
	indications chan Indication
}

func (t *wmsIndicationTransport) emit(ind Indication) {
	t.indications <- ind
}

func (t *wmsIndicationTransport) waitCalls(tb testing.TB, want int) {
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

func (t *wmsIndicationTransport) Indications(ctx context.Context, _ ServiceType, _ uint8, _ MessageID) (<-chan Indication, error) {
	t.indications = make(chan Indication, 4)
	go func() {
		<-ctx.Done()
		close(t.indications)
	}()
	return t.indications, nil
}
