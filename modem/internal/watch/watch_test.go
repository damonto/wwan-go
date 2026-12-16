package watch

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/damonto/wwan-go/modem/contract"
)

func TestSnapshots(t *testing.T) {
	subscribeErr := errors.New("subscription unavailable")
	queryErr := errors.New("query failed")
	decodeErr := errors.New("decode failed")
	tests := []struct {
		name      string
		startErr  error
		eventErr  error
		wantDelay time.Duration
	}{
		{name: "periodic resync", wantDelay: ResyncInterval},
		{name: "failed subscription polls immediately", startErr: subscribeErr, wantDelay: PollInterval},
		{name: "decode failure terminates", eventErr: decodeErr},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				events := make(chan int, 1)
				var subscriptionDone <-chan struct{}
				subscribe := func(ctx context.Context) (<-chan int, error) {
					subscriptionDone = ctx.Done()
					if tt.startErr != nil {
						return nil, tt.startErr
					}
					events <- 42
					return events, nil
				}
				calls := 0
				query := func(context.Context) (int, error) {
					if subscriptionDone == nil {
						t.Error("query ran before subscription")
					}
					calls++
					if calls == 1 {
						return calls, nil
					}
					return calls, queryErr
				}
				decode := func(event int) contract.Result[int] {
					return contract.Result[int]{Value: event, Err: tt.eventErr}
				}
				start := time.Now()
				out := Snapshots(ctx, subscribe, query, decode)
				if got := <-out; got.Value != 1 || got.Err != nil || !time.Now().Equal(start) {
					t.Fatalf("initial snapshot = %+v at %v", got, time.Since(start))
				}
				if tt.startErr == nil {
					if got := <-out; got.Value != 42 || got.Err != tt.eventErr {
						t.Fatalf("indication = %+v, want value 42 and error %v", got, tt.eventErr)
					}
				}
				if tt.eventErr == nil {
					if got := <-out; got.Value != 2 || got.Err != queryErr {
						t.Fatalf("second snapshot = %+v, want partial value 2 and query error", got)
					}
					if elapsed := time.Since(start); elapsed != tt.wantDelay {
						t.Errorf("second query after %s, want %s", elapsed, tt.wantDelay)
					}
				}
				if _, ok := <-out; ok {
					t.Fatal("stream continued after a terminal error")
				}
				select {
				case <-subscriptionDone:
				default:
					t.Fatal("subscription was not canceled")
				}
			})
		})
	}
}

func TestSnapshotsClosedSubscription(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		events := make(chan int)
		subscribe := func(context.Context) (<-chan int, error) { return events, nil }
		calls := 0
		query := func(ctx context.Context) (int, error) {
			calls++
			return calls, ctx.Err()
		}
		decode := func(event int) contract.Result[int] { return contract.Result[int]{Value: event} }
		start := time.Now()
		out := Snapshots(ctx, subscribe, query, decode)
		if got := <-out; got.Value != 1 || got.Err != nil {
			t.Fatalf("initial snapshot = %+v", got)
		}
		close(events)
		if got := <-out; got.Value != 2 || got.Err != nil || !time.Now().Equal(start) {
			t.Fatalf("first poll = %+v at %s, want immediate value 2", got, time.Since(start))
		}
		if got := <-out; got.Value != 3 || got.Err != nil || time.Since(start) != PollInterval {
			t.Fatalf("next poll = %+v at %s, want value 3 after %s", got, time.Since(start), PollInterval)
		}
		cancel()
		if _, ok := <-out; ok {
			t.Fatal("stream continued polling after cancellation")
		}
	})
}

func TestSnapshotsCancelBlockedSend(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		events := make(chan int)
		subscribe := func(context.Context) (<-chan int, error) { return events, nil }
		query := func(context.Context) (int, error) { return 1, nil }
		decode := func(event int) contract.Result[int] { return contract.Result[int]{Value: event} }
		out := Snapshots(ctx, subscribe, query, decode)
		// Leave the initial snapshot buffered so the indication cannot be sent.
		events <- 2
		synctest.Wait()
		cancel()
		synctest.Wait()
		if got := <-out; got.Value != 1 || got.Err != nil {
			t.Fatalf("initial snapshot = %+v", got)
		}
		if _, ok := <-out; ok {
			t.Fatal("blocked send survived cancellation")
		}
	})
}
