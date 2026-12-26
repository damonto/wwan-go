//go:build linux

package controlproxy

import (
	"errors"
	"io"
	"net"
	"os"
	"sync/atomic"
	"time"

	"github.com/damonto/wwan-go/mbim"
)

type mbimPeer struct {
	conn  net.Conn
	out   chan mbimFrame
	limit atomic.Int32
}

func (p *mbimPeer) send(f mbimFrame) {
	select {
	case p.out <- f:
	default:
		_ = p.conn.Close()
	}
}

func serveMBIM(conn net.Conn, lookup func(string) (backend, error)) error {
	_ = conn.SetReadDeadline(time.Now().Add(35 * time.Second))
	parts := make(mbimFragments)
	cfg, err := readMBIMMessage(conn, parts)
	if err != nil {
		return clientReadError(err)
	}
	config, err := cfg.proxyConfiguration()
	if err != nil {
		return err
	}
	b, err := lookup(config.DevicePath)
	if err != nil {
		return errors.Join(err, writeMBIMConfigFailure(conn, cfg))
	}
	d := b.(*mbimDevice)
	timeout := time.Duration(config.Timeout) * time.Second
	d.start(timeout)
	select {
	case <-d.ready:
	case <-time.After(timeout):
		// A later client may have a shorter deadline than the shared OPEN.
		return errors.Join(os.ErrDeadlineExceeded, writeMBIMConfigFailure(conn, cfg))
	case <-d.done:
		return errors.Join(io.ErrClosedPipe, writeMBIMConfigFailure(conn, cfg))
	}
	_ = conn.SetReadDeadline(time.Time{})
	p := &mbimPeer{conn: conn, out: make(chan mbimFrame, 32)}
	p.limit.Store(4096)
	d.mu.Lock()
	select {
	case <-d.done:
		d.mu.Unlock()
		return io.ErrClosedPipe
	default:
	}
	d.clients[p] = mbimStandard
	if d.version != nil {
		p.send(d.version)
	}
	// libmbim applies a cached MBIMEx version during configuration, before
	// completing the handshake. Queue both frames before other device events.
	p.send(cfg.reply(mbim.StatusNone, nil))
	d.mu.Unlock()
	stopped := make(chan struct{})
	finished := make(chan struct{})
	go p.write(stopped, finished)
	defer func() {
		close(stopped)
		_ = conn.Close()
		<-finished
		d.detach(p)
	}()
	for {
		f, err := readMBIMMessage(conn, parts)
		if err != nil {
			return clientReadError(err)
		}
		if err := d.process(p, config.DevicePath, f); err != nil {
			return err
		}
	}
}

// A slow physical open may finish after the initial socket read deadline.
func writeMBIMConfigFailure(conn net.Conn, cfg mbimFrame) error {
	_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	return writeMBIMFrame(conn, cfg.reply(mbim.StatusFailure, nil))
}

func (p *mbimPeer) write(stopped <-chan struct{}, finished chan<- struct{}) {
	defer close(finished)
	for {
		select {
		case <-stopped:
			return
		case f := <-p.out:
			_ = p.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err := writeMBIMFrames(p.conn, f, int(p.limit.Load())); err != nil {
				_ = p.conn.Close()
				return
			}
		}
	}
}

func (d *mbimDevice) process(p *mbimPeer, path string, f mbimFrame) error {
	switch f.kind() {
	case mbim.MessageTypeOpen:
		if len(f) != 16 || little.Uint32(f[12:]) < 64 {
			return errors.New("invalid MBIM open")
		}
		p.limit.Store(int32(min(little.Uint32(f[12:]), 4096)))
		p.send(mbimDone(mbim.MessageTypeOpenDone, f.tid(), 0))
	case mbim.MessageTypeClose:
		if len(f) != 12 {
			return errors.New("invalid MBIM close")
		}
		p.send(mbimDone(mbim.MessageTypeCloseDone, f.tid(), 0))
	case mbim.MessageTypeCommand:
		if f.service() == mbim.ServiceMbimProxyControl {
			target, err := f.proxyConfiguration()
			status := mbim.StatusFailure
			if err == nil && target.DevicePath == path {
				status = mbim.StatusNone
			}
			p.send(f.reply(status, nil))
			return nil
		}
		if f.service() == mbim.ServiceBasicConnect && f.cid() == mbim.CIDDeviceServiceSubscribeList && little.Uint32(f[40:]) == uint32(mbim.CommandTypeSet) {
			var list mbim.DeviceServiceSubscribeList
			if err := list.UnmarshalBinary(f.commandData()); err != nil {
				p.send(f.reply(mbim.StatusInvalidParameters, nil))
				return nil
			}
			return d.updateSubscriptions(p, f, list)
		}
		if _, err := d.send(f, p, p.send); err != nil {
			return err
		}
	case mbim.MessageTypeHostError:
		// Host errors refer to this peer's transaction namespace. Stop
		// delivery of the abandoned transaction without disturbing peers.
		if len(f) != 16 {
			return errors.New("invalid MBIM host error")
		}
		d.mu.Lock()
		for tid, t := range d.pending {
			if t.peer == p && t.original == f.tid() {
				delete(d.pending, tid)
			}
		}
		d.mu.Unlock()
	default:
		return errors.New("unexpected MBIM message from client")
	}
	return nil
}
