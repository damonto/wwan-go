package mbim

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestClientIndicationAPIs(t *testing.T) {
	tests := []struct {
		name  string
		watch bool
	}{
		{name: "next indication"},
		{name: "watch indications", watch: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clientConn, serverConn := net.Pipe()
			t.Cleanup(func() { _ = clientConn.Close() })

			payload := []byte{1, 2, 3, 4}
			errCh := make(chan error, 1)
			go func() {
				defer close(errCh)
				defer serverConn.Close()
				_, err := serverConn.Write(mbimIndication(ServiceBasicConnect, CIDRadioState, payload))
				errCh <- err
			}()

			client := &Client{conn: clientConn}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()

			var got Indication
			if tt.watch {
				indications, err := client.WatchIndications(ctx, ServiceBasicConnect, CIDRadioState)
				if err != nil {
					t.Fatalf("WatchIndications() error = %v", err)
				}
				select {
				case got = <-indications:
				case <-ctx.Done():
					t.Fatalf("waiting for MBIM indication: %v", ctx.Err())
				}
			} else {
				var err error
				got, err = client.NextIndication(ctx, ServiceBasicConnect, CIDRadioState)
				if err != nil {
					t.Fatalf("NextIndication() error = %v", err)
				}
			}

			if got.ServiceID != ServiceBasicConnect || got.CommandID != CIDRadioState {
				t.Fatalf("indication = service %x CID %d", got.ServiceID, got.CommandID)
			}
			if !bytes.Equal(got.InformationBuffer, payload) {
				t.Fatalf("InformationBuffer = %x, want %x", got.InformationBuffer, payload)
			}
			if err := <-errCh; err != nil {
				t.Fatalf("device peer exchange error = %v", err)
			}
		})
	}
}

func TestIndicationOverflow(t *testing.T) {
	newClient := func() *Client {
		client := &Client{clientState: newClientState()}
		client.receiverStarted = true
		return client
	}
	publish := func(client *Client, sequence int) {
		client.publishIndication(Indication{
			ServiceID: ServiceBasicConnect, CommandID: CIDRadioState,
			InformationBuffer: []byte{byte(sequence)},
		})
	}
	checkValue := func(t *testing.T, result WatchResult[Indication], sequence int) {
		t.Helper()
		if result.Err != nil || !bytes.Equal(result.Value.InformationBuffer, []byte{byte(sequence)}) {
			t.Fatalf("indication %d = %+v", sequence, result)
		}
	}
	subscribe := func(t *testing.T, client *Client) <-chan WatchResult[Indication] {
		t.Helper()
		results, err := client.WatchIndicationResults(t.Context(), ServiceBasicConnect, CIDRadioState)
		if err != nil {
			t.Fatal(err)
		}
		return results
	}
	checkOverflow := func(t *testing.T, results <-chan WatchResult[Indication]) {
		t.Helper()
		for sequence := range maxQueuedIndications {
			checkValue(t, <-results, sequence)
		}
		if result := <-results; !errors.Is(result.Err, ErrIndicationOverflow) {
			t.Fatalf("terminal error = %v", result.Err)
		}
		if _, open := <-results; open {
			t.Fatal("overflowed subscription is still open")
		}
	}
	t.Run("slow subscriber", func(t *testing.T) {
		client := newClient()
		slow, fast := subscribe(t, client), subscribe(t, client)
		for sequence := range maxQueuedIndications + 1 {
			publish(client, sequence)
			checkValue(t, <-fast, sequence)
		}
		checkOverflow(t, slow)
		resumed := subscribe(t, client)
		publish(client, 100)
		checkValue(t, <-resumed, 100)
		checkValue(t, <-fast, 100)
	})
	t.Run("queued before subscribing", func(t *testing.T) {
		client := newClient()
		for sequence := range maxQueuedIndications + 3 {
			publish(client, sequence)
		}
		checkOverflow(t, subscribe(t, client))
	})
	t.Run("queued before reading", func(t *testing.T) {
		client := newClient()
		for sequence := range maxQueuedIndications + 3 {
			publish(client, sequence)
		}
		for sequence := range maxQueuedIndications {
			value, err := client.NextIndication(t.Context(), ServiceBasicConnect, CIDRadioState)
			checkValue(t, WatchResult[Indication]{Value: value, Err: err}, sequence)
		}
		_, err := client.NextIndication(t.Context(), ServiceBasicConnect, CIDRadioState)
		if !errors.Is(err, ErrIndicationOverflow) {
			t.Fatalf("NextIndication() = %v", err)
		}
		publish(client, 100)
		value, err := client.NextIndication(t.Context(), ServiceBasicConnect, CIDRadioState)
		checkValue(t, WatchResult[Indication]{Value: value, Err: err}, 100)
	})
}

func TestCanceledIndicationReadPreservesQueue(t *testing.T) {
	for _, tt := range []struct {
		name  string
		watch bool
	}{{name: "next"}, {name: "subscribe", watch: true}} {
		t.Run(tt.name, func(t *testing.T) {
			client := &Client{clientState: newClientState()}
			client.receiverStarted = true
			client.publishIndication(Indication{
				ServiceID: ServiceBasicConnect, CommandID: CIDRadioState, InformationBuffer: []byte{42},
			})
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			var err error
			if tt.watch {
				_, err = client.WatchIndicationResults(ctx, ServiceBasicConnect, CIDRadioState)
			} else {
				_, err = client.NextIndication(ctx, ServiceBasicConnect, CIDRadioState)
			}
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("canceled read = %v, want context.Canceled", err)
			}
			value, err := client.NextIndication(t.Context(), ServiceBasicConnect, CIDRadioState)
			if err != nil || !bytes.Equal(value.InformationBuffer, []byte{42}) {
				t.Fatalf("queued indication = %+v, %v", value, err)
			}
		})
	}
}

func TestDecodedIndicationOverflow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := &Client{clientState: newClientState()}
		client.receiverStarted = true
		results, err := client.WatchTransmissionStatusResults(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		values, err := client.WatchTransmissionStatus(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for sequence := range maxQueuedIndications + 1 {
			payload := make([]byte, 12)
			binary.LittleEndian.PutUint32(payload[8:], uint32(sequence))
			client.publishIndication(Indication{
				ServiceID: ServiceMSSAR, CommandID: CIDMSSARTransmissionStatus, InformationBuffer: payload,
			})
			synctest.Wait()
		}
		for sequence := range maxQueuedIndications {
			want := uint32(sequence)
			if result, ok := <-results; !ok || result.Err != nil || result.Value.HysteresisTimer != want {
				t.Fatalf("result %d = %+v, open %v", sequence, result, ok)
			}
			if value, ok := <-values; !ok || value.HysteresisTimer != want {
				t.Fatalf("value %d = %+v, open %v", sequence, value, ok)
			}
		}
		if result := <-results; !errors.Is(result.Err, ErrIndicationOverflow) {
			t.Fatalf("terminal error = %v, want ErrIndicationOverflow", result.Err)
		}
		if _, ok := <-results; ok {
			t.Fatal("decoded result stream still open")
		}
		if _, ok := <-values; ok {
			t.Fatal("value stream still open")
		}
	})
}

func TestCancelOneIndicationWaiter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := &Client{clientState: newClientState()}
		client.receiverStarted = true
		read := func(ctx context.Context) <-chan WatchResult[Indication] {
			done := make(chan WatchResult[Indication], 1)
			go func() {
				value, err := client.NextIndication(ctx, ServiceBasicConnect, CIDRadioState)
				done <- WatchResult[Indication]{Value: value, Err: err}
			}()
			return done
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		first := read(ctx)
		synctest.Wait()
		second := read(t.Context())
		synctest.Wait()
		cancel()
		if result := <-first; !errors.Is(result.Err, context.Canceled) {
			t.Fatalf("first reader = %+v, want context.Canceled", result)
		}
		client.publishIndication(Indication{
			ServiceID: ServiceBasicConnect, CommandID: CIDRadioState, InformationBuffer: []byte{42},
		})
		if result := <-second; result.Err != nil || !bytes.Equal(result.Value.InformationBuffer, []byte{42}) {
			t.Fatalf("second reader = %+v", result)
		}
	})
}

func TestClientNextIndicationFiltersAndQueues(t *testing.T) {
	tests := []struct {
		name         string
		firstCID     uint32
		secondCID    uint32
		requestedCID uint32
	}{
		{
			name:         "different CID remains queued",
			firstCID:     CIDSignalState,
			secondCID:    CIDRadioState,
			requestedCID: CIDRadioState,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clientConn, serverConn := net.Pipe()
			t.Cleanup(func() { _ = clientConn.Close() })

			errCh := make(chan error, 1)
			go func() {
				defer close(errCh)
				defer serverConn.Close()
				if _, err := serverConn.Write(mbimIndication(ServiceBasicConnect, tt.firstCID, []byte{1})); err != nil {
					errCh <- err
					return
				}
				if _, err := serverConn.Write(mbimIndication(ServiceBasicConnect, tt.secondCID, []byte{2})); err != nil {
					errCh <- err
					return
				}
			}()

			client := &Client{conn: clientConn}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()

			got, err := client.NextIndication(ctx, ServiceBasicConnect, tt.requestedCID)
			if err != nil {
				t.Fatalf("NextIndication(requested) error = %v", err)
			}
			if got.CommandID != tt.secondCID || !bytes.Equal(got.InformationBuffer, []byte{2}) {
				t.Fatalf("requested indication = CID %d data %x", got.CommandID, got.InformationBuffer)
			}

			queued, err := client.NextIndication(ctx, ServiceBasicConnect, tt.firstCID)
			if err != nil {
				t.Fatalf("NextIndication(queued) error = %v", err)
			}
			if queued.CommandID != tt.firstCID || !bytes.Equal(queued.InformationBuffer, []byte{1}) {
				t.Fatalf("queued indication = CID %d data %x", queued.CommandID, queued.InformationBuffer)
			}
			if err := <-errCh; err != nil {
				t.Fatalf("device peer exchange error = %v", err)
			}
		})
	}
}

func TestClientWatchIndicationResultsReportsReceiverError(t *testing.T) {
	tests := []struct {
		name string
	}{
		{name: "connection closes"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clientConn, serverConn := net.Pipe()
			t.Cleanup(func() { _ = clientConn.Close() })

			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			client := &Client{conn: clientConn}
			results, err := client.WatchIndicationResults(ctx, ServiceBasicConnect, CIDRadioState)
			if err != nil {
				t.Fatalf("WatchIndicationResults() error = %v", err)
			}
			pacs, err := client.WatchSTKPACResults(ctx)
			if err != nil {
				t.Fatalf("WatchSTKPACResults() error = %v", err)
			}
			if err := serverConn.Close(); err != nil {
				t.Fatalf("Close() error = %v", err)
			}

			select {
			case result := <-results:
				if result.Err == nil || !strings.Contains(result.Err.Error(), "receiving MBIM message") {
					t.Fatalf("result error = %v, want receiver error", result.Err)
				}
			case <-ctx.Done():
				t.Fatalf("waiting for receiver error: %v", ctx.Err())
			}
			select {
			case result := <-pacs:
				const want = "watching MBIM STK PAC: receiving MBIM message: EOF"
				if !errors.Is(result.Err, io.EOF) || result.Err.Error() != want {
					t.Errorf("STK PAC error = %v, want %q", result.Err, want)
				}
			case <-ctx.Done():
				t.Fatalf("waiting for STK PAC receiver error: %v", ctx.Err())
			}
		})
	}
}

func TestClientNextIndicationReportsReceiverError(t *testing.T) {
	tests := []struct {
		name string
	}{
		{name: "connection closes while waiting"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clientConn, serverConn := net.Pipe()
			t.Cleanup(func() { _ = clientConn.Close() })
			go func() { _ = serverConn.Close() }()

			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			_, err := (&Client{conn: clientConn}).NextIndication(ctx, ServiceBasicConnect, CIDRadioState)
			if err == nil || !strings.Contains(err.Error(), "receiving MBIM message") {
				t.Fatalf("NextIndication() error = %v, want receiver error", err)
			}
		})
	}
}

func TestClientWatchSTKPACResultsReportsDecodeError(t *testing.T) {
	tests := []struct {
		name    string
		payload []byte
	}{
		{name: "truncated PAC", payload: []byte{1}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clientConn, serverConn := net.Pipe()
			t.Cleanup(func() { _ = clientConn.Close() })

			errCh := make(chan error, 1)
			go func() {
				defer close(errCh)
				defer serverConn.Close()
				_, err := serverConn.Write(mbimIndication(ServiceSTK, CIDSTKPAC, tt.payload))
				errCh <- err
			}()

			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			client := &Client{conn: clientConn}
			results, err := client.WatchSTKPACResults(ctx)
			if err != nil {
				t.Fatalf("WatchSTKPACResults() error = %v", err)
			}
			select {
			case result := <-results:
				if want := "parsing MBIM STK PAC: payload is truncated"; result.Err == nil || result.Err.Error() != want {
					t.Fatalf("result error = %v, want %q", result.Err, want)
				}
			case <-ctx.Done():
				t.Fatalf("waiting for STK PAC decode error: %v", ctx.Err())
			}
			if err := <-errCh; err != nil {
				t.Fatalf("device peer exchange error = %v", err)
			}
		})
	}
}
