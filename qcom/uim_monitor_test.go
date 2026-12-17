package qcom

import (
	"bytes"
	"context"
	"encoding/binary"
	"slices"
	"testing"
	"time"

	"github.com/damonto/wwan-go/qcom/idl/uim"
	"github.com/damonto/wwan-go/qcom/tlv"
)

func TestMonitorTLVEncoding(t *testing.T) {
	tests := []struct {
		name    string
		build   func() (tlv.TLVs, error)
		check   func(*testing.T, tlv.TLVs)
		wantErr bool
	}{
		{
			name: "card status register",
			build: func() (tlv.TLVs, error) {
				return registerEventsTLVs(uim.EventRegistrationFlagCardStatus)
			},
			check: func(t *testing.T, tlvs tlv.TLVs) {
				t.Helper()
				assertTLV(t, tlvs, 0x01, binary.LittleEndian.AppendUint32(nil, uim.EventRegistrationFlagCardStatus))
			},
		},
		{
			name: "slot register",
			build: func() (tlv.TLVs, error) {
				return registerEventsTLVs(uim.EventRegistrationFlagPhysicalSlotStatus)
			},
			check: func(t *testing.T, tlvs tlv.TLVs) {
				t.Helper()
				assertTLV(t, tlvs, 0x01, binary.LittleEndian.AppendUint32(nil, uim.EventRegistrationFlagPhysicalSlotStatus))
			},
		},
		{
			name: "refresh files",
			build: func() (tlv.TLVs, error) {
				return refreshRegisterTLVs(RefreshWatchConfig{
					Session:     uim.SessionTypeCardOnSlot1,
					AID:         []byte{0xA0, 0x00},
					VoteForInit: true,
					Files: []RefreshFile{{
						Path: []byte{0x3F, 0x00, 0x7F, 0xFF, 0x6F, 0xAD},
					}},
				}, true)
			},
			check: func(t *testing.T, tlvs tlv.TLVs) {
				t.Helper()
				assertTLV(t, tlvs, 0x01, []byte{byte(uim.SessionTypeCardOnSlot1), 0x02, 0xA0, 0x00})
				assertTLV(t, tlvs, 0x02, []byte{
					0x01, 0x01,
					0x01, 0x00,
					0xAD, 0x6F,
					0x04, 0x00, 0x3F, 0xFF, 0x7F,
				})
			},
		},
		{
			name: "refresh files unregister",
			build: func() (tlv.TLVs, error) {
				return refreshRegisterTLVs(RefreshWatchConfig{
					Session: uim.SessionTypeCardOnSlot1,
					Files:   []RefreshFile{{Path: []byte{0x3F, 0x00, 0x2F, 0xE2}}},
				}, false)
			},
			check: func(t *testing.T, tlvs tlv.TLVs) {
				t.Helper()
				assertTLV(t, tlvs, 0x02, []byte{
					0x00, 0x00,
					0x01, 0x00,
					0xE2, 0x2F,
					0x02, 0x00, 0x3F,
				})
			},
		},
		{
			name: "refresh all",
			build: func() (tlv.TLVs, error) {
				return refreshRegisterAllTLVs(uim.SessionTypeCardOnSlot1, nil, true)
			},
			check: func(t *testing.T, tlvs tlv.TLVs) {
				t.Helper()
				assertTLV(t, tlvs, 0x01, []byte{byte(uim.SessionTypeCardOnSlot1), 0x00})
				assertTLV(t, tlvs, 0x02, []byte{0x01})
			},
		},
		{
			name: "refresh ok",
			build: func() (tlv.TLVs, error) {
				return refreshOKTLVs(uim.SessionTypeCardOnSlot1, nil, true)
			},
			check: func(t *testing.T, tlvs tlv.TLVs) {
				t.Helper()
				assertTLV(t, tlvs, 0x01, []byte{byte(uim.SessionTypeCardOnSlot1), 0x00})
				assertTLV(t, tlvs, 0x02, []byte{0x01})
			},
		},
		{
			name: "refresh complete",
			build: func() (tlv.TLVs, error) {
				return refreshCompleteTLVs(uim.SessionTypeCardOnSlot1, []byte{0xA0, 0x00}, true)
			},
			check: func(t *testing.T, tlvs tlv.TLVs) {
				t.Helper()
				assertTLV(t, tlvs, 0x01, []byte{byte(uim.SessionTypeCardOnSlot1), 0x02, 0xA0, 0x00})
				assertTLV(t, tlvs, 0x02, []byte{0x01})
			},
		},
		{
			name: "maximum refresh files",
			build: func() (tlv.TLVs, error) {
				return refreshRegisterTLVs(RefreshWatchConfig{
					Files: slices.Repeat([]RefreshFile{{Path: []byte{0x3F, 0x00, 0x2F, 0xE2}}}, uim.RefreshFilesMax),
				}, true)
			},
			check: func(t *testing.T, tlvs tlv.TLVs) {
				t.Helper()
				value, ok := tlv.Value(tlvs, 0x02)
				if !ok || len(value) < 4 {
					t.Fatalf("refresh register TLV = % X, present %t", value, ok)
				}
				if got := binary.LittleEndian.Uint16(value[2:4]); got != uim.RefreshFilesMax {
					t.Fatalf("refresh file count = %d, want %d", got, uim.RefreshFilesMax)
				}
			},
		},
		{
			name: "too many refresh files",
			build: func() (tlv.TLVs, error) {
				return refreshRegisterTLVs(RefreshWatchConfig{
					Files: slices.Repeat([]RefreshFile{{Path: []byte{0x3F, 0x00, 0x2F, 0xE2}}}, uim.RefreshFilesMax+1),
				}, true)
			},
			wantErr: true,
		},
		{
			name: "reject odd path",
			build: func() (tlv.TLVs, error) {
				return refreshRegisterTLVs(RefreshWatchConfig{
					Files: []RefreshFile{{Path: []byte{0x3F}}},
				}, true)
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.build()
			if tt.wantErr {
				if err == nil {
					t.Fatal("build() error = nil, want error")
				}
				return
			}
			if err != nil {
				t.Fatalf("build() error = %v", err)
			}
			tt.check(t, got)
		})
	}
}

func TestRefreshNeedsImmediateCompletion(t *testing.T) {
	tests := []struct {
		name  string
		event RefreshEvent
		want  bool
	}{
		{
			name:  "FCN provisioning",
			event: RefreshEvent{Stage: uim.RefreshStageStart, Mode: uim.RefreshModeFcn, Session: uim.SessionTypePrimaryGW},
			want:  true,
		},
		{
			name:  "init non-provisioning",
			event: RefreshEvent{Stage: uim.RefreshStageStart, Mode: uim.RefreshModeInit, Session: uim.SessionTypeNonprovisioningSlot1},
			want:  true,
		},
		{
			name:  "init FCN non-provisioning",
			event: RefreshEvent{Stage: uim.RefreshStageStart, Mode: uim.RefreshModeInitFcn, Session: uim.SessionTypeNonprovisioningSlot2},
			want:  true,
		},
		{
			name:  "init full FCN non-provisioning",
			event: RefreshEvent{Stage: uim.RefreshStageStart, Mode: uim.RefreshModeInitFullFcn, Session: uim.SessionTypeNonprovisioningSlot3},
			want:  true,
		},
		{
			name:  "application reset non-provisioning",
			event: RefreshEvent{Stage: uim.RefreshStageStart, Mode: uim.RefreshModeAppReset, Session: uim.SessionTypeNonprovisioningSlot4},
			want:  true,
		},
		{
			name:  "3G reset non-provisioning",
			event: RefreshEvent{Stage: uim.RefreshStageStart, Mode: uim.RefreshMode3gReset, Session: uim.SessionTypeNonprovisioningSlot5},
			want:  true,
		},
		{
			name:  "init provisioning",
			event: RefreshEvent{Stage: uim.RefreshStageStart, Mode: uim.RefreshModeInit, Session: uim.SessionTypePrimaryGW},
		},
		{
			name:  "init FCN provisioning",
			event: RefreshEvent{Stage: uim.RefreshStageStart, Mode: uim.RefreshModeInitFcn, Session: uim.SessionTypePrimaryGW},
		},
		{
			name:  "init full FCN provisioning",
			event: RefreshEvent{Stage: uim.RefreshStageStart, Mode: uim.RefreshModeInitFullFcn, Session: uim.SessionTypePrimaryGW},
		},
		{
			name:  "application reset provisioning",
			event: RefreshEvent{Stage: uim.RefreshStageStart, Mode: uim.RefreshModeAppReset, Session: uim.SessionTypePrimaryGW},
		},
		{
			name:  "3G reset provisioning",
			event: RefreshEvent{Stage: uim.RefreshStageStart, Mode: uim.RefreshMode3gReset, Session: uim.SessionTypePrimaryGW},
		},
		{
			name:  "reset non-provisioning",
			event: RefreshEvent{Stage: uim.RefreshStageStart, Mode: uim.RefreshModeReset, Session: uim.SessionTypeNonprovisioningSlot1},
		},
		{
			name:  "end FCN",
			event: RefreshEvent{Stage: uim.RefreshStageEndWithSuccess, Mode: uim.RefreshModeFcn, Session: uim.SessionTypePrimaryGW},
		},
		{
			name:  "wait for OK",
			event: RefreshEvent{Stage: uim.RefreshStageWaitForOK, Mode: uim.RefreshModeFcn, Session: uim.SessionTypePrimaryGW},
		},
		{
			name:  "unknown mode",
			event: RefreshEvent{Stage: uim.RefreshStageStart, Mode: -1, Session: uim.SessionTypeNonprovisioningSlot1},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := refreshNeedsImmediateCompletion(tt.event); got != tt.want {
				t.Fatalf("refreshNeedsImmediateCompletion(%+v) = %t, want %t", tt.event, got, tt.want)
			}
		})
	}
}

func TestWatchCardStatus(t *testing.T) {
	tests := []struct {
		name string
	}{
		{name: "forwards ready card status"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			transport := &fakeIndicationTransport{
				fakeTransport: fakeTransport{
					t: t,
					calls: []transportCall{
						{
							check: func(req Request) {
								if req.MessageID != uim.MessageEventReg {
									t.Fatalf("MessageID = 0x%04X, want register events", req.MessageID)
								}
								assertTLV(t, req.TLVs, 0x01, binary.LittleEndian.AppendUint32(nil, uim.EventRegistrationFlagCardStatus))
							},
							resp: successResponse(uim.MessageEventReg),
						},
						{
							check: func(req Request) {
								assertTLV(t, req.TLVs, 0x01, []byte{0, 0, 0, 0})
							},
							resp: successResponse(uim.MessageEventReg),
						},
					},
				},
			}
			client := &Client{transport: transport, slot: 1, clientIDs: map[ServiceType]uint8{uim.Service: 7}}

			statuses, err := client.WatchCardStatus(ctx)
			if err != nil {
				t.Fatalf("WatchCardStatus() error = %v", err)
			}
			transport.emit(Indication{
				Service:   uim.Service,
				ClientID:  7,
				MessageID: uim.MessageStatusChange,
				TLVs:      tlv.TLVs{tlv.Bytes(0x10, encodeCardStatus(true))},
			})

			select {
			case status := <-statuses:
				if !status.Ready() {
					t.Fatalf("card status = %+v, want ready USIM", status)
				}
			case <-time.After(time.Second):
				t.Fatal("timed out waiting for card status")
			}

			cancel()
			transport.waitCalls(t, 2)
		})
	}
}

func TestDecodeRefreshEvent(t *testing.T) {
	eventValue := []byte{
		byte(uim.RefreshStageStart),
		byte(uim.RefreshModeFcn),
		byte(uim.SessionTypeCardOnSlot1),
		0x02, 0xA0, 0x00,
		0x01, 0x00,
		0xAD, 0x6F,
		0x04, 0x00, 0x3F, 0xFF, 0x7F,
	}

	got, err := decodeRefreshEvent(tlv.TLVs{tlv.Bytes(0x10, eventValue)})
	if err != nil {
		t.Fatalf("decodeRefreshEvent() error = %v", err)
	}
	if got.Stage != uim.RefreshStageStart || got.Mode != uim.RefreshModeFcn || got.Session != uim.SessionTypeCardOnSlot1 {
		t.Fatalf("decodeRefreshEvent() = %+v", got)
	}
	if !bytes.Equal(got.AID, []byte{0xA0, 0x00}) {
		t.Fatalf("AID = % X, want A0 00", got.AID)
	}
	if len(got.Files) != 1 {
		t.Fatalf("Files length = %d, want 1", len(got.Files))
	}
	if got.Files[0].FileID != 0x6FAD || !bytes.Equal(got.Files[0].Path, []byte{0x3F, 0x00, 0x7F, 0xFF, 0x6F, 0xAD}) {
		t.Fatalf("Files[0] = %+v", got.Files[0])
	}
}

func TestWatchSlotStatus(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	transport := &fakeIndicationTransport{
		fakeTransport: fakeTransport{
			t: t,
			calls: []transportCall{
				{
					check: func(req Request) {
						if req.MessageID != uim.MessageEventReg {
							t.Fatalf("MessageID = 0x%04X, want register events", req.MessageID)
						}
						assertTLV(t, req.TLVs, 0x01, binary.LittleEndian.AppendUint32(nil, uim.EventRegistrationFlagPhysicalSlotStatus))
					},
					resp: successResponse(uim.MessageEventReg),
				},
				{
					check: func(req Request) {
						assertTLV(t, req.TLVs, 0x01, []byte{0, 0, 0, 0})
					},
					resp: successResponse(uim.MessageEventReg),
				},
			},
		},
	}
	reader := &Client{transport: transport, slot: 1, clientIDs: map[ServiceType]uint8{uim.Service: 7}}

	statuses, err := reader.WatchSlotStatus(ctx)
	if err != nil {
		t.Fatalf("WatchSlotStatus() error = %v", err)
	}
	transport.emit(Indication{
		Service:   uim.Service,
		ClientID:  7,
		MessageID: uim.MessageSlotStatusChange,
		TLVs: tlv.TLVs{
			tlv.Bytes(0x10, encodeSlotStatus(1)),
			tlv.Bytes(0x11, encodeSlotInformation()),
		},
	})

	select {
	case status := <-statuses:
		if status.ActiveSlot != 1 {
			t.Fatalf("ActiveSlot = %d, want 1", status.ActiveSlot)
		}
		if status.Slots[1].CardProtocol != uim.CardProtocolUICC || !status.Slots[1].IsEUICC {
			t.Fatalf("Slots[1] = %+v, want UICC eUICC slot information", status.Slots[1])
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for slot status")
	}

	cancel()
	transport.waitCalls(t, 2)
}

func TestUIMEventRegistrationReferences(t *testing.T) {
	tests := []struct {
		name  string
		mask  uint32
		watch startTestWatch
	}{
		{name: "card status", mask: uim.EventRegistrationFlagCardStatus, watch: testWatch((*Client).WatchCardStatus)},
		{name: "physical slot status", mask: uim.EventRegistrationFlagPhysicalSlotStatus, watch: testWatch((*Client).WatchSlotStatus)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &watchTransport{}
			transport.fakeTransport = fakeTransport{t: t, calls: []transportCall{
				{
					check: func(req Request) {
						assertTLV(t, req.TLVs, 0x01, binary.LittleEndian.AppendUint32(nil, tt.mask))
					},
					resp: successResponse(uim.MessageEventReg),
				},
				{
					check: func(req Request) {
						assertTLV(t, req.TLVs, 0x01, []byte{0, 0, 0, 0})
					},
					resp: successResponse(uim.MessageEventReg),
				},
			}}

			client := &Client{transport: transport, slot: 1, clientIDs: map[ServiceType]uint8{uim.Service: 7}}

			checkSharedWatch(t, client, transport, tt.watch)
		})
	}
}

func TestWatchRefreshFilesRespondsToProtocolEvents(t *testing.T) {
	tests := []struct {
		name        string
		stage       uim.RefreshStage
		mode        uim.RefreshMode
		session     uim.SessionType
		wantMessage MessageID
	}{
		{
			name:        "allows refresh waiting for OK",
			stage:       uim.RefreshStageWaitForOK,
			mode:        uim.RefreshModeInit,
			session:     uim.SessionTypeNonprovisioningSlot1,
			wantMessage: uim.MessageRefreshOK,
		},
		{
			name:        "completes FCN start",
			stage:       uim.RefreshStageStart,
			mode:        uim.RefreshModeFcn,
			session:     uim.SessionTypeCardOnSlot1,
			wantMessage: uim.MessageRefreshComplete,
		},
		{
			name:    "leaves provisioning init to modem",
			stage:   uim.RefreshStageStart,
			mode:    uim.RefreshModeInit,
			session: uim.SessionTypePrimaryGW,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls := []transportCall{{
				check: func(req Request) {
					if req.MessageID != uim.MessageRefreshRegister {
						t.Fatalf("MessageID = 0x%04X, want refresh register", req.MessageID)
					}
				},
				resp: successResponse(uim.MessageRefreshRegister),
			}}
			if tt.wantMessage != 0 {
				calls = append(calls, transportCall{
					check: func(req Request) {
						if req.MessageID != tt.wantMessage {
							t.Fatalf("MessageID = 0x%04X, want 0x%04X", req.MessageID, tt.wantMessage)
						}
						assertTLV(t, req.TLVs, 0x01, []byte{byte(tt.session), 0x00})
						assertTLV(t, req.TLVs, 0x02, []byte{0x01})
					},
					resp: successResponse(tt.wantMessage),
				})
			}
			calls = append(calls, transportCall{
				check: func(req Request) {
					if req.MessageID != uim.MessageRefreshRegister {
						t.Fatalf("MessageID = 0x%04X, want refresh unregister", req.MessageID)
					}
				},
				resp: successResponse(uim.MessageRefreshRegister),
			})

			transport := &fakeIndicationTransport{
				fakeTransport: fakeTransport{t: t, calls: calls},
			}
			client := &Client{transport: transport, slot: 1, clientIDs: map[ServiceType]uint8{uim.Service: 7}}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			events, err := client.WatchRefreshFiles(ctx, RefreshWatchConfig{
				Session: tt.session,
				Files:   []RefreshFile{{Path: []byte{0x3F, 0x00, 0x2F, 0xE2}}},
			})
			if err != nil {
				t.Fatalf("WatchRefreshFiles() error = %v", err)
			}
			transport.emit(refreshIndication(tt.stage, tt.mode, tt.session))

			select {
			case event := <-events:
				if event.Stage != tt.stage || event.Mode != tt.mode || event.Session != tt.session {
					t.Fatalf("event = %+v", event)
				}
			case <-time.After(time.Second):
				t.Fatal("timed out waiting for refresh event")
			}

			wantCalls := 1
			if tt.wantMessage != 0 {
				wantCalls++
			}
			if got := transport.callCount(); got != wantCalls {
				t.Fatalf("Do() calls before cancellation = %d, want %d", got, wantCalls)
			}
			cancel()
			transport.waitCalls(t, wantCalls+1)
		})
	}
}

func TestWatchRefreshFilesStopsWhenProtocolResponseFails(t *testing.T) {
	tests := []struct {
		name     string
		response transportCall
	}{
		{
			name:     "transport error",
			response: transportCall{err: context.DeadlineExceeded},
		},
		{
			name:     "QMI error",
			response: transportCall{resp: errorResponse(uim.MessageRefreshOK, QMIErrorInternal)},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.response.check = func(req Request) {
				if req.MessageID != uim.MessageRefreshOK {
					t.Fatalf("MessageID = 0x%04X, want refresh OK", req.MessageID)
				}
			}
			transport := &fakeIndicationTransport{
				fakeTransport: fakeTransport{t: t, calls: []transportCall{
					{resp: successResponse(uim.MessageRefreshRegister)},
					tt.response,
					{resp: successResponse(uim.MessageRefreshRegister)},
				}},
			}
			client := &Client{transport: transport, slot: 1, clientIDs: map[ServiceType]uint8{uim.Service: 7}}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			events, err := client.WatchRefreshFiles(ctx, RefreshWatchConfig{
				Session: uim.SessionTypeNonprovisioningSlot1,
				Files:   []RefreshFile{{Path: []byte{0x3F, 0x00, 0x2F, 0xE2}}},
			})
			if err != nil {
				t.Fatalf("WatchRefreshFiles() error = %v", err)
			}
			transport.emit(refreshIndication(
				uim.RefreshStageWaitForOK,
				uim.RefreshModeInit,
				uim.SessionTypeNonprovisioningSlot1,
			))

			select {
			case event, ok := <-events:
				if ok {
					t.Fatalf("event = %+v, want closed channel", event)
				}
			case <-time.After(time.Second):
				t.Fatal("timed out waiting for refresh watcher to stop")
			}
			transport.waitCalls(t, 3)
		})
	}
}

func TestRefreshWatcherIsExclusive(t *testing.T) {
	tests := []struct {
		name string
	}{
		{name: "rejects concurrent watcher and allows replacement"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &fakeIndicationTransport{
				fakeTransport: fakeTransport{t: t, calls: []transportCall{
					{resp: successResponse(uim.MessageRefreshRegister)},
					{resp: successResponse(uim.MessageRefreshRegister)},
					{resp: successResponse(uim.MessageRefreshRegister)},
					{resp: successResponse(uim.MessageRefreshRegister)},
				}},
			}
			client := &Client{transport: transport, slot: 1, clientIDs: map[ServiceType]uint8{uim.Service: 7}}
			ctx, cancel := context.WithCancel(context.Background())

			events, err := client.WatchRefreshFiles(ctx, RefreshWatchConfig{
				Session: uim.SessionTypeCardOnSlot1,
				Files:   []RefreshFile{{Path: []byte{0x3F, 0x00, 0x2F, 0xE2}}},
			})
			if err != nil {
				t.Fatalf("first WatchRefreshFiles() error = %v", err)
			}
			if _, err := client.WatchRefreshAll(context.Background(), uim.SessionTypeCardOnSlot1, nil); err == nil {
				t.Fatal("concurrent WatchRefreshAll() error = nil, want active watcher error")
			}

			cancel()
			waitClosed(t, events)

			replacementCtx, replacementCancel := context.WithCancel(context.Background())
			replacement, err := client.WatchRefreshAll(replacementCtx, uim.SessionTypeCardOnSlot1, nil)
			if err != nil {
				t.Fatalf("replacement WatchRefreshAll() error = %v", err)
			}
			replacementCancel()
			waitClosed(t, replacement)
			transport.waitCalls(t, 4)
		})
	}
}

func TestWatchRefreshFilesCompletesWhenConsumerIsSlow(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	eventValue := []byte{
		byte(uim.RefreshStageStart),
		byte(uim.RefreshModeFcn),
		byte(uim.SessionTypeCardOnSlot1),
		0x00,
		0x00, 0x00,
	}
	calls := []transportCall{
		{
			check: func(req Request) {
				if req.MessageID != uim.MessageRefreshRegister {
					t.Fatalf("MessageID = 0x%04X, want refresh register", req.MessageID)
				}
			},
			resp: successResponse(uim.MessageRefreshRegister),
		},
	}
	for range 10 {
		calls = append(calls, transportCall{
			check: func(req Request) {
				if req.MessageID != uim.MessageRefreshComplete {
					t.Fatalf("MessageID = 0x%04X, want refresh complete", req.MessageID)
				}
			},
			resp: successResponse(uim.MessageRefreshComplete),
		})
	}
	calls = append(calls, transportCall{
		check: func(req Request) {
			if req.MessageID != uim.MessageRefreshRegister {
				t.Fatalf("MessageID = 0x%04X, want refresh unregister", req.MessageID)
			}
		},
		resp: successResponse(uim.MessageRefreshRegister),
	})

	transport := &fakeIndicationTransport{
		fakeTransport: fakeTransport{
			t:     t,
			calls: calls,
		},
	}
	reader := &Client{transport: transport, slot: 1, clientIDs: map[ServiceType]uint8{uim.Service: 7}}

	_, err := reader.WatchRefreshFiles(ctx, RefreshWatchConfig{
		Session: uim.SessionTypeCardOnSlot1,
		Files: []RefreshFile{{
			Path: []byte{0x3F, 0x00, 0x2F, 0xE2},
		}},
	})
	if err != nil {
		t.Fatalf("WatchRefreshFiles() error = %v", err)
	}
	for range 10 {
		transport.emit(Indication{
			Service:   uim.Service,
			ClientID:  7,
			MessageID: uim.MessageRefresh,
			TLVs:      tlv.TLVs{tlv.Bytes(0x10, eventValue)},
		})
	}

	transport.waitCalls(t, 11)
	cancel()
	transport.waitCalls(t, 12)
}

type fakeIndicationTransport struct {
	fakeTransport
	indications chan Indication
	onSubscribe func()
}

func (t *fakeIndicationTransport) emit(ind Indication) {
	t.indications <- ind
}

func (t *fakeIndicationTransport) waitCalls(tb testing.TB, want int) {
	tb.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if t.callCount() >= want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	tb.Fatalf("Do() calls = %d, want at least %d", t.callCount(), want)
}

func refreshIndication(stage uim.RefreshStage, mode uim.RefreshMode, session uim.SessionType) Indication {
	return Indication{
		Service:   uim.Service,
		ClientID:  7,
		MessageID: uim.MessageRefresh,
		TLVs: tlv.TLVs{tlv.Bytes(0x10, []byte{
			byte(stage), byte(mode), byte(session),
			0x00,
			0x00, 0x00,
		})},
	}
}

func waitClosed(t *testing.T, events <-chan RefreshEvent) {
	t.Helper()
	select {
	case _, ok := <-events:
		if ok {
			t.Fatal("refresh event channel remains open")
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for refresh event channel to close")
	}
}

func (t *fakeIndicationTransport) Indications(ctx context.Context, _ ServiceType, _ uint8, _ MessageID) (<-chan Indication, error) {
	if t.onSubscribe != nil {
		t.onSubscribe()
	}
	input := make(chan Indication, 8)
	t.indications = input
	go func() {
		<-ctx.Done()
		close(input)
	}()
	return input, nil
}
