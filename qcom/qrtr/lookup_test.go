package qrtr

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestWaitLookupRetryHonorsContext(t *testing.T) {
	tests := []struct {
		name string
	}{
		{name: "canceled while waiting"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			done := make(chan error, 1)
			go func() {
				done <- waitLookupRetry(ctx, time.Minute)
			}()

			cancel()
			select {
			case err := <-done:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("waitLookupRetry() error = %v, want context canceled", err)
				}
			case <-time.After(time.Second):
				t.Fatal("waitLookupRetry did not return after cancellation")
			}
		})
	}
}

func TestServerSelectionAndRemoval(t *testing.T) {
	// NEW_SERVER, IMS DCM, version 1, instance 0x10203, node 7, port 12.
	packet := []byte{4, 0, 0, 0, 2, 3, 0, 0, 1, 3, 2, 1, 7, 0, 0, 0, 12, 0, 0, 0}
	server, ok := serverPacket(packet, packetTypeNewServer)
	if !ok || !server.matches(0x302, nil) || !server.matches(0x302, &serverInstance{1, 0x10203}) ||
		server.matches(2, nil) || server.matches(0x302, &serverInstance{2, 0x10203}) || server.matches(0x302, &serverInstance{1, 3}) {
		t.Fatalf("server %+v", server)
	}
	if server.removedBy(packet) {
		t.Fatal("NEW_SERVER removed the server")
	}
	packet[0] = 5
	if !server.removedBy(packet) {
		t.Fatal("DEL_SERVER ignored")
	}
	for _, idx := range []int{4, 8, 12, 16} {
		packet[idx]++
		if server.removedBy(packet) {
			t.Fatalf("unrelated DEL_SERVER at %d", idx)
		}
		packet[idx]--
	}
	bye := []byte{3, 0, 0, 0, 7, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}
	if !server.removedBy(bye) {
		t.Fatal("BYE ignored")
	}
	bye[4] = 8
	if server.removedBy(bye) {
		t.Fatal("unrelated BYE")
	}
	for i := range packet {
		if server.removedBy(packet[:i]) {
			t.Fatalf("short DEL_SERVER accepted at %d", i)
		}
	}
	if _, err := Open(t.Context(), WithServiceInstance(0x302, 1, 1<<24)); err == nil {
		t.Fatal("instance overflow accepted")
	}
}
