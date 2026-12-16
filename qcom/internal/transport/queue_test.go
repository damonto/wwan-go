package transport

import (
	"context"
	"testing"
	"testing/synctest"

	"github.com/damonto/wwan-go/qcom"
)

func TestQueueSlowConsumer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := NewQueue(t.Context())
		defer q.Stop()
		n := cap(q.Indications()) * 4
		for i := range n {
			q.Enqueue(qcom.Indication{TransactionID: uint16(i)})
		}
		for i := range n {
			if ind, ok := <-q.Indications(); !ok || int(ind.TransactionID) != i {
				t.Fatalf("indication %d: got %d, open %t", i, ind.TransactionID, ok)
			}
		}
	})
}

func TestQueueStop(t *testing.T) {
	for _, tt := range []struct {
		name  string
		count int
	}{
		{"empty", 0}, {"partial buffer", 5}, {"blocked subscriber", 100},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				q := NewQueue(ctx)
				for i := range tt.count {
					q.Enqueue(qcom.Indication{TransactionID: uint16(i)})
				}
				synctest.Wait()
				cancel()
				<-q.Done()
				q.Enqueue(qcom.Indication{TransactionID: 1000})
				q.Stop()
				got := 0
				for ind := range q.Indications() {
					if int(ind.TransactionID) != got {
						t.Fatalf("indication %d: got %d", got, ind.TransactionID)
					}
					got++
				}
				if want := min(tt.count, cap(q.Indications())); got != want {
					t.Fatalf("received %d, want %d", got, want)
				}
				if len(q.queue) != 0 {
					t.Fatal("stopped queue retained indications")
				}
			})
		})
	}
}
