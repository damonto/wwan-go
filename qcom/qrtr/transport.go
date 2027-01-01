package qrtr

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/damonto/wwan-go/qcom"
	"github.com/damonto/wwan-go/qcom/idl/ctl"
	"github.com/damonto/wwan-go/qcom/idl/uim"
	"github.com/damonto/wwan-go/qcom/transport"
)

// ErrServiceRemoved terminates outstanding work when a QRTR service goes
// away. The next operation on a dialing transport discovers a fresh endpoint.
// Existing subscriptions and stateful sessions must be re-established.
var ErrServiceRemoved = errors.New("QRTR service removed")

var errTransportClosed = errors.New("QRTR transport is closed")

type packetConn interface {
	io.ReadWriter
	SetReadDeadline(time.Time) error
	Close() error
}

type writeDeadlineSetter interface {
	SetWriteDeadline(time.Time) error
}

type Header struct {
	MessageType   qcom.MessageType
	TransactionID uint16
	MessageID     qcom.MessageID
	MessageLength uint16
}

type Request struct {
	qcom.Request
}

func (r Request) MarshalBinary() ([]byte, error) {
	return marshalRequest(r.Request)
}

func (r Request) WriteTo(w io.Writer) (int64, error) {
	data, err := r.MarshalBinary()
	if err != nil {
		return 0, err
	}
	var written int64
	for len(data) > 0 {
		n, err := w.Write(data)
		if n < 0 || n > len(data) {
			if err == nil {
				err = fmt.Errorf("invalid write count %d for buffer length %d", n, len(data))
			}
			return written, err
		}
		written += int64(n)
		if err != nil {
			return written, err
		}
		if n == 0 {
			return written, io.ErrShortWrite
		}
		data = data[n:]
	}
	return written, nil
}

// Transport multiplexes QMI services over separate QRTR client sockets.
// Qualcomm's QRTR QCCI transport opens one socket for each service client;
// the map here gives a qcom.Client the same multi-service view as QMUX.
type Transport struct {
	dialer Dialer

	mu       sync.Mutex
	services map[qcom.ServiceType]*serviceTransport
	opening  *serviceDial
	closed   bool
}

type serviceDial struct {
	done   chan struct{}
	cancel context.CancelFunc
}

// New creates a transport bound to a caller-provided UIM connection. It is
// primarily useful for tests and custom connection ownership. Open should be
// used when the client needs more than one QMI service.
func New(conn packetConn) *Transport {
	return newTransport(conn, uim.Service)
}

func newTransport(conn packetConn, service qcom.ServiceType) *Transport {
	return &Transport{
		services: map[qcom.ServiceType]*serviceTransport{
			service: newServiceTransport(conn, service),
		},
	}
}

func newDialingTransport(dialer Dialer, service qcom.ServiceType, conn packetConn) *Transport {
	t := newTransport(conn, service)
	t.dialer = dialer
	return t
}

// ClientID reports the implicit QRTR client ID. Establishing the service
// socket here lets qcom.Client avoid the QMUX-only CTL Allocate Client ID flow.
func (t *Transport) ClientID(ctx context.Context, service qcom.ServiceType) (uint8, error) {
	if _, err := t.endpoint(ctx, service); err != nil {
		return 0, err
	}
	return 0, nil
}

// BindService pins related requests and indications to one QRTR socket.
// A removed socket stays closed even if a later call rediscovers the service.
func (t *Transport) BindService(ctx context.Context, service qcom.ServiceType) (qcom.ServiceEndpoint, error) {
	return t.endpoint(ctx, service)
}

func (t *Transport) Close() error {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return errTransportClosed
	}
	t.closed = true
	if dial := t.opening; dial != nil {
		dial.cancel()
		t.mu.Unlock()
		<-dial.done
		t.mu.Lock()
	}
	services := t.services
	t.services = nil
	t.mu.Unlock()

	var closeErr error
	for _, service := range services {
		closeErr = errors.Join(closeErr, service.Close())
	}
	return closeErr
}

func (t *Transport) Do(ctx context.Context, req qcom.Request) (qcom.Response, error) {
	service, err := t.endpoint(ctx, req.Service)
	if err != nil {
		return qcom.Response{}, err
	}
	return service.Do(ctx, req)
}

func (t *Transport) Indications(
	ctx context.Context,
	service qcom.ServiceType,
	_ uint8,
	id qcom.MessageID,
) (<-chan qcom.Indication, error) {
	endpoint, err := t.endpoint(ctx, service)
	if err != nil {
		return nil, err
	}
	return endpoint.Indications(ctx, id)
}

func (t *Transport) endpoint(ctx context.Context, service qcom.ServiceType) (*serviceTransport, error) {
	if service == ctl.Service {
		return nil, errors.New("QRTR does not expose the QMI control service")
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	var previous *serviceTransport
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if t.closed {
			return nil, errTransportClosed
		}
		previous = t.services[service]
		if previous != nil && (t.dialer == nil || !previous.removed()) {
			return previous, nil
		}
		if t.dialer == nil {
			return nil, fmt.Errorf("QRTR transport is not configured to open service 0x%X", service)
		}
		dial := t.opening
		if dial == nil {
			break
		}
		t.mu.Unlock()
		select {
		case <-dial.done:
		case <-ctx.Done():
		}
		t.mu.Lock()
	}
	dialCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	t.opening = &serviceDial{done: done, cancel: cancel}
	delete(t.services, service)
	t.mu.Unlock()
	endpoint, err := t.dialService(dialCtx, service, previous)
	cancel()
	t.mu.Lock()
	if err == nil {
		t.services[service] = endpoint
	}
	t.opening = nil
	close(done)
	if t.closed {
		return nil, errTransportClosed
	}
	return endpoint, err
}

func (t *Transport) dialService(ctx context.Context, service qcom.ServiceType, previous *serviceTransport) (*serviceTransport, error) {
	if previous != nil {
		if err := previous.Close(); err != nil {
			return nil, fmt.Errorf("closing removed QRTR service %#x: %w", service, err)
		}
	}
	conn, err := t.dialer.Dial(ctx, service)
	if err != nil {
		return nil, fmt.Errorf("opening QRTR service 0x%X: %w", service, err)
	}
	return newServiceTransport(conn, service), nil
}

type serviceTransport struct {
	conn    packetConn
	service qcom.ServiceType

	writeGate transport.WriteGate
	readOnce  sync.Once
	mu        sync.Mutex
	pending   map[messageKey]chan responseResult
	subs      map[uint64]*subscription
	nextSub   uint64
	readErr   error
	done      chan struct{}
	closed    bool
}

func (t *serviceTransport) removed() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return errors.Is(t.readErr, ErrServiceRemoved)
}

func newServiceTransport(conn packetConn, service qcom.ServiceType) *serviceTransport {
	return &serviceTransport{
		conn:      conn,
		done:      make(chan struct{}),
		service:   service,
		writeGate: transport.NewWriteGate(),
		pending:   make(map[messageKey]chan responseResult),
		subs:      make(map[uint64]*subscription),
	}
}

func (t *serviceTransport) Done() <-chan struct{} { return t.done }

func (t *serviceTransport) Close() error {
	err := t.conn.Close()
	t.fail(errTransportClosed)
	return err
}

func (t *serviceTransport) Do(ctx context.Context, req qcom.Request) (qcom.Response, error) {
	if req.Service != t.service {
		return qcom.Response{}, fmt.Errorf("QRTR service endpoint 0x%X received request for service 0x%X", t.service, req.Service)
	}
	deadlineWriter, ok := t.conn.(writeDeadlineSetter)
	if !ok {
		return qcom.Response{}, errors.New("QRTR connection does not support write deadlines")
	}

	packet, err := (Request{Request: req}).MarshalBinary()
	if err != nil {
		return qcom.Response{}, err
	}

	waitCtx, cancel := transport.RequestContext(ctx, req.Timeout)
	defer cancel()

	key := messageKey{
		txn:     req.TransactionID,
		message: req.MessageID,
	}
	result := make(chan responseResult, 1)
	if err := t.addPending(key, result); err != nil {
		return qcom.Response{}, err
	}
	t.startReader()

	if err := t.writeGate.Acquire(waitCtx); err != nil {
		t.removePending(key)
		return qcom.Response{}, err
	}
	// The endpoint may have disappeared while this writer was queued.
	select {
	case outcome := <-result:
		t.writeGate.Release()
		return outcome.resp, outcome.err
	default:
	}
	deadline, hasDeadline := waitCtx.Deadline()
	if hasDeadline {
		if err := deadlineWriter.SetWriteDeadline(deadline); err != nil {
			t.writeGate.Release()
			t.removePending(key)
			return qcom.Response{}, fmt.Errorf("setting QRTR write deadline: %w", err)
		}
	}
	interruptDone := make(chan struct{})
	stopInterrupt := context.AfterFunc(waitCtx, func() {
		defer close(interruptDone)
		// The write result remains authoritative; this deadline only wakes a
		// syscall whose request context has already ended.
		_ = deadlineWriter.SetWriteDeadline(time.Now())
	})
	written, writeErr := t.conn.Write(packet)
	if writeErr == nil && written != len(packet) {
		writeErr = io.ErrShortWrite
	}
	if !stopInterrupt() {
		<-interruptDone
	}
	// A stale deadline would incorrectly fail the next request on this service.
	_ = deadlineWriter.SetWriteDeadline(time.Time{})
	t.writeGate.Release()
	if writeErr != nil {
		if !t.expirePending(key, result) {
			outcome := <-result
			return outcome.resp, outcome.err
		}
		if ctxErr := waitCtx.Err(); ctxErr != nil && transport.WriteInterruptedByContext(writeErr) && (written == 0 || written == len(packet)) {
			return qcom.Response{}, ctxErr
		}
		terminalErr := fmt.Errorf("writing QRTR request: %w", writeErr)
		t.fail(terminalErr)
		return qcom.Response{}, terminalErr
	}

	select {
	case result := <-result:
		return result.resp, result.err
	case <-waitCtx.Done():
		if !t.expirePending(key, result) {
			outcome := <-result
			return outcome.resp, outcome.err
		}
		return qcom.Response{}, waitCtx.Err()
	}
}

func (t *serviceTransport) Indications(ctx context.Context, id qcom.MessageID) (<-chan qcom.Indication, error) {
	sub := newSubscription(ctx, id)

	t.mu.Lock()
	if t.readErr != nil {
		t.mu.Unlock()
		sub.queue.Stop()
		return nil, t.readErr
	}
	if t.closed {
		t.mu.Unlock()
		sub.queue.Stop()
		return nil, errTransportClosed
	}
	t.nextSub++
	idn := t.nextSub
	t.subs[idn] = sub
	t.mu.Unlock()

	t.startReader()
	go t.removeFinishedSubscription(idn, sub)
	return sub.queue.Indications(), nil
}

type messageKey struct {
	txn     uint16
	message qcom.MessageID
}

type responseResult struct {
	resp qcom.Response
	err  error
}

type subscription struct {
	message qcom.MessageID
	queue   *transport.Queue
}

func newSubscription(ctx context.Context, message qcom.MessageID) *subscription {
	return &subscription{
		message: message,
		queue:   transport.NewQueue(ctx),
	}
}

func (t *serviceTransport) addPending(key messageKey, ch chan responseResult) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.readErr != nil {
		return t.readErr
	}
	if t.closed {
		return errTransportClosed
	}
	if _, ok := t.pending[key]; ok {
		return errors.New("QRTR request is already pending")
	}
	t.pending[key] = ch
	return nil
}

func (t *serviceTransport) removePending(key messageKey) {
	t.mu.Lock()
	delete(t.pending, key)
	t.mu.Unlock()
}

func (t *serviceTransport) expirePending(key messageKey, ch chan responseResult) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.pending[key] != ch {
		return false
	}
	delete(t.pending, key)
	return true
}

func (t *serviceTransport) removeFinishedSubscription(id uint64, sub *subscription) {
	<-sub.queue.Done()
	t.mu.Lock()
	if t.subs[id] == sub {
		delete(t.subs, id)
	}
	t.mu.Unlock()
}

func (t *serviceTransport) removeSubscription(id uint64) {
	t.mu.Lock()
	sub := t.subs[id]
	delete(t.subs, id)
	t.mu.Unlock()
	if sub != nil {
		sub.queue.Stop()
	}
}

func (t *serviceTransport) startReader() {
	t.readOnce.Do(func() {
		go t.readLoop()
	})
}

func (t *serviceTransport) readLoop() {
	for {
		buf := make([]byte, qcom.MaxQRTRQMIMessageLength)
		n, err := t.conn.Read(buf)
		if err != nil {
			t.fail(fmt.Errorf("reading QRTR QMI message: %w", err))
			return
		}

		var wire Response
		if err := wire.UnmarshalBinary(buf[:n]); err != nil {
			t.fail(err)
			return
		}
		switch wire.MessageType {
		case qcom.MessageTypeResponse:
			t.deliverResponse(wire.qcomResponse(t.service))
		case qcom.MessageTypeIndication:
			t.deliverIndication(wire.qcomIndication(t.service))
		}
	}
}

func (t *serviceTransport) deliverResponse(resp qcom.Response) {
	key := messageKey{
		txn:     resp.TransactionID,
		message: resp.MessageID,
	}

	t.mu.Lock()
	ch, ok := t.pending[key]
	if ok {
		delete(t.pending, key)
	}
	t.mu.Unlock()
	if ok {
		ch <- responseResult{resp: resp}
	}
}

func (t *serviceTransport) deliverIndication(ind qcom.Indication) {
	t.mu.Lock()
	subs := make([]*subscription, 0, len(t.subs))
	for _, sub := range t.subs {
		if sub.message == ind.MessageID {
			subs = append(subs, sub)
		}
	}
	t.mu.Unlock()

	for _, sub := range subs {
		sub.queue.Enqueue(ind)
	}
}

func (t *serviceTransport) fail(err error) {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return
	}
	t.closed = true
	t.readErr = err
	close(t.done)
	pending := t.pending
	t.pending = make(map[messageKey]chan responseResult)
	subs := t.subs
	t.subs = make(map[uint64]*subscription)
	t.mu.Unlock()

	for _, ch := range pending {
		ch <- responseResult{err: err}
	}
	for _, sub := range subs {
		sub.queue.Stop()
	}
}

func MarshalRequest(req qcom.Request) ([]byte, error) {
	return (Request{Request: req}).MarshalBinary()
}

func marshalRequest(req qcom.Request) ([]byte, error) {
	if req.TransactionID == 0 {
		return nil, errors.New("QRTR QMI transaction ID is zero")
	}

	payload, err := req.TLVs.MarshalBinary()
	if err != nil {
		return nil, fmt.Errorf("marshal QRTR QMI TLVs: %w", err)
	}
	if len(payload) > qcom.MaxQRTRServiceTLVLength {
		return nil, fmt.Errorf("QRTR QMI message TLVs length %d exceeds limit %d", len(payload), qcom.MaxQRTRServiceTLVLength)
	}

	out := new(bytes.Buffer)
	if err := binary.Write(out, binary.LittleEndian, Header{
		MessageType:   qcom.MessageTypeRequest,
		TransactionID: req.TransactionID,
		MessageID:     req.MessageID,
		MessageLength: uint16(len(payload)),
	}); err != nil {
		return nil, fmt.Errorf("write QRTR QMI header: %w", err)
	}
	if _, err := out.Write(payload); err != nil {
		return nil, fmt.Errorf("write QRTR QMI payload: %w", err)
	}
	return out.Bytes(), nil
}
