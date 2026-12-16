// Package watch coordinates snapshot queries and indication streams for modem backends.
package watch

import (
	"context"
	"time"

	"github.com/damonto/wwan-go/modem/contract"
)

const (
	// PollInterval applies when a backend cannot subscribe to indications.
	PollInterval = 2 * time.Second
	// ResyncInterval limits the time between full queries while subscribed.
	ResyncInterval = time.Minute
)

// Poll emits an immediate snapshot and then queries periodically.
func Poll[T any](ctx context.Context, query func(context.Context) (T, error)) <-chan contract.Result[T] {
	return contract.PollStream(ctx, PollInterval, query)
}

// ForwardPoll switches an existing stream to polling. Its caller owns out.
func ForwardPoll[T any](ctx context.Context, out chan<- contract.Result[T], query func(context.Context) (T, error)) {
	for result := range Poll(ctx, query) {
		if !contract.SendStreamResult(ctx, out, result) {
			return
		}
	}
}

// QueryAndSend returns the snapshot and whether the watcher should continue.
// A query error is delivered with any partial value before stopping.
func QueryAndSend[T any](ctx context.Context, out chan<- contract.Result[T], query func(context.Context) (T, error)) (T, bool) {
	value, err := query(ctx)
	sent := contract.SendStreamResult(ctx, out, contract.Result[T]{Value: value, Err: err})
	return value, sent && err == nil
}

// Snapshots subscribes before the initial query. Each event supplies a complete
// snapshot. A missing or closed subscription falls back to polling, while query
// and decode errors terminate the stream.
func Snapshots[E, T any](
	ctx context.Context,
	subscribe func(context.Context) (<-chan E, error),
	query func(context.Context) (T, error),
	decode func(E) contract.Result[T],
) <-chan contract.Result[T] {
	watchCtx, cancel := context.WithCancel(ctx)
	events, err := subscribe(watchCtx)
	if err != nil {
		cancel()
		return Poll(ctx, query)
	}

	out := make(chan contract.Result[T], 1)
	go func() {
		defer close(out)
		defer cancel()
		if _, ok := QueryAndSend(watchCtx, out, query); !ok {
			return
		}
		resync := time.NewTimer(ResyncInterval)
		defer resync.Stop()
		for {
			select {
			case <-watchCtx.Done():
				return
			case event, ok := <-events:
				if !ok {
					cancel()
					ForwardPoll(ctx, out, query)
					return
				}
				result := decode(event)
				if !contract.SendStreamResult(watchCtx, out, result) || result.Err != nil {
					return
				}
			case <-resync.C:
				if _, ok := QueryAndSend(watchCtx, out, query); !ok {
					return
				}
				resync.Reset(ResyncInterval)
			}
		}
	}()
	return out
}
