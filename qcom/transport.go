package qcom

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/damonto/wwan-go/qcom/idl/ctl"
	"github.com/damonto/wwan-go/qcom/idl/wds"
	"github.com/damonto/wwan-go/qcom/tlv"
)

// ErrClientIDRevoked means CTL invalidated a client ID. The outcome of an
// interrupted transaction is unknown, so the client must not replay it.
var ErrClientIDRevoked = errors.New("QMI client ID revoked")

func (c *Client) revokedLocked(service ServiceType, id uint8) bool {
	tr, ok := c.transport.(interface{ ClientIDRevoked(ServiceType, uint8) bool })
	return ok && tr.ClientIDRevoked(service, id)
}

var (
	errClientClosed               = errors.New("QCOM client is closed")
	errRequestDispatchUnsupported = errors.New("QMI transport does not support ordered request dispatch")
)

// RequestDeadline returns the earlier of the context deadline and the request
// timeout. A non-positive timeout leaves an existing context deadline intact.
func RequestDeadline(ctx context.Context, timeout time.Duration) (time.Time, bool) {
	if deadline, ok := ctx.Deadline(); ok {
		if timeout <= 0 {
			return deadline, true
		}

		timeoutDeadline := time.Now().Add(timeout)
		if deadline.Before(timeoutDeadline) {
			return deadline, true
		}
		return timeoutDeadline, true
	}
	if timeout <= 0 {
		return time.Time{}, false
	}
	return time.Now().Add(timeout), true
}

func (c *Client) serviceClientID(ctx context.Context, service ServiceType) (uint8, error) {
	unlock, err := c.lockService(ctx, service)
	if err != nil {
		return 0, err
	}
	defer unlock()
	return c.serviceClientIDLocked(ctx, service)
}

func (c *Client) serviceClientIDLocked(ctx context.Context, service ServiceType) (uint8, error) {
	if transport, ok := c.transport.(transportClientIDProvider); ok {
		return c.transportClientIDLocked(ctx, transport, service)
	}

	boundService, serviceBound := boundQMIService(c.transport)
	if serviceBound {
		if boundService != service {
			return 0, fmt.Errorf("QMI transport is bound to service 0x%02X, want 0x%02X", boundService, service)
		}
		return 0, nil
	}

	if clientID := c.clientIDs[service]; clientID != 0 {
		if !c.revokedLocked(service, clientID) {
			return clientID, nil
		}
		c.invalidateClientIDLocked(service, clientID)
	}

	clientID, err := c.allocateServiceClientIDLocked(ctx, service)
	if err != nil {
		return 0, err
	}
	if c.clientIDs == nil {
		c.clientIDs = make(map[ServiceType]uint8)
	}
	c.clientIDs[service] = clientID
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	return clientID, nil
}

func (c *Client) transportClientIDLocked(
	ctx context.Context,
	transport transportClientIDProvider,
	service ServiceType,
) (uint8, error) {
	requestCtx, finish, err := c.beginRequest(ctx, true)
	if err != nil {
		return 0, err
	}
	defer finish()
	if _, ok := transport.(serviceBinder); ok {
		c.mu.Unlock()
		defer c.mu.Lock()
	}
	return transport.ClientID(requestCtx, service)
}

// A newly allocated CID can have the same numeric value as its predecessor.
// Discard the subscriptions and registrations owned by the old allocation.
func (c *Client) invalidateClientIDLocked(service ServiceType, cid uint8) bool {
	if cid == 0 || c.clientIDs[service] != cid || transportManagesClientIDs(c.transport) {
		return false
	}
	c.stopWatchesLocked(service)
	delete(c.clientIDs, service)
	c.forgetAllocatedClientIDLocked(service, cid)
	return true
}

func (c *Client) allocateServiceClientID(ctx context.Context, service ServiceType) (uint8, error) {
	unlock, err := c.lockService(ctx, service)
	if err != nil {
		return 0, err
	}
	defer unlock()
	return c.allocateServiceClientIDLocked(ctx, service)
}

// sessionServiceClientID returns a service endpoint suitable for a stateful
// session. QMUX sessions receive a dedicated CID that the session must
// release; QRTR sessions are identified by their service socket instead.
func (c *Client) sessionServiceClientID(ctx context.Context, service ServiceType) (uint8, bool, error) {
	unlock, err := c.lockService(ctx, service)
	if err != nil {
		return 0, false, err
	}
	defer unlock()
	if transportManagesClientIDs(c.transport) {
		clientID, err := c.serviceClientIDLocked(ctx, service)
		return clientID, false, err
	}
	clientID, err := c.allocateServiceClientIDLocked(ctx, service)
	return clientID, err == nil, err
}

func (c *Client) allocateServiceClientIDLocked(ctx context.Context, service ServiceType) (uint8, error) {
	if service > 0xff {
		return 0, fmt.Errorf("allocating QMI client ID: service 0x%X exceeds QMUX 8-bit limit", service)
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}

	// Do not let a modem recycle a dedicated session's numeric ID until
	// the owner has closed the stale session. Cached IDs have no such owner.
	for addr := range c.allocatedClientIDs {
		if addr.service != service || !c.revokedLocked(service, addr.clientID) {
			continue
		}
		if c.clientIDs[service] != addr.clientID {
			return 0, ErrClientIDRevoked
		}
		c.invalidateClientIDLocked(service, addr.clientID)
	}

	// CID allocation transfers ownership. Once started, settle the transaction
	// under a bounded internal timeout even if the caller goes away. The QMUX
	// transport treats a written-but-unanswered allocation as terminal so the
	// next direct core synchronizes the control point before allocating again.
	requestCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), clientIDRequestTimeout)
	defer cancel()
	values, err := (&ctl.GetClientIDRequest{QMISvcType: uint8(service)}).MarshalTLVs()
	if err != nil {
		return 0, err
	}
	resp, err := c.sendRequest(requestCtx, ctl.Service, 0, ctl.MessageGetClientID, values, clientIDRequestTimeout)
	if err != nil {
		return 0, err
	}
	if err := resultOK(resp); err != nil {
		return 0, err
	}

	var allocation ctl.GetClientIDResponse
	if err := allocation.UnmarshalTLVs(resp.TLVs); err != nil {
		return 0, fmt.Errorf("allocating QMI client ID: %w", err)
	}
	allocatedService := ServiceType(allocation.SvcClientID.QMISvcType)
	clientID := allocation.SvcClientID.ClientID
	if clientID == 0 || clientID == 0xff {
		return 0, fmt.Errorf("allocating QMI client ID: modem returned reserved client ID %d", clientID)
	}
	if allocatedService != service {
		mismatchErr := fmt.Errorf(
			"allocating QMI client ID: service mismatch: requested 0x%X, got 0x%X",
			service,
			allocatedService,
		)
		c.rememberAllocatedClientIDLocked(allocatedService, clientID)
		cleanupCtx, cancel := context.WithTimeout(context.Background(), clientIDRequestTimeout)
		defer cancel()
		if err := c.releaseServiceClientIDLocked(cleanupCtx, allocatedService, clientID); err != nil {
			return 0, errors.Join(mismatchErr, fmt.Errorf("releasing mismatched QMI client ID: %w", err))
		}
		return 0, mismatchErr
	}
	c.rememberAllocatedClientIDLocked(service, clientID)
	if !c.isOpenLocked() {
		return 0, errClientClosed
	}
	return clientID, nil
}

func (c *Client) releaseServiceClientID(ctx context.Context, service ServiceType, clientID uint8) error {
	unlock, err := c.lockService(ctx, service)
	if err != nil {
		return err
	}
	defer unlock()
	return c.releaseServiceClientIDLocked(ctx, service, clientID)
}

func (c *Client) releaseServiceClientIDLocked(ctx context.Context, service ServiceType, clientID uint8) error {
	if service > 0xff {
		return fmt.Errorf("releasing QMI client ID: service 0x%X exceeds QMUX 8-bit limit", service)
	}
	values, err := (&ctl.ReleaseClientIDRequest{SvcClientID: ctl.SvcClidType{QMISvcType: uint8(service), ClientID: clientID}}).MarshalTLVs()
	if err != nil {
		return err
	}
	resp, err := c.sendRequest(ctx, ctl.Service, 0, ctl.MessageReleaseClientID, values, DefaultRequestTimeout)
	if errors.Is(err, ErrClientIDRevoked) {
		c.forgetAllocatedClientIDLocked(service, clientID)
		return nil
	}
	if err != nil {
		return err
	}
	if err := resultOK(resp); err != nil && !errors.Is(err, QMIErrorInvalidClientID) {
		return err
	}
	c.forgetAllocatedClientIDLocked(service, clientID)
	return nil
}

func (c *Client) rememberAllocatedClientIDLocked(service ServiceType, clientID uint8) {
	if c.allocatedClientIDs == nil {
		c.allocatedClientIDs = make(map[allocatedClientID]struct{})
	}
	c.allocatedClientIDs[allocatedClientID{service: service, clientID: clientID}] = struct{}{}
}

func (c *Client) forgetAllocatedClientIDLocked(service ServiceType, clientID uint8) {
	delete(c.allocatedClientIDs, allocatedClientID{service: service, clientID: clientID})
}

// releaseServiceClientIDForCloseLocked bypasses normal lifecycle admission.
// Close owns c.mu exclusively and uses its own bounded cleanup context.
func (c *Client) releaseServiceClientIDForCloseLocked(
	ctx context.Context,
	service ServiceType,
	clientID uint8,
) error {
	if service > 0xff {
		return fmt.Errorf("releasing QMI client ID: service 0x%X exceeds QMUX 8-bit limit", service)
	}
	values, err := (&ctl.ReleaseClientIDRequest{SvcClientID: ctl.SvcClidType{QMISvcType: uint8(service), ClientID: clientID}}).MarshalTLVs()
	if err != nil {
		return err
	}
	resp, err := c.sendCloseRequest(ctx, ctl.Service, 0, ctl.MessageReleaseClientID, values, DefaultRequestTimeout)
	if errors.Is(err, ErrClientIDRevoked) {
		c.forgetAllocatedClientIDLocked(service, clientID)
		return nil
	}
	if err != nil {
		return err
	}
	err = resultOK(resp)
	if errors.Is(err, QMIErrorInvalidClientID) {
		return nil
	}
	return err
}

func (c *Client) requestService(
	ctx context.Context,
	service ServiceType,
	clientID uint8,
	id MessageID,
	tlvs tlv.TLVs,
) (Response, error) {
	return c.requestServiceWithTimeout(ctx, service, clientID, id, tlvs, DefaultRequestTimeout)
}

func (c *Client) requestServiceWithTimeout(
	ctx context.Context,
	service ServiceType,
	clientID uint8,
	id MessageID,
	tlvs tlv.TLVs,
	timeout time.Duration,
) (Response, error) {
	unlock, err := c.lockService(ctx, service)
	if err != nil {
		return Response{}, err
	}
	defer unlock()
	return c.sendRequest(ctx, service, clientID, id, tlvs, timeout)
}

type responseWaiter func() (Response, error)

type requestDispatcher interface {
	Dispatch(context.Context, Request) (func() (Response, error), error)
}

func requestDispatcherFor(transport Transport) (requestDispatcher, error) {
	dispatcher, ok := transport.(requestDispatcher)
	if !ok {
		return nil, errRequestDispatchUnsupported
	}
	return dispatcher, nil
}

func (c *Client) checkRequestDispatch(ctx context.Context) error {
	if err := c.mu.LockContext(ctx); err != nil {
		return err
	}
	defer c.mu.Unlock()
	if !c.isOpenLocked() {
		return errClientClosed
	}
	_, err := requestDispatcherFor(c.transport)
	return err
}

// dispatchWDSStarts writes the batch in order. Its WDS reservation covers all
// responses, while unrelated services can proceed once the batch is written.
func (c *Client) dispatchWDSStarts(ctx context.Context, requests []Request) ([]Response, []error, error) {
	unlock, err := c.lockService(ctx, wds.Service)
	if err != nil {
		return nil, nil, err
	}
	defer unlock()
	dispatcher, err := requestDispatcherFor(c.transport)
	if err != nil {
		return nil, nil, err
	}
	requestCtx, finish, err := c.beginRequest(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	defer finish()

	waiters := make([]responseWaiter, 0, len(requests))
	var dispatchErr error
	for i, request := range requests {
		request.TransactionID = c.nextTransactionID(request.Service)
		wait, err := dispatcher.Dispatch(requestCtx, request)
		if err != nil {
			dispatchErr = fmt.Errorf("dispatch request %d: %w", i, err)
			break
		}
		waiters = append(waiters, wait)
	}
	c.mu.Unlock()
	defer c.mu.Lock()
	responses, responseErrs := settleResponseWaiters(waiters)
	return responses, responseErrs, dispatchErr
}

func settleResponseWaiters(waiters []responseWaiter) ([]Response, []error) {
	responses := make([]Response, len(waiters))
	errs := make([]error, len(waiters))
	for i, wait := range waiters {
		responses[i], errs[i] = wait()
	}
	return responses, errs
}

// sendRequest assumes c.mu is held and c.transport is live.
func (c *Client) sendRequest(
	ctx context.Context,
	service ServiceType,
	clientID uint8,
	id MessageID,
	tlvs tlv.TLVs,
	timeout time.Duration,
) (Response, error) {
	return c.doRequest(ctx, Request{
		Service:       service,
		ClientID:      clientID,
		TransactionID: c.nextTransactionID(service),
		MessageID:     id,
		Timeout:       timeout,
		TLVs:          tlvs,
	})
}

// doRequest assumes c.mu is held and c.transport is live.
func (c *Client) doRequest(ctx context.Context, req Request) (Response, error) {
	return c.doRequestOn(ctx, req, nil)
}

func (c *Client) doRequestOn(ctx context.Context, req Request, socket ServiceEndpoint) (Response, error) {
	cancelOnClose := req.Service != ctl.Service || req.MessageID != ctl.MessageGetClientID
	requestCtx, finish, err := c.beginRequest(ctx, cancelOnClose)
	if err != nil {
		return Response{}, err
	}
	defer finish()
	return c.transactLocked(requestCtx, req, socket)
}

// The service reservation pins the CID or QRTR socket across the wait. CTL
// ownership changes and synchronous-only transports finish under mu.
func (c *Client) transactLocked(ctx context.Context, req Request, socket ServiceEndpoint) (Response, error) {
	if req.Service != ctl.Service {
		if _, ok := c.transport.(serviceBinder); ok {
			do := c.transport.Do
			if socket != nil {
				do = socket.Do
			}
			c.mu.Unlock()
			defer c.mu.Lock()
			return do(ctx, req)
		}
		if dispatcher, ok := c.transport.(requestDispatcher); ok {
			wait, err := dispatcher.Dispatch(ctx, req)
			if err != nil {
				return Response{}, err
			}
			c.mu.Unlock()
			defer c.mu.Lock()
			return wait()
		}
	}
	return c.transport.Do(ctx, req)
}

// sendCloseRequest is reserved for Close after it has canceled normal work and
// acquired c.mu. Its context is independent from the canceled client lifecycle.
func (c *Client) sendCloseRequest(
	ctx context.Context,
	service ServiceType,
	clientID uint8,
	id MessageID,
	tlvs tlv.TLVs,
	timeout time.Duration,
) (Response, error) {
	return c.transport.Do(ctx, Request{
		Service:       service,
		ClientID:      clientID,
		TransactionID: c.nextTransactionID(service),
		MessageID:     id,
		Timeout:       timeout,
		TLVs:          tlvs,
	})
}

func boolByte(v bool) byte {
	if v {
		return 1
	}
	return 0
}
