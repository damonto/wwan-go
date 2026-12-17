package qcom

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/damonto/wwan-go/qcom/idl/cat2"
)

const (
	catOwnerProbeTimeout = 2 * time.Second
	// Qualcomm CAT keeps CATI_MAX_CLIDS at five in the reference stack; probing
	// beyond that can hang older firmware instead of returning InvalidClientId.
	catMaxClientID = 5
)

type CATServiceState struct {
	RawGlobalMask     uint32
	RawClientMask     uint32
	DecodedGlobalMask uint32
	DecodedClientMask uint32
	FullFunctionMask  uint32
}

type CATEventClaimConfig struct {
	RawMask            uint32
	FullFunctionMask   uint32
	CandidateClientIDs []uint8
}

type CATEventClaim struct {
	Service          ServiceType
	ClientID         uint8
	ReleasedClientID uint8
	StateBefore      CATServiceState
}

func (c *CAT) ServiceState(ctx context.Context) (CATServiceState, error) {
	service, clientID, err := c.client.catClient(ctx)
	if err != nil {
		return CATServiceState{}, err
	}

	r, err := catCall(ctx, c.client, service, clientID, &cat2.GetServiceStateRequest{})
	if err != nil {
		return CATServiceState{}, fmt.Errorf("reading QMI CAT service state: %w", err)
	}
	return catServiceState(r), nil
}

func (c *CAT) ForceClaimEvents(ctx context.Context, config CATEventClaimConfig) (CATEventClaim, error) {
	if config.RawMask == 0 && config.FullFunctionMask == 0 {
		return CATEventClaim{}, errors.New("claiming QMI CAT events: event mask is empty")
	}

	service, clientID, err := c.client.catClient(ctx)
	if err != nil {
		return CATEventClaim{}, err
	}

	claim := CATEventClaim{Service: service, ClientID: clientID}
	release := func() {
		// Cleanup cannot replace the claim error returned by the caller.
		_ = c.client.releaseCATClient(ctx, service, clientID)
	}
	ok, rawConflict, err := c.trySetEventReport(ctx, service, clientID, config.RawMask, config.FullFunctionMask)
	if err != nil {
		return CATEventClaim{}, err
	}
	if ok {
		return claim, nil
	}
	if !rawConflict {
		release()
		return CATEventClaim{}, errors.New("claiming QMI CAT events: registration rejected without raw event conflict")
	}

	state, err := c.ServiceState(ctx)
	if err != nil {
		release()
		return CATEventClaim{}, err
	}
	claim.StateBefore = state
	if state.RawGlobalMask&config.RawMask == 0 {
		release()
		return CATEventClaim{}, fmt.Errorf("claiming QMI CAT events: raw global mask 0x%08X does not contain requested mask 0x%08X", state.RawGlobalMask, config.RawMask)
	}

	candidates := config.CandidateClientIDs
	if len(candidates) == 0 {
		candidates = catCandidateClientIDs(clientID)
	}
	for _, candidate := range candidates {
		owner, err := c.eventOwner(ctx, service, clientID, config.RawMask, candidate)
		if err != nil || owner == 0 {
			continue
		}
		if err := c.releaseServiceClientID(ctx, service, owner); err != nil {
			release()
			return CATEventClaim{}, fmt.Errorf("claiming QMI CAT events: release owner client %d: %w", owner, err)
		}
		ok, _, err := c.trySetEventReport(ctx, service, clientID, config.RawMask, config.FullFunctionMask)
		if err != nil {
			release()
			return CATEventClaim{}, err
		}
		if ok {
			claim.ReleasedClientID = owner
			return claim, nil
		}
	}

	release()
	return CATEventClaim{}, fmt.Errorf("claiming QMI CAT events: raw mask 0x%08X is still owned by another CAT client", config.RawMask)
}

func (c *CAT) eventOwner(ctx context.Context, service ServiceType, ownClientID uint8, rawMask uint32, candidate uint8) (uint8, error) {
	if candidate == 0 || candidate == ownClientID {
		return 0, nil
	}
	state, err := c.serviceStateForClient(ctx, service, candidate, catOwnerProbeTimeout)
	if err != nil {
		return 0, err
	}
	if state.RawClientMask&rawMask == 0 {
		return 0, nil
	}
	return candidate, nil
}

func (c *CAT) serviceStateForClient(ctx context.Context, service ServiceType, clientID uint8, timeout time.Duration) (CATServiceState, error) {
	if err := c.client.mu.LockContext(ctx); err != nil {
		return CATServiceState{}, err
	}
	defer c.client.mu.Unlock()
	if !c.client.isOpenLocked() {
		return CATServiceState{}, errClientClosed
	}
	resp, err := c.client.sendRequest(ctx, service, clientID, cat2.MessageGetServiceState, nil, timeout)
	if err != nil {
		return CATServiceState{}, err
	}
	if err := resultOK(resp); err != nil {
		return CATServiceState{}, err
	}
	var state cat2.GetServiceStateResponse
	if err := state.UnmarshalTLVs(resp.TLVs); err != nil {
		return CATServiceState{}, err
	}
	return catServiceState(&state), nil
}

func (c *CAT) releaseServiceClientID(ctx context.Context, service ServiceType, clientID uint8) error {
	if err := c.client.mu.LockContext(ctx); err != nil {
		return err
	}
	defer c.client.mu.Unlock()
	if !c.client.isOpenLocked() {
		return errClientClosed
	}
	return c.client.releaseServiceClientIDLocked(ctx, service, clientID)
}

func (c *CAT) trySetEventReport(ctx context.Context, service ServiceType, clientID uint8, rawMask, fullMask uint32) (bool, bool, error) {
	resp, err := c.registerEvents(ctx, service, clientID, rawMask, fullMask)
	if err != nil {
		return false, false, fmt.Errorf("registering QMI CAT events: %w", err)
	}
	var r cat2.SetEventReportResponse
	if err := r.UnmarshalTLVs(resp.TLVs); err != nil {
		return false, false, err
	}
	rawConflict := r.PcEvtReportReqErrMask != nil && *r.PcEvtReportReqErrMask&rawMask != 0
	if err := eventRegistrationError(&r, rawMask, fullMask); err != nil {
		return false, rawConflict, nil
	}
	if err := resultOK(resp); err != nil {
		return false, rawConflict, nil
	}
	return true, false, nil
}

func catServiceState(r *cat2.GetServiceStateResponse) CATServiceState {
	s := CATServiceState{RawGlobalMask: r.CATServiceState.CATCommonEvtRegStateMask, RawClientMask: r.CATServiceState.PcEvtReportMask}
	if d := r.DecodedCATServiceState; d != nil {
		s.DecodedGlobalMask, s.DecodedClientMask = d.CATCommonEvtRegStateMask, d.PcEvtReportMask
	}
	if v := r.PcFullFuncEvtReportMask; v != nil {
		s.FullFunctionMask = *v
	}
	return s
}

func catCandidateClientIDs(ownClientID uint8) []uint8 {
	ids := make([]uint8, 0, catMaxClientID-1)
	for id := uint8(1); id <= catMaxClientID; id++ {
		if id != ownClientID {
			ids = append(ids, id)
		}
	}
	return ids
}
