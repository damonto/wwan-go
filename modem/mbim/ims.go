package mbim

import (
	"context"
	"errors"
	"sync"

	mbimproto "github.com/damonto/wwan-go/mbim"
	"github.com/damonto/wwan-go/modem/contract"
)

type imsPDN interface {
	Info() mbimproto.IMSPDNInfo
	Close() error
}

// IMSPDNSession is an IMS data session owned by the MBIM backend. Close
// disconnects it and releases its ID. Closing the backend also closes it.
type IMSPDNSession struct {
	backend *Backend
	pdn     imsPDN
	id      uint32

	closeOnce sync.Once
	closeErr  error
}

// Info returns a copy of the IMS data session's connection parameters.
func (s *IMSPDNSession) Info() mbimproto.IMSPDNInfo { return s.pdn.Info() }

// Close disconnects the IMS data session. Repeated calls return the same result.
func (s *IMSPDNSession) Close() error {
	s.closeOnce.Do(func() {
		s.closeErr = s.pdn.Close()
		s.backend.releaseIMSSession(s.id)
	})
	return s.closeErr
}

// OpenIMSPDN opens an IMS data session using the same ID allocator as Internet
// bearers. An unspecified ID selects the first available nonzero ID.
func (b *Backend) OpenIMSPDN(ctx context.Context, cfg mbimproto.IMSPDNConfig) (*IMSPDNSession, error) {
	return b.openIMSPDN(ctx, b.client, func(ctx context.Context, cfg mbimproto.IMSPDNConfig) (imsPDN, error) {
		return b.client.OpenIMSPDN(ctx, cfg)
	}, cfg)
}

func (b *Backend) openIMSPDN(ctx context.Context, client sessionControl, open func(context.Context, mbimproto.IMSPDNConfig) (imsPDN, error), cfg mbimproto.IMSPDNConfig) (*IMSPDNSession, error) {
	var requested *uint32
	if cfg.SessionIDSet || cfg.SessionID != 0 {
		id := uint32(cfg.SessionID)
		requested = &id
	}
	ctx, stop := b.sessionContext(ctx)
	defer stop()

	b.sessionMu.Lock()
	id, err := b.reserveSessionLocked(ctx, client, requested, true)
	if err != nil {
		b.sessionMu.Unlock()
		return nil, err
	}
	b.imsOpenWG.Add(1)
	b.sessionMu.Unlock()
	defer b.imsOpenWG.Done()

	cfg.SessionID, cfg.SessionIDSet = mbimproto.SessionID(id), true
	pdn, err := open(ctx, cfg)
	b.sessionMu.Lock()
	if err == nil {
		err = ctx.Err()
	}
	if err == nil && b.sessionCtx.Err() != nil {
		err = contract.ErrClosed
	}
	if err == nil {
		session := &IMSPDNSession{backend: b, pdn: pdn, id: id}
		if b.imsSessions == nil {
			b.imsSessions = make(map[uint32]*IMSPDNSession)
		}
		b.imsSessions[id] = session
		b.sessionMu.Unlock()
		return session, nil
	}
	b.sessionMu.Unlock()
	if pdn != nil {
		err = errors.Join(err, pdn.Close())
	}
	b.releaseIMSSession(id)
	return nil, err
}

func (b *Backend) releaseIMSSession(id uint32) {
	b.sessionMu.Lock()
	b.slots[id] = sessionFormerIMS
	delete(b.imsSessions, id)
	b.sessionMu.Unlock()
}
