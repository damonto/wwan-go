package qcom

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/damonto/wwan-go/qcom/idl/uim"
	"github.com/damonto/wwan-go/qcom/tlv"
)

type uimChunkTransport struct {
	fakeTransport
	want   MessageID
	stream chan Indication
	done   <-chan struct{}
}

func TestUIMLongResponse(t *testing.T) {
	for _, tc := range []struct {
		name                string
		request, indication MessageID
		header              tlv.TLVs
	}{
		{"APDU", 0x3b, 0x3b, tlv.TLVs{tlv.Bytes(0x11, []byte{4, 0, 1, 2, 3, 4})}},
		{"transparent", 0x20, 0x49, tlv.TLVs{tlv.Bytes(0x14, []byte{4, 0}), tlv.Bytes(0x15, []byte{1, 2, 3, 4})}},
		{"BER-TLV", 0x6f, 0x70, tlv.TLVs{tlv.Bytes(0x13, []byte{4, 0, 0, 0}), tlv.Bytes(0x14, []byte{1, 2, 3, 4})}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := &uimChunkTransport{fakeTransport: fakeTransport{t: t}, want: tc.indication}
			last := []byte{1, 2, 3, 4, 4, 0, 2, 0, 2, 0, 0x90, 0}
			tr.calls = []transportCall{{check: func(req Request) {
				if req.MessageID != tc.request || req.Service != uim.Service || tr.stream == nil {
					t.Fatalf("request before subscription or wrong ID: %+v", req)
				}
				if tc.request == uim.MessageReadBERTLV {
					assertTLV(t, req.TLVs, 3, []byte{0x78, 0x56, 0x34, 0x12})
				}
				for _, value := range [][]byte{
					{9, 0, 0, 0, 1, 0, 0, 0, 1, 0, 0xff}, last, {1, 2, 3, 4, 4, 0, 0, 0, 2, 0, 0xaa, 0xbb},
				} {
					fields := tlv.TLVs{tlv.Bytes(1, value)}
					if value[0] == 9 && tc.request != uim.MessageSendAPDU {
						// A failed read on another token must not abort this transfer.
						fields = append(fields, tlv.Bytes(0x10, []byte{0x6a, 0x82}))
					}
					if tc.request == uim.MessageReadTransparent {
						fields = append(fields, tlv.Bytes(0x11, []byte{1}))
					}
					tr.stream <- Indication{Service: uim.Service, MessageID: tc.indication, TLVs: fields}
				}
			}, resp: errorResponse(tc.request, QMIErrorInsufficientResources, tc.header...)}}
			c := &Client{transport: tr, slot: 1}
			file := File{Path: []byte{0x6f, 7}}
			var got []byte
			var err error
			switch tc.request {
			case uim.MessageSendAPDU:
				got, err = c.SendAPDU(t.Context(), 1, []byte{0, 0xa4, 0, 0})
			case uim.MessageReadTransparent:
				var result UIMTransparentReadResult
				result, err = c.ReadTransparentResult(t.Context(), TransparentRead{File: file, Length: 4})
				if !result.EncryptedKnown || !result.Encrypted {
					t.Errorf("encryption = %+v", result)
				}
				got = result.Data
			case uim.MessageReadBERTLV:
				got, err = c.ReadBERTLV(t.Context(), file, 0x12345678)
			}
			clear(last)
			if err != nil || !bytes.Equal(got, []byte{0xaa, 0xbb, 0x90, 0}) {
				t.Fatalf("got % X, %v", got, err)
			}
			select {
			case <-tr.done:
			default:
				t.Fatal("subscription still active")
			}
		})
	}
}

func TestUIMExtendedCommand(t *testing.T) {
	cmd := append(bytes.Repeat([]byte{0xab}, 1024), 0xcd, 0xef)
	tr := &fakeTransport{t: t, calls: []transportCall{
		{check: func(req Request) {
			if req.MessageID != 0x3a {
				t.Fatalf("missing capability check: %x", req.MessageID)
			}
			assertTLV(t, req.TLVs, 0x10, []byte{0, 1, 0, 0})
		}, resp: successResponse(uim.MessageGetConfiguration, tlv.Bytes(0x1b, []byte{1}))},
		{check: func(req Request) {
			assertTLV(t, req.TLVs, 2, append([]byte{0, 4}, cmd[:1024]...))
			assertTLV(t, req.TLVs, 0x12, []byte{2, 4, 0, 0, 0, 0, 0, 0})
		}, resp: successResponse(uim.MessageSendAPDU)},
		{check: func(req Request) {
			assertTLV(t, req.TLVs, 2, []byte{2, 0, 0xcd, 0xef})
			assertTLV(t, req.TLVs, 0x12, []byte{2, 4, 0, 0, 0, 0, 0, 4})
		}, resp: successResponse(uim.MessageSendAPDU, tlv.Bytes(0x10, []byte{2, 0, 0x90, 0}))},
	}}
	c := &Client{transport: tr, clientIDs: map[ServiceType]uint8{uim.Service: 7}}
	data, err := c.SendAPDU(t.Context(), 1, cmd)
	if err != nil || !bytes.Equal(data, []byte{0x90, 0}) {
		t.Fatalf("response = % X, %v", data, err)
	}
	tr.calls = append(tr.calls, transportCall{resp: successResponse(uim.MessageGetConfiguration)})
	if _, err := c.SendAPDU(t.Context(), 1, cmd); err == nil {
		t.Fatal("sent extended command without advertised support")
	}
	if _, err := c.SendAPDU(t.Context(), 1, make([]byte, 65536)); err == nil {
		t.Fatal("accepted oversized command")
	}
}

func TestUIMInvalidChunks(t *testing.T) {
	first := []byte{1, 0, 0, 0, 4, 0, 0, 0, 2, 0, 1, 2}
	for name, parts := range map[string][][]byte{
		"missing token": {{}}, "short header": {{1, 0, 0, 0}},
		"overlap": {first, {1, 0, 0, 0, 4, 0, 1, 0, 2, 0, 2, 3}},
		"hole":    {first}, "total changed": {first, {1, 0, 0, 0, 3, 0, 2, 0, 1, 0, 3}},
		"out of range": {{1, 0, 0, 0, 4, 0, 3, 0, 2, 0, 1, 2}},
		"bad length":   {{1, 0, 0, 0, 4, 0, 0, 0, 2, 0, 1}},
		"no progress":  {{1, 0, 0, 0, 4, 0, 0, 0, 0, 0}},
	} {
		t.Run(name, func(t *testing.T) {
			stream := make(chan Indication, len(parts))
			for _, v := range parts {
				stream <- Indication{TLVs: tlv.TLVs{tlv.Bytes(1, v)}}
			}
			close(stream)
			if got, err := readUIMChunks(t.Context(), stream, uim.MessageSendAPDU, 1, 4); err == nil || got.Data != nil {
				t.Fatalf("got %+v, %v", got, err)
			}
		})
	}
}

func TestUIMWaitingForChunks(t *testing.T) {
	for _, tc := range []struct {
		name        string
		closeClient bool
	}{
		{name: "cancel"},
		{name: "close", closeClient: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			started := make(chan struct{})
			tr := &uimChunkTransport{fakeTransport: fakeTransport{t: t}, want: uim.MessageSendAPDU}
			tr.calls = []transportCall{
				{
					check: func(Request) { close(started) },
					resp:  errorResponse(uim.MessageSendAPDU, QMIErrorInsufficientResources, tlv.Bytes(0x11, []byte{4, 0, 1, 0, 0, 0})),
				},
			}
			c := &Client{transport: tr, slot: 1}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			done := make(chan error, 1)
			go func() { _, err := c.SendAPDU(ctx, 0, []byte{0, 0xa4, 0, 0}); done <- err }()
			select {
			case <-started:
			case <-time.After(time.Second):
				t.Fatal("no request")
			}
			if tc.closeClient {
				if err := c.Close(); err != nil {
					t.Fatal(err)
				}
			} else {
				cancel()
			}
			select {
			case err := <-done:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("got %v", err)
				}
			case <-time.After(time.Second):
				t.Fatal("transfer still blocked")
			}
		})
	}
}

func TestTransparentReadEncryptionFlags(t *testing.T) {
	for _, tc := range []struct {
		name    string
		last    uint8
		wantErr bool
	}{
		{"same", 1, false},
		{"changed", 0, true},
		{"invalid", 2, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stream := make(chan Indication, 2)
			for i, flag := range []uint8{1, tc.last} {
				stream <- Indication{TLVs: tlv.TLVs{
					tlv.Bytes(1, []byte{1, 0, 0, 0, 2, 0, byte(i), 0, 1, 0, byte(i + 1)}),
					tlv.Uint(0x11, flag),
				}}
			}
			close(stream)
			got, err := readUIMChunks(t.Context(), stream, uim.MessageReadTransparent, 1, 2)
			if tc.wantErr {
				if err == nil || got.Data != nil {
					t.Fatalf("got %+v, %v", got, err)
				}
				return
			}
			if err != nil || !got.EncryptedKnown || !got.Encrypted || !bytes.Equal(got.Data, []byte{1, 2}) {
				t.Fatalf("got %+v, %v", got, err)
			}
		})
	}
}

func (tr *uimChunkTransport) QMIService() ServiceType { return uim.Service }

func (tr *uimChunkTransport) Indications(ctx context.Context, svc ServiceType, cid uint8, id MessageID) (<-chan Indication, error) {
	if svc != uim.Service || cid != 0 || id != tr.want {
		return nil, fmt.Errorf("unexpected subscription %d/%d/%d", svc, cid, id)
	}
	tr.done = ctx.Done()
	tr.stream = make(chan Indication, 8)
	go func(ch chan Indication) { <-ctx.Done(); close(ch) }(tr.stream)
	return tr.stream, nil
}
