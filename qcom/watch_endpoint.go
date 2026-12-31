package qcom

import (
	"context"
	"errors"

	"github.com/damonto/wwan-go/qcom/idl/wds"
	"github.com/damonto/wwan-go/qcom/tlv"
)

// Each allocation owns its registrations, even when the modem recycles a CID.
// Client.mu protects the endpoint map. Registration changes take mu first,
// then Client.mu only for I/O. Invalidation never takes the registration lock.
type watchEndpoint struct {
	client *Client
	serviceBinding
	lifetime context.Context
	stop     context.CancelFunc

	mu       contextMutex
	refs     map[MessageID]int
	profiles map[wds.ProfileEventRegisterType]int
	masks    map[uint64]int
	baseMask uint64
	refresh  bool
}

func (c *Client) stopWatchesLocked(service ServiceType) {
	if ep := c.watches[service]; ep != nil {
		delete(c.watches, service)
		ep.stop()
	}
}

func (c *Client) watchEndpoint(ctx context.Context, service ServiceType) (*watchEndpoint, error) {
	if err := c.mu.LockContext(ctx); err != nil {
		return nil, err
	}
	defer c.mu.Unlock()
	if !c.isOpenLocked() {
		return nil, errClientClosed
	}
	binding, err := c.bindLocked(ctx, service)
	if err != nil {
		return nil, err
	}
	if ep := c.watches[service]; ep != nil {
		if ep.cid == binding.cid && (ep.socket == nil || ep.socket.Done() == binding.socket.Done()) {
			return ep, nil
		}
		c.stopWatchesLocked(service)
	}
	if c.watches == nil {
		c.watches = make(map[ServiceType]*watchEndpoint)
	}
	ep := &watchEndpoint{client: c, serviceBinding: binding, refs: make(map[MessageID]int)}
	ep.lifetime, ep.stop = context.WithCancel(context.Background())
	if ep.socket != nil {
		go func() {
			select {
			case <-ep.socket.Done():
				ep.stop()
			case <-ep.lifetime.Done():
			}
		}()
	}
	c.watches[service] = ep
	return ep, nil
}

func (ep *watchEndpoint) send(ctx context.Context, id MessageID, values tlv.TLVs) error {
	c := ep.client
	if err := c.mu.LockContext(ctx); err != nil {
		return err
	}
	defer c.mu.Unlock()
	if !c.isOpenLocked() {
		return errClientClosed
	}
	if c.watches[ep.service] != ep || c.revokedLocked(ep.service, ep.cid) {
		return ErrClientIDRevoked
	}
	if ep.socket != nil {
		select {
		case <-ep.socket.Done():
			return errClientClosed
		default:
		}
	}
	_, err, rejected := c.exchangeLocked(ctx, ep.serviceBinding, Request{Service: ep.service, MessageID: id, TLVs: values})
	if rejected {
		return &watchRegistrationRejected{err}
	}
	return err
}

// Only a rejection reported by exchangeLocked permits a registration retry.
type watchRegistrationRejected struct{ error }

func (e *watchRegistrationRejected) Unwrap() error { return e.error }

func registerCommand[R tlvUnmarshaler](ctx context.Context, ep *watchEndpoint, m Command[R]) error {
	req, err := NewRequest(m)
	if err != nil {
		return err
	}
	if req.Service != ep.service {
		return errors.New("QMI registration service mismatch")
	}
	return ep.send(ctx, req.MessageID, req.TLVs)
}

// A registration updates the modem and local counts under watchEndpoint.mu.
// Failed activation must leave the previous state intact.
type registration func(context.Context, *watchEndpoint, bool) error

type watchStreams struct {
	endpoint *watchEndpoint
	inputs   []<-chan Indication
	release  func()
}

func (c *Client) startWatch(ctx context.Context, service ServiceType, reg registration, ids ...MessageID) (context.Context, watchStreams, error) {
	tr, err := c.indicationTransportContext(ctx)
	if err != nil {
		return nil, watchStreams{}, err
	}
	for attempt := 0; ; attempt++ {
		ep, err := c.watchEndpoint(ctx, service)
		if err != nil {
			return nil, watchStreams{}, err
		}
		watchCtx, streams, err := ep.subscribe(ctx, tr, reg, ids)
		if _, rejected := errors.AsType[*watchRegistrationRejected](err); attempt == 0 && rejected && ctx.Err() == nil {
			continue
		}
		return watchCtx, streams, err
	}
}

func (ep *watchEndpoint) subscribe(ctx context.Context, tr IndicationTransport, reg registration, ids []MessageID) (context.Context, watchStreams, error) {
	if err := ep.mu.LockContext(ctx); err != nil {
		return nil, watchStreams{}, err
	}
	defer ep.mu.Unlock()
	if ep.lifetime.Err() != nil {
		return nil, watchStreams{}, ErrClientIDRevoked
	}
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(ep.lifetime, cancel)
	detach := func() {
		stop()
		cancel()
	}
	inputs := make([]<-chan Indication, len(ids))
	for i, id := range ids {
		ch, err := ep.indications(ctx, tr, id)
		if err != nil {
			detach()
			return nil, watchStreams{}, err
		}
		inputs[i] = ch
	}
	if reg != nil {
		if err := reg(ctx, ep, true); err != nil {
			detach()
			return nil, watchStreams{}, err
		}
	}
	release := func() {
		detach()
		if reg == nil || ep.lifetime.Err() != nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), monitorCleanupTimeout)
		defer cancel()
		ep.mu.Lock()
		defer ep.mu.Unlock()
		// Local counts must be released even when remote cleanup times out.
		_ = reg(ctx, ep, false)
	}
	return ctx, watchStreams{endpoint: ep, inputs: inputs, release: release}, nil
}
