//go:build linux

package controlproxy

import (
	"bufio"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/damonto/wwan-go/mbim"
)

type mbimTxn struct {
	peer        *mbimPeer
	original    uint32
	expires     time.Time
	requestKind mbim.MessageType
	service     [16]byte
	cid         uint32
	// deliver runs on the device reader with mu held. It must not block.
	deliver func(mbimFrame)
}

func (t mbimTxn) matches(f mbimFrame) bool {
	switch f.kind() {
	case mbim.MessageTypeFunctionError:
		return len(f) == 16
	case mbim.MessageTypeCloseDone:
		return t.requestKind == mbim.MessageTypeClose && len(f) == 16
	case mbim.MessageTypeCommandDone:
		return t.requestKind == mbim.MessageTypeCommand && t.service == f.service() && t.cid == f.cid()
	default:
		return false
	}
}

type mbimDevice struct {
	conn            io.ReadWriteCloser
	limit           int
	ready           chan struct{}
	mu              sync.Mutex
	next            uint32
	clients         map[*mbimPeer]mbim.DeviceServiceSubscribeList
	pending         map[uint32]mbimTxn
	version         mbimFrame
	done            chan struct{}
	ended           chan struct{}
	startOnce       sync.Once
	stopOnce        sync.Once
	closeOnce       sync.Once
	closeErr        error
	writeMu         sync.Mutex
	subscriptionsMu sync.Mutex
	subscriptions   []byte
}

func newMBIM(conn io.ReadWriteCloser) *mbimDevice {
	limit := 4096
	if c, ok := conn.(interface{ MaxControlTransfer() int }); ok {
		limit = min(c.MaxControlTransfer(), limit)
	}
	d := &mbimDevice{
		conn:    conn,
		limit:   limit,
		next:    1,
		clients: make(map[*mbimPeer]mbim.DeviceServiceSubscribeList),
		pending: make(map[uint32]mbimTxn),
		ready:   make(chan struct{}),
		done:    make(chan struct{}),
		ended:   make(chan struct{}),
	}
	baseline := mbimMergeSubscriptions(nil)
	d.subscriptions, _ = baseline.MarshalBinary() // This fixed list always encodes.
	return d
}

// The first configuring client supplies the timeout for the shared physical OPEN.
func (d *mbimDevice) start(timeout time.Duration) {
	d.startOnce.Do(func() { go d.receive(timeout) })
}

func (d *mbimDevice) Done() <-chan struct{} { return d.done }

// open performs a single physical OPEN for all logical clients.
func (d *mbimDevice) open(r io.Reader, timeout time.Duration) error {
	req := mbim.OpenDeviceRequest{TransactionID: 1, MaxControlTransfer: uint32(d.limit)}
	f, err := req.Request().MarshalBinary()
	if err != nil {
		return err
	}
	timer := time.AfterFunc(timeout, d.shutdown)
	defer timer.Stop()
	if err = writeMBIMFrame(d.conn, f); err != nil {
		return err
	}
	for {
		response, err := readMBIMFrame(r)
		if err != nil {
			return err
		}
		if response.tid() != 1 {
			continue
		}
		if response.kind() != mbim.MessageTypeOpenDone || len(response) != 16 || little.Uint32(response[12:]) != 0 {
			return errors.New("opening MBIM control channel rejected")
		}
		close(d.ready)
		return nil
	}
}

func (d *mbimDevice) shutdown() {
	d.stopOnce.Do(func() {
		close(d.done)
		_ = d.conn.Close()
		d.mu.Lock()
		defer d.mu.Unlock()
		for p := range d.clients {
			_ = p.conn.Close()
		}
	})
}

func (d *mbimDevice) Close() error {
	d.closeOnce.Do(func() {
		// Removal may race the first configuration handshake. If no receiver
		// has started, retire it here and prevent a later start.
		d.startOnce.Do(func() { close(d.ended) })
		select {
		case <-d.ready:
			d.closeErr = d.closeChannel()
		default:
		}
		d.shutdown()
		<-d.ended
	})
	return d.closeErr
}

// A peer's logical CLOSE never reaches the modem. The owner sends a physical
// CLOSE when retiring an open device, with a deadline covering write and reply.
func (d *mbimDevice) closeChannel() error {
	select {
	case <-d.done:
		return nil
	default:
	}
	timer := time.AfterFunc(2*time.Second, d.shutdown)
	defer timer.Stop()
	req := mbim.CloseRequest{}
	frame, err := req.Request().MarshalBinary()
	if err != nil {
		return err
	}
	replies := make(chan mbimFrame, 1)
	if _, err := d.send(frame, nil, func(f mbimFrame) { replies <- f }); err != nil {
		return err
	}
	select {
	case f := <-replies:
		var result mbim.CommandResponse
		return result.UnmarshalBinary(f)
	case <-d.done:
		return io.ErrClosedPipe
	}
}

func (d *mbimDevice) receive(timeout time.Duration) {
	defer close(d.ended)
	defer d.shutdown()
	r := bufio.NewReaderSize(d.conn, max(d.limit, 4096))
	if err := d.open(r, timeout); err != nil {
		return
	}
	fragments := make(mbimFragments)
	for {
		f, err := readMBIMMessage(r, fragments)
		if err != nil {
			return
		}
		if f.kind() == mbim.MessageTypeFunctionError && len(f) == 16 && little.Uint32(f[12:]) == uint32(mbim.ProtocolErrorNotOpened) {
			// A device reset invalidates every logical client and its subscriptions.
			// The next configuration handshake opens a fresh physical channel.
			return
		}
		d.dispatch(f)
	}
}

func (d *mbimDevice) dispatch(f mbimFrame) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if f.kind() == mbim.MessageTypeIndicateStatus {
		for p, list := range d.clients {
			if mbimSubscribed(list, f) {
				p.send(f)
			}
		}
		return
	}
	req, ok := d.pending[f.tid()]
	if !ok || !req.matches(f) {
		return
	}
	delete(d.pending, f.tid())
	if f.kind() == mbim.MessageTypeCommandDone {
		d.notifyVersionLocked(f)
	}
	little.PutUint32(f[8:], req.original)
	req.deliver(f)
}

func (d *mbimDevice) notifyVersionLocked(f mbimFrame) {
	if f.service() != mbim.ServiceMSBasicConnectExtensions || f.cid() != mbim.CIDVersion ||
		little.Uint32(f[40:]) != 0 || len(f.commandData()) != 4 {
		return
	}
	indication := mbimHeader(mbim.MessageTypeIndicateStatus, 0, 48)
	little.PutUint32(indication[12:], 1)
	copy(indication[20:], mbim.ServiceMbimProxyControl[:])
	little.PutUint32(indication[36:], mbim.CIDProxyControlVersion)
	little.PutUint32(indication[40:], 4)
	copy(indication[44:], f.commandData())
	d.version = indication
	for p := range d.clients {
		p.send(indication)
	}
}

func (d *mbimDevice) send(f mbimFrame, peer *mbimPeer, deliver func(mbimFrame)) (uint32, error) {
	d.writeMu.Lock()
	defer d.writeMu.Unlock()
	d.mu.Lock()
	select {
	case <-d.done:
		d.mu.Unlock()
		return 0, io.ErrClosedPipe
	default:
	}
	now := time.Now()
	for tid, p := range d.pending {
		if !now.Before(p.expires) {
			delete(d.pending, tid)
		}
	}
	if len(d.pending) >= 2048 {
		d.mu.Unlock()
		return 0, errors.New("too many pending MBIM transactions")
	}
	for {
		d.next++
		if _, ok := d.pending[d.next]; !ok && d.next != 0 {
			break
		}
	}
	tid := d.next
	txn := mbimTxn{
		peer:        peer,
		original:    f.tid(),
		expires:     now.Add(5 * time.Minute),
		requestKind: f.kind(),
		deliver:     deliver,
	}
	if txn.requestKind == mbim.MessageTypeCommand {
		txn.service = f.service()
		txn.cid = f.cid()
	}
	d.pending[tid] = txn
	d.mu.Unlock()
	little.PutUint32(f[8:], tid)
	if c, ok := d.conn.(interface{ SetWriteDeadline(time.Time) error }); ok {
		_ = c.SetWriteDeadline(now.Add(5 * time.Second))
	}
	err := writeMBIMFrames(d.conn, f, d.limit)
	if err != nil {
		d.shutdown()
	}
	return tid, err
}

func (d *mbimDevice) detach(p *mbimPeer) {
	d.mu.Lock()
	delete(d.clients, p)
	for tid, req := range d.pending {
		if req.peer == p {
			delete(d.pending, tid)
		}
	}
	d.mu.Unlock()
	// Recalculate the remaining clients' union after disconnect. The shared
	// writer elides a device request when the effective list did not change.
	_ = d.updateSubscriptions(nil, nil, mbim.DeviceServiceSubscribeList{})
}
