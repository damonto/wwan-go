package qmi

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"time"

	"github.com/damonto/wwan-go/qcom"
	"github.com/damonto/wwan-go/qcom/idl/ctl"
	"github.com/damonto/wwan-go/qcom/transport"
)

type QMUXHeader struct {
	IfType       uint8
	Length       uint16
	ControlFlags uint8
	ServiceType  uint8
	ClientID     uint8
}

type Header[T uint8 | uint16] struct {
	MessageType   qcom.MessageType
	TransactionID T
	MessageID     qcom.MessageID
	MessageLength uint16
}

type Request struct {
	qcom.Request
}

// TransportError reports a terminal transport failure. A QMI transport cannot
// preserve transactions or client IDs after this error and must be reopened.
type TransportError struct {
	Err error
}

func (e *TransportError) Error() string { return e.Err.Error() }

func (e *TransportError) Unwrap() error { return e.Err }

// ResponseTimeoutError identifies a complete QMUX request that received no reply
// before its deadline. Its outcome is unknown.
type ResponseTimeoutError struct {
	Service  qcom.ServiceType
	ClientID uint8
	Message  qcom.MessageID
}

func (e *ResponseTimeoutError) Error() string {
	return fmt.Sprintf("waiting for QMI service %#x client %d message %#x: %v", e.Service, e.ClientID, e.Message, context.DeadlineExceeded)
}

func (e *ResponseTimeoutError) Unwrap() error { return context.DeadlineExceeded }

func (r Request) MarshalBinary() ([]byte, error) {
	return marshalRequest(r.Request)
}

func (r Request) WriteTo(w io.Writer) (int64, error) {
	data, err := r.MarshalBinary()
	if err != nil {
		return 0, err
	}
	written, err := writeFull(w, data)
	return int64(written), err
}

type Transport struct {
	*transportCore

	proxy     bool
	shared    bool
	lease     *transportLease
	closeOnce sync.Once
	closeErr  error
	release   func() error
}

type transportLease struct {
	closed atomic.Bool
}

type transportCore struct {
	conn Conn

	writeGate     transport.WriteGate
	readOnce      sync.Once
	mu            sync.Mutex
	pending       map[messageKey]chan responseResult
	pendingOwners map[messageKey]*transportLease
	guards        map[clientAddress]clientAccess
	subs          map[uint64]*subscription
	nextSub       uint64
	terminalErr   error
	closed        bool
	txn           atomic.Uint32
	ctlTxn        atomic.Uint32
}

// UsesProxy reports whether the transport was opened through qmi-proxy.
func (t *Transport) UsesProxy() bool { return t.proxy }

// TerminalError returns the error which made the transport unusable, if any.
func (t *Transport) TerminalError() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.terminalErr
}

func New(conn Conn) *Transport {
	core := newTransportCore(conn)
	transport := &Transport{transportCore: core}
	transport.release = transport.closeCore
	return transport
}

func newTransportCore(conn Conn) *transportCore {
	return &transportCore{
		conn:          conn,
		writeGate:     transport.NewWriteGate(),
		pending:       make(map[messageKey]chan responseResult),
		pendingOwners: make(map[messageKey]*transportLease),
		subs:          make(map[uint64]*subscription),
	}
}

func (t *Transport) Close() error {
	t.closeOnce.Do(func() {
		if t.lease != nil {
			t.closeLease()
		}
		if t.release != nil {
			t.closeErr = t.release()
		}
	})
	return t.closeErr
}

func (t *Transport) closeLease() {
	if !t.lease.closed.CompareAndSwap(false, true) {
		return
	}

	t.mu.Lock()
	for addr, access := range t.guards {
		if access.owner == t.lease {
			t.guards[addr] = clientAccess{}
		}
	}
	var pending []chan responseResult
	for key, owner := range t.pendingOwners {
		if owner != t.lease {
			continue
		}
		pending = append(pending, t.pending[key])
		delete(t.pending, key)
		delete(t.pendingOwners, key)
	}
	var subs []*subscription
	for id, sub := range t.subs {
		if sub.owner != t.lease {
			continue
		}
		subs = append(subs, sub)
		delete(t.subs, id)
	}
	t.mu.Unlock()

	err := errors.New("QMI transport lease is closed")
	for _, ch := range pending {
		ch <- responseResult{err: err}
	}
	for _, sub := range subs {
		sub.queue.Stop()
	}
}

func (t *Transport) closeCore() error {
	err := t.conn.Close()
	t.fail(errors.New("QMI transport is closed"))
	return err
}

func (t *Transport) Do(ctx context.Context, req qcom.Request) (qcom.Response, error) {
	wait, err := t.Dispatch(ctx, req)
	if err != nil {
		return qcom.Response{}, err
	}
	return wait()
}

// Dispatch writes a QMI request before returning a function that waits for
// its response. This lets callers issue ordered requests without waiting for
// each modem transaction to complete before writing the next one. The caller
// must invoke the returned function to release the pending transaction.
func (t *Transport) Dispatch(ctx context.Context, req qcom.Request) (func() (qcom.Response, error), error) {
	if t.shared {
		req.TransactionID = t.nextTransactionID(req.Service)
	}
	packet, err := (Request{Request: req}).MarshalBinary()
	if err != nil {
		return nil, err
	}

	waitCtx, cancel := transport.RequestContext(ctx, req.Timeout)

	key := messageKey{
		service: ctl.Service,
		client:  req.ClientID,
		txn:     req.TransactionID,
		message: req.MessageID,
	}
	if req.Service != ctl.Service {
		key.service = req.Service
	}
	result := make(chan responseResult, 1)
	if err := t.addPending(key, result); err != nil {
		cancel()
		return nil, err
	}
	t.startReader()

	if err := t.writeGate.Acquire(waitCtx); err != nil {
		t.expirePending(key, result)
		cancel()
		return nil, err
	}
	// A CID can be revoked while a request waits behind another writer.
	addr := clientAddress{req.Service, req.ClientID}
	if req.Service == ctl.Service && req.MessageID == ctl.MessageReleaseClientID {
		addr, _ = releaseAddress(req.TLVs)
	}
	t.mu.Lock()
	revoked := t.revokedLocked(addr)
	pending := t.pending[key] == result
	t.mu.Unlock()
	if revoked || !pending {
		t.writeGate.Release()
		cancel()
		if t.expirePending(key, result) {
			return nil, qcom.ErrClientIDRevoked
		}
		outcome := <-result
		return func() (qcom.Response, error) { return outcome.resp, outcome.err }, nil
	}
	deadline, hasDeadline := waitCtx.Deadline()
	if hasDeadline {
		if err := t.conn.SetWriteDeadline(deadline); err != nil {
			t.writeGate.Release()
			t.expirePending(key, result)
			cancel()
			return nil, fmt.Errorf("setting QMI write deadline: %w", err)
		}
	}
	interruptDone := make(chan struct{})
	stopInterrupt := context.AfterFunc(waitCtx, func() {
		defer close(interruptDone)
		// The write result remains authoritative; this deadline only wakes a
		// syscall whose request context has already ended.
		_ = t.conn.SetWriteDeadline(time.Now())
	})
	written, writeErr := writeFull(t.conn, packet)
	if !stopInterrupt() {
		<-interruptDone
	}
	// A stale deadline would incorrectly fail the next writer sharing this core.
	_ = t.conn.SetWriteDeadline(time.Time{})
	t.writeGate.Release()
	if writeErr != nil {
		if !t.expirePending(key, result) {
			outcome := <-result
			cancel()
			return func() (qcom.Response, error) {
				return outcome.resp, outcome.err
			}, nil
		}
		ctxErr := waitCtx.Err()
		cancel()
		if ctxErr != nil && transport.WriteInterruptedByContext(writeErr) && (written == 0 || written == len(packet)) {
			if written == len(packet) && isClientIDAllocation(req) {
				return nil, t.failUncertainClientIDAllocation(ctxErr)
			}
			return nil, ctxErr
		}
		terminalErr := &TransportError{Err: fmt.Errorf("writing QMI request: %w", writeErr)}
		t.fail(terminalErr)
		return nil, terminalErr
	}

	var once sync.Once
	var response qcom.Response
	var responseErr error
	return func() (qcom.Response, error) {
		once.Do(func() {
			defer cancel()
			select {
			case outcome := <-result:
				response, responseErr = outcome.resp, outcome.err
			case <-waitCtx.Done():
				if !t.expirePending(key, result) {
					outcome := <-result
					response, responseErr = outcome.resp, outcome.err
					return
				}
				if isClientIDAllocation(req) {
					responseErr = t.failUncertainClientIDAllocation(waitCtx.Err())
					return
				}
				responseErr = waitCtx.Err()
				if errors.Is(responseErr, context.DeadlineExceeded) {
					responseErr = &ResponseTimeoutError{Service: req.Service, ClientID: req.ClientID, Message: req.MessageID}
				}
			}
		})
		return response, responseErr
	}, nil
}

func isClientIDAllocation(req qcom.Request) bool {
	return req.Service == ctl.Service && req.MessageID == ctl.MessageGetClientID
}

func (t *Transport) failUncertainClientIDAllocation(err error) error {
	terminalErr := &TransportError{Err: fmt.Errorf("completing QMI client ID allocation: result unknown: %w", err)}
	t.fail(terminalErr)
	return terminalErr
}

func (t *Transport) nextTransactionID(service qcom.ServiceType) uint16 {
	if service == ctl.Service {
		for {
			txn := uint8(t.ctlTxn.Add(1))
			if txn != 0 {
				return uint16(txn)
			}
		}
	}
	for {
		txn := uint16(t.txn.Add(1))
		if txn != 0 {
			return txn
		}
	}
}

func (t *Transport) Indications(ctx context.Context, service qcom.ServiceType, clientID uint8, id qcom.MessageID) (<-chan qcom.Indication, error) {
	sub := newSubscription(ctx, service, clientID, id)
	sub.owner = t.lease

	t.mu.Lock()
	if t.lease != nil && t.lease.closed.Load() {
		t.mu.Unlock()
		sub.queue.Stop()
		return nil, errors.New("QMI transport lease is closed")
	}
	if t.terminalErr != nil {
		t.mu.Unlock()
		sub.queue.Stop()
		return nil, t.terminalErr
	}
	if t.closed {
		t.mu.Unlock()
		sub.queue.Stop()
		return nil, errors.New("QMI transport is closed")
	}
	if t.revokedLocked(clientAddress{service, clientID}) {
		t.mu.Unlock()
		sub.queue.Stop()
		return nil, qcom.ErrClientIDRevoked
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
	service qcom.ServiceType
	client  uint8
	txn     uint16
	message qcom.MessageID
}

type responseResult struct {
	resp qcom.Response
	err  error
}

type subscription struct {
	service qcom.ServiceType
	client  uint8
	message qcom.MessageID
	owner   *transportLease
	queue   *transport.Queue
}

func newSubscription(
	ctx context.Context,
	service qcom.ServiceType,
	clientID uint8,
	message qcom.MessageID,
) *subscription {
	return &subscription{
		service: service,
		client:  clientID,
		message: message,
		queue:   transport.NewQueue(ctx),
	}
}

func (t *Transport) addPending(key messageKey, ch chan responseResult) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.lease != nil && t.lease.closed.Load() {
		return errors.New("QMI transport lease is closed")
	}
	if t.terminalErr != nil {
		return t.terminalErr
	}
	if t.closed {
		return errors.New("QMI transport is closed")
	}
	if t.revokedLocked(clientAddress{key.service, key.client}) {
		return qcom.ErrClientIDRevoked
	}
	if _, ok := t.pending[key]; ok {
		return errors.New("QMI request is already pending")
	}
	t.pending[key] = ch
	t.pendingOwners[key] = t.lease
	return nil
}

func (t *Transport) expirePending(key messageKey, ch chan responseResult) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.pending[key] != ch {
		return false
	}
	delete(t.pending, key)
	delete(t.pendingOwners, key)
	return true
}

func (t *Transport) removeFinishedSubscription(id uint64, sub *subscription) {
	<-sub.queue.Done()
	t.mu.Lock()
	if t.subs[id] == sub {
		delete(t.subs, id)
	}
	t.mu.Unlock()
}

func (t *Transport) removeSubscription(id uint64) {
	t.mu.Lock()
	sub := t.subs[id]
	delete(t.subs, id)
	t.mu.Unlock()
	if sub != nil {
		sub.queue.Stop()
	}
}

func (t *Transport) startReader() {
	t.readOnce.Do(func() {
		go t.readLoop()
	})
}

func (t *Transport) readLoop() {
	for {
		frame, err := ReadFrame(t.conn)
		if err != nil {
			t.fail(&TransportError{Err: fmt.Errorf("reading QMI message: %w", err)})
			return
		}
		var wire Response
		if err := wire.UnmarshalBinary(frame); err != nil {
			if errors.Is(err, errUnexpectedServiceMessageType) {
				continue
			}
			t.fail(&TransportError{Err: err})
			return
		}
		switch {
		case wire.isResponse():
			t.deliverResponse(wire.qcomResponse())
		case wire.isIndication():
			t.deliverIndication(wire.qcomIndication())
		}
	}
}

func (t *Transport) deliverResponse(resp qcom.Response) {
	key := messageKey{
		service: resp.Service,
		client:  resp.ClientID,
		txn:     resp.TransactionID,
		message: resp.MessageID,
	}
	if resp.Service == ctl.Service {
		key.client = 0
	}

	t.mu.Lock()
	ch, ok := t.pending[key]
	if ok {
		t.updateGuardLocked(resp, t.pendingOwners[key])
		delete(t.pending, key)
		delete(t.pendingOwners, key)
	}
	t.mu.Unlock()
	if ok {
		ch <- responseResult{resp: resp}
	}
}

func (t *Transport) deliverIndication(ind qcom.Indication) {
	t.mu.Lock()
	stopped := t.revokeLocked(ind)
	subs := make([]*subscription, 0, len(t.subs))
	for _, sub := range t.subs {
		// qmi_i.h reserves 0xff for service-wide broadcast indications.
		if sub.service == ind.Service && (sub.client == ind.ClientID || ind.ClientID == 0xff) && sub.message == ind.MessageID {
			subs = append(subs, sub)
		}
	}
	t.mu.Unlock()

	for _, sub := range stopped {
		sub.queue.Stop()
	}
	for _, sub := range subs {
		sub.queue.Enqueue(ind)
	}
}

func (t *Transport) fail(err error) {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return
	}
	t.closed = true
	t.terminalErr = err
	pending := t.pending
	t.pending = make(map[messageKey]chan responseResult)
	t.pendingOwners = make(map[messageKey]*transportLease)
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
	if err := validateRequest(req); err != nil {
		return nil, err
	}

	payload, err := req.TLVs.MarshalBinary()
	if err != nil {
		return nil, fmt.Errorf("marshal QMI TLVs: %w", err)
	}
	maxPayloadLength := qcom.MaxQMUXServiceTLVLength
	if req.Service == ctl.Service {
		maxPayloadLength = qcom.MaxQMUXControlTLVLength
	}
	if len(payload) > maxPayloadLength {
		return nil, fmt.Errorf("QMI message TLVs length %d exceeds limit %d", len(payload), maxPayloadLength)
	}

	sdu := new(bytes.Buffer)
	if req.Service == ctl.Service {
		if err := binary.Write(sdu, binary.LittleEndian, Header[uint8]{
			MessageType:   qcom.MessageTypeRequest,
			TransactionID: uint8(req.TransactionID),
			MessageID:     req.MessageID,
			MessageLength: uint16(len(payload)),
		}); err != nil {
			return nil, fmt.Errorf("write control QMI header: %w", err)
		}
	} else {
		if err := binary.Write(sdu, binary.LittleEndian, Header[uint16]{
			MessageType:   qcom.MessageTypeRequest,
			TransactionID: req.TransactionID,
			MessageID:     req.MessageID,
			MessageLength: uint16(len(payload)),
		}); err != nil {
			return nil, fmt.Errorf("write service QMI header: %w", err)
		}
	}
	if _, err := sdu.Write(payload); err != nil {
		return nil, fmt.Errorf("write QMI payload: %w", err)
	}

	out := new(bytes.Buffer)
	if err := binary.Write(out, binary.LittleEndian, QMUXHeader{
		IfType:       qcom.QMUXIfType,
		Length:       uint16(sdu.Len() + 5),
		ControlFlags: qcom.QMUXControlFlagRequest,
		ServiceType:  uint8(req.Service),
		ClientID:     req.ClientID,
	}); err != nil {
		return nil, fmt.Errorf("write QMUX header: %w", err)
	}
	if _, err := out.Write(sdu.Bytes()); err != nil {
		return nil, fmt.Errorf("write QMUX payload: %w", err)
	}
	return out.Bytes(), nil
}

func validateRequest(req qcom.Request) error {
	if req.Service > 0xFF {
		return fmt.Errorf("QMUX service ID 0x%X exceeds 8-bit wire limit", req.Service)
	}
	if req.Service == ctl.Service && req.ClientID != 0 {
		return fmt.Errorf("QMI control client ID %d is not zero", req.ClientID)
	}
	if req.TransactionID == 0 {
		return errors.New("QMI transaction ID is zero")
	}
	if req.Service == ctl.Service && req.TransactionID > 0xFF {
		return fmt.Errorf("QMI control transaction ID %d exceeds limit 255", req.TransactionID)
	}
	return nil
}

func writeFull(w io.Writer, p []byte) (int, error) {
	written := 0
	for len(p) > 0 {
		n, err := w.Write(p)
		if n < 0 || n > len(p) {
			if err == nil {
				err = fmt.Errorf("invalid write count %d for buffer length %d", n, len(p))
			}
			return written, err
		}
		written += n
		if err != nil {
			return written, err
		}
		if n == 0 {
			return written, io.ErrShortWrite
		}
		p = p[n:]
	}
	return written, nil
}
