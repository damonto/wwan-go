package qcom

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"

	"github.com/damonto/wwan-go/qcom/idl/auth"
	"github.com/damonto/wwan-go/qcom/idl/ctl"
	"github.com/damonto/wwan-go/qcom/tlv"
)

type authTransport struct {
	fakeTransport
	results chan Indication
	want    MessageID
	done    <-chan struct{}
}

func TestRunAKA(t *testing.T) {
	tr := &authTransport{fakeTransport: fakeTransport{t: t}, want: 0x26}
	tr.calls = []transportCall{{check: func(r Request) {
		if r.MessageID != 0x25 || r.Service != auth.Service || r.ClientID != 9 || tr.results == nil {
			t.Fatalf("request = %+v", r)
		}
		assertTLV(t, r.TLVs, 1, []byte{1})
		assertTLV(t, r.TLVs, 0x10, []byte{2, 1, 2, 1, 3})
		for _, h := range []byte{1, 2} {
			tr.results <- Indication{Service: auth.Service, MessageID: 0x26, ClientID: 9, TLVs: tlv.TLVs{
				tlv.Bytes(1, []byte{h, 0, 0, 0, 1}), tlv.Bytes(0x10, []byte{0, 2, 5, 6}),
			}}
		}
	}, resp: successResponse(0x25, tlv.Uint(1, uint32(2)))}}
	c := &Client{transport: tr, clientIDs: map[ServiceType]uint8{auth.Service: 9}}
	if _, err := c.RunAKA(t.Context(), auth.RunAKAAlgoRequest{AKAVer: 2}); err == nil {
		t.Fatal("reserved AKA version accepted")
	}
	result, err := c.RunAKA(t.Context(), auth.RunAKAAlgoRequest{
		AKAVer:    auth.AKAVerV2,
		AKAParams: &auth.AKAParams{Rand: []byte{1, 2}, Autn: []byte{3}},
	})
	if err != nil || result.AKAAlgoResult.AKAHandle != 2 || result.AKAAlgoResult.AKAStatus != auth.AKAStatusSyncFailure ||
		result.AKAResponseData == nil || !bytes.Equal(result.AKAResponseData.AKAData, []byte{5, 6}) {
		t.Fatalf("result %+v, %v", result, err)
	}
	select {
	case <-tr.done:
	default:
		t.Fatal("AKA subscription still active")
	}
}

func TestEAPSession(t *testing.T) {
	tr := &authTransport{fakeTransport: fakeTransport{t: t}, want: 0x22}
	packet := bytes.Repeat([]byte{0x42}, 4096)
	tr.calls = []transportCall{
		{resp: allocatedClientResponse(auth.Service, 9)},
		{check: func(r Request) {
			if tr.results == nil || r.Service != auth.Service || r.ClientID != 9 || r.MessageID != 0x20 {
				t.Fatalf("start %+v", r)
			}
			assertTLV(t, r.TLVs, 0x10, []byte{4, 0, 0, 0})
			tr.results <- Indication{Service: auth.Service, ClientID: 9, MessageID: 0x22, TLVs: tlv.TLVs{tlv.Uint(1, uint8(0))}}
		}, resp: successResponse(0x20)},
		{check: func(r Request) {
			if r.ClientID != 9 || r.MessageID != 0x2c {
				t.Fatalf("packet %+v", r)
			}
			assertTLV(t, r.TLVs, 1, packet)
		}, resp: successResponse(0x2c, tlv.Bytes(1, []byte{1, 2, 3}))},
		{check: func(r Request) {
			if r.MessageID != 0x2d {
				t.Fatalf("credentials %+v", r)
			}
			assertTLV(t, r.TLVs, 1, []byte{1, 0, 0, 0})
		}, resp: successResponse(0x2d, tlv.Bytes(0x10, []byte{1, 0, 42}))},
		{check: func(r Request) {
			if r.MessageID != 0x24 || r.ClientID != 9 {
				t.Fatalf("end %+v", r)
			}
		}, resp: errorResponse(0x24, QMIErrorInvalidArgument)},
		{check: func(r Request) {
			if r.Service != ctl.Service || r.MessageID != ctl.MessageReleaseClientID {
				t.Fatalf("release %+v", r)
			}
			assertTLV(t, r.TLVs, 1, []byte{7, 9})
		}, resp: successResponse(ctl.MessageReleaseClientID)},
	}
	c, err := NewClient(tr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithCancel(t.Context())
	s, err := c.StartEAPSession(ctx, auth.StartEAPSessionRequest{EAPMethodMask: new(uint32(auth.EAPMethodMaskAKAPrime))})
	cancel()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := c.StartEAPSession(t.Context(), auth.StartEAPSessionRequest{}); err == nil {
		t.Fatal("duplicate EAP session")
	}
	if _, err := s.SendLegacyPacket(t.Context(), packet); err == nil {
		t.Fatal("oversized legacy packet accepted")
	}
	got, err := s.SendPacket(t.Context(), packet)
	if err != nil || !bytes.Equal(got, []byte{1, 2, 3}) {
		t.Fatalf("packet = %x, %v", got, err)
	}
	if ok, err := s.WaitResult(t.Context()); err != nil || !ok {
		t.Fatalf("result %v %v", ok, err)
	}
	cred, err := s.Credentials(t.Context(), auth.MaskEAPCredMsk)
	if err != nil || cred.Msk == nil || !bytes.Equal(*cred.Msk, []byte{42}) {
		t.Fatalf("credentials %+v %v", cred, err)
	}
	result := make(chan error, 1)
	go func() { _, err := s.WaitResult(t.Context()); result <- err }()
	for range 2 {
		if err := s.Close(); !errors.Is(err, QMIErrorInvalidArgument) {
			t.Fatalf("close = %v", err)
		}
	}
	if err := <-result; !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("wait = %v", err)
	}
	if _, err := s.SendPacket(t.Context(), nil); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("send after close = %v", err)
	}
	if tr.callCount() != len(tr.calls) {
		t.Fatalf("got %d calls", tr.callCount())
	}
}

func (tr *authTransport) Indications(ctx context.Context, service ServiceType, cid uint8, id MessageID) (<-chan Indication, error) {
	if service != auth.Service || cid != 9 || id != tr.want {
		return nil, errors.New("wrong AUTH subscription")
	}
	tr.done = ctx.Done()
	tr.results = make(chan Indication, 2)
	go func(ch chan Indication) { <-ctx.Done(); close(ch) }(tr.results)
	return tr.results, nil
}
