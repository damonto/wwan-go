package qcom

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/damonto/wwan-go/qcom/idl/ctl"
	"github.com/damonto/wwan-go/qcom/idl/nas"
	"github.com/damonto/wwan-go/qcom/tlv"
)

type watchTransport struct {
	fakeTransport
	streams []watchStream
}

type watchStream struct {
	cid   uint8
	id    MessageID
	done  <-chan struct{}
	input chan Indication
}

func (tr *watchTransport) Indications(ctx context.Context, service ServiceType, cid uint8, id MessageID) (<-chan Indication, error) {
	ch := make(chan Indication, 1)
	tr.streams = append(tr.streams, watchStream{cid, id, ctx.Done(), ch})
	go func() { <-ctx.Done(); close(ch) }()
	return ch, nil
}

func TestWatchRebindsBeforeRegistration(t *testing.T) {
	tr := &watchTransport{}
	tr.fakeTransport = fakeTransport{t: t, calls: []transportCall{
		{resp: successResponse(ctl.MessageGetClientID, tlv.Bytes(1, []byte{nas.Service, 5}))},
		{resp: errorResponse(nas.MessageIndicationRegister, QMIErrorInvalidClientID)},
		{resp: successResponse(ctl.MessageGetClientID, tlv.Bytes(1, []byte{nas.Service, 6}))},
		{resp: successResponse(nas.MessageIndicationRegister), check: func(req Request) {
			if len(tr.streams) != 2 || tr.streams[0].cid != 5 || tr.streams[1].cid != 6 || req.ClientID != 6 {
				t.Fatalf("streams=%v, registered=%d", tr.streams, req.ClientID)
			}
			select {
			case <-tr.streams[0].done:
			default:
				t.Fatal("stale subscription still active")
			}
			tr.streams[1].input <- Indication{MessageID: nas.MessageSigInfo}
		}},
		{resp: successResponse(nas.MessageIndicationRegister), check: func(req Request) {
			if req.ClientID != 6 {
				t.Errorf("cleanup CID %d", req.ClientID)
			}
		}},
		{resp: successResponse(ctl.MessageReleaseClientID)},
	}}
	c := &Client{transport: tr, slot: 1}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	updates, err := c.NASWatchSignalInfo(ctx)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case _, ok := <-updates:
		if !ok {
			t.Fatal("stream closed")
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	cancel()
	for range updates {
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	if tr.callCount() != 6 {
		t.Fatalf("got %d requests", tr.callCount())
	}
}

func TestWatchRegistrationFailure(t *testing.T) {
	for _, tt := range []struct {
		name  string
		calls []transportCall
		want  error
	}{
		{"revoked", []transportCall{{err: ErrClientIDRevoked}}, ErrClientIDRevoked},
		{"invalid twice", []transportCall{
			{resp: errorResponse(nas.MessageIndicationRegister, QMIErrorInvalidClientID)},
			{resp: successResponse(ctl.MessageGetClientID, tlv.Bytes(1, []byte{nas.Service, 5}))},
			{resp: errorResponse(nas.MessageIndicationRegister, QMIErrorInvalidClientID)},
		}, QMIErrorInvalidClientID},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tr := &watchTransport{fakeTransport: fakeTransport{t: t, calls: tt.calls}}
			c := &Client{transport: tr, clientIDs: map[ServiceType]uint8{nas.Service: 5}}
			if _, err := c.NASWatchSignalInfo(t.Context()); !errors.Is(err, tt.want) || err.Error() != tt.want.Error() {
				t.Fatalf("NASWatchSignalInfo() error = %v, want %v", err, tt.want)
			}
			if tr.callCount() != len(tt.calls) {
				t.Fatalf("got %d requests", tr.callCount())
			}
			for _, s := range tr.streams {
				select {
				case <-s.done:
				default:
					t.Fatal("stream leaked")
				}
			}
			if c.clientIDs[nas.Service] != 0 {
				t.Fatal("stale CID cached")
			}
		})
	}
}

type startTestWatch func(*testing.T, *Client) func()

func testWatch[T any](start func(*Client, context.Context) (<-chan T, error)) startTestWatch {
	return func(t *testing.T, c *Client) func() {
		t.Helper()
		ctx, cancel := context.WithCancel(t.Context())
		out, err := start(c, ctx)
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		return func() {
			cancel()
			select {
			case _, ok := <-out:
				if ok {
					t.Fatal("unexpected event")
				}
			case <-time.After(time.Second):
				t.Fatal("watch did not stop")
			}
		}
	}
}

func checkSharedWatch(t *testing.T, c *Client, tr *watchTransport, start startTestWatch) {
	t.Helper()
	before := tr.callCount()
	first := start(t, c)
	second := start(t, c)
	if tr.callCount() != before+1 {
		t.Fatal("duplicate registration")
	}
	first()
	if tr.callCount() != before+1 {
		t.Fatal("premature deregistration")
	}
	second()
	if tr.callCount() != before+2 {
		t.Fatal("missing deregistration")
	}
}

func TestWatchCIDReuse(t *testing.T) {
	tr := &watchTransport{}
	tr.fakeTransport = fakeTransport{t: t, calls: []transportCall{
		{resp: successResponse(nas.MessageIndicationRegister)},
		{resp: errorResponse(nas.MessageGetSigInfo, QMIErrorInvalidClientID)},
		{resp: successResponse(ctl.MessageGetClientID, tlv.Bytes(1, []byte{nas.Service, 5}))},
		{resp: successResponse(nas.MessageIndicationRegister), check: func(req Request) { assertTLV(t, req.TLVs, 0x19, []byte{1}) }},
		{resp: successResponse(nas.MessageIndicationRegister), check: func(req Request) { assertTLV(t, req.TLVs, 0x19, []byte{0}) }},
		{resp: successResponse(ctl.MessageReleaseClientID)},
	}}
	c := &Client{transport: tr, clientIDs: map[ServiceType]uint8{nas.Service: 5}}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	old, err := c.NASWatchSignalInfo(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := CallOnce(ctx, c, &nas.GetSigInfoRequest{}); !errors.Is(err, QMIErrorInvalidClientID) {
		t.Fatal(err)
	}
	if tr.callCount() != 2 {
		t.Fatal("CallOnce replayed")
	}
	fresh, err := c.NASWatchSignalInfo(ctx)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case _, ok := <-old:
		if ok {
			t.Fatal("stale stream still active")
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if tr.callCount() != 4 {
		t.Fatal("old cleanup changed new registration")
	}
	tr.streams[1].input <- Indication{MessageID: nas.MessageSigInfo}
	select {
	case _, ok := <-fresh:
		if !ok {
			t.Fatal("new stream closed")
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	cancel()
	for range fresh {
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	if tr.callCount() != 6 {
		t.Fatal("missing cleanup")
	}
}
