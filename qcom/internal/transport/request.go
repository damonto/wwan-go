package transport

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/damonto/wwan-go/qcom"
)

// RequestContext applies the request timeout without extending the caller's deadline.
func RequestContext(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	deadline, ok := qcom.RequestDeadline(ctx, timeout)
	if !ok {
		return ctx, func() {}
	}
	return context.WithDeadline(ctx, deadline)
}

// WriteInterruptedByContext reports whether cancellation could explain a write error.
func WriteInterruptedByContext(err error) bool {
	return errors.Is(err, context.Canceled) ||
		errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, os.ErrDeadlineExceeded)
}

// WriteGate serializes writes and deadline changes on one connection.
type WriteGate struct{ token chan struct{} }

// NewWriteGate returns an unlocked gate.
func NewWriteGate() WriteGate { return WriteGate{token: make(chan struct{}, 1)} }

// Acquire waits for exclusive access unless ctx is canceled.
func (g WriteGate) Acquire(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case g.token <- struct{}{}:
		// The gate and cancellation can become ready together.
		if err := ctx.Err(); err != nil {
			g.Release()
			return err
		}
		return nil
	}
}

// Release relinquishes a successful acquisition.
func (g WriteGate) Release() { <-g.token }
