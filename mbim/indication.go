package mbim

import (
	"context"
	"errors"
	"fmt"
	"slices"
)

const maxQueuedIndications = 32

// ErrIndicationOverflow marks a gap after the buffered indications.
var ErrIndicationOverflow = errors.New("MBIM indication queue overflow")

// WatchResult is a value or the terminal error from a notification stream.
// A result with a non-nil Err is always the last result sent by the stream.
type WatchResult[T any] struct {
	Value T
	Err   error
}

type indicationKey struct {
	serviceID [16]byte
	commandID uint32
}

type indicationWaiter struct {
	ch    chan WatchResult[Indication]
	owner *clientLease
}

type indicationSubscription struct {
	owner     *clientLease
	results   chan WatchResult[Indication]
	operation string
	stop      func() bool
}

func (sub *indicationSubscription) finish(err error) {
	if sub.stop != nil {
		sub.stop()
	}
	if err != nil {
		sub.results <- WatchResult[Indication]{Err: fmt.Errorf("%s: %w", sub.operation, err)}
	}
	close(sub.results)
}

// NextIndication waits for the next unsolicited indication matching serviceID
// and commandID. Indications received before the call remain queued and are
// returned in arrival order. ErrIndicationOverflow follows the buffered
// prefix when the receiver could not retain all indications for this key.
func (c *Client) NextIndication(ctx context.Context, serviceID [16]byte, commandID uint32) (Indication, error) {
	indication, err := c.nextIndication(ctx, indicationKey{serviceID: serviceID, commandID: commandID})
	if err != nil {
		return Indication{}, fmt.Errorf("reading MBIM indication for service %x CID %d: %w", serviceID, commandID, err)
	}
	return indication, nil
}

// WatchIndications streams unsolicited indications matching serviceID and
// commandID. The channel closes on cancellation, receiver failure or
// overflow. Use WatchIndicationResults to inspect the terminal error.
func (c *Client) WatchIndications(ctx context.Context, serviceID [16]byte, commandID uint32) (<-chan Indication, error) {
	return watchValues(ctx, func(ctx context.Context) (<-chan WatchResult[Indication], error) {
		return c.WatchIndicationResults(ctx, serviceID, commandID)
	})
}

// WatchIndicationResults streams unsolicited indications and reports receiver
// failures through the terminal result. A slow subscriber receives its
// buffered prefix followed by ErrIndicationOverflow and can subscribe again.
func (c *Client) WatchIndicationResults(
	ctx context.Context,
	serviceID [16]byte,
	commandID uint32,
) (<-chan WatchResult[Indication], error) {
	operation := fmt.Sprintf("watching MBIM indications for service %x CID %d", serviceID, commandID)
	return c.watchIndicationResults(ctx, serviceID, commandID, operation)
}

func (c *Client) watchIndicationResults(ctx context.Context, serviceID [16]byte, commandID uint32, operation string) (<-chan WatchResult[Indication], error) {
	indications, err := c.subscribeIndication(ctx, indicationKey{serviceID: serviceID, commandID: commandID}, operation)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", operation, err)
	}
	return indications, nil
}

// A stopped receiver can still have buffered indications preceding its error.
func (c *Client) prepareIndicationReadLocked(ctx context.Context, key indicationKey) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if c.receiverErr != nil && len(c.indications[key]) > 0 {
		return c.checkOpenLocked(false)
	}
	return c.ensureReceiverLocked(false)
}

func (c *Client) nextIndication(ctx context.Context, key indicationKey) (Indication, error) {
	c.ensureState()
	c.mu.Lock()
	if err := c.prepareIndicationReadLocked(ctx, key); err != nil {
		c.mu.Unlock()
		return Indication{}, err
	}

	queue := c.indications[key]
	if len(queue) > 0 {
		result := queue[0]
		queue[0] = WatchResult[Indication]{}
		if len(queue) == 1 {
			delete(c.indications, key)
		} else {
			c.indications[key] = queue[1:]
		}
		c.mu.Unlock()
		return result.Value, result.Err
	}
	waiter := &indicationWaiter{ch: make(chan WatchResult[Indication], 1), owner: c.lease}
	c.waiters[key] = append(c.waiters[key], waiter)
	c.mu.Unlock()

	var result WatchResult[Indication]
	select {
	case result = <-waiter.ch:
	case <-ctx.Done():
		if c.removeIndicationWaiter(key, waiter) {
			return Indication{}, ctx.Err()
		}
		result = <-waiter.ch
	}
	return result.Value, result.Err
}

func (c *Client) subscribeIndication(ctx context.Context, key indicationKey, operation string) (<-chan WatchResult[Indication], error) {
	c.ensureState()
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.prepareIndicationReadLocked(ctx, key); err != nil {
		return nil, err
	}

	queued := c.indications[key]
	sub := &indicationSubscription{
		owner: c.lease, operation: operation,
		results: make(chan WatchResult[Indication], maxQueuedIndications+1),
	}
	delete(c.indications, key)
	for _, result := range queued {
		if result.Err != nil {
			sub.finish(result.Err)
			return sub.results, nil
		}
		sub.results <- result
	}
	if c.receiverErr != nil {
		sub.finish(c.receiverErr)
		return sub.results, nil
	}
	if c.subs[key] == nil {
		c.subs[key] = make(map[*indicationSubscription]struct{})
	}
	c.subs[key][sub] = struct{}{}
	sub.stop = context.AfterFunc(ctx, func() { c.unsubscribeIndication(key, sub) })
	return sub.results, nil
}

func (c *Client) unsubscribeIndication(key indicationKey, sub *indicationSubscription) {
	c.mu.Lock()
	defer c.mu.Unlock()
	subs := c.subs[key]
	if _, ok := subs[sub]; !ok {
		return
	}
	delete(subs, sub)
	sub.finish(nil)
	if len(subs) == 0 {
		delete(c.subs, key)
	}
}

// If the waiter was already removed, the publisher or closer owns its one reply.
func (c *Client) removeIndicationWaiter(key indicationKey, waiter *indicationWaiter) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	waiters := c.waiters[key]
	index := slices.Index(waiters, waiter)
	if index < 0 {
		return false
	}
	if len(waiters) == 1 {
		delete(c.waiters, key)
	} else {
		c.waiters[key] = slices.Delete(waiters, index, index+1)
	}
	return true
}

func (c *Client) publishIndication(indication Indication) {
	key := indicationKey{serviceID: indication.ServiceID, commandID: indication.CommandID}

	c.mu.Lock()
	defer c.mu.Unlock()
	subs := c.subs[key]
	waiters := c.waiters[key]
	var waiter *indicationWaiter
	if len(waiters) > 0 {
		waiter = waiters[0]
		if len(waiters) == 1 {
			delete(c.waiters, key)
		} else {
			waiters[0] = nil
			c.waiters[key] = waiters[1:]
		}
	}
	if len(subs) == 0 && waiter == nil {
		c.queueIndicationLocked(key, indication)
		return
	}
	for sub := range subs {
		if len(sub.results) >= maxQueuedIndications {
			delete(subs, sub)
			sub.finish(ErrIndicationOverflow)
			continue
		}
		sub.results <- WatchResult[Indication]{Value: cloneIndication(indication)}
	}
	if len(subs) == 0 {
		delete(c.subs, key)
	}
	if waiter != nil {
		waiter.ch <- WatchResult[Indication]{Value: cloneIndication(indication)}
	}
}

func (c *Client) queueIndicationLocked(key indicationKey, indication Indication) {
	queue := c.indications[key]
	if len(queue) > 0 && queue[len(queue)-1].Err != nil {
		return
	}
	if len(queue) == maxQueuedIndications {
		c.indications[key] = append(queue, WatchResult[Indication]{Err: ErrIndicationOverflow})
		return
	}
	c.indications[key] = append(queue, WatchResult[Indication]{Value: cloneIndication(indication)})
}

func watchValues[T any](ctx context.Context, subscribe func(context.Context) (<-chan WatchResult[T], error)) (<-chan T, error) {
	ctx, cancel := context.WithCancel(ctx)
	results, err := subscribe(ctx)
	if err != nil {
		cancel()
		return nil, err
	}
	out := make(chan T, maxQueuedIndications)
	go func() {
		defer close(out)
		defer cancel()
		for result := range results {
			if ctx.Err() != nil || result.Err != nil {
				return
			}
			select {
			case out <- result.Value:
			default:
				return
			}
		}
	}()
	return out, nil
}

func watchDecoded[T any](
	ctx context.Context,
	client *Client,
	serviceID [16]byte,
	commandID uint32,
	operation string,
	decode func([]byte) (T, error),
) (<-chan WatchResult[T], error) {
	ctx, cancel := context.WithCancel(ctx)
	indications, err := client.watchIndicationResults(ctx, serviceID, commandID, operation)
	if err != nil {
		cancel()
		return nil, err
	}
	out := make(chan WatchResult[T], maxQueuedIndications+1)
	go func() {
		defer close(out)
		defer cancel()
		for indication := range indications {
			if ctx.Err() != nil {
				return
			}
			result := WatchResult[T]{Err: indication.Err}
			if result.Err == nil {
				if len(out) < maxQueuedIndications {
					result.Value, result.Err = decode(indication.Value.InformationBuffer)
				} else {
					result.Err = fmt.Errorf("%s: %w", operation, ErrIndicationOverflow)
				}
			}
			out <- result
			if result.Err != nil {
				return
			}
		}
	}()
	return out, nil
}

func cloneIndication(indication Indication) Indication {
	indication.InformationBuffer = slices.Clone(indication.InformationBuffer)
	return indication
}
