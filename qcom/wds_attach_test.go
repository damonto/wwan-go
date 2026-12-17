package qcom

import (
	"context"
	"errors"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/damonto/wwan-go/qcom/idl/ctl"
	"github.com/damonto/wwan-go/qcom/idl/wds"
	"github.com/damonto/wwan-go/qcom/tlv"
)

func TestWDSLTEAttachRequests(t *testing.T) {
	action := wds.AttachPDNListActionDetachOrPDNDisconnect
	tests := []struct {
		name    string
		build   func() (Request, error)
		wantID  MessageID
		wantTLV map[byte][]byte
		wantErr string
	}{
		{
			name: "get parameters",
			build: func() (Request, error) {
				return NewRequest(&wds.GetLTEAttachParamsRequest{})
			},
			wantID: wds.MessageGetLTEAttachParams,
		},
		{
			name: "get PDN list",
			build: func() (Request, error) {
				return NewRequest(&wds.GetLTEAttachPDNListRequest{})
			},
			wantID: wds.MessageGetLTEAttachPDNList,
		},
		{
			name: "set PDN list",
			build: func() (Request, error) {
				return attachRequest([]uint16{1, 0x1234}, &action)
			},
			wantID: wds.MessageSetLTEAttachPDNList,
			wantTLV: map[byte][]byte{
				0x01: {2, 1, 0, 0x34, 0x12},
				0x10: {2, 0, 0, 0},
			},
		},
		{
			name: "clear PDN list",
			build: func() (Request, error) {
				return attachRequest(nil, nil)
			},
			wantID:  wds.MessageSetLTEAttachPDNList,
			wantTLV: map[byte][]byte{0x01: {0}},
		},
		{
			name: "too many profiles",
			build: func() (Request, error) {
				return attachRequest(make([]uint16, 57), nil)
			},
			wantErr: "exceeds",
		},
		{
			name: "invalid action",
			build: func() (Request, error) {
				invalid := wds.AttachPDNListActionEnumType(0)
				return attachRequest(nil, &invalid)
			},
			wantErr: "action",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.build()
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("Request() error = %v, want text %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Request() error = %v", err)
			}
			if got.Service != wds.Service || got.MessageID != tt.wantID {
				t.Fatalf("Request() = %+v", got)
			}
			if len(got.TLVs) != len(tt.wantTLV) {
				t.Fatalf("TLVs len = %d, want %d", len(got.TLVs), len(tt.wantTLV))
			}
			for typ, want := range tt.wantTLV {
				assertTLV(t, got.TLVs, typ, want)
			}
		})
	}
}

func TestWDSGetLTEAttachParametersResponseUnmarshalTLVs(t *testing.T) {
	tests := []struct {
		name    string
		tlvs    tlv.TLVs
		want    wds.GetLTEAttachParamsResponse
		wantErr bool
	}{
		{name: "empty", want: wds.GetLTEAttachParamsResponse{}},
		{
			name: "all fields",
			tlvs: tlv.TLVs{
				tlv.Bytes(0x10, []byte("internet")),
				tlv.Uint(0x11, uint8(wds.IPSupportTypeIpv4v6)),
				tlv.Uint(0x12, uint8(1)),
			},
			want: wds.GetLTEAttachParamsResponse{
				APNString: new("internet"), IPType: new(wds.IPSupportTypeIpv4v6), OTAAttachPerformed: new(uint8(1)),
			},
		},
		{name: "IP support length", tlvs: tlv.TLVs{tlv.Bytes(0x11, nil)}, wantErr: true},
		{name: "OTA attach length", tlvs: tlv.TLVs{tlv.Bytes(0x12, []byte{1, 2})}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got wds.GetLTEAttachParamsResponse
			err := got.UnmarshalTLVs(withResultTLV(tt.tlvs))
			if tt.wantErr {
				if err == nil {
					t.Fatal("UnmarshalTLVs() error = nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("UnmarshalTLVs() error = %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("parameters = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestWDSGetLTEAttachPDNListResponseUnmarshalTLVs(t *testing.T) {
	tests := []struct {
		name    string
		tlvs    tlv.TLVs
		want    wds.GetLTEAttachPDNListResponse
		wantErr bool
	}{
		{name: "empty response", want: wds.GetLTEAttachPDNListResponse{}},
		{
			name: "current and pending",
			tlvs: tlv.TLVs{
				tlv.Bytes(0x10, []byte{2, 1, 0, 2, 0}),
				tlv.Bytes(0x11, []byte{1, 3, 0}),
			},
			want: wds.GetLTEAttachPDNListResponse{
				AttachPDNList:        &[]uint16{1, 2},
				PendingAttachPDNList: &[]uint16{3},
			},
		},
		{
			name: "empty known lists",
			tlvs: tlv.TLVs{tlv.Bytes(0x10, []byte{0}), tlv.Bytes(0x11, []byte{0})},
			want: wds.GetLTEAttachPDNListResponse{AttachPDNList: &[]uint16{}, PendingAttachPDNList: &[]uint16{}},
		},
		{name: "current count missing", tlvs: tlv.TLVs{tlv.Bytes(0x10, nil)}, wantErr: true},
		{name: "current truncated", tlvs: tlv.TLVs{tlv.Bytes(0x10, []byte{1, 1})}, wantErr: true},
		{name: "pending trailing data", tlvs: tlv.TLVs{tlv.Bytes(0x11, []byte{0, 1})}, wantErr: true},
		{name: "count exceeds", tlvs: tlv.TLVs{tlv.Bytes(0x10, []byte{56 + 1})}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got wds.GetLTEAttachPDNListResponse
			err := got.UnmarshalTLVs(withResultTLV(tt.tlvs))
			if tt.wantErr {
				if err == nil {
					t.Fatal("UnmarshalTLVs() error = nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("UnmarshalTLVs() error = %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("list = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestClientWDSLTEAttach(t *testing.T) {
	action := wds.AttachPDNListActionNone
	tests := []struct {
		name  string
		calls []transportCall
		run   func(context.Context, *Client) error
	}{
		{
			name: "get parameters",
			calls: []transportCall{{
				check: func(req Request) {
					if req.MessageID != wds.MessageGetLTEAttachParams || len(req.TLVs) != 0 {
						t.Fatalf("request = %+v", req)
					}
				},
				resp: successResponse(wds.MessageGetLTEAttachParams, tlv.Bytes(0x10, []byte("ims"))),
			}},
			run: func(ctx context.Context, client *Client) error {
				got, err := Call(ctx, client, &wds.GetLTEAttachParamsRequest{})
				if err == nil && (got.APNString == nil || *got.APNString != "ims") {
					t.Fatalf("parameters = %+v", got)
				}
				return err
			},
		},
		{
			name: "get PDN list",
			calls: []transportCall{{
				check: func(req Request) {
					if req.MessageID != wds.MessageGetLTEAttachPDNList || len(req.TLVs) != 0 {
						t.Fatalf("request = %+v", req)
					}
				},
				resp: successResponse(wds.MessageGetLTEAttachPDNList, tlv.Bytes(0x10, []byte{1, 7, 0})),
			}},
			run: func(ctx context.Context, client *Client) error {
				got, err := Call(ctx, client, &wds.GetLTEAttachPDNListRequest{})
				if err == nil && (got.AttachPDNList == nil || !slices.Equal(*got.AttachPDNList, []uint16{7})) {
					t.Fatalf("list = %+v", got)
				}
				return err
			},
		},
		{
			name: "set PDN list",
			calls: []transportCall{{
				check: func(req Request) {
					if req.MessageID != wds.MessageSetLTEAttachPDNList {
						t.Fatalf("MessageID = 0x%04X", req.MessageID)
					}
					assertTLV(t, req.TLVs, 0x01, []byte{2, 7, 0, 8, 0})
					assertTLV(t, req.TLVs, 0x10, []byte{1, 0, 0, 0})
				},
				resp: successResponse(wds.MessageSetLTEAttachPDNList),
			}},
			run: func(ctx context.Context, client *Client) error {
				return client.WDSSetLTEAttachPDNList(ctx, []uint16{7, 8}, &action)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &fakeTransport{t: t, calls: tt.calls}
			client := &Client{transport: transport, slot: 1, clientIDs: map[ServiceType]uint8{wds.Service: 7}}
			if err := tt.run(context.Background(), client); err != nil {
				t.Fatalf("operation error = %v", err)
			}
		})
	}
}

func TestWDSAttachAddresses(t *testing.T) {
	var r wds.GetLTEAttachParamsResponse
	value := tlv.TLVs{
		tlv.Bytes(0x13, []byte{4, 3, 2, 1}), tlv.Bytes(0x14, []byte{1, 3, 2, 1}), tlv.Bytes(0x15, []byte{0, 255, 255, 255}),
		tlv.Bytes(0x16, []byte{0x20, 1, 0x0d, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 2, 64}),
		tlv.Bytes(0x17, []byte{0xfe, 0x80, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 128}),
	}
	if err := r.UnmarshalTLVs(withResultTLV(value)); err != nil {
		t.Fatal(err)
	}
	if *r.IPv4Address != 0x01020304 ||
		*r.IPv4GatewayAddr != 0x01020301 ||
		*r.IPv4SubnetMask != 0xffffff00 ||
		r.IPv6Addr.IPv6PrefixLength != 64 ||
		netip.AddrFrom16(r.IPv6Addr.IPv6Addr) != netip.MustParseAddr("2001:db8::2") ||
		r.IPv6GatewayAddr.IPv6PrefixLength != 128 ||
		netip.AddrFrom16(r.IPv6GatewayAddr.IPv6Addr) != netip.MustParseAddr("fe80::1") {
		t.Fatalf("parameters = %+v", r)
	}
	for _, bad := range []tlv.TLV{
		tlv.Bytes(0x13, []byte{1}),
		tlv.Bytes(0x16, make([]byte, 16)),
	} {
		if err := r.UnmarshalTLVs(withResultTLV(tlv.TLVs{bad})); err == nil {
			t.Errorf("accepted malformed TLV %x", bad.Type)
		}
	}
}

func TestWDSAttachResubscribesOnInvalidClientID(t *testing.T) {
	tr := &watchTransport{}
	tr.fakeTransport = fakeTransport{t: t, calls: []transportCall{
		{resp: errorResponse(wds.MessageSetLTEAttachPDNList, QMIErrorInvalidClientID), check: func(req Request) {
			if len(tr.streams) != 1 || tr.streams[0].cid != 5 || req.ClientID != 5 {
				t.Fatalf("initial streams=%v, request CID=%d", tr.streams, req.ClientID)
			}
		}},
		{resp: successResponse(ctl.MessageGetClientID, tlv.Bytes(1, []byte{wds.Service, 6})), check: func(Request) {
			select {
			case <-tr.streams[0].done:
			default:
				t.Fatal("old subscription still active during CID allocation")
			}
		}},
		{resp: successResponse(wds.MessageSetLTEAttachPDNList), check: func(req Request) {
			if len(tr.streams) != 2 || tr.streams[1].cid != 6 || tr.streams[1].id != 0x93 || req.ClientID != 6 {
				t.Fatalf("retry streams=%v, request CID=%d", tr.streams, req.ClientID)
			}
			// The modem can report completion before acknowledging the retry.
			tr.streams[1].input <- Indication{
				Service: wds.Service, ClientID: 6, MessageID: 0x93,
				TLVs: tlv.TLVs{tlv.Bytes(1, []byte{1})},
			}
		}},
		{resp: successResponse(ctl.MessageReleaseClientID)},
	}}
	c := &Client{transport: tr, clientIDs: map[ServiceType]uint8{wds.Service: 5}}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if err := c.WDSSetLTEAttachPDNListAndWait(ctx, []uint16{1}, wds.AttachPDNListActionDetachOrPDNDisconnect); err != nil {
		t.Fatal(err)
	}
	select {
	case <-tr.streams[1].done:
	default:
		t.Fatal("subscription still active after completion")
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	if tr.callCount() != 4 {
		t.Fatalf("got %d requests", tr.callCount())
	}
}

func TestWDSWaitForAttachAction(t *testing.T) {
	for _, tc := range []struct {
		name   string
		result []byte
		want   error
	}{
		{"early success", []byte{1}, nil}, {"failure", []byte{0}, ErrWDSAttachAction}, {"cancel", nil, context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			tr := &wdsStatusIndicationTransport{fakeTransport: fakeTransport{t: t}}
			tr.calls = []transportCall{{check: func(req Request) {
				if req.MessageID != 0x93 || req.ClientID != 7 {
					t.Fatal("wrong attach command")
				}
				assertTLV(t, req.TLVs, 0x10, []byte{2, 0, 0, 0})
				if tr.channels[0x93] == nil {
					t.Fatal("missing subscription")
				}
				if tc.result == nil {
					cancel()
					return
				}
				tr.emit(0x93, Indication{Service: wds.Service, ClientID: 7, MessageID: 0x93, TLVs: tlv.TLVs{tlv.Bytes(1, tc.result)}})
			}, resp: successResponse(0x93)}}
			c := &Client{transport: tr, clientIDs: map[ServiceType]uint8{wds.Service: 7}}
			if err := c.WDSSetLTEAttachPDNListAndWait(ctx, []uint16{1}, wds.AttachPDNListActionDetachOrPDNDisconnect); !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
}
