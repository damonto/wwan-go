package qcom

import (
	"testing"

	"github.com/damonto/wwan-go/qcom/idl/dms"
)

func TestDMSEventReferences(t *testing.T) {
	tests := []struct {
		name string
	}{
		{name: "shared event registration"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &watchTransport{}
			transport.fakeTransport = fakeTransport{t: t, calls: []transportCall{
				{
					check: func(req Request) { assertDMSEventRegistration(t, req, 1) },
					resp:  successResponse(dms.MessageSetEventReport),
				},
				{
					check: func(req Request) { assertDMSEventRegistration(t, req, 0) },
					resp:  successResponse(dms.MessageSetEventReport),
				},
			}}

			client := &Client{transport: transport, slot: 1, clientIDs: map[ServiceType]uint8{dms.Service: 7}}

			checkSharedWatch(t, client, transport, testWatch((*Client).DMSWatchEvents))
		})
	}
}

func assertDMSEventRegistration(t *testing.T, req Request, want byte) {
	t.Helper()
	if req.Service != dms.Service || req.MessageID != dms.MessageSetEventReport {
		t.Fatalf("request = service 0x%02X message 0x%04X", req.Service, req.MessageID)
	}
	for _, typ := range []byte{
		0x10,
		0x12,
		0x13,
		0x14,
		0x15,
		0x16,
		0x17,
	} {
		assertTLV(t, req.TLVs, typ, []byte{want})
	}
}
