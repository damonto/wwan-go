package qcom

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/damonto/wwan-go/qcom/idl/cat2"
	"github.com/damonto/wwan-go/qcom/tlv"
)

const (
	catCleanupTimeout = 5 * time.Second
)

type CAT struct {
	client *Client
}

type CATConfiguration struct {
	Mode          cat2.ConfigMode
	CustomProfile []byte
}

type CATCommand struct {
	Ref                   uint32
	Data                  []byte
	ExpectedResponse      cat2.IndicationExpectedResponse
	ExpectedResponseKnown bool
}

type CATEventConfirmation struct {
	UserConfirmed *bool
	IconDisplayed *bool
}

// CAT v1 and CAT2 use the same commands here. Preserve the selected service
// and CID for the lifetime of the toolkit session.
func catCall[R tlvUnmarshaler](ctx context.Context, c *Client, service ServiceType, cid uint8, cmd Command[R]) (R, error) {
	_, id, out := cmd.QMICommand()
	fields, err := cmd.MarshalTLVs()
	if err != nil {
		return out, err
	}
	resp, err := c.requestService(ctx, service, cid, MessageID(id), fields)
	if err != nil {
		return out, err
	}
	return out, errors.Join(resultOK(resp), out.UnmarshalTLVs(resp.TLVs))
}

func (c *Client) catSlot() *cat2.SlotType { return &cat2.SlotType{Slot: cat2.Slot(c.slot)} }

func NewCAT(client *Client) *CAT {
	return &CAT{client: client}
}

func (c *CAT) Configuration(ctx context.Context) (CATConfiguration, error) {
	service, clientID, err := c.client.catClient(ctx)
	if err != nil {
		return CATConfiguration{}, err
	}
	resp, err := catCall(ctx, c.client, service, clientID, &cat2.GetConfigurationRequest{})
	if err != nil {
		return CATConfiguration{}, err
	}
	if resp.CATConfigMode == nil {
		return CATConfiguration{}, errors.New("reading QMI CAT configuration: mode TLV missing")
	}
	config := CATConfiguration{Mode: *resp.CATConfigMode, CustomProfile: optionalItems(resp.CustomTp)}
	return config, nil
}

func (c *CAT) SetConfiguration(ctx context.Context, config CATConfiguration) error {
	service, clientID, err := c.client.catClient(ctx)
	if err != nil {
		return err
	}
	if err := c.setConfiguration(ctx, service, clientID, config); err != nil {
		return fmt.Errorf("setting QMI CAT configuration: %w", err)
	}
	return nil
}

func (c *CAT) Commands(ctx context.Context, eventMask, fullFunctionMask uint32) (<-chan CATCommand, error) {
	commands, _, err := c.commands(ctx, CATEventClaimConfig{
		RawMask:          eventMask,
		FullFunctionMask: fullFunctionMask,
	}, false)
	return commands, err
}

// ForceClaimCommands installs the indication watch before force-claiming the
// requested events, so cached commands replayed during registration are not
// lost. Releasing another CAT client is disruptive and must be explicitly
// requested by the caller.
func (c *CAT) ForceClaimCommands(ctx context.Context, config CATEventClaimConfig) (<-chan CATCommand, CATEventClaim, error) {
	return c.commands(ctx, config, true)
}

func (c *CAT) commands(ctx context.Context, config CATEventClaimConfig, forceClaim bool) (<-chan CATCommand, CATEventClaim, error) {
	transport, err := c.client.indicationTransport()
	if err != nil {
		return nil, CATEventClaim{}, fmt.Errorf("watching QMI CAT commands: %w", err)
	}
	service, clientID, err := c.client.catClient(ctx)
	if err != nil {
		return nil, CATEventClaim{}, fmt.Errorf("watching QMI CAT commands: %w", err)
	}

	watchCtx, cancel := context.WithCancel(ctx)
	indications, err := transport.Indications(watchCtx, service, clientID, cat2.MessageSetEventReport)
	if err != nil {
		cancel()
		return nil, CATEventClaim{}, fmt.Errorf("watching QMI CAT commands: %w", err)
	}

	var claim CATEventClaim
	if forceClaim {
		claim, err = c.ForceClaimEvents(ctx, config)
	} else {
		err = c.setEventReport(ctx, service, clientID, config.RawMask, config.FullFunctionMask)
	}
	if err != nil {
		cancel()
		c.releaseCATClient(service, clientID)
		return nil, CATEventClaim{}, err
	}

	out := make(chan CATCommand, 8)
	go func() {
		defer close(out)
		defer c.releaseCATClient(service, clientID)
		defer cancel()

		for ind := range indications {
			command, err := decodeCATCommand(ind.TLVs)
			if err != nil {
				return
			}
			if !sendWatch(ctx, c.client, out, command) {
				return
			}
		}
	}()
	return out, claim, nil
}

func (c *CAT) TerminalResponse(ctx context.Context, ref uint32, response []byte) error {
	if len(response) > cat2.TerminalResponseMaxLength {
		return fmt.Errorf("sending QMI CAT terminal response: response length %d exceeds QMI CAT terminal response limit %d", len(response), cat2.TerminalResponseMaxLength)
	}

	service, clientID, err := c.client.catClient(ctx)
	if err != nil {
		return err
	}
	_, err = catCall(ctx, c.client, service, clientID, &cat2.SendTrRequest{
		TerminalResponse: cat2.TerminalResponseType{UIMRefID: ref, TerminalResponse: response}, Slot: c.client.catSlot(),
	})
	return err
}

func (c *CAT) EventConfirmation(ctx context.Context, confirmation CATEventConfirmation) error {
	service, clientID, err := c.client.catClient(ctx)
	if err != nil {
		return err
	}
	req := cat2.EventConfirmationRequest{Slot: c.client.catSlot()}
	if confirmation.UserConfirmed != nil {
		req.Confirm = &cat2.UserConfirmType{Confirm: boolByte(*confirmation.UserConfirmed)}
	}
	if confirmation.IconDisplayed != nil {
		req.Display = &cat2.UserIconDisplayType{Display: boolByte(*confirmation.IconDisplayed)}
	}
	_, err = catCall(ctx, c.client, service, clientID, &req)
	return err
}

func (c *CAT) Envelope(ctx context.Context, envelope []byte, envType cat2.EnvCmdType) (EnvelopeResponse, error) {
	resp, err := c.client.sendCATEnvelope(ctx, envelope, envType)
	if err != nil {
		return EnvelopeResponse{}, err
	}
	return resp, nil
}

func (c *CAT) TerminalProfile(ctx context.Context) ([]byte, error) {
	service, clientID, err := c.client.catClient(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := catCall(ctx, c.client, service, clientID, &cat2.GetTerminalProfileRequest{Slot: c.client.catSlot()})
	if err != nil {
		return nil, err
	}
	if resp.TerminalProfileData == nil {
		return nil, errors.New("reading QMI CAT terminal profile: profile TLV missing")
	}
	return *resp.TerminalProfileData, nil
}

// CachedProactiveCommand retrieves a recovery copy of a persistent proactive
// command. The returned command is historical state and must not receive a
// terminal response.
func (c *CAT) CachedProactiveCommand(ctx context.Context, commandID cat2.CachedCommandID) (CATCommand, error) {
	if commandID < cat2.CachedCommandIDSetupMenu || commandID > cat2.CachedCommandIDSetupIdleText {
		return CATCommand{}, fmt.Errorf("reading cached QMI CAT command: command ID %d is unsupported", commandID)
	}

	service, clientID, err := c.client.catClient(ctx)
	if err != nil {
		return CATCommand{}, err
	}
	r, err := catCall(ctx, c.client, service, clientID, &cat2.GetCachedProactiveCmdRequest{CommandID: commandID, Slot: c.client.catSlot()})
	if err != nil {
		return CATCommand{}, err
	}
	switch commandID {
	case cat2.CachedCommandIDSetupMenu:
		if v := r.SetupMenu; v != nil {
			return CATCommand{Ref: v.UIMRefID, Data: v.PcSetupMenu}, nil
		}
	case cat2.CachedCommandIDSetupEventList:
		if v := r.SetupEventListRaw; v != nil {
			return CATCommand{Ref: v.UIMRefID, Data: v.PcSetupEventList}, nil
		}
	case cat2.CachedCommandIDSetupIdleText:
		if v := r.IdleModeText; v != nil {
			return CATCommand{Ref: v.UIMRefID, Data: v.PcSetupIdleModeText}, nil
		}
	}
	return CATCommand{}, errors.New("cached proactive command missing")
}

func (c *CAT) registerEvents(ctx context.Context, service ServiceType, clientID uint8, raw, full uint32) (Response, error) {
	req := cat2.SetEventReportRequest{PcEvtReportReqMask: &raw, SlotMask: new(uint8(1 << (c.client.slot - 1)))}
	if full != 0 {
		req.PcFullFuncEvtReportReqMask = &full
	}
	fields, err := req.MarshalTLVs()
	if err != nil {
		return Response{}, err
	}
	return c.client.requestService(ctx, service, clientID, cat2.MessageSetEventReport, fields)
}

func (c *CAT) setEventReport(ctx context.Context, service ServiceType, clientID uint8, mask, full uint32) error {
	resp, err := c.registerEvents(ctx, service, clientID, mask, full)
	if err != nil {
		return fmt.Errorf("registering QMI CAT events: %w", err)
	}
	if err := checkEventReportRegistration(resp.TLVs, mask, full); err != nil {
		return fmt.Errorf("registering QMI CAT events: %w", err)
	}
	if err := resultOK(resp); err != nil {
		return fmt.Errorf("registering QMI CAT events: %w", err)
	}
	return nil
}

func (c *CAT) setConfiguration(ctx context.Context, service ServiceType, clientID uint8, config CATConfiguration) error {
	if len(config.CustomProfile) > cat2.TerminalProfileMaxLength {
		return fmt.Errorf("terminal profile length %d exceeds %d", len(config.CustomProfile), cat2.TerminalProfileMaxLength)
	}

	_, err := catCall(ctx, c.client, service, clientID, &cat2.SetConfigurationRequest{
		CATConfigMode: config.Mode,
		CustomTp:      optionalArray(config.CustomProfile),
	})
	return err
}

func (c *CAT) releaseCATClient(service ServiceType, clientID uint8) {
	ctx, cancel := context.WithTimeout(context.Background(), catCleanupTimeout)
	defer cancel()
	// Client-ID release is best effort after the command stream has ended.
	_ = c.client.releaseCATClient(ctx, service, clientID)
}

func decodeCATCommand(tlvs tlv.TLVs) (CATCommand, error) {
	var event cat2.EventReportIndication
	if err := event.UnmarshalTLVs(tlvs); err != nil {
		return CATCommand{}, err
	}
	ref, data, ok := event.RawCommand()
	if !ok {
		return CATCommand{}, errors.New("parsing QMI CAT indication: raw command TLV missing")
	}
	c := CATCommand{Ref: ref, Data: data}
	if v := event.RspType; v != nil && (*v == cat2.ExpectedResponseTr || *v == cat2.ExpectedResponseEventConf) {
		c.ExpectedResponse, c.ExpectedResponseKnown = *v, true
	}
	return c, nil
}

func checkEventReportRegistration(tlvs tlv.TLVs, raw, full uint32) error {
	var resp cat2.SetEventReportResponse
	if err := resp.UnmarshalTLVs(tlvs); err != nil {
		return err
	}
	return eventRegistrationError(&resp, raw, full)
}

func eventRegistrationError(resp *cat2.SetEventReportResponse, raw, full uint32) error {
	if v := resp.PcEvtReportReqErrMask; v != nil && *v&raw != 0 {
		return fmt.Errorf("raw mask 0x%08X already registered by another control point", *v&raw)
	}
	if v := resp.PcFullFuncEvtReportErrMask; v != nil && *v&full != 0 {
		return fmt.Errorf("full-function mask 0x%08X was not enabled", *v&full)
	}
	return nil
}

func (c *Client) sendCATEnvelope(ctx context.Context, envelope []byte, envType cat2.EnvCmdType) (EnvelopeResponse, error) {
	if len(envelope) < 2 {
		return EnvelopeResponse{}, fmt.Errorf("running QMI CAT envelope: envelope length %d is too short", len(envelope))
	}
	if len(envelope) > cat2.EnvelopeDataMaxLength {
		return EnvelopeResponse{}, fmt.Errorf("running QMI CAT envelope: envelope length %d exceeds QMI CAT raw envelope limit %d", len(envelope), cat2.EnvelopeDataMaxLength)
	}

	service, clientID, err := c.catClient(ctx)
	if err != nil {
		return EnvelopeResponse{}, err
	}

	resp, err := catCall(ctx, c, service, clientID, &cat2.SendEnvelopeCmdRequest{
		EnvelopeCmd: cat2.EnvelopeCmdType{EnvCmdType: envType, EnvelopeData: envelope}, Slot: c.catSlot(),
	})
	if err != nil {
		return EnvelopeResponse{}, fmt.Errorf("running QMI CAT envelope: %w", err)
	}
	v := resp.EnvRespData
	if v == nil {
		return EnvelopeResponse{}, errors.New("running QMI CAT envelope: raw response TLV missing")
	}
	return EnvelopeResponse{SW1: v.SW1, SW2: v.SW2, Data: v.EnvRespData}, nil
}

type EnvelopeResponse struct {
	SW1  byte
	SW2  byte
	Data []byte
}
