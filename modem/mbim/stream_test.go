package mbim

import (
	"context"
	"encoding/binary"
	"reflect"
	"slices"
	"testing"
	"time"

	mbimproto "github.com/damonto/wwan-go/mbim"
)

func TestMergeWatchNotifications(t *testing.T) {
	tests := []struct {
		name        string
		current     []mbimproto.DeviceServiceSubscribeEntry
		requested   []mbimproto.DeviceServiceSubscribeEntry
		want        []mbimproto.DeviceServiceSubscribeEntry
		wantChanged bool
	}{
		{
			name: "merges services and CIDs",
			current: []mbimproto.DeviceServiceSubscribeEntry{{
				ServiceID: mbimproto.ServiceBasicConnect,
				CIDs:      []uint32{mbimproto.CIDSignalState},
			}},
			requested: []mbimproto.DeviceServiceSubscribeEntry{
				{ServiceID: mbimproto.ServiceBasicConnect, CIDs: []uint32{mbimproto.CIDRegisterState}},
				{ServiceID: mbimproto.ServiceSMS, CIDs: []uint32{mbimproto.CIDSMSRead, mbimproto.CIDSMSMessageStoreStatus}},
			},
			want: []mbimproto.DeviceServiceSubscribeEntry{
				{ServiceID: mbimproto.ServiceBasicConnect, CIDs: []uint32{mbimproto.CIDSignalState, mbimproto.CIDRegisterState}},
				{ServiceID: mbimproto.ServiceSMS, CIDs: []uint32{mbimproto.CIDSMSRead, mbimproto.CIDSMSMessageStoreStatus}},
			},
			wantChanged: true,
		},
		{
			name: "keeps existing subscriptions",
			current: []mbimproto.DeviceServiceSubscribeEntry{{
				ServiceID: mbimproto.ServiceUSSD,
				CIDs:      []uint32{mbimproto.CIDUSSD},
			}},
			requested: []mbimproto.DeviceServiceSubscribeEntry{{
				ServiceID: mbimproto.ServiceUSSD,
				CIDs:      []uint32{mbimproto.CIDUSSD},
			}},
			want: []mbimproto.DeviceServiceSubscribeEntry{{
				ServiceID: mbimproto.ServiceUSSD,
				CIDs:      []uint32{mbimproto.CIDUSSD},
			}},
		},
		{
			name: "empty CID list subscribes to all notifications",
			requested: []mbimproto.DeviceServiceSubscribeEntry{
				{ServiceID: mbimproto.ServiceSMS},
				{ServiceID: mbimproto.ServiceSMS, CIDs: []uint32{mbimproto.CIDSMSRead, mbimproto.CIDSMSRead}},
			},
			want: []mbimproto.DeviceServiceSubscribeEntry{{
				ServiceID: mbimproto.ServiceSMS,
			}},
			wantChanged: true,
		},
		{
			name: "deduplicates CIDs for a new service",
			requested: []mbimproto.DeviceServiceSubscribeEntry{{
				ServiceID: mbimproto.ServiceSMS,
				CIDs:      []uint32{mbimproto.CIDSMSRead, mbimproto.CIDSMSRead},
			}},
			want: []mbimproto.DeviceServiceSubscribeEntry{{
				ServiceID: mbimproto.ServiceSMS,
				CIDs:      []uint32{mbimproto.CIDSMSRead},
			}},
			wantChanged: true,
		},
		{
			name: "widens an existing service to all notifications",
			current: []mbimproto.DeviceServiceSubscribeEntry{{
				ServiceID: mbimproto.ServiceBasicConnect,
				CIDs:      []uint32{mbimproto.CIDSignalState},
			}},
			requested: []mbimproto.DeviceServiceSubscribeEntry{{
				ServiceID: mbimproto.ServiceBasicConnect,
			}},
			want: []mbimproto.DeviceServiceSubscribeEntry{{
				ServiceID: mbimproto.ServiceBasicConnect,
			}},
			wantChanged: true,
		},
		{
			name: "all notifications absorb narrower requests",
			current: []mbimproto.DeviceServiceSubscribeEntry{{
				ServiceID: mbimproto.ServiceUSSD,
			}},
			requested: []mbimproto.DeviceServiceSubscribeEntry{{
				ServiceID: mbimproto.ServiceUSSD,
				CIDs:      []uint32{mbimproto.CIDUSSD},
			}},
			want: []mbimproto.DeviceServiceSubscribeEntry{{
				ServiceID: mbimproto.ServiceUSSD,
			}},
		},
	}

	cloneEntries := func(entries []mbimproto.DeviceServiceSubscribeEntry) []mbimproto.DeviceServiceSubscribeEntry {
		cloned := slices.Clone(entries)
		for i := range cloned {
			cloned[i].CIDs = slices.Clone(cloned[i].CIDs)
		}
		return cloned
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			currentBefore := cloneEntries(tt.current)
			requestedBefore := cloneEntries(tt.requested)
			got, changed := mergeWatchNotifications(tt.current, tt.requested)
			if changed != tt.wantChanged {
				t.Fatalf("mergeWatchNotifications() changed = %t, want %t", changed, tt.wantChanged)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("mergeWatchNotifications() = %+v, want %+v", got, tt.want)
			}
			if !reflect.DeepEqual(tt.current, currentBefore) || !reflect.DeepEqual(tt.requested, requestedBefore) {
				t.Fatal("mergeWatchNotifications() modified its input")
			}
			if len(got) > 0 && len(got[0].CIDs) > 0 {
				got[0].CIDs[0] = 0
				if !reflect.DeepEqual(tt.current, currentBefore) || !reflect.DeepEqual(tt.requested, requestedBefore) {
					t.Fatal("mergeWatchNotifications() reused an input CID slice")
				}
			}
		})
	}
}

func TestShouldRetrySIMState(t *testing.T) {
	tests := []struct {
		name     string
		state    SIMState
		attempts int
		want     bool
	}{
		{name: "unknown state starts retrying", state: SIMStateUnknown, want: true},
		{name: "last retry is allowed", state: SIMStateUnknown, attempts: watchSIMRetryLimit - 1, want: true},
		{name: "retry limit is bounded", state: SIMStateUnknown, attempts: watchSIMRetryLimit},
		{name: "ready state does not retry", state: SIMStateReady},
		{name: "locked state does not retry", state: SIMStateLocked},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := shouldRetrySIMState(tt.state, tt.attempts); got != tt.want {
				t.Errorf("shouldRetrySIMState(%d, %d) = %t, want %t", tt.state, tt.attempts, got, tt.want)
			}
		})
	}
}

func TestWatchSignalIndications(t *testing.T) {
	backend, modem := newMessagingTestBackend(t, nil, mbimproto.StatusNone)
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	stream, err := backend.WatchSignal(ctx)
	if err != nil {
		t.Fatal(err)
	}
	next := func() Result[Signal] {
		t.Helper()
		select {
		case result, ok := <-stream:
			if !ok {
				t.Fatal("WatchSignal closed before delivering the next result")
			}
			return result
		case <-ctx.Done():
			t.Fatalf("waiting for signal: %v", ctx.Err())
			return Result[Signal]{}
		}
	}
	if got := next(); got.Err != nil || len(got.Value.Radios) != 0 {
		t.Fatalf("initial signal = %+v, want unknown RSSI", got)
	}
	emit := func(data []byte) {
		t.Helper()
		if err := modem.write(testIndication(mbimproto.ServiceBasicConnect, mbimproto.CIDSignalState, data)); err != nil {
			t.Fatal(err)
		}
	}
	data := make([]byte, 20)
	binary.LittleEndian.PutUint32(data, 31)
	emit(data)
	if got := next(); got.Err != nil || got.Value.Quality != 100 {
		t.Fatalf("updated signal = %+v, want full signal", got)
	}
	emit(data[:4])
	if got, want := next(), "parsing MBIM signal state: payload is truncated"; got.Err == nil || got.Err.Error() != want {
		t.Fatalf("truncated signal error = %v, want %q", got.Err, want)
	}
	select {
	case _, ok := <-stream:
		if ok {
			t.Fatal("unexpected signal after decode error")
		}
	case <-ctx.Done():
		t.Fatal("WatchSignal did not stop after decode error")
	}
}
