package mbim

import (
	"context"
	"errors"
	"math"
	"reflect"
	"slices"
	"testing"

	mbimproto "github.com/damonto/wwan-go/mbim"
)

func TestPopulateActiveSIMSlot(t *testing.T) {
	tests := []struct {
		name  string
		slots []SIMSlot
		sim   SIMInfo
		want  []SIMSlot
	}{
		{
			name:  "copies identity and ATR only to active slot",
			slots: []SIMSlot{{Index: 1}, {Index: 2, Active: true}},
			sim:   SIMInfo{ICCID: "8986001234567890123", EID: "89049032000000000000000000000001", ATR: []byte{0x3B, 0x00}},
			want:  []SIMSlot{{Index: 1}, {Index: 2, Active: true, ICCID: "8986001234567890123", EID: "89049032000000000000000000000001", ATR: []byte{0x3B, 0x00}}},
		},
		{
			name:  "does not guess when mapping has no active slot",
			slots: []SIMSlot{{Index: 1}, {Index: 2}},
			sim:   SIMInfo{ICCID: "8986001234567890123"},
			want:  []SIMSlot{{Index: 1}, {Index: 2}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			populateActiveSIMSlot(tt.slots, tt.sim)
			if !reflect.DeepEqual(tt.slots, tt.want) {
				t.Errorf("SIM slots = %+v, want %+v", tt.slots, tt.want)
			}
			if len(tt.sim.ATR) == 0 {
				return
			}
			for i := range tt.slots {
				if !tt.slots[i].Active {
					continue
				}
				tt.slots[i].ATR[0] = 0
				if tt.sim.ATR[0] == 0 {
					t.Fatal("populateActiveSIMSlot() returned an aliased ATR")
				}
			}
		})
	}
}

func TestSIMInfoFromSubscriber(t *testing.T) {
	tests := []struct {
		name  string
		ready mbimproto.SubscriberReadyStatusResponse
		want  SIMInfo
	}{
		{
			name: "legacy active slot defaults to slot one",
			ready: mbimproto.SubscriberReadyStatusResponse{
				ReadyState:       mbimproto.SubscriberReadyStateInitialized,
				SlotID:           math.MaxUint32,
				SIMICCID:         "8986001234567890123",
				SubscriberID:     "460001234567890",
				TelephoneNumbers: []string{"+123"},
			},
			want: SIMInfo{
				State:      SIMStateReady,
				Slot:       1,
				ICCID:      "8986001234567890123",
				IMSI:       "460001234567890",
				OwnNumbers: []string{"+123"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := simInfoFromSubscriber(tt.ready)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("simInfoFromSubscriber() = %+v, want %+v", got, tt.want)
			}
			got.OwnNumbers[0] = "changed"
			if tt.ready.TelephoneNumbers[0] != "+123" {
				t.Fatal("simInfoFromSubscriber() reused the response telephone number slice")
			}
		})
	}
}

type fakeSIMPINReader struct {
	pin   mbimproto.PINInfo
	err   error
	calls int
}

func (r *fakeSIMPINReader) PIN(context.Context) (mbimproto.PINInfo, error) {
	r.calls++
	return r.pin, r.err
}

func TestResolveSubscriberSIMState(t *testing.T) {
	queryErr := errors.New("PIN query unavailable")
	tests := []struct {
		name         string
		readyState   mbimproto.SubscriberReadyState
		pin          mbimproto.PINInfo
		pinErr       error
		wantState    SIMState
		wantPINValid bool
		wantCalls    int
	}{
		{
			name:       "initialized with PIN unlocked is ready",
			readyState: mbimproto.SubscriberReadyStateInitialized,
			pin:        mbimproto.PINInfo{Type: mbimproto.PINTypePIN1, State: mbimproto.PINStateUnlocked, RemainingAttempts: 3},
			wantState:  SIMStateReady, wantPINValid: true, wantCalls: 1,
		},
		{
			name:       "transient device lock with PIN unlocked is unknown",
			readyState: mbimproto.SubscriberReadyStateDeviceLocked,
			pin:        mbimproto.PINInfo{Type: mbimproto.PINTypePIN1, State: mbimproto.PINStateUnlocked, RemainingAttempts: 3},
			wantState:  SIMStateUnknown, wantPINValid: true, wantCalls: 1,
		},
		{
			name:       "PIN1 lock is locked",
			readyState: mbimproto.SubscriberReadyStateDeviceLocked,
			pin:        mbimproto.PINInfo{Type: mbimproto.PINTypePIN1, State: mbimproto.PINStateLocked, RemainingAttempts: 2},
			wantState:  SIMStateLocked, wantPINValid: true, wantCalls: 1,
		},
		{
			name:       "PUK1 lock is locked",
			readyState: mbimproto.SubscriberReadyStateInitialized,
			pin:        mbimproto.PINInfo{Type: mbimproto.PINTypePUK1, State: mbimproto.PINStateLocked, RemainingAttempts: 8},
			wantState:  SIMStateLocked, wantPINValid: true, wantCalls: 1,
		},
		{
			name:       "personalization lock is not reported as SIM PIN",
			readyState: mbimproto.SubscriberReadyStateDeviceLocked,
			pin:        mbimproto.PINInfo{Type: mbimproto.PINTypeNetwork, State: mbimproto.PINStateLocked, RemainingAttempts: 5},
			wantState:  SIMStateUnknown, wantPINValid: true, wantCalls: 1,
		},
		{
			name:         "PIN required status assumes PIN1",
			readyState:   mbimproto.SubscriberReadyStateDeviceLocked,
			pinErr:       mbimproto.StatusPINRequired,
			wantState:    SIMStateLocked,
			wantPINValid: true,
			wantCalls:    1,
		},
		{
			name:       "PIN required status preserves response",
			readyState: mbimproto.SubscriberReadyStateDeviceLocked,
			pin:        mbimproto.PINInfo{Type: mbimproto.PINTypePIN1, State: mbimproto.PINStateLocked, RemainingAttempts: 1},
			pinErr:     mbimproto.StatusPINRequired,
			wantState:  SIMStateLocked, wantPINValid: true, wantCalls: 1,
		},
		{
			name:       "PIN query failure keeps subscriber state",
			readyState: mbimproto.SubscriberReadyStateDeviceLocked,
			pinErr:     queryErr,
			wantState:  SIMStateUnknown, wantCalls: 1,
		},
		{
			name:       "not initialized skips PIN query",
			readyState: mbimproto.SubscriberReadyStateNotInitialized,
			pin:        mbimproto.PINInfo{Type: mbimproto.PINTypePIN1, State: mbimproto.PINStateLocked},
			wantState:  SIMStateUnknown,
		},
		{
			name:       "missing SIM skips PIN query",
			readyState: mbimproto.SubscriberReadyStateSIMNotInserted,
			pin:        mbimproto.PINInfo{Type: mbimproto.PINTypePIN1, State: mbimproto.PINStateLocked},
			wantState:  SIMStateAbsent,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reader := &fakeSIMPINReader{pin: tt.pin, err: tt.pinErr}
			gotState, gotPIN, gotPINValid := resolveSubscriberSIMState(t.Context(), tt.readyState, reader)
			if gotState != tt.wantState {
				t.Errorf("resolveSubscriberSIMState() state = %d, want %d", gotState, tt.wantState)
			}
			if gotPINValid != tt.wantPINValid {
				t.Errorf("resolveSubscriberSIMState() PIN valid = %t, want %t", gotPINValid, tt.wantPINValid)
			}
			wantPIN := tt.pin
			if tt.wantCalls == 0 {
				wantPIN = mbimproto.PINInfo{}
			}
			if gotPIN != wantPIN {
				t.Errorf("resolveSubscriberSIMState() PIN = %+v, want %+v", gotPIN, wantPIN)
			}
			if reader.calls != tt.wantCalls {
				t.Errorf("PIN() call count = %d, want %d", reader.calls, tt.wantCalls)
			}
		})
	}
}

type fakeSIMATRReader struct {
	responses []struct {
		atr []byte
		err error
	}
	calls int
}

func (r *fakeSIMATRReader) QueryUICCATR(context.Context) ([]byte, error) {
	response := r.responses[r.calls]
	r.calls++
	return response.atr, response.err
}

func TestReadSIMATR(t *testing.T) {
	errATR := errors.New("ATR unavailable")
	tests := []struct {
		name      string
		state     mbimproto.SubscriberReadyState
		responses []struct {
			atr []byte
			err error
		}
		want [][]byte
	}{
		{
			name:  "not initialized SIM skips ATR",
			state: mbimproto.SubscriberReadyStateNotInitialized,
			want:  [][]byte{nil},
		},
		{
			name:  "missing SIM skips ATR",
			state: mbimproto.SubscriberReadyStateSIMNotInserted,
			want:  [][]byte{nil},
		},
		{
			name:  "bad SIM skips ATR",
			state: mbimproto.SubscriberReadyStateBadSIM,
			want:  [][]byte{nil},
		},
		{
			name:  "failed SIM skips ATR",
			state: mbimproto.SubscriberReadyStateFailure,
			want:  [][]byte{nil},
		},
		{
			name:  "locked SIM reads ATR",
			state: mbimproto.SubscriberReadyStateDeviceLocked,
			responses: []struct {
				atr []byte
				err error
			}{{atr: []byte{0x3B, 0x80, 0x81, 0x2F, 0x82, 0xAC}}},
			want: [][]byte{{0x3B, 0x80, 0x81, 0x2F, 0x82, 0xAC}},
		},
		{
			name:  "ready SIM reads ATR",
			state: mbimproto.SubscriberReadyStateInitialized,
			responses: []struct {
				atr []byte
				err error
			}{{atr: []byte{0x3B, 0x00}}},
			want: [][]byte{{0x3B, 0x00}},
		},
		{
			name:  "not activated SIM reads ATR",
			state: mbimproto.SubscriberReadyStateNotActivated,
			responses: []struct {
				atr []byte
				err error
			}{{atr: []byte{0x3B, 0x80}}},
			want: [][]byte{{0x3B, 0x80}},
		},
		{
			name:  "profileless eSIM reads ATR",
			state: mbimproto.SubscriberReadyStateNoESIMProfile,
			responses: []struct {
				atr []byte
				err error
			}{{atr: []byte{0x3B, 0x9F, 0x96, 0x80, 0x1F}}},
			want: [][]byte{{0x3B, 0x9F, 0x96, 0x80, 0x1F}},
		},
		{
			name:  "transient failure is retried",
			state: mbimproto.SubscriberReadyStateDeviceLocked,
			responses: []struct {
				atr []byte
				err error
			}{
				{err: errATR},
				{atr: []byte{0x3B, 0x80, 0x81, 0x2F, 0x82, 0xAC}},
			},
			want: [][]byte{nil, {0x3B, 0x80, 0x81, 0x2F, 0x82, 0xAC}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reader := &fakeSIMATRReader{responses: tt.responses}
			for i, want := range tt.want {
				got := readSIMATR(t.Context(), tt.state, reader)
				if !slices.Equal(got, want) {
					t.Fatalf("readSIMATR() call %d = % X, want % X", i+1, got, want)
				}
				if len(got) > 0 {
					got[0] = 0
					if tt.responses[i].atr[0] == 0 {
						t.Fatal("readSIMATR() returned an aliased ATR")
					}
				}
			}
			if reader.calls != len(tt.responses) {
				t.Fatalf("QueryUICCATR() call count = %d, want %d", reader.calls, len(tt.responses))
			}
		})
	}
}
