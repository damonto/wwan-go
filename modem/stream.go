package modem

import (
	"context"

	"github.com/damonto/wwan-go/modem/contract"
)

// startStream preserves event order. The source decides when an error is
// terminal, since malformed incoming messages need not end an SMS stream.
func startStream[T any](
	ctx, lifetime context.Context,
	start func(context.Context) (<-chan Result[T], error),
	annotate func(*T),
) (<-chan Result[T], error) {
	ctx, cancel := withLifetime(ctx, lifetime)
	stream, err := start(ctx)
	if err != nil {
		cancel()
		return nil, err
	}
	out := make(chan Result[T], 16)
	go func() {
		defer close(out)
		defer cancel()
		for {
			select {
			case <-ctx.Done():
				return
			case result, ok := <-stream:
				if !ok {
					return
				}
				if annotate != nil {
					annotate(&result.Value)
				}
				if !contract.SendStreamResult(ctx, out, result) {
					return
				}
			}
		}
	}()
	return out, nil
}
