package qcom_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"testing"

	"github.com/damonto/wwan-go/qcom"
	"github.com/damonto/wwan-go/qcom/idl/auth"
	"github.com/damonto/wwan-go/qcom/idl/ctl"
	"github.com/damonto/wwan-go/qcom/tlv"
)

type transport struct {
	t      *testing.T
	ids    []qcom.MessageID
	events chan qcom.Indication
	closed chan struct{}
}

func (tr *transport) Close() error { close(tr.closed); return nil }
func (tr *transport) Indications(ctx context.Context, s qcom.ServiceType, cid uint8, id qcom.MessageID) (<-chan qcom.Indication, error) {
	if s != 7 || cid != 9 || id != 0x22 {
		tr.t.Fatalf("unexpected subscription %x/%d/%x", s, cid, id)
	}
	tr.events = make(chan qcom.Indication, 2)
	go func() {
		defer close(tr.events)
		for _, b := range [][]byte{nil, {1}} {
			select {
			case tr.events <- qcom.Indication{Service: s, ClientID: cid, MessageID: id, TLVs: tlv.TLVs{tlv.Bytes(1, b)}}:
			case <-ctx.Done():
				return
			case <-tr.closed:
				return
			}
		}
		select {
		case <-ctx.Done():
		case <-tr.closed:
		}
	}()
	return tr.events, nil
}
func (tr *transport) Do(ctx context.Context, r qcom.Request) (qcom.Response, error) {
	if err := ctx.Err(); err != nil {
		return qcom.Response{}, err
	}
	tr.ids = append(tr.ids, r.MessageID)
	v := tlv.TLVs{tlv.Bytes(2, make([]byte, 4))}
	switch r.Service {
	case 0:
		if r.ClientID != 0 {
			tr.t.Fatal("CTL CID != 0")
		}
		switch r.MessageID {
		case 0x22, 0x23:
			v = append(v, tlv.Bytes(1, []byte{7, 9}))
		case 0x2f:
			v = append(v, tlv.Bytes(0x10, []byte{1, 7}))
		default:
			tr.t.Fatalf("unexpected CTL request %x", r.MessageID)
		}
	case 7:
		if r.ClientID != 9 || r.MessageID != 0x21 {
			tr.t.Fatalf("unexpected request %+v", r)
		}
		if len(tr.ids) == 3 {
			v = append(v, r.TLVs...)
		} else {
			v[0] = tlv.Bytes(2, []byte{1, 0, 48, 0})
		}
	default:
		tr.t.Fatalf("unexpected service %x", r.Service)
	}
	return qcom.Response{Service: r.Service, MessageID: r.MessageID, TransactionID: r.TransactionID, ClientID: r.ClientID, TLVs: v}, nil
}

func TestCallAndSubscribe(t *testing.T) {
	tr := &transport{t: t, closed: make(chan struct{})}
	c, err := qcom.NewClient(tr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx := t.Context()
	if _, err := qcom.CallOnce(ctx, c, &ctl.GetClientIDRequest{QMISvcType: 7}); err == nil {
		t.Fatal("untracked CID allocation")
	}
	list, err := qcom.CallOnce(ctx, c, &ctl.GetSvcAvailListRequest{})
	if err != nil || list.QMIService == nil || !bytes.Equal(*list.QMIService, []byte{7}) {
		t.Fatalf("availability list %+v %v", list, err)
	}
	sub, err := qcom.Subscribe[auth.EAPSessionResultIndication](ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	req := &auth.SendEAPPacketRequest{EAPRequestPkt: []byte{1, 2}}
	resp, err := qcom.CallOnce(ctx, c, req)
	if err != nil || !bytes.Equal(resp.EAPResponsePkt, req.EAPRequestPkt) {
		t.Fatalf("response %+v %v", resp, err)
	}
	resp, err = qcom.CallOnce(ctx, c, req)
	if !errors.Is(err, qcom.QMIErrorInvalidArgument) || resp == nil || resp.Resp.Error != 48 {
		t.Fatalf("failure %+v %v", resp, err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := sub.Next(canceled); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := sub.Next(ctx); err == nil {
		t.Fatal("accepted empty EAP result")
	}
	event, err := sub.Next(ctx)
	if err != nil || event.EAPResult != 1 {
		t.Fatalf("event %+v %v", event, err)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := sub.Next(ctx); !errors.Is(err, io.EOF) {
		t.Fatal(err)
	}
	if !slices.Equal(tr.ids, []qcom.MessageID{0x2f, 0x22, 0x21, 0x21, 0x23}) {
		t.Fatalf("calls %x", tr.ids)
	}
}
