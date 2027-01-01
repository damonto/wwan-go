package mbim

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/damonto/wwan-go/internal/devicepath"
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

type deviceSessions struct {
	key   string
	refs  int
	gate  chan struct{}
	mu    sync.Mutex
	slots map[uint32]sessionSlot
}

type sessionSlot struct {
	owner *Backend
	kind  sessionKind
}

var deviceSessionPools = struct {
	sync.Mutex
	byPath map[string]*deviceSessions
}{byPath: make(map[string]*deviceSessions)}

func sessionsForDevice(path string) *deviceSessions {
	path = devicepath.Key(path)
	deviceSessionPools.Lock()
	defer deviceSessionPools.Unlock()
	if pool := deviceSessionPools.byPath[path]; pool != nil {
		pool.refs++
		return pool
	}
	pool := &deviceSessions{key: path, refs: 1, gate: make(chan struct{}, 1), slots: make(map[uint32]sessionSlot)}
	if path != "" {
		deviceSessionPools.byPath[path] = pool
	}
	return pool
}

func (pool *deviceSessions) detach() {
	deviceSessionPools.Lock()
	defer deviceSessionPools.Unlock()
	pool.refs--
	if pool.refs == 0 {
		delete(deviceSessionPools.byPath, pool.key)
	}
}

func (pool *deviceSessions) lockAllocation(ctx context.Context) error {
	select {
	case pool.gate <- struct{}{}:
		if err := ctx.Err(); err != nil {
			<-pool.gate
			return err
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (pool *deviceSessions) slot(id uint32) sessionSlot {
	pool.mu.Lock()
	defer pool.mu.Unlock()
	return pool.slots[id]
}

func (b *Backend) reserveSession(ctx context.Context, client sessionControl, requested *uint32, kind sessionKind) (uint32, error) {
	if b.sessionCtx.Err() != nil {
		return 0, contract.ErrClosed
	}
	pool := b.allocation
	if err := pool.lockAllocation(ctx); err != nil {
		return 0, err
	}
	defer func() { <-pool.gate }()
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
	for id := start; id < end; id++ {
		if pool.slot(id).owner != nil {
			continue
		}
		info, err := querySession(ctx, client, id)
		if err != nil {
			return 0, fmt.Errorf("querying session %d before allocation: %w", id, err)
		}
		if sessionActive(info) {
			continue
		}
		pool.mu.Lock()
		defer pool.mu.Unlock()
		if b.sessionCtx.Err() != nil {
			return 0, contract.ErrClosed
		}
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		pool.slots[id] = sessionSlot{owner: b, kind: kind}
		return id, nil
	}
	if requested != nil {
		return 0, fmt.Errorf("allocating session: ID %d is already in use", *requested)
	}
	return 0, errors.New("allocating session: no free session IDs")
}

// RecoverInternetSession deactivates the specified Internet session left by
// a previous owner. The caller must establish that the session is abandoned.
func (b *Backend) RecoverInternetSession(ctx context.Context, id uint32) error {
	ctx, finish, err := b.beginSessionOpen(ctx)
	if err != nil {
		return err
	}
	defer finish()
	return b.recoverInternetSession(ctx, b.client, id)
}

func (b *Backend) recoverInternetSession(ctx context.Context, client sessionControl, id uint32) error {
	pool := b.allocation
	if err := pool.lockAllocation(ctx); err != nil {
		return err
	}
	defer func() { <-pool.gate }()
	slot := pool.slot(id)
	if slot.owner != nil {
		return fmt.Errorf("recovering session %d: ID is in use", id)
	}
	info, err := querySession(ctx, client, id)
	if err != nil {
		return fmt.Errorf("querying session %d before recovery: %w", id, err)
	}
	if !sessionActive(info) {
		return nil
	}
	if slot.kind == imsSession || info.ContextType != mbimproto.ContextTypeInternet {
		return fmt.Errorf("recovering session %d: not an abandoned Internet context", id)
	}
	return disconnectInternetSession(ctx, client, id)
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
	if err == nil && info.SessionID != mbimproto.SessionID(id) {
		return mbimproto.ConnectInfo{}, fmt.Errorf("modem returned session ID %d", info.SessionID)
	}
	return info, err
}

func sessionActive(info mbimproto.ConnectInfo) bool {
	return info.ActivationState != mbimproto.ActivationStateUnknown &&
		info.ActivationState != mbimproto.ActivationStateDeactivated
}

func (b *Backend) trackSession(ctx context.Context, id uint32, session io.Closer) error {
	b.sessionMu.Lock()
	defer b.sessionMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if b.sessionCtx.Err() != nil {
		return contract.ErrClosed
	}
	b.sessions[id] = session
	return nil
}

func (b *Backend) releaseSession(id uint32) {
	pool := b.allocation
	pool.mu.Lock()
	defer pool.mu.Unlock()
	slot := pool.slots[id]
	if slot.owner != b {
		return
	}
	b.sessionMu.Lock()
	delete(b.sessions, id)
	b.sessionMu.Unlock()
	if slot.kind == imsSession {
		// A modem can misreport an active IMS context as Internet after close.
		pool.slots[id] = sessionSlot{kind: imsSession}
	} else {
		delete(pool.slots, id)
	}
}
