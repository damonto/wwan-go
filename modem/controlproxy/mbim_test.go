//go:build linux

package controlproxy

import (
	"bytes"
	"net"
	"testing"
	"testing/synctest"
	"time"

	"github.com/damonto/wwan-go/mbim"
)

func mbimTestWrite(t *testing.T, conn net.Conn, frame mbimFrame) {
	t.Helper()
	if err := writeMBIMFrames(conn, frame, 256); err != nil {
		t.Fatal(err)
	}
}
func mbimTestRead(t *testing.T, conn net.Conn) mbimFrame {
	t.Helper()
	f, err := readMBIMMessage(conn, make(mbimFragments))
	if err != nil {
		t.Fatal(err)
	}
	return f
}
func mbimTestRequest(t *testing.T, req *mbim.Request) mbimFrame {
	t.Helper()
	f, err := req.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestMBIMConcurrentClients(t *testing.T) {
	raw, hardware := net.Pipe()
	_ = hardware.SetDeadline(time.Now().Add(5 * time.Second))
	d := newMBIM(raw)
	d.start(5 * time.Second)
	t.Cleanup(func() { _ = hardware.Close(); _ = d.Close() })
	open := mbimTestRead(t, hardware)
	if open.kind() != mbim.MessageTypeOpen {
		t.Fatalf("physical open = %x", open)
	}
	mbimTestWrite(t, hardware, mbimDone(mbim.MessageTypeOpenDone, open.tid(), 0))
	peer := func() net.Conn {
		client, server := net.Pipe()
		_ = client.SetDeadline(time.Now().Add(5 * time.Second))
		done := make(chan struct{})
		go func() {
			defer close(done)
			_ = serveMBIM(server, func(path string) (backend, error) {
				if path != "/dev/fake" {
					t.Errorf("open %q", path)
				}
				return d, nil
			})
			_ = server.Close()
		}()
		t.Cleanup(func() { _ = client.Close(); <-done })
		cfg := mbim.ProxyConfigRequest{TransactionID: 1, DevicePath: "/dev/fake", Timeout: 5}
		mbimTestWrite(t, client, mbimTestRequest(t, cfg.Request()))
		r := mbimTestRead(t, client)
		if r.kind() != mbim.MessageTypeCommandDone || little.Uint32(r[40:]) != 0 {
			t.Fatalf("config reply %x", r)
		}
		open := mbim.OpenDeviceRequest{TransactionID: 2, MaxControlTransfer: 64}
		mbimTestWrite(t, client, mbimTestRequest(t, open.Request()))
		r = mbimTestRead(t, client)
		if r.kind() != mbim.MessageTypeOpenDone {
			t.Fatalf("logical open %x", r)
		}
		return client
	}
	a, b := peer(), peer()
	vendor := [16]byte{0xfa, 0xce}
	cmd := func(conn net.Conn, cid uint32) {
		req := mbim.Request{MessageType: mbim.MessageTypeCommand, TransactionID: 3, Command: &mbim.Command{FragmentTotal: 1, ServiceID: vendor, CommandID: cid, Data: bytes.Repeat([]byte{42}, 4600)}}
		mbimTestWrite(t, conn, mbimTestRequest(t, &req))
	}
	for _, v := range []struct {
		p   net.Conn
		cid uint32
	}{{a, 7}, {b, 8}} {
		cmd(v.p, v.cid)
	}
	first, second := mbimTestRead(t, hardware), mbimTestRead(t, hardware)
	if first.tid() == second.tid() {
		t.Fatal("colliding physical transaction IDs")
	}
	// A delayed or unrelated response with the same transaction number must
	// not consume either pending command.
	wrongCID := first.reply(mbim.StatusNone, nil)
	little.PutUint32(wrongCID[36:], 42)
	mbimTestWrite(t, hardware, wrongCID)
	mbimTestWrite(t, hardware, mbimDone(mbim.MessageTypeCloseDone, second.tid(), 0))
	for _, f := range []mbimFrame{second, first} {
		mbimTestWrite(t, hardware, f.reply(mbim.StatusNone, bytes.Repeat([]byte{byte(f.cid())}, 120)))
	}
	for _, v := range []struct {
		p   net.Conn
		cid uint32
	}{{a, 7}, {b, 8}} {
		r := mbimTestRead(t, v.p)
		if r.tid() != 3 || r.cid() != v.cid || !bytes.Equal(r[48:], bytes.Repeat([]byte{byte(v.cid)}, 120)) {
			t.Fatalf("wrong reply %x", r)
		}
	}
	// Client A replaces its default subscriptions with a vendor-specific
	// indication. Client B continues receiving the standard radio indication.
	list := mbim.DeviceServiceSubscribeList{Entries: []mbim.DeviceServiceSubscribeEntry{{ServiceID: vendor, CIDs: []uint32{17}}}}
	sub := mbim.DeviceServiceSubscribeListRequest{TransactionID: 11, List: list}
	mbimTestWrite(t, a, mbimTestRequest(t, sub.Request()))
	merged := mbimTestRead(t, hardware)
	var mergedList mbim.DeviceServiceSubscribeList
	if err := mergedList.UnmarshalBinary(merged[48:]); err != nil {
		t.Fatal(err)
	}
	indication := func(id [16]byte, cid uint32) mbimFrame {
		frame := mbimHeader(mbim.MessageTypeIndicateStatus, 0, 44)
		little.PutUint32(frame[12:], 1)
		copy(frame[20:], id[:])
		little.PutUint32(frame[36:], cid)
		return frame
	}
	vendorEvent := indication(vendor, 17)
	radioEvent := indication(mbim.ServiceBasicConnect, mbim.CIDRadioState)
	if !mbimSubscribed(mergedList, vendorEvent) || !mbimSubscribed(mergedList, radioEvent) {
		t.Fatalf("missing subscription in device union %+v", mergedList)
	}
	mbimTestWrite(t, hardware, merged.reply(mbim.StatusNone, merged[48:]))
	mbimTestWrite(t, hardware, vendorEvent)
	if reply := mbimTestRead(t, a); reply.tid() != 11 {
		t.Fatalf("subscription reply %x", reply)
	}
	mbimTestWrite(t, hardware, radioEvent)
	if f := mbimTestRead(t, a); f.service() != vendor {
		t.Fatalf("unexpected vendor indication %x", f)
	}
	if f := mbimTestRead(t, b); f.service() != mbim.ServiceBasicConnect {
		t.Fatalf("unexpected standard indication %x", f)
	}

	closeRequest := mbim.CloseRequest{TransactionID: 4}
	mbimTestWrite(t, a, mbimTestRequest(t, closeRequest.Request()))
	if f := mbimTestRead(t, a); f.kind() != mbim.MessageTypeCloseDone {
		t.Fatalf("close reply %x", f)
	}
	_ = a.Close()
	// Removing A's subscription must retain B's standard subscriptions.
	update := mbimTestRead(t, hardware)
	if err := mergedList.UnmarshalBinary(update[48:]); err != nil {
		t.Fatal(err)
	}
	if mbimSubscribed(mergedList, vendorEvent) || !mbimSubscribed(mergedList, radioEvent) {
		t.Fatalf("wrong union after disconnect %+v", mergedList)
	}
	mbimTestWrite(t, hardware, update.reply(mbim.StatusNone, update[48:]))
	cmd(b, 9)
	r := mbimTestRead(t, hardware)
	mbimTestWrite(t, hardware, r.reply(mbim.StatusNone, nil))
	if f := mbimTestRead(t, b); f.cid() != 9 {
		t.Fatalf("surviving client got %x", f)
	}
}

func TestMBIMSubscriptionWildcard(t *testing.T) {
	id := [16]byte{0xfe}
	specific := mbim.DeviceServiceSubscribeList{Entries: []mbim.DeviceServiceSubscribeEntry{{ServiceID: id, CIDs: []uint32{4}}}}
	wildcard := mbim.DeviceServiceSubscribeList{Entries: []mbim.DeviceServiceSubscribeEntry{{ServiceID: id}}}
	merged := mbimMergeSubscriptions([]mbim.DeviceServiceSubscribeList{specific, wildcard})
	f := mbimHeader(mbim.MessageTypeIndicateStatus, 0, 44)
	copy(f[20:36], id[:])
	little.PutUint32(f[36:], 5)
	if !mbimSubscribed(merged, f) || mbimSubscribed(specific, f) {
		t.Fatal("incorrect indication filtering")
	}
}

func TestMBIMProxyOpenTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		raw, hardware := net.Pipe()
		defer hardware.Close()
		device := newMBIM(raw)
		defer device.Close()
		connect := func(timeout uint32) (net.Conn, <-chan error) {
			client, server := net.Pipe()
			finished := make(chan error, 1)
			go func() {
				defer server.Close()
				finished <- serveMBIM(server, func(string) (backend, error) { return device, nil })
			}()
			cfg := mbim.ProxyConfigRequest{TransactionID: 7, DevicePath: "/dev/mock", Timeout: timeout}
			mbimTestWrite(t, client, mbimTestRequest(t, cfg.Request()))
			return client, finished
		}
		start := time.Now()
		client, finished := connect(45)
		defer client.Close()
		if f := mbimTestRead(t, hardware); f.kind() != mbim.MessageTypeOpen {
			t.Fatalf("physical open = %x", f)
		}
		impatient, left := connect(2)
		defer impatient.Close()
		shortReply := mbimTestRead(t, impatient)
		if elapsed := time.Since(start); elapsed != 2*time.Second || little.Uint32(shortReply[40:]) != uint32(mbim.StatusFailure) {
			t.Fatalf("second client got %x after %v", shortReply, elapsed)
		}
		if err := <-left; err == nil {
			t.Fatal("second client unexpectedly configured")
		}
		// Leave the modem silent. Only the deadline requested by this client
		// should end the physical open.
		reply := mbimTestRead(t, client)
		if reply.kind() != mbim.MessageTypeCommandDone || reply.tid() != 7 ||
			mbim.Status(little.Uint32(reply[40:])) != mbim.StatusFailure {
			t.Fatalf("configuration reply = %x", reply)
		}
		if elapsed := time.Since(start); elapsed != 45*time.Second {
			t.Fatalf("physical open lasted %v, want 45s", elapsed)
		}
		if err := <-finished; err == nil {
			t.Fatal("configuration succeeded with an unresponsive modem")
		}
	})
}
