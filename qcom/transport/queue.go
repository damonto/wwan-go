// Package transport provides shared QMI and QRTR transport primitives.
package transport

import (
	"context"
	"slices"
	"sync"

	"github.com/damonto/wwan-go/qcom"
)

// Queue delivers indications in order to one subscriber. The backlog grows
// with the consumer's lag. Cancellation flushes only what fits without waiting.
type Queue struct {
	ch     chan qcom.Indication
	notify chan struct{}
	done   chan struct{}
	cancel context.CancelFunc

	mu      sync.Mutex
	queue   []qcom.Indication
	stopped bool
}

// NewQueue starts delivery until ctx is canceled or Stop is called.
func NewQueue(ctx context.Context) *Queue {
	ctx, cancel := context.WithCancel(ctx)
	q := &Queue{
		ch:     make(chan qcom.Indication, 16),
		notify: make(chan struct{}, 1),
		done:   make(chan struct{}),
		cancel: cancel,
	}
	go q.run(ctx)
	return q
}

// Indications returns the ordered output stream.
func (q *Queue) Indications() <-chan qcom.Indication { return q.ch }

// Done closes after the output stream closes.
func (q *Queue) Done() <-chan struct{} { return q.done }

func (q *Queue) run(ctx context.Context) {
	defer close(q.done)
	defer close(q.ch)

	for {
		if ind, ok := q.next(); ok {
			select {
			case q.ch <- ind:
			case <-ctx.Done():
				q.flushBuffered(ind)
				return
			}
			continue
		}

		select {
		case <-q.notify:
		case <-ctx.Done():
			q.flushBuffered()
			return
		}
	}
}

func (q *Queue) flushBuffered(first ...qcom.Indication) {
	// Detach the backlog so racing producers cannot prolong shutdown.
	q.mu.Lock()
	q.stopped = true
	pending := q.queue
	q.queue = nil
	q.mu.Unlock()
	for _, ind := range first {
		select {
		case q.ch <- ind:
		default:
			return
		}
	}
	for _, ind := range pending {
		select {
		case q.ch <- ind:
		default:
			return
		}
	}
}

func (q *Queue) next() (qcom.Indication, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.queue) == 0 {
		return qcom.Indication{}, false
	}

	ind := q.queue[0]
	q.queue[0] = qcom.Indication{}
	q.queue = q.queue[1:]
	if len(q.queue) == 0 {
		q.queue = nil
	}
	return ind, true
}

// Enqueue appends an indication without blocking the transport reader.
func (q *Queue) Enqueue(ind qcom.Indication) {
	q.mu.Lock()
	if q.stopped {
		q.mu.Unlock()
		return
	}
	// Several subscriptions can receive the same indication. Give each
	// consumer independent storage before publishing the first message.
	ind.TLVs = slices.Clone(ind.TLVs)
	for i := range ind.TLVs {
		ind.TLVs[i].Value = slices.Clone(ind.TLVs[i].Value)
	}
	q.queue = append(q.queue, ind)
	q.mu.Unlock()

	select {
	case q.notify <- struct{}{}:
	default:
	}
}

// Stop cancels delivery and waits for the output channel to close.
func (q *Queue) Stop() {
	q.cancel()
	<-q.done
}
