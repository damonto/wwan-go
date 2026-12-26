package controlproxy

import (
	"encoding/binary"
	"io"
	"net"
	"testing"
	"time"

	"github.com/damonto/wwan-go/qcom"
	"github.com/damonto/wwan-go/qcom/idl/ctl"
	"github.com/damonto/wwan-go/qcom/idl/uim"
	"github.com/damonto/wwan-go/qcom/idl/uimremote"
	"github.com/damonto/wwan-go/qcom/qmi"
	"github.com/damonto/wwan-go/qcom/tlv"
)

func qmiTestRequest(t *testing.T, service, cid byte, transaction, msg uint16, values ...tlv.TLV) qmiFrame {
	t.Helper()
	request := qmi.Request{Request: qcom.Request{
		Service: qcom.ServiceType(service), ClientID: cid, TransactionID: transaction, MessageID: qcom.MessageID(msg), TLVs: values,
	}}
	frame, err := request.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	return frame
}

func qmiTestRead(t *testing.T, r net.Conn) qmiFrame {
	t.Helper()
	if err := r.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	frame, err := readQMIFrame(r)
	if err != nil {
		t.Fatal(err)
	}
	return frame
}

func qmiTestWrite(t *testing.T, w net.Conn, f qmiFrame) {
	t.Helper()
	if err := w.SetWriteDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(f); err != nil {
		t.Fatal(err)
	}
}

func qmiTestCIDResponse(req qmiFrame, service, cid byte) qmiFrame {
	resp := req.result(qcom.QMIErrorNone)
	resp = append(resp, 1, 2, 0, service, cid)
	binary.LittleEndian.PutUint16(resp[1:], uint16(len(resp)-1))
	binary.LittleEndian.PutUint16(resp[10:], uint16(len(resp)-12))
	return resp
}

func TestQMIConcurrentClients(t *testing.T) {
	raw, modem := net.Pipe()
	d := newQMI(raw)
	t.Cleanup(func() { _ = modem.Close(); _ = d.Close() })
	connect := func() net.Conn {
		client, server := net.Pipe()
		done := make(chan struct{})
		go func() {
			defer close(done)
			defer server.Close()
			_ = serveQMI(server, func(path string) (backend, error) {
				if path != "/dev/mock" {
					return nil, io.EOF
				}
				return d, nil
			})
		}()
		t.Cleanup(func() { _ = client.Close(); <-done })
		req := qmiTestRequest(t, 0, 0, 1, ctl.MessageInternalProxyOpen, tlv.Bytes(1, []byte("/dev/mock")))
		qmiTestWrite(t, client, req)
		open := qmiTestRead(t, client)
		if !open.isResponse() || open.message() != ctl.MessageInternalProxyOpen {
			t.Fatal("invalid proxy open response")
		}
		return client
	}

	a, b := connect(), connect()
	// Two libqmi clients can issue the same CTL transaction concurrently.
	alloc := qmiTestRequest(t, 0, 0, 7, ctl.MessageGetClientID, tlv.Uint(1, byte(2)))
	qmiTestWrite(t, a, alloc)
	first := qmiTestRead(t, modem)
	qmiTestWrite(t, b, alloc)
	second := qmiTestRead(t, modem)
	if first.transaction() == second.transaction() {
		t.Fatal("device CTL transaction ID reused")
	}
	allocate := func(req qmiFrame, cid byte, client net.Conn) {
		resp := qmiTestCIDResponse(req, 2, cid)
		qmiTestWrite(t, modem, resp)
		got := qmiTestRead(t, client)
		if got.transaction() != 7 || got[len(got)-1] != cid {
			t.Fatal("misrouted CTL response")
		}
	}
	allocate(second, 2, b)
	allocate(first, 1, a)
	syncInd := qmiTestRequest(t, 0, 0, 1, ctl.MessageSync)
	syncInd[3], syncInd[6] = 0x80, 2
	qmiTestWrite(t, modem, syncInd)
	for _, peer := range []net.Conn{a, b} {
		if f := qmiTestRead(t, peer); !f.isIndication() || f.message() != ctl.MessageSync {
			t.Fatal("missing CTL SYNC")
		}
	}
	// A service broadcast is delivered once to each subscribed client.
	ind := qmiTestRequest(t, 2, 1, 1, 0xffab)
	ind[3], ind[5], ind[6] = 0x80, 0xff, 4
	qmiTestWrite(t, modem, ind)
	for _, peer := range []net.Conn{a, b} {
		if f := qmiTestRead(t, peer); !f.isIndication() || f.message() != 0xffab {
			t.Fatal("missing broadcast")
		}
	}
	ind[5] = 2
	qmiTestWrite(t, modem, ind)
	if got := qmiTestRead(t, b); got[5] != 2 {
		t.Fatal("missing directed indication")
	}
	request := qmiTestRequest(t, 2, 1, 9, 0x4444)
	qmiTestWrite(t, b, request)
	if got := qmiTestRead(t, b); !got.isResponse() || got[len(got)-2] != byte(qcom.QMIErrorInvalidClientID) {
		t.Fatal("accepted a different client's CID")
	}
	_ = b.Close()
	qmiTestWrite(t, a, request)
	wire := qmiTestRead(t, modem)
	qmiTestWrite(t, modem, wire.result(qcom.QMIErrorNone))
	if got := qmiTestRead(t, a); got.message() != request.message() || got.transaction() != 9 {
		t.Fatal("remaining client's response lost")
	}
}

func TestQMIDisownedCID(t *testing.T) {
	routes := newQMIRoutes()
	former, current := new(qmiPeer), new(qmiPeer)
	pending := qmiTestRequest(t, 2, 1, 3, 0x41)
	if code := routes.request(former, pending); code != qcom.QMIErrorNone {
		t.Fatal(code)
	}
	routes.forget(former)
	// A reopened CID can be used immediately. Keep the outstanding ID
	// reserved until its stale response arrives.
	if code := routes.request(current, pending); code != qcom.QMIErrorInvalidTransactionID {
		t.Fatalf("reused pending ID: %v", code)
	}
	resumed := qmiTestRequest(t, 2, 1, 4, 0x41)
	if code := routes.request(current, resumed); code != qcom.QMIErrorNone {
		t.Fatal(code)
	}
	if peer := routes.response(pending.result(qcom.QMIErrorNone)); peer != nil {
		t.Fatal("late response delivered to a new connection")
	}
	if peer := routes.response(resumed.result(qcom.QMIErrorNone)); peer != current {
		t.Fatal("resumed CID lost response")
	}
}

func TestQMIReopenedUIMTransaction(t *testing.T) {
	for _, service := range []byte{uim.Service, uimremote.Service} {
		routes := newQMIRoutes()
		former, current := new(qmiPeer), new(qmiPeer)
		request := func(peer *qmiPeer, id uint16, want qcom.QMIError) qmiFrame {
			t.Helper()
			frame := qmiTestRequest(t, service, 1, id, 0x22)
			if got := routes.request(peer, frame); got != want {
				t.Fatalf("service %d transaction %d: got %v, want %v", service, id, got, want)
			}
			return frame
		}
		stale := request(former, 1, qcom.QMIErrorNone)
		routes.forget(former)
		reopened := request(current, 1, qcom.QMIErrorNone)
		if reopened.transaction() == 1 {
			t.Fatal("new request reused an outstanding wire transaction ID")
		}
		concurrentID := reopened.transaction()
		concurrent := request(current, concurrentID, qcom.QMIErrorNone)
		if peer := routes.response(stale.result(qcom.QMIErrorNone)); peer != nil {
			t.Fatal("delivered stale response to new client")
		}
		request(current, 1, qcom.QMIErrorInvalidTransactionID)
		for _, item := range []struct {
			frame qmiFrame
			id    uint16
		}{{concurrent, concurrentID}, {reopened, 1}} {
			resp := item.frame.result(qcom.QMIErrorNone)
			if peer := routes.response(resp); peer != current || resp.transaction() != item.id {
				t.Fatalf("misrouted response for transaction %d", item.id)
			}
		}
		if frame := request(current, 1, qcom.QMIErrorNone); frame.transaction() != 1 {
			t.Fatal("failed to reclaim completed transaction")
		}
	}
}

func TestQMILateReleaseAfterCIDReassignment(t *testing.T) {
	routes := newQMIRoutes()
	first, next := new(qmiPeer), new(qmiPeer)
	addr := qmiAddress{service: 2, cid: 4}
	routes.owners[addr] = first
	release := qmiTestRequest(t, 0, 0, 1, ctl.MessageReleaseClientID, tlv.Bytes(1, []byte{addr.service, addr.cid}))
	allocate := qmiTestRequest(t, 0, 0, 1, ctl.MessageGetClientID, tlv.Uint(1, addr.service))
	if code := routes.request(first, release); code != qcom.QMIErrorNone {
		t.Fatal(code)
	}
	if code := routes.request(next, allocate); code != qcom.QMIErrorNone {
		t.Fatal(code)
	}
	if routes.response(qmiTestCIDResponse(allocate, addr.service, addr.cid)) != next {
		t.Fatal("allocation response lost")
	}
	if routes.response(qmiTestCIDResponse(release, addr.service, addr.cid)) != first {
		t.Fatal("release response lost")
	}
	if routes.owners[addr] != next {
		t.Fatal("late release removed the new owner's indication route")
	}
}
