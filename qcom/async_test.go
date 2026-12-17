package qcom_test

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/damonto/wwan-go/qcom"
	"github.com/damonto/wwan-go/qcom/idl/uim"
	"github.com/damonto/wwan-go/qcom/tlv"
)

type asyncTransport struct {
	t      *testing.T
	input  chan qcom.Indication
	done   <-chan struct{}
	ack    uint32
	result uint32
	cancel context.CancelFunc
}

func (*asyncTransport) QMIService() qcom.ServiceType { return uim.Service }
func (*asyncTransport) Close() error                 { return nil }
func (a *asyncTransport) Indications(ctx context.Context, service qcom.ServiceType, cid uint8, id qcom.MessageID) (<-chan qcom.Indication, error) {
	if service != uim.Service || cid != 0 || id != 0x34 {
		a.t.Fatalf("subscription %x/%x/%x", service, cid, id)
	}
	a.done = ctx.Done()
	a.input = make(chan qcom.Indication, 2)
	go func() { <-a.done; close(a.input) }()
	return a.input, nil
}

func (a *asyncTransport) Do(ctx context.Context, req qcom.Request) (qcom.Response, error) {
	if err := ctx.Err(); err != nil {
		return qcom.Response{}, err
	}
	token, ok := req.TLVs.Find(0x10)
	if a.input == nil || req.Service != 11 || req.ClientID != 0 || req.MessageID != 0x34 || !ok || !bytes.Equal(token.Value, []byte{4, 3, 2, 1}) {
		a.t.Fatalf("request or subscription = %+v, %v", req, a.input)
	}
	// Deliver unrelated and matching completions before returning the ACK.
	if a.cancel != nil {
		a.cancel()
	} else {
		for _, id := range []uint32{99, 0x01020304} {
			a.input <- qcom.Indication{Service: 11, MessageID: 0x34, TLVs: tlv.TLVs{
				tlv.Uint(1, id), tlv.Uint(2, a.result), tlv.Bytes(0x11, []byte{1, 0, 0xab}),
			}}
		}
	}
	return qcom.Response{Service: 11, MessageID: 0x34, TransactionID: req.TransactionID, TLVs: tlv.TLVs{
		tlv.Uint(2, uint32(0)), tlv.Uint(0x12, a.ack),
	}}, nil
}

func TestCallAsync(t *testing.T) {
	const token = uint32(0x01020304)
	for _, tc := range []struct {
		name    string
		ack     uint32
		result  uint32
		cancel  bool
		wantErr error
	}{
		{"early indication", token, 0, false, nil},
		{"completion failure", token, 48<<16 | 1, false, qcom.QMIErrorInvalidArgument},
		{"wrong echo", token + 1, 0, false, nil},
		{"cancel", token, 0, true, context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			tr := &asyncTransport{t: t, ack: tc.ack, result: tc.result}
			if tc.cancel {
				tr.cancel = cancel
			}
			c, err := qcom.NewClient(tr)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			if _, _, err := qcom.CallAsync(ctx, c, &uim.AuthenticateRequest{}); err == nil || tr.input != nil {
				t.Fatal("accepted missing token")
			}
			ack, ind, err := qcom.CallAsync(ctx, c, &uim.AuthenticateRequest{IndicationToken: new(token)})
			if ack == nil || *ack.IndicationToken != tc.ack {
				t.Fatalf("ack = %+v, %v", ack, err)
			}
			select {
			case <-tr.done:
			default:
				t.Fatal("subscription still active")
			}
			if tc.ack != token {
				if err == nil || ind != nil {
					t.Fatalf("mismatch: %+v, %v", ind, err)
				}
				return
			}
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if !tc.cancel && (ind == nil || ind.IndicationToken != token || ind.Content == nil || !bytes.Equal(*ind.Content, []byte{0xab})) {
				t.Fatalf("completion = %+v", ind)
			}
		})
	}
}
