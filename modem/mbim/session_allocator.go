package mbim

import (
	"context"
	"errors"
	"fmt"
	"maps"

	mbimproto "github.com/damonto/wwan-go/mbim"
	"github.com/damonto/wwan-go/modem/contract"
)

// beginSessionOpen keeps the client available for rollback during shutdown.
// Registration and the shutdown snapshot are serialized by sessionMu.
func (b *Backend) beginSessionOpen(ctx context.Context) (context.Context, func(), error) {
	b.sessionMu.Lock()
	defer b.sessionMu.Unlock()
	if b.sessionCtx.Err() != nil {
		return nil, nil, contract.ErrClosed
	}
	b.sessionOpenWG.Add(1)
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(b.sessionCtx, cancel)
	return ctx, func() {
		stop()
		cancel()
		b.sessionOpenWG.Done()
	}, nil
}

type sessionControl interface {
	DeviceCaps(context.Context) (mbimproto.DeviceCapsInfo, error)
	QueryConnect(context.Context, mbimproto.SessionID) (mbimproto.ConnectInfo, error)
	SetConnect(context.Context, mbimproto.ConnectConfig) (mbimproto.ConnectInfo, error)
}

type sessionKind uint8

const (
	internetSession sessionKind = iota
	imsSession
)

type sessionSlot uint8

const (
	sessionReserved sessionSlot = iota + 1
	// A former IMS slot still needs a modem query before reuse. Keep it
	// outside Internet recovery even if a modem reports it as Internet.
	sessionFormerIMS
)

// reserveSession serializes selection and first-use recovery. Releases can
// proceed during device I/O. A slot released after the snapshot is skipped
// until the next allocation, so it cannot be mistaken for a stale session.
func (b *Backend) reserveSession(ctx context.Context, client sessionControl, requested *uint32, kind sessionKind) (uint32, error) {
	if b.sessionCtx.Err() != nil {
		return 0, contract.ErrClosed
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	select {
	case b.allocationGate <- struct{}{}:
		defer func() { <-b.allocationGate }()
	case <-ctx.Done():
		return 0, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	var minimum uint32
	if kind == imsSession {
		minimum = 1 // IMS must have its own nonzero session ID.
	}
	caps, err := client.DeviceCaps(ctx)
	if err != nil {
		return 0, fmt.Errorf("allocating session: %w", err)
	}
	maximum := max(caps.MaxSessions, 1)
	if requested != nil && (*requested < minimum || *requested >= maximum) {
		return 0, fmt.Errorf("allocating session: ID %d is outside [%d, %d)", *requested, minimum, maximum)
	}
	if minimum >= maximum {
		return 0, fmt.Errorf("allocating session: no supported ID at or above %d", minimum)
	}

	start, end := minimum, maximum
	if requested != nil {
		start, end = *requested, *requested+1
	}
	b.sessionMu.Lock()
	slots := maps.Clone(b.slots)
	b.sessionMu.Unlock()
	if kind == internetSession && !b.internetSessionsPrepared {
		if err := cleanupStaleInternetSessions(ctx, client, start, end, slots); err != nil {
			return 0, fmt.Errorf("preparing data sessions: %w", err)
		}
		b.internetSessionsPrepared = true
	}

	for id := start; id < end; id++ {
		if slots[id] == sessionReserved {
			continue
		}
		info, err := querySession(ctx, client, id)
		if err != nil {
			return 0, fmt.Errorf("querying session %d before allocation: %w", id, err)
		}
		if sessionActive(info) {
			continue
		}
		b.sessionMu.Lock()
		defer b.sessionMu.Unlock()
		if b.sessionCtx.Err() != nil {
			return 0, contract.ErrClosed
		}
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		if b.slots == nil {
			b.slots = make(map[uint32]sessionSlot)
		}
		b.slots[id] = sessionReserved
		return id, nil
	}
	if requested != nil {
		return 0, fmt.Errorf("allocating session: ID %d is already in use", *requested)
	}
	return 0, errors.New("allocating session: no free session IDs")
}

func cleanupStaleInternetSessions(ctx context.Context, client sessionControl, start, end uint32, slots map[uint32]sessionSlot) error {
	for id := start; id < end; id++ {
		if slots[id] != 0 {
			continue
		}
		info, err := querySession(ctx, client, id)
		if err != nil {
			return fmt.Errorf("querying session %d before first connection: %w", id, err)
		}
		// An IMS or other PDN can belong to the modem or another client.
		if info.ContextType != mbimproto.ContextTypeInternet || !sessionActive(info) {
			continue
		}
		if err := disconnectInternetSession(ctx, client, id); err != nil {
			return fmt.Errorf("cleaning stale Internet session: %w", err)
		}
	}
	return nil
}

func disconnectInternetSession(ctx context.Context, client sessionControl, id uint32) error {
	_, err := client.SetConnect(ctx, mbimproto.ConnectConfig{
		SessionID:         mbimproto.SessionID(id),
		ActivationCommand: mbimproto.ActivationCommandDeactivate,
		ContextType:       mbimproto.ContextTypeInternet,
	})
	if err != nil && !errors.Is(err, mbimproto.StatusContextNotActivated) {
		return fmt.Errorf("disconnecting Internet session %d: %w", id, err)
	}
	return nil
}

func querySession(ctx context.Context, client sessionControl, id uint32) (mbimproto.ConnectInfo, error) {
	info, err := client.QueryConnect(ctx, mbimproto.SessionID(id))
	if errors.Is(err, mbimproto.StatusContextNotActivated) {
		return mbimproto.ConnectInfo{}, nil
	}
	return info, err
}

func sessionActive(info mbimproto.ConnectInfo) bool {
	return info.ActivationState != mbimproto.ActivationStateUnknown &&
		info.ActivationState != mbimproto.ActivationStateDeactivated
}

func (b *Backend) releaseSession(id uint32) {
	b.sessionMu.Lock()
	delete(b.slots, id)
	b.sessionMu.Unlock()
}

func (b *Backend) releaseIMSSession(id uint32) {
	b.sessionMu.Lock()
	b.slots[id] = sessionFormerIMS
	delete(b.imsSessions, id)
	b.sessionMu.Unlock()
}
