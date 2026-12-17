package transport

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestWriteGateCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gate := NewWriteGate()
		if err := gate.Acquire(t.Context()); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		result := make(chan error, 1)
		go func() { result <- gate.Acquire(ctx) }()
		synctest.Wait()
		cancel()
		if err := <-result; !errors.Is(err, context.Canceled) {
			t.Fatalf("blocked Acquire = %v", err)
		}
		gate.Release()
		if err := gate.Acquire(ctx); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled Acquire = %v", err)
		}
		if err := gate.Acquire(t.Context()); err != nil {
			t.Fatal(err)
		}
		gate.Release()
	})
}

func TestRequestContext(t *testing.T) {
	for _, tt := range []struct {
		name                  string
		parent, timeout, want time.Duration
	}{
		{"unlimited", 0, 0, 0},
		{"parent only", time.Second, 0, time.Second},
		{"request only", 0, time.Second, time.Second},
		{"earlier parent", time.Second, time.Minute, time.Second},
		{"earlier request", time.Minute, time.Second, time.Second},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx := t.Context()
				if tt.parent > 0 {
					var cancel context.CancelFunc
					ctx, cancel = context.WithTimeout(ctx, tt.parent)
					defer cancel()
				}
				req, finish := RequestContext(ctx, tt.timeout)
				defer finish()
				deadline, ok := req.Deadline()
				if ok != (tt.want > 0) || ok && time.Until(deadline) != tt.want {
					t.Fatalf("deadline %v (set %t), want duration %v", deadline, ok, tt.want)
				}
			})
		})
	}
}
