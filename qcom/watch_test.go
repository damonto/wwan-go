package qcom

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/damonto/wwan-go/qcom/idl/dsd"
	"github.com/damonto/wwan-go/qcom/idl/loc"
	"github.com/damonto/wwan-go/qcom/idl/wds"
	"github.com/damonto/wwan-go/qcom/tlv"
)

func TestSwitchDDSImmediateResult(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	tr := &pdcTestTransport{t: t, calls: []pdcTransportCall{{
		check: func(req Request) {
			if req.Service != 0x2a || req.ClientID != 7 || req.MessageID != 0x4e {
				t.Fatalf("switch request %+v", req)
			}
			assertTLV(t, req.TLVs, 1, []byte{2, 0, 0, 0})
			assertTLV(t, req.TLVs, 16, []byte{1, 0, 0, 0})
		},
		resp:        successResponse(0x4e),
		indications: []Indication{{MessageID: 0x4e, TLVs: tlv.TLVs{tlv.Uint(1, uint32(1))}}},
	}}}
	c := &Client{transport: tr, clientIDs: map[ServiceType]uint8{dsd.Service: 7}}
	result, err := c.DSDSwitchDDS(ctx, dsd.SwitchDdsRequest{
		Subscription:  dsd.SecondarySubs,
		DdsSwitchType: new(dsd.DdsSwitchTemporary),
	})
	if err != nil || result.DdsSwitchResult != dsd.DdsSwitchNotAllowed {
		t.Fatalf("result %+v, %v", result, err)
	}
}

func TestSerializedOperationCancellation(t *testing.T) {
	c := new(Client)
	c.locMu.Lock()
	defer c.locMu.Unlock()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := CallLOC(ctx, c, &loc.GetOperationModeRequest{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("waiting for LOC lock: %v", err)
	}
}

func TestSharedDDSWatch(t *testing.T) {
	tr := &pdcTestTransport{t: t}
	for _, flag := range []byte{1, 0} {
		tr.calls = append(tr.calls, pdcTransportCall{resp: successResponse(0x38), check: func(req Request) {
			if req.MessageID != 0x38 || req.Service != 0x2a || req.ClientID != 7 {
				t.Fatalf("registration %+v", req)
			}
			assertTLV(t, req.TLVs, 0x18, []byte{flag})
		}})
	}
	c := &Client{transport: tr, clientIDs: map[ServiceType]uint8{dsd.Service: 7}}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	first, stopFirst := context.WithCancel(ctx)
	defer stopFirst()
	second, stopSecond := context.WithCancel(ctx)
	defer stopSecond()
	a, err := c.DSDWatchCurrentDDS(first)
	if err != nil {
		t.Fatal(err)
	}
	b, err := c.DSDWatchCurrentDDS(second)
	if err != nil {
		t.Fatal(err)
	}
	stopFirst()
	if _, ok := <-a; ok || tr.callCount() != 1 {
		t.Fatal("first close deregistered shared watch")
	}
	tr.emit(Indication{MessageID: 0x50, TLVs: tlv.TLVs{tlv.Uint(1, uint32(2))}})
	if v, ok := <-b; !ok || v.Dds != dsd.SecondarySubs {
		t.Fatalf("update %+v, open %v", v, ok)
	}
	stopSecond()
	if _, ok := <-b; ok || tr.callCount() != 2 {
		t.Fatal("last close did not deregister")
	}
}

func TestProfileEventFilters(t *testing.T) {
	for _, fail := range []bool{false, true} {
		name := "shared filter"
		if fail {
			name = "activation rollback"
		}
		t.Run(name, func(t *testing.T) {
			tr := &pdcTestTransport{t: t}
			for _, step := range []struct {
				id    MessageID
				tag   byte
				value []byte
			}{
				{0xa7, 16, []byte{2, 0, 3, 1, 7}}, {3, 0x19, []byte{1}}, {0xa7, 16, []byte{0}}, {3, 0x19, []byte{0}},
			} {
				call := pdcTransportCall{resp: successResponse(step.id), check: func(req Request) {
					if req.MessageID != step.id || req.Service != 1 {
						t.Errorf("profile request %+v", req)
					}
					assertTLV(t, req.TLVs, step.tag, step.value)
				}}
				if fail && step.id == 3 {
					call.resp = errorResponse(3, QMIErrorInvalidArgument)
				}
				tr.calls = append(tr.calls, call)
			}
			c := &Client{transport: tr, clientIDs: map[ServiceType]uint8{wds.Service: 7}}
			filter := []wds.ProfileEventRegisterType{{ProfileType: 1, ProfileIndex: 7}, {ProfileIndex: 3}, {ProfileIndex: 3}}
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			a, err := c.WDSWatchProfileChanges(ctx, filter)
			if fail {
				if !errors.Is(err, QMIErrorInvalidArgument) || len(c.watches[wds.Service].profiles) != 0 || tr.callCount() != 3 {
					t.Fatalf("rollback: %v, %d calls", err, tr.callCount())
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			b, err := c.WDSWatchProfileChanges(ctx, filter)
			if err != nil {
				t.Fatal(err)
			}
			tr.emit(Indication{MessageID: 0xa8, TLVs: tlv.TLVs{tlv.Bytes(16, []byte{1, 7, 3})}})
			for _, ch := range []<-chan wds.ProfileEventRegisterIndication{a, b} {
				if v := <-ch; v.ProfileChangedInd == nil || v.ProfileChangedInd.ProfileIndex != 7 {
					t.Fatalf("event %+v", v)
				}
			}
			cancel()
			<-a
			<-b
			if tr.callCount() != 4 || len(c.watches[wds.Service].profiles) != 0 {
				t.Fatalf("cleanup: %d calls", tr.callCount())
			}
		})
	}
}
