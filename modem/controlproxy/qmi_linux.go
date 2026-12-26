package controlproxy

import (
	"bufio"
	"errors"
	"io"
	"net"
	"sync"
	"time"

	"github.com/damonto/wwan-go/qcom"
	"github.com/damonto/wwan-go/qcom/idl/ctl"
)

type qmiPeer struct {
	conn net.Conn
	out  chan qmiFrame
	stop chan struct{}
	done chan struct{}
	// Client-side transaction IDs currently using a different ID on the wire.
	remapped map[qmiTransaction]bool
}

type qmiDevice struct {
	dev      io.ReadWriteCloser
	writeMu  sync.Mutex
	mu       sync.Mutex
	routes   qmiRoutes
	peers    map[*qmiPeer]struct{}
	stopOnce sync.Once
	closeErr error
	stopped  chan struct{}
	done     chan struct{}
}

func newQMI(dev io.ReadWriteCloser) *qmiDevice {
	d := &qmiDevice{
		dev:     dev,
		routes:  newQMIRoutes(),
		peers:   make(map[*qmiPeer]struct{}),
		stopped: make(chan struct{}),
		done:    make(chan struct{}),
	}
	go d.read()
	return d
}

func (d *qmiDevice) Done() <-chan struct{} { return d.done }

func (d *qmiDevice) stop() {
	d.stopOnce.Do(func() {
		d.mu.Lock()
		close(d.stopped)
		for peer := range d.peers {
			_ = peer.conn.Close()
		}
		d.mu.Unlock()
		d.closeErr = d.dev.Close()
	})
}

func (d *qmiDevice) Close() error {
	d.stop()
	<-d.done
	return d.closeErr
}

func (d *qmiDevice) read() {
	defer close(d.done)
	defer d.stop()
	r := bufio.NewReaderSize(d.dev, 1<<16)
	for {
		f, err := readQMIFrame(r)
		if err != nil {
			return
		}
		d.mu.Lock()
		switch {
		case f.isResponse():
			if peer := d.routes.response(f); peer != nil {
				peer.enqueue(f)
			}
		case f.isIndication() && f.control() && f.message() == ctl.MessageSync:
			// QMUX distributes CTL SYNC to every attached client.
			for peer := range d.peers {
				peer.enqueue(f)
			}
		case f.isIndication():
			for peer := range d.routes.indications(f) {
				peer.enqueue(f)
			}
		}
		d.mu.Unlock()
	}
}

// enqueue never stalls the device reader on one unresponsive peer.
func (p *qmiPeer) enqueue(f qmiFrame) {
	select {
	case p.out <- f:
	default:
		_ = p.conn.Close()
	}
}

func (p *qmiPeer) write() {
	defer close(p.done)
	for {
		select {
		case <-p.stop:
			return
		case f := <-p.out:
			n, err := p.conn.Write(f)
			if err != nil || n != len(f) {
				_ = p.conn.Close()
				return
			}
		}
	}
}

func serveQMI(conn net.Conn, lookup func(string) (backend, error)) error {
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	open, err := readQMIFrame(conn)
	if err != nil {
		return clientReadError(err)
	}
	path, err := open.openPath()
	if err != nil {
		return err
	}
	b, err := lookup(path)
	if err != nil {
		_, _ = conn.Write(open.result(qcom.QMIErrorNoEntry))
		return err
	}
	d := b.(*qmiDevice)
	p := &qmiPeer{
		conn: conn,
		out:  make(chan qmiFrame, 64),
		stop: make(chan struct{}),
		done: make(chan struct{}),
	}
	d.mu.Lock()
	select {
	case <-d.stopped:
		d.mu.Unlock()
		return net.ErrClosed
	default:
	}
	_ = conn.SetDeadline(time.Time{})
	p.enqueue(open.result(qcom.QMIErrorNone))
	d.peers[p] = struct{}{}
	d.mu.Unlock()
	go p.write()
	defer func() {
		d.mu.Lock()
		delete(d.peers, p)
		d.routes.forget(p)
		d.mu.Unlock()
		close(p.stop)
		_ = conn.Close()
		<-p.done
	}()
	for {
		f, err := readQMIFrame(conn)
		if err != nil {
			return clientReadError(err)
		}
		if !f.isRequest() || (f.control() && f.message() == ctl.MessageInternalProxyOpen) {
			return errors.New("unexpected QMI proxy request")
		}
		if err := d.send(p, f); err != nil {
			return err
		}
	}
}

func (d *qmiDevice) send(peer *qmiPeer, f qmiFrame) error {
	d.writeMu.Lock()
	defer d.writeMu.Unlock()
	d.mu.Lock()
	result := d.routes.request(peer, f)
	d.mu.Unlock()
	if result != qcom.QMIErrorNone {
		peer.enqueue(f.result(result))
		return nil
	}
	if dev, ok := d.dev.(interface{ SetWriteDeadline(time.Time) error }); ok {
		_ = dev.SetWriteDeadline(time.Now().Add(5 * time.Second))
	}
	n, err := d.dev.Write(f)
	if err == nil && n != len(f) {
		err = io.ErrShortWrite
	}
	if err != nil {
		d.stop()
	}
	return err
}
