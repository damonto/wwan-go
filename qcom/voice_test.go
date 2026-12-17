package qcom

import (
	"testing"

	"github.com/damonto/wwan-go/qcom/idl/voice"
)

func TestVoiceIndicationRegistrationReferences(t *testing.T) {
	tests := []struct {
		name    string
		watch   startTestWatch
		tlvType byte
	}{
		{name: "calls", watch: testWatch((*Client).VoiceWatchCalls), tlvType: 0x13},
		{name: "DTMF", watch: testWatch((*Client).VoiceWatchDTMF), tlvType: 0x10},
		{name: "USSD", watch: testWatch((*Client).VoiceWatchUSSD), tlvType: 0x16},
		{name: "supplementary notification", watch: testWatch((*Client).VoiceWatchSupplementaryNotifications), tlvType: 0x12},
		{name: "supplementary result", watch: testWatch((*Client).VoiceWatchSupplementaryResults), tlvType: 0x17},
		{name: "modification", watch: testWatch((*Client).VoiceWatchModifications), tlvType: 0x18},
		{name: "handover", watch: testWatch((*Client).VoiceWatchHandover), tlvType: 0x14},
		{name: "speech", watch: testWatch((*Client).VoiceWatchSpeechCodec), tlvType: 0x15},
		{name: "privacy", watch: testWatch((*Client).VoiceWatchPrivacy), tlvType: 0x11},
		{name: "TTY", watch: testWatch((*Client).VoiceWatchTTY), tlvType: 0x20},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &watchTransport{}
			transport.fakeTransport = fakeTransport{t: t, calls: []transportCall{
				{
					check: func(req Request) { assertTLV(t, req.TLVs, tt.tlvType, []byte{1}) },
					resp:  successResponse(voice.MessageIndicationRegister),
				},
				{
					check: func(req Request) { assertTLV(t, req.TLVs, tt.tlvType, []byte{0}) },
					resp:  successResponse(voice.MessageIndicationRegister),
				},
			}}

			client := &Client{transport: transport, slot: 1, clientIDs: map[ServiceType]uint8{voice.Service: 7}}

			checkSharedWatch(t, client, transport, tt.watch)
		})
	}
}
