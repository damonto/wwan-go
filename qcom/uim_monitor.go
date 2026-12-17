package qcom

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"time"

	"github.com/damonto/wwan-go/qcom/idl/uim"
	"github.com/damonto/wwan-go/qcom/tlv"
)

const (
	monitorCleanupTimeout = 5 * time.Second
)

// WatchCardStatus subscribes to logical UIM card and application changes.
func (c *Client) WatchCardStatus(ctx context.Context) (<-chan CardStatus, error) {
	mask := uint32(uim.EventRegistrationFlagCardStatus)
	if c.LogicalSlot() > 2 {
		mask = uim.EventRegistrationFlagExtendedCardStatus
	}
	watchCtx, streams, err := c.startWatch(ctx, uim.Service, uimEventMask(mask), uim.MessageStatusChange)
	if err != nil {
		return nil, fmt.Errorf("watching QMI UIM card status: %w", err)
	}
	indications := streams.inputs[0]
	out := make(chan CardStatus, 8)
	go func() {
		defer close(out)
		defer streams.release()

		for ind := range indications {
			status, err := decodeCardStatusChange(ind.TLVs)
			if err != nil {
				return
			}
			if !sendWatch(watchCtx, c, out, status) {
				return
			}
		}
	}()
	return out, nil
}

func (c *Client) WatchSlotStatus(ctx context.Context) (<-chan SlotStatus, error) {
	watchCtx, streams, err := c.startWatch(ctx, uim.Service, uimEventMask(uim.EventRegistrationFlagPhysicalSlotStatus), uim.MessageSlotStatusChange)
	if err != nil {
		return nil, fmt.Errorf("watching QMI UIM slot status: %w", err)
	}
	indications := streams.inputs[0]
	out := make(chan SlotStatus, 8)
	go func() {
		defer close(out)
		defer streams.release()

		for ind := range indications {
			status, err := decodeSlotStatusChange(ind.TLVs)
			if err != nil {
				return
			}
			if !sendWatch(watchCtx, c, out, status) {
				return
			}
		}
	}()
	return out, nil
}

// WatchRefreshFiles watches refresh events for specific UIM files. Only one
// refresh watcher may be active on a Client at a time. The returned channel
// closes if a required refresh protocol response fails.
func (c *Client) WatchRefreshFiles(ctx context.Context, req RefreshWatchConfig) (<-chan RefreshEvent, error) {
	if len(req.Files) == 0 {
		return nil, errors.New("watching QMI UIM refresh files: file list is empty")
	}
	if err := validateUIMAIDLength(req.AID); err != nil {
		return nil, fmt.Errorf("watching QMI UIM refresh files: %w", err)
	}

	tlvs, err := refreshRegisterTLVs(req, true)
	if err != nil {
		return nil, fmt.Errorf("watching QMI UIM refresh files: %w", err)
	}
	off, err := refreshRegisterTLVs(req, false)
	if err != nil {
		return nil, err
	}
	return c.watchRefresh(ctx, uim.MessageRefreshRegister, tlvs, off)
}

// WatchRefreshAll watches all refresh events for a UIM session. Only one
// refresh watcher may be active on a Client at a time. The returned channel
// closes if a required refresh protocol response fails.
func (c *Client) WatchRefreshAll(ctx context.Context, session uim.SessionType, aid []byte) (<-chan RefreshEvent, error) {
	if err := validateUIMAIDLength(aid); err != nil {
		return nil, fmt.Errorf("watching all QMI UIM refresh files: %w", err)
	}

	tlvs, err := refreshRegisterAllTLVs(session, aid, true)
	if err != nil {
		return nil, fmt.Errorf("watching all QMI UIM refresh files: %w", err)
	}
	off, err := refreshRegisterAllTLVs(session, aid, false)
	if err != nil {
		return nil, err
	}
	return c.watchRefresh(ctx, uim.MessageRefreshRegisterAll, tlvs, off)
}

func (c *Client) watchRefresh(ctx context.Context, id MessageID, on, off tlv.TLVs) (<-chan RefreshEvent, error) {
	reg := func(ctx context.Context, ep *watchEndpoint, enable bool) error {
		if !enable {
			ep.refresh = false
			return ep.send(ctx, id, off)
		}
		if ep.refresh {
			return errors.New("another QMI UIM refresh watcher is active")
		}
		if err := ep.send(ctx, id, on); err != nil {
			return err
		}
		ep.refresh = true
		return nil
	}
	ctx, streams, err := c.startWatch(ctx, uim.Service, reg, uim.MessageRefresh)
	if err != nil {
		return nil, fmt.Errorf("watching QMI UIM refresh: %w", err)
	}
	out := make(chan RefreshEvent, 8)
	go streams.endpoint.forwardRefreshEvents(ctx, streams.inputs[0], out, streams.release)
	return out, nil
}

func (c *Client) indicationTransport() (IndicationTransport, error) {
	return c.indicationTransportContext(context.Background())
}

func (c *Client) indicationTransportContext(ctx context.Context) (IndicationTransport, error) {
	if err := c.mu.LockContext(ctx); err != nil {
		return nil, err
	}
	defer c.mu.Unlock()
	if !c.isOpenLocked() {
		return nil, errClientClosed
	}
	transport, ok := c.transport.(IndicationTransport)
	if !ok {
		return nil, errors.New("QMI transport does not support indications")
	}
	return transport, nil
}

func uimEventMask(mask uint32) registration {
	return eventMask(uint64(mask), func(ctx context.Context, ep *watchEndpoint, mask uint64) error {
		return registerCommand(ctx, ep, &uim.EventRegRequest{EventMask: uint32(mask)})
	})
}

func (ep *watchEndpoint) forwardRefreshEvents(
	ctx context.Context,
	indications <-chan Indication,
	out chan<- RefreshEvent,
	cleanup func(),
) {
	defer close(out)
	defer cleanup()

	for ind := range indications {
		event, err := decodeRefreshEvent(ind.TLVs)
		if err != nil {
			return
		}
		switch {
		case event.Stage == uim.RefreshStageWaitForOK:
			if err := ep.allowRefresh(ctx, event); err != nil {
				return
			}
		case refreshNeedsImmediateCompletion(event):
			if err := ep.completeRefresh(ctx, event); err != nil {
				return
			}
		}

		if !trySendRefreshEvent(ctx, out, event) {
			return
		}
	}
}

// trySendRefreshEvent drops only the user-facing event; protocol ACK work is
// completed before this point.
func trySendRefreshEvent(ctx context.Context, out chan<- RefreshEvent, event RefreshEvent) bool {
	select {
	case <-ctx.Done():
		return false
	default:
	}

	select {
	case out <- event:
	case <-ctx.Done():
		return false
	default:
	}
	return true
}

func refreshNeedsImmediateCompletion(event RefreshEvent) bool {
	if event.Stage != uim.RefreshStageStart {
		return false
	}
	if event.Mode == uim.RefreshModeFcn {
		return true
	}
	if !isNonProvisioningSession(event.Session) {
		return false
	}
	switch event.Mode {
	case uim.RefreshModeInit,
		uim.RefreshModeInitFcn,
		uim.RefreshModeInitFullFcn,
		uim.RefreshModeAppReset,
		uim.RefreshMode3gReset:
		return true
	default:
		return false
	}
}

func isNonProvisioningSession(session uim.SessionType) bool {
	switch session {
	case uim.SessionTypeNonprovisioningSlot1,
		uim.SessionTypeNonprovisioningSlot2,
		uim.SessionTypeNonprovisioningSlot3,
		uim.SessionTypeNonprovisioningSlot4,
		uim.SessionTypeNonprovisioningSlot5:
		return true
	default:
		return false
	}
}

func (ep *watchEndpoint) allowRefresh(ctx context.Context, event RefreshEvent) error {
	tlvs, err := refreshOKTLVs(event.Session, event.AID, true)
	if err != nil {
		return fmt.Errorf("encoding QMI UIM refresh OK request: %w", err)
	}
	if err := ep.send(ctx, uim.MessageRefreshOK, tlvs); err != nil {
		return fmt.Errorf("sending QMI UIM refresh OK request: %w", err)
	}
	return nil
}

func (ep *watchEndpoint) completeRefresh(ctx context.Context, event RefreshEvent) error {
	tlvs, err := refreshCompleteTLVs(event.Session, event.AID, true)
	if err != nil {
		return fmt.Errorf("encoding QMI UIM refresh complete request: %w", err)
	}
	if err := ep.send(ctx, uim.MessageRefreshComplete, tlvs); err != nil {
		return fmt.Errorf("sending QMI UIM refresh complete request: %w", err)
	}
	return nil
}

func registerEventsTLVs(mask uint32) (tlv.TLVs, error) {
	return (&uim.EventRegRequest{EventMask: mask}).MarshalTLVs()
}

func refreshSession(session uim.SessionType, aid []byte) uim.SessionInformationType {
	return uim.SessionInformationType{SessionType: session, AID: aid}
}

func refreshOKTLVs(session uim.SessionType, aid []byte, allowed bool) (tlv.TLVs, error) {
	return (&uim.RefreshOKRequest{SessionInformation: refreshSession(session, aid), OKToRefresh: boolByte(allowed)}).MarshalTLVs()
}

func refreshCompleteTLVs(session uim.SessionType, aid []byte, success bool) (tlv.TLVs, error) {
	return (&uim.RefreshCompleteRequest{SessionInformation: refreshSession(session, aid), RefreshSuccess: boolByte(success)}).MarshalTLVs()
}

func refreshRegisterTLVs(req RefreshWatchConfig, register bool) (tlv.TLVs, error) {
	info := uim.RegisterRefreshType{RegisterFlag: boolByte(register), VoteForInit: boolByte(req.VoteForInit)}
	for _, file := range req.Files {
		id, path, err := splitFilePath(file.Path)
		if err != nil {
			return nil, err
		}
		info.Files = append(info.Files, uim.RegisterRefreshFileIDType{FileID: id, Path: path})
	}
	return (&uim.RefreshRegisterRequest{SessionInformation: refreshSession(req.Session, req.AID), RegisterRefresh: info}).MarshalTLVs()
}

func refreshRegisterAllTLVs(session uim.SessionType, aid []byte, register bool) (tlv.TLVs, error) {
	return (&uim.RefreshRegisterAllRequest{SessionInformation: refreshSession(session, aid), RegisterForRefresh: boolByte(register)}).MarshalTLVs()
}

func decodeRefreshEvent(tlvs tlv.TLVs) (RefreshEvent, error) {
	var raw uim.RefreshIndication
	if err := raw.UnmarshalTLVs(tlvs); err != nil {
		return RefreshEvent{}, err
	}
	event := raw.RefreshEvent
	if event == nil {
		return RefreshEvent{}, errors.New("reading refresh event: event TLV missing")
	}
	out := RefreshEvent{
		Stage:   event.Stage,
		Mode:    event.Mode,
		Session: event.SessionType,
		AID:     event.AID,
		Files:   make([]RefreshFile, 0, len(event.Files)),
	}
	for _, f := range event.Files {
		path, err := joinQMIFilePath(f.FileID, f.Path)
		if err != nil {
			return RefreshEvent{}, fmt.Errorf("reading refresh event: %w", err)
		}
		out.Files = append(out.Files, RefreshFile{FileID: f.FileID, Path: path})
	}
	return out, nil
}

func joinQMIFilePath(fileID uint16, path []byte) ([]byte, error) {
	if len(path)%2 != 0 {
		return nil, fmt.Errorf("QMI path %X length must be an even number of bytes", path)
	}

	out := make([]byte, 0, len(path)+2)
	for i := 0; i < len(path); i += 2 {
		out = append(out, path[i+1], path[i])
	}
	out = binary.BigEndian.AppendUint16(out, fileID)
	return out, nil
}

type RefreshFile struct {
	FileID uint16
	Path   []byte
}

type RefreshEvent struct {
	Stage   uim.RefreshStage
	Mode    uim.RefreshMode
	Session uim.SessionType
	AID     []byte
	Files   []RefreshFile
}

type RefreshWatchConfig struct {
	Session     uim.SessionType
	AID         []byte
	VoteForInit bool
	Files       []RefreshFile
}
