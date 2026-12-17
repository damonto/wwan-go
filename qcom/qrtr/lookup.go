package qrtr

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/damonto/wwan-go/qcom"
	"golang.org/x/sys/unix"
)

const serviceLookupTimeout = 5 * time.Second

func (c *Conn) findService(ctx context.Context, serviceType qcom.ServiceType, selection *serverInstance) (*service, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(serviceLookupTimeout)
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
	}

	interruptDone := make(chan struct{})
	stopInterrupt := context.AfterFunc(ctx, func() {
		defer close(interruptDone)
		// Waking the poll is sufficient; the loop observes ctx.Err directly.
		_ = c.wakeReader()
	})
	defer func() {
		if !stopInterrupt() {
			<-interruptDone
		}
	}()

	if err := c.sendControlPacket(ctx, deadline, serviceType); err != nil {
		return nil, lookupContextError(ctx, err)
	}
	for time.Now().Before(deadline) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		buf, from, err := c.recvPacketWithDeadline(deadline, c.currentDeadlineSeq())
		if err != nil {
			if errors.Is(err, errReadDeadlineChanged) {
				continue
			}
			if errors.Is(err, os.ErrDeadlineExceeded) {
				break
			}
			return nil, lookupContextError(ctx, err)
		}
		if from.Port != portControl {
			continue
		}
		server, ok := serverPacket(buf, packetTypeNewServer)
		if ok && server.matches(serviceType, selection) {
			return &server, nil
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if ctxDeadline, ok := ctx.Deadline(); ok && !time.Now().Before(ctxDeadline) {
		return nil, context.DeadlineExceeded
	}
	return nil, fmt.Errorf("service %d not found", serviceType)
}

func (c *Conn) sendControlPacket(ctx context.Context, deadline time.Time, serviceType qcom.ServiceType) error {
	pkt := &controlPacket{
		Command: packetTypeNewLookup,
		Service: service{
			Service:  uint32(serviceType),
			Instance: 0,
			Node:     0,
			Port:     0,
		},
	}
	buf := new(bytes.Buffer)
	if err := binary.Write(buf, binary.LittleEndian, pkt); err != nil {
		return fmt.Errorf("write QRTR control packet: %w", err)
	}
	addr, err := c.localAddr()
	if err != nil {
		return err
	}
	addr.Port = portControl
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		_, err = c.sendTo(addr, buf.Bytes())
		if err == nil {
			return nil
		}
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if !errors.Is(err, unix.EAGAIN) && !errors.Is(err, unix.EWOULDBLOCK) {
			return err
		}
		wait := min(writeRetryDelay, time.Until(deadline))
		if wait <= 0 {
			return os.ErrDeadlineExceeded
		}
		if err := waitLookupRetry(ctx, wait); err != nil {
			return err
		}
	}
}

func waitLookupRetry(ctx context.Context, wait time.Duration) error {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func lookupContextError(ctx context.Context, err error) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	if deadline, ok := ctx.Deadline(); ok && !time.Now().Before(deadline) {
		return context.DeadlineExceeded
	}
	return err
}

// The QRTR control union uses the server layout for NEW/DEL_SERVER and
// the client layout for BYE (Qualcomm qrtr/lib/qrtr.c, qrtr_decode).
func serverPacket(b []byte, command packetType) (service, bool) {
	if len(b) < 20 || packetType(binary.LittleEndian.Uint32(b)) != command {
		return service{}, false
	}
	return service{
		Service:  binary.LittleEndian.Uint32(b[4:]),
		Instance: binary.LittleEndian.Uint32(b[8:]),
		Node:     binary.LittleEndian.Uint32(b[12:]),
		Port:     binary.LittleEndian.Uint32(b[16:]),
	}, true
}

func (s service) matches(id qcom.ServiceType, selection *serverInstance) bool {
	if s.Service != uint32(id) || s.Port == 0 || s.Port == portControl {
		return false
	}
	return selection == nil || (uint8(s.Instance) == selection.version && s.Instance>>8 == selection.instance)
}

func (s service) removedBy(b []byte) bool {
	if len(b) < 20 {
		return false
	}
	if packetType(binary.LittleEndian.Uint32(b)) == packetTypeBye {
		return binary.LittleEndian.Uint32(b[4:]) == s.Node
	}
	removed, ok := serverPacket(b, packetTypeDelServer)
	return ok && removed == s
}
