package qcom

import (
	"context"
	"encoding/binary"
	"testing"
	"time"

	"github.com/damonto/wwan-go/qcom/idl/wds"
	"github.com/damonto/wwan-go/qcom/tlv"
)

func TestPDNSessionWDSControlUsesSessionClient(t *testing.T) {
	tests := []struct {
		name    string
		message MessageID
		call    func(*PDNSession) error
		resp    Response
	}{
		{
			name:    "channel rates",
			message: wds.MessageGetCurrentChannelRate,
			call: func(s *PDNSession) error {
				_, err := CallPDN(context.Background(), s, &wds.GetCurrentChannelRateRequest{})
				return err
			},
			resp: successResponse(wds.MessageGetCurrentChannelRate, tlv.Bytes(0x01, make([]byte, 16))),
		},
		{
			name:    "statistics",
			message: wds.MessageGetPktStatistics,
			call: func(s *PDNSession) error {
				_, err := CallPDN(context.Background(), s, &wds.GetPktStatisticsRequest{StatsMask: wds.MaskStatsTxBytesOK})
				return err
			},
			resp: successResponse(wds.MessageGetPktStatistics),
		},
		{
			name:    "go dormant",
			message: wds.MessageGoDormant,
			call: func(s *PDNSession) error {
				_, err := CallPDN(context.Background(), s, &wds.GoDormantRequest{})
				return err
			},
			resp: successResponse(wds.MessageGoDormant),
		},
		{
			name:    "go active",
			message: wds.MessageGoActive,
			call: func(s *PDNSession) error {
				_, err := CallPDN(context.Background(), s, &wds.GoActiveRequest{})
				return err
			},
			resp: successResponse(wds.MessageGoActive),
		},
		{
			name:    "dormancy status",
			message: wds.MessageGetDormancyStatus,
			call: func(s *PDNSession) error {
				_, err := CallPDN(context.Background(), s, &wds.GetDormancyStatusRequest{})
				return err
			},
			resp: successResponse(wds.MessageGetDormancyStatus, tlv.Uint(0x01, uint8(wds.DormancyStatusActive))),
		},
		{
			name:    "extended bearer",
			message: wds.MessageGetDataBearerTechnologyEx,
			call: func(s *PDNSession) error {
				_, err := CallPDN(context.Background(), s, &wds.GetDataBearerTechnologyExRequest{})
				return err
			},
			resp: successResponse(wds.MessageGetDataBearerTechnologyEx),
		},
		{
			name:    "bind subscription",
			message: wds.MessageBindSubscription,
			call: func(s *PDNSession) error {
				return s.bindSubscription(context.Background(), wds.TertiarySubs)
			},
			resp: successResponse(wds.MessageBindSubscription),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &fakeTransport{t: t, calls: []transportCall{{
				check: func(req Request) {
					if req.Service != wds.Service || req.ClientID != 11 || req.MessageID != tt.message {
						t.Fatalf("request = service 0x%X client %d message 0x%04X", req.Service, req.ClientID, req.MessageID)
					}
				},
				resp: tt.resp,
			}}}
			client := &Client{transport: transport, slot: 1}
			session := &PDNSession{client: client, wdsClientID: 11, wdsClientReady: true, timeout: time.Second}
			if err := tt.call(session); err != nil {
				t.Fatalf("session operation error = %v", err)
			}
		})
	}
}

func TestPDNSessionWDSControlRejectsUnavailableSession(t *testing.T) {
	tests := []struct {
		name    string
		session *PDNSession
	}{
		{name: "nil"},
		{name: "closed", session: &PDNSession{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := CallPDN(context.Background(), tt.session, &wds.GetCurrentChannelRateRequest{})
			if err == nil {
				t.Fatal("ChannelRates() error = nil, want non-nil")
			}
		})
	}
}

func appendUint32sForTest(values ...uint32) []byte {
	var out []byte
	for _, value := range values {
		out = binary.LittleEndian.AppendUint32(out, value)
	}
	return out
}
