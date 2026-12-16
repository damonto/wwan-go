package modem

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
)

type messageWatchBackend struct {
	unsupportedBackend
	watch func(context.Context) (<-chan Result[Message], error)
}

func (b *messageWatchBackend) WatchMessages(ctx context.Context) (<-chan Result[Message], error) {
	return b.watch(ctx)
}

func TestWatchMessagesPreservesOrder(t *testing.T) {
	decodeErr := &MessageDecodeError{Err: errors.New("malformed PDU")}
	want := []Result[Message]{
		{Value: Message{ID: 3}},
		{Err: decodeErr},
		{Value: Message{ID: 1}},
	}
	source := make(chan Result[Message], len(want))
	for _, event := range want {
		source <- event
	}
	close(source)
	backend := &messageWatchBackend{watch: func(context.Context) (<-chan Result[Message], error) {
		return source, nil
	}}
	m := newModem(Port{Type: PortQMI}, AccessDirect, backend)
	stream, err := m.WatchMessages(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for i, event := range want {
		got, ok := <-stream
		if !ok || got.Value.ID != event.Value.ID || !errors.Is(got.Err, event.Err) {
			t.Fatalf("event %d = %+v, ok = %t, want %+v", i, got, ok, event)
		}
	}
	if _, ok := <-stream; ok {
		t.Fatal("stream still open after source ended")
	}
}

func TestCloseCancelsWatchSetup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		started := make(chan struct{})
		backend := &messageWatchBackend{watch: func(ctx context.Context) (<-chan Result[Message], error) {
			close(started)
			<-ctx.Done()
			return nil, ctx.Err()
		}}
		m := newModem(Port{Type: PortMBIM}, AccessDirect, backend)
		result := make(chan error, 1)
		go func() {
			_, err := m.WatchMessages(t.Context())
			result <- err
		}()
		<-started
		if err := m.Close(); err != nil {
			t.Fatal(err)
		}
		if err := <-result; !errors.Is(err, context.Canceled) {
			t.Fatalf("WatchMessages() error = %v, want cancellation", err)
		}
	})
}

func TestWatchMessagesBlockedConsumer(t *testing.T) {
	for _, tt := range []struct {
		name       string
		closeModem bool
	}{
		{name: "cancel caller"},
		{name: "close modem", closeModem: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				source := make(chan Result[Message])
				var done <-chan struct{}
				backend := &messageWatchBackend{watch: func(ctx context.Context) (<-chan Result[Message], error) {
					done = ctx.Done()
					return source, nil
				}}
				m := newModem(Port{Type: PortQMI}, AccessDirect, backend)
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				stream, err := m.WatchMessages(ctx)
				if err != nil {
					t.Fatal(err)
				}
				// The last unbuffered send leaves the forwarder holding one
				// message while the consumer's channel is full.
				for range cap(stream) + 1 {
					source <- Result[Message]{}
				}
				if tt.closeModem {
					if err := m.Close(); err != nil {
						t.Fatal(err)
					}
				} else {
					cancel()
				}
				<-done
				// Leave the output unread. synctest checks the forwarder exits.
			})
		})
	}
}

type eventSession struct {
	lifecycleSession
}

func (s *eventSession) Watch(context.Context) (<-chan Result[BearerEvent], error) {
	out := make(chan Result[BearerEvent], 1)
	out <- Result[BearerEvent]{Value: BearerEvent{Info: s.Info()}}
	close(out)
	return out, nil
}

func TestBearerWatchUsesOwnedID(t *testing.T) {
	m := newModem(Port{Type: PortQMI}, AccessDirect, &lifecycleBackend{})
	session := &eventSession{}
	session.value = BearerInfo{ID: 77, Connected: true}
	b, err := m.registerBearer(t.Context(), session)
	if err != nil {
		t.Fatal(err)
	}
	stream, err := b.Watch(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	event, ok := <-stream
	if !ok || event.Err != nil || event.Value.Info.ID != b.Info().ID || !event.Value.Info.Connected {
		t.Fatalf("event = %+v, ok = %t, want active bearer %d", event, ok, b.Info().ID)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
}
