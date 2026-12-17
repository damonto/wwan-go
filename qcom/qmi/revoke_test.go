package qmi

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/damonto/wwan-go/qcom"
	"github.com/damonto/wwan-go/qcom/idl/ctl"
	"github.com/damonto/wwan-go/qcom/idl/uim"
	"github.com/damonto/wwan-go/qcom/tlv"
)

func controlClientFrame(frame []byte, service, client byte) []byte {
	frame[1] += 5
	frame[10] += 5
	return append(frame, 1, 2, 0, service, client)
}

func TestClientRevocationOnSharedCore(t *testing.T) {
	for _, tt := range []struct {
		name string
		id   qcom.MessageID
	}{
		{"revoked", 0x24}, {"invalid", 0x25},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			conn := newAsyncDeadlineConn()
			core := newTransportCore(conn)
			a := &Transport{transportCore: core, shared: true, lease: new(transportLease)}
			b := &Transport{transportCore: core, shared: true, lease: new(transportLease)}
			defer a.closeCore()
			defer a.Close()
			defer b.Close()
			sub, err := a.Indications(ctx, uim.Service, 7, 0x20)
			if err != nil {
				t.Fatal(err)
			}
			ctl, err := a.Indications(ctx, ctl.Service, 0, tt.id)
			if err != nil {
				t.Fatal(err)
			}
			req := qcom.Request{Service: uim.Service, ClientID: 7, MessageID: 0x20}
			first, err := a.Dispatch(ctx, req)
			if err != nil {
				t.Fatal(err)
			}
			req.ClientID = 8
			other, err := b.Dispatch(ctx, req)
			if err != nil {
				t.Fatal(err)
			}
			peer := serviceResultFrame(2, 0x20)
			peer[5] = 8
			conn.frames <- joinFrames(controlClientFrame(controlIndicationFrame(0, tt.id), 11, 7), peer)
			if _, err := first(); !errors.Is(err, qcom.ErrClientIDRevoked) {
				t.Fatalf("first request: %v", err)
			}
			if _, err := other(); err != nil {
				t.Fatalf("peer: %v", err)
			}
			select {
			case _, ok := <-sub:
				if ok {
					t.Fatal("revoked subscription open")
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			select {
			case ind, ok := <-ctl:
				if !ok || ind.MessageID != tt.id {
					t.Fatalf("control indication %+v", ind)
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			if _, err := a.Indications(ctx, uim.Service, 7, 0x20); !errors.Is(err, qcom.ErrClientIDRevoked) {
				t.Fatalf("resubscription: %v", err)
			}
			allocation, err := b.Dispatch(ctx, qcom.Request{MessageID: 0x22, TLVs: tlv.TLVs{tlv.Uint(1, uint8(11))}})
			if err != nil {
				t.Fatal(err)
			}
			conn.frames <- controlClientFrame(controlResultFrame(1, 0x22), 11, 7)
			if _, err := allocation(); err != nil {
				t.Fatal(err)
			}
			if !a.ClientIDRevoked(11, 7) || b.ClientIDRevoked(11, 7) {
				t.Fatal("reallocation restored stale lease")
			}
			_, err = a.Do(ctx, qcom.Request{MessageID: 0x23, TLVs: tlv.TLVs{tlv.Bytes(1, []byte{11, 7})}})
			if !errors.Is(err, qcom.ErrClientIDRevoked) {
				t.Fatalf("stale release: %v", err)
			}
			if got := len(conn.deadlinesAtWrite()); got != 3 {
				t.Fatalf("got %d writes, want 3", got)
			}
		})
	}
}

func TestClientRevocationDoesNotReplay(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	conn := newAsyncDeadlineConn()
	c, err := qcom.NewClient(New(conn))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	done := make(chan error, 1)
	call := func() { _, err := c.Exchange(ctx, uim.Service, 0x20, nil); done <- err }
	go call()
	conn.waitWrites(t, 1)
	conn.frames <- controlClientFrame(controlResultFrame(1, 0x22), 11, 7)
	conn.waitWrites(t, 2)
	conn.frames <- controlClientFrame(controlIndicationFrame(0, 0x24), 11, 7)
	if err := <-done; !errors.Is(err, qcom.ErrClientIDRevoked) {
		t.Fatal(err)
	}
	go call()
	conn.waitWrites(t, 3)
	conn.frames <- controlClientFrame(controlResultFrame(2, 0x22), 11, 7)
	conn.waitWrites(t, 4)
	conn.frames <- serviceResultFrame(2, 0x20)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	go func() { done <- c.Close() }()
	conn.waitWrites(t, 5)
	conn.frames <- controlClientFrame(controlResultFrame(3, 0x23), 11, 7)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestQMUXBroadcastIndication(t *testing.T) {
	tr := New(newAsyncDeadlineConn())
	defer tr.Close()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	var receivers []<-chan qcom.Indication
	for _, cid := range []uint8{7, 8} {
		ch, err := tr.Indications(ctx, 11, cid, 0x32)
		if err != nil {
			t.Fatal(err)
		}
		receivers = append(receivers, ch)
	}
	tr.deliverIndication(qcom.Indication{Service: 11, ClientID: 9, MessageID: 0x32})
	tr.deliverIndication(qcom.Indication{Service: 11, ClientID: 0xff, MessageID: 0x32, TLVs: tlv.TLVs{tlv.Uint(0x10, uint8(5))}})
	for _, ch := range receivers {
		select {
		case ind := <-ch:
			if ind.ClientID != 0xff || len(ind.TLVs) != 1 || ind.TLVs[0].Value[0] != 5 {
				t.Fatalf("unexpected indication %+v", ind)
			}
			ind.TLVs[0].Value[0] = 0
			ind.TLVs[0] = tlv.TLV{}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
}
