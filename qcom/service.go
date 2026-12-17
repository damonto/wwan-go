package qcom

import (
	"context"
	"errors"

	"github.com/damonto/wwan-go/qcom/idl/ctl"
	"github.com/damonto/wwan-go/qcom/tlv"
)

// Exchange sends one low-level request on the client's cached service endpoint.
// It returns the response even on a QMI result error so callers can decode
// service-specific diagnostics. It never replays a request. Callers own any
// service state they change, including sessions and event registrations.
// CTL client ID allocation and release are reserved for Client itself.
func (c *Client) Exchange(ctx context.Context, service ServiceType, id MessageID, values tlv.TLVs) (Response, error) {
	resp, _, err := c.exchange(ctx, Request{Service: service, MessageID: id, TLVs: values}, nil, false)
	return resp, err
}

// ExchangeWithIndications subscribes before sending on the same client ID.
// The caller must cancel ctx when finished, including on failure. The stream
// may contain indications for other operations on the same endpoint.
func (c *Client) ExchangeWithIndications(ctx context.Context, service ServiceType, id MessageID, values tlv.TLVs, indication MessageID) (Response, <-chan Indication, error) {
	return c.exchange(ctx, Request{Service: service, MessageID: id, TLVs: values}, &indication, false)
}

// ServiceEndpoint represents a specific service socket on transports such
// as QRTR. Done closes when this socket is lost. The transport owns it.
type ServiceEndpoint interface {
	Do(context.Context, Request) (Response, error)
	Indications(context.Context, MessageID) (<-chan Indication, error)
	Done() <-chan struct{}
}

type serviceBinder interface {
	BindService(context.Context, ServiceType) (ServiceEndpoint, error)
}

// QMUX routes by service and CID. QRTR routes by socket, even when all CIDs
// are zero. Never rediscover a socket between subscription and transmission.
type serviceBinding struct {
	service ServiceType
	cid     uint8
	socket  ServiceEndpoint
}

func (c *Client) bindLocked(ctx context.Context, service ServiceType) (serviceBinding, error) {
	b := serviceBinding{service: service}
	if service == ctl.Service {
		return b, nil
	}
	if tr, ok := c.transport.(serviceBinder); ok {
		ctx, finish, err := c.beginRequest(ctx, true)
		if err != nil {
			return b, err
		}
		defer finish()
		b.socket, err = tr.BindService(ctx, service)
		return b, err
	}
	var err error
	b.cid, err = c.serviceClientIDLocked(ctx, service)
	return b, err
}

func (b serviceBinding) indications(ctx context.Context, tr Transport, id MessageID) (<-chan Indication, error) {
	if b.socket != nil {
		return b.socket.Indications(ctx, id)
	}
	stream, ok := tr.(IndicationTransport)
	if !ok {
		return nil, errors.New("QMI transport does not support indications")
	}
	return stream.Indications(ctx, b.service, b.cid, id)
}

func (c *Client) exchange(ctx context.Context, req Request, indication *MessageID, retry bool) (Response, <-chan Indication, error) {
	if req.Service == ctl.Service && (req.MessageID == ctl.MessageGetClientID || req.MessageID == ctl.MessageReleaseClientID) {
		return Response{}, nil, errors.New("QMI client IDs are managed by Client")
	}
	if err := c.mu.LockContext(ctx); err != nil {
		return Response{}, nil, err
	}
	defer c.mu.Unlock()
	if !c.isOpenLocked() {
		return Response{}, nil, errClientClosed
	}
	var stale error
	for {
		binding, err := c.bindLocked(ctx, req.Service)
		if err != nil {
			if stale != nil {
				err = errors.Join(stale, err)
			}
			return Response{}, nil, err
		}
		var input <-chan Indication
		var cancel context.CancelFunc
		if indication != nil {
			input, cancel, err = binding.subscribe(ctx, c.transport, *indication)
			if err != nil {
				return Response{}, nil, err
			}
		}
		resp, err, rejected := c.exchangeLocked(ctx, binding, req)
		if !retry || !rejected || stale != nil {
			return resp, input, err
		}
		if cancel != nil {
			cancel()
		}
		stale = err
	}
}

// The caller's context owns a successful stream. On retry, stop only the
// rejected attempt before another allocation can reuse its numeric CID.
func (b serviceBinding) subscribe(ctx context.Context, tr Transport, id MessageID) (<-chan Indication, context.CancelFunc, error) {
	ctx, cancel := context.WithCancel(ctx)
	input, err := b.indications(ctx, tr, id)
	if err != nil {
		cancel()
		return nil, nil, err
	}
	return input, cancel, nil
}

// Only an explicit negative result makes retry safe. A revocation may have
// interrupted a successful operation before its response arrived.
func (c *Client) exchangeLocked(ctx context.Context, b serviceBinding, req Request) (Response, error, bool) {
	req.ClientID = b.cid
	req.TransactionID = c.nextTransactionID(b.service)
	if req.Timeout == 0 {
		req.Timeout = DefaultRequestTimeout
	}
	do := c.transport.Do
	if b.socket != nil {
		do = b.socket.Do
	}
	resp, err := c.doRequestOn(ctx, req, do)
	if err != nil {
		if errors.Is(err, ErrClientIDRevoked) {
			c.invalidateClientIDLocked(b.service, b.cid)
		}
		return Response{}, err, false
	}
	err = resultOK(resp)
	rejected := errors.Is(err, QMIErrorInvalidClientID) && c.invalidateClientIDLocked(b.service, b.cid)
	return resp, err, rejected
}

// ServiceIndications subscribes locally on the same endpoint used by Exchange.
// Cancel ctx to unsubscribe. No modem event registration is changed.
func (c *Client) ServiceIndications(ctx context.Context, service ServiceType, id MessageID) (<-chan Indication, error) {
	tr, err := c.indicationTransportContext(ctx)
	if err != nil {
		return nil, err
	}
	var cid uint8
	if service != ctl.Service {
		cid, err = c.serviceClientID(ctx, service)
		if err != nil {
			return nil, err
		}
	}
	return tr.Indications(ctx, service, cid, id)
}

// operationResult waits for a single untagged result sharing the command ID.
// Callers serialize operations on the service until this returns.
func (c *Client) operationResult(ctx context.Context, req Request) (tlv.TLVs, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	_, events, err := c.ExchangeWithIndications(ctx, req.Service, req.MessageID, req.TLVs, req.MessageID)
	if err != nil {
		return nil, err
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-c.closingSignal():
		return nil, errClientClosed
	case event, ok := <-events:
		if !ok {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			return nil, errors.New("QMI operation result stream closed")
		}
		return event.TLVs, nil
	}
}
