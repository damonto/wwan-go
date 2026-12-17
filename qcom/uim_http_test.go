package qcom

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/damonto/wwan-go/qcom/idl/uimhttp"
	"github.com/damonto/wwan-go/qcom/tlv"
)

type httpTransport struct {
	serviceBoundFakeTransport
	incoming chan Indication
	requests chan Request
}

func TestUIMHTTP(t *testing.T) {
	tr := &httpTransport{requests: make(chan Request)}
	tr.service = uimhttp.Service
	c, err := NewClient(tr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	body := bytes.Repeat([]byte{0xab}, 2049)
	received := make(chan UIMHTTPRequest, 1)
	handler := func(ctx context.Context, r UIMHTTPRequest) UIMHTTPResponse {
		select {
		case received <- r:
		case <-ctx.Done():
		}
		return UIMHTTPResponse{Body: body, Headers: []uimhttp.HeaderType{{Name: "A", Value: "B"}}}
	}
	done, err := c.WatchUIMHTTP(ctx, 4096, handler)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.WatchUIMHTTP(ctx, 4096, handler); err == nil {
		t.Fatal("second handler accepted")
	}
	for i := range 2 {
		fields := tlv.TLVs{
			tlv.Uint(1, uint32(42)),
			tlv.Bytes(0x12, []byte{2, 0, 0, 0, byte(i), 0, 0, 0}),
			tlv.Bytes(0x13, []byte{1, 0, byte(i)}),
		}
		if i == 0 {
			fields = append(fields, tlv.Bytes(0x10, []byte("test")), tlv.Bytes(0x11, []byte{1, 0, 'x', 0}))
		}
		tr.incoming <- Indication{Service: uimhttp.Service, MessageID: 0x21, TLVs: fields}
	}
	select {
	case got := <-received:
		if got.TokenID != 42 || got.URL == nil || *got.URL != "test" || got.Headers == nil || got.Headers.ContentType != "x" || !bytes.Equal(got.Body, []byte{0, 1}) {
			t.Fatalf("request %+v", got)
		}
	case err := <-done:
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	for i := range 2 {
		select {
		case r := <-tr.requests:
			if r.Service != uimhttp.Service || r.MessageID != 0x21 || r.ClientID != 0 {
				t.Fatalf("wrong endpoint %+v", r)
			}
			assertTLV(t, r.TLVs, 1, []byte{0, 0, 0, 0})
			assertTLV(t, r.TLVs, 2, []byte{42, 0, 0, 0})
			assertTLV(t, r.TLVs, 0x11, []byte{1, 8, 0, 0, 0, byte(8 * i), 0, 0})
			if i == 0 {
				assertTLV(t, r.TLVs, 0x10, []byte{1, 1, 'A', 1, 0, 'B'})
				assertTLV(t, r.TLVs, 0x12, append([]byte{0, 8}, body[:2048]...))
			} else {
				if _, ok := r.TLVs.Find(0x10); ok {
					t.Fatal("repeated headers")
				}
				assertTLV(t, r.TLVs, 0x12, []byte{1, 0, 0xab})
			}
		case err := <-done:
			t.Fatal(err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("shutdown: %v", err)
	}
}

func TestUIMHTTPInvalidSegment(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		token, total, offset uint32
		url                  *string
	}{
		{"gap", 1, 3, 2, nil}, {"overlap", 1, 3, 0, nil}, {"changed token", 2, 3, 1, nil},
		{"changed total", 1, 4, 1, nil}, {"over limit", 1, 0xffffffff, 1, nil},
		{"offset overflow", 1, 3, 0xffffffff, nil}, {"repeated URL", 1, 3, 1, new("a")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var a uimHTTPAssembly
			m := uimhttp.TransactionIndication{TokenID: 1, SegmentInfo: &uimhttp.SegmentInfoType{TotalSize: 3}, PayloadBody: &[]byte{1}}
			if done, err := a.append(&m, 4); err != nil || done {
				t.Fatalf("start: %v, %v", done, err)
			}
			m.TokenID, m.SegmentInfo.TotalSize, m.SegmentInfo.SegmentOffset, m.URL = tc.token, tc.total, tc.offset, tc.url
			if _, err := a.append(&m, 4); err == nil {
				t.Fatal("invalid segment accepted")
			}
		})
	}
}

func TestUIMHTTPStopAfterFailedChunk(t *testing.T) {
	tr := &fakeTransport{t: t, calls: []transportCall{{resp: errorResponse(0x21, QMIErrorInvalidArgument)}}}
	c := &Client{transport: tr}
	err := c.sendUIMHTTP(t.Context(), 3, 1, UIMHTTPResponse{Body: make([]byte, 4096)})
	if !errors.Is(err, QMIErrorInvalidArgument) || tr.callCount() != 1 {
		t.Fatalf("calls %d, err %v", tr.callCount(), err)
	}
}

func (tr *httpTransport) Indications(ctx context.Context, service ServiceType, cid uint8, id MessageID) (<-chan Indication, error) {
	if service != uimhttp.Service || cid != 0 || id != 0x21 {
		return nil, errors.New("wrong subscription")
	}
	tr.incoming = make(chan Indication, 2)
	go func() { <-ctx.Done(); close(tr.incoming) }()
	return tr.incoming, nil
}

func (tr *httpTransport) Do(ctx context.Context, req Request) (Response, error) {
	select {
	case tr.requests <- req:
		return successResponse(req.MessageID), nil
	case <-ctx.Done():
		return Response{}, ctx.Err()
	}
}
