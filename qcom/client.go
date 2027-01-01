package qcom

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/damonto/wwan-go/qcom/idl/ctl"
)

const (
	DefaultRequestTimeout  = 30 * time.Second
	defaultCloseTimeout    = 5 * time.Second
	clientIDRequestTimeout = 10 * time.Second
)

// A QMUX proxy can retain an unanswered service request after its peer closes.
// Reconnecting clients may receive the same CID. Advance the wire transaction
// sequence across those clients so a new request cannot immediately reuse it.
var proxyServiceTransactions [256]atomic.Uint32

// Client owns a QMI transport and every QMUX client ID allocated through it.
// Closing Client invalidates any stateful session created from it.
type Client struct {
	// mu protects endpoint ownership and transaction IDs. A service stays
	// reserved while a multiplexed transport waits outside this lock.
	mu                 contextMutex
	activeServices     map[ServiceType]chan struct{}
	transport          Transport
	clientIDs          map[ServiceType]uint8
	allocatedClientIDs map[allocatedClientID]struct{}
	watches            map[ServiceType]*watchEndpoint
	catService         ServiceType
	txn                uint16
	ctlTxn             uint8
	closed             bool

	lifecycleMu sync.Mutex
	lifetime    context.Context
	cancel      context.CancelFunc
	requests    sync.WaitGroup
	closeOnce   sync.Once
	closeErr    error

	slot        uint8
	logicalSlot atomic.Uint32

	// Each multi-message operation serializes only its own service flow.
	wdsAttachMu   contextMutex
	pdcMu         contextMutex
	pdcToken      uint32
	ddsMu         contextMutex
	locMu         contextMutex
	uimDownloadMu sync.Mutex
	uimHTTPMu     sync.Mutex
	eapMu         sync.Mutex
}

type allocatedClientID struct {
	service  ServiceType
	clientID uint8
}

// Option configures a Client.
type Option func(*config)

type config struct {
	slot uint8
}

type serviceBoundTransport interface {
	QMIService() ServiceType
}

// transportClientIDProvider is implemented by transports, such as QRTR,
// where the transport endpoint itself identifies the QMI client. Calling
// ClientID may also establish the service endpoint.
type transportClientIDProvider interface {
	ClientID(ctx context.Context, service ServiceType) (uint8, error)
}

type terminalErrorTransport interface {
	TerminalError() error
}

// WithSlot selects the physical UICC slot used by UIM and CAT operations.
func WithSlot(slot uint8) Option {
	return func(c *config) {
		c.slot = slot
	}
}

// NewClient creates a QCOM QMI client. Service client IDs are allocated on
// first use and released by Close.
func NewClient(transport Transport, opts ...Option) (*Client, error) {
	if transport == nil {
		return nil, errors.New("creating QCOM client: transport is nil")
	}

	cfg := config{slot: 1}
	for _, opt := range opts {
		opt(&cfg)
	}
	if cfg.slot < 1 || cfg.slot > 5 {
		return nil, fmt.Errorf("creating QCOM client: slot %d is out of range", cfg.slot)
	}

	return &Client{
		transport: transport,
		slot:      cfg.slot,
	}, nil
}

// Close cancels in-flight work, releases allocated QMUX client IDs, and closes the
// transport. It is safe to call more than once.
func (c *Client) Close() error {
	c.closeOnce.Do(func() {
		c.startClose()
		c.requests.Wait()
		c.mu.Lock()
		defer c.mu.Unlock()

		if c.transport != nil {
			ctx, cancel := context.WithTimeout(context.Background(), defaultCloseTimeout)
			defer cancel()
			releaseErr := c.releaseClientIDs(ctx)
			c.closeErr = errors.Join(releaseErr, c.transport.Close())
		}
		for service := range c.watches {
			c.stopWatchesLocked(service)
		}
		c.transport = nil
		c.clientIDs = nil
		c.allocatedClientIDs = nil
		c.catService = 0
		c.closed = true
	})
	return c.closeErr
}

// releaseClientIDs requires c.mu and a live transport. Remote cleanup failures
// must not prevent Close from releasing the local transport.
func (c *Client) releaseClientIDs(ctx context.Context) error {
	if transportManagesClientIDs(c.transport) || transportTerminalError(c.transport) != nil {
		return nil
	}
	allocated := make(map[allocatedClientID]struct{}, len(c.allocatedClientIDs)+len(c.clientIDs))
	maps.Copy(allocated, c.allocatedClientIDs)
	for service, clientID := range c.clientIDs {
		allocated[allocatedClientID{service: service, clientID: clientID}] = struct{}{}
	}
	clientIDs := slices.Collect(maps.Keys(allocated))
	slices.SortFunc(clientIDs, func(a, b allocatedClientID) int {
		if a.service != b.service {
			return int(a.service) - int(b.service)
		}
		return int(a.clientID) - int(b.clientID)
	})
	var result error
	for _, allocated := range clientIDs {
		if transportTerminalError(c.transport) != nil {
			break
		}
		if err := ctx.Err(); err != nil {
			return errors.Join(result, fmt.Errorf("release remaining QMI client IDs: %w", err))
		}
		err := c.releaseServiceClientIDForCloseLocked(ctx, allocated.service, allocated.clientID)
		if err == nil {
			continue
		}
		if transportTerminalError(c.transport) != nil {
			break
		}
		result = errors.Join(result, fmt.Errorf("release QMI client ID (service=%#x, client_id=%d): %w", allocated.service, allocated.clientID, err))
		// The same expired budget must not produce a timeout for every ID.
		if ctx.Err() != nil {
			break
		}
	}
	return result
}

func (c *Client) lifetimeLocked() context.Context {
	if c.lifetime == nil {
		c.lifetime, c.cancel = context.WithCancel(context.Background())
	}
	return c.lifetime
}

func (c *Client) lifetimeContext() context.Context {
	c.lifecycleMu.Lock()
	defer c.lifecycleMu.Unlock()
	return c.lifetimeLocked()
}

func subscriptionContext(parent, lifetime context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(parent)
	stopOnClose := context.AfterFunc(lifetime, cancel)
	context.AfterFunc(ctx, func() { stopOnClose() })
	return ctx, cancel
}

// A closed transport unblocks readers but cannot unblock a watcher that
// has already read an indication and is waiting for a slow consumer.
func sendWatch[T any](ctx context.Context, c *Client, out chan<- T, value T) bool {
	select {
	case out <- value:
		return true
	case <-ctx.Done():
	case <-c.lifetimeContext().Done():
	}
	return false
}

func (c *Client) startClose() {
	c.lifecycleMu.Lock()
	defer c.lifecycleMu.Unlock()
	c.lifetimeLocked()
	c.cancel()
}

// isOpenLocked reports whether callers may start transport work. c.mu must be
// held so transport and closed are read consistently with Close.
func (c *Client) isOpenLocked() bool {
	return !c.closed && c.transport != nil && c.lifetimeContext().Err() == nil
}

// Close drains admitted transport calls before releasing client IDs.
func (c *Client) admitRequest() (context.Context, error) {
	c.lifecycleMu.Lock()
	defer c.lifecycleMu.Unlock()
	lifetime := c.lifetimeLocked()
	if lifetime.Err() != nil {
		return nil, errClientClosed
	}
	c.requests.Add(1)
	return lifetime, nil
}

func (c *Client) beginRequest(ctx context.Context, cancelOnClose bool) (context.Context, func(), error) {
	lifetime, err := c.admitRequest()
	if err != nil {
		return nil, nil, err
	}
	if !cancelOnClose {
		return ctx, c.requests.Done, nil
	}
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(lifetime, cancel)
	return ctx, func() {
		stop()
		cancel()
		c.requests.Done()
	}, nil
}

func boundQMIService(transport Transport) (ServiceType, bool) {
	bound, ok := transport.(serviceBoundTransport)
	if !ok {
		return 0, false
	}
	return bound.QMIService(), true
}

func transportManagesClientIDs(transport Transport) bool {
	if _, ok := transport.(transportClientIDProvider); ok {
		return true
	}
	_, ok := boundQMIService(transport)
	return ok
}

func transportTerminalError(transport Transport) error {
	reporter, ok := transport.(terminalErrorTransport)
	if !ok {
		return nil
	}
	return reporter.TerminalError()
}

func (c *Client) nextTransactionID(service ServiceType) uint16 {
	if service == ctl.Service {
		c.ctlTxn++
		if c.ctlTxn == 0 {
			c.ctlTxn++
		}
		return uint16(c.ctlTxn)
	}

	if proxy, ok := c.transport.(interface{ UsesProxy() bool }); ok && proxy.UsesProxy() && service < 256 {
		for {
			if id := uint16(proxyServiceTransactions[service].Add(1)); id != 0 {
				return id
			}
		}
	}

	c.txn++
	if c.txn == 0 {
		c.txn++
	}
	return c.txn
}
