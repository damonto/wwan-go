package modem

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
)

func TestCloseCancelsPowerStateWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		issued := make(chan struct{})
		backend := &connectBackend{
			power:          PowerStateOff,
			holdPower:      true,
			cancelAfterSet: func() { close(issued) },
		}
		m := newModem(Port{Type: PortQMI}, AccessDirect, backend)
		result := make(chan error, 1)
		go func() {
			result <- m.SetPowerState(t.Context(), PowerStateOn)
		}()
		<-issued
		if err := m.Close(); err != nil {
			t.Fatal(err)
		}
		if err := <-result; !errors.Is(err, context.Canceled) {
			t.Fatalf("SetPowerState() error = %v, want cancellation", err)
		}
	})
}
