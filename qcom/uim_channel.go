package qcom

import (
	"context"
	"errors"
	"fmt"

	"github.com/damonto/wwan-go/qcom/idl/uim"
	"github.com/damonto/wwan-go/qcom/tlv"
)

// LogicalChannel is an opened application channel and its selected response.
type LogicalChannel struct {
	Channel        uint8
	SelectResponse []byte
}

func (c *Client) OpenLogicalChannel(ctx context.Context, aid []byte) (uint8, error) {
	response, err := c.OpenLogicalChannelWithConfig(ctx, uim.OpenLogicalChannelRequest{AID: &aid})
	if err != nil {
		return 0, err
	}
	return response.Channel, nil
}

// OpenLogicalChannelWithConfig selects an application on the active slot.
// When both response forms are present, the short form takes precedence.
func (c *Client) OpenLogicalChannelWithConfig(ctx context.Context, config uim.OpenLogicalChannelRequest) (LogicalChannel, error) {
	config.Slot = c.LogicalSlot()
	if config.AID != nil && len(*config.AID) == 0 {
		config.AID = nil
	}
	if f := config.FileControlInformation; f != nil && (*f < 0 || *f > uim.FileControlInformationFmd) {
		return LogicalChannel{}, fmt.Errorf("invalid file control information %d", *f)
	}
	resp, err := Call(ctx, c, &config)
	if err != nil {
		return LogicalChannel{}, fmt.Errorf("opening QMI UIM logical channel: %w", err)
	}
	if err := checkCard(resp.CardResult); err != nil {
		return LogicalChannel{}, err
	}
	if resp.ChannelID == nil {
		return LogicalChannel{}, errors.New("opening QMI UIM logical channel: channel TLV missing")
	}
	selected := resp.SelectResponse
	if selected == nil {
		selected = resp.LongSelectResponse
	}
	return LogicalChannel{Channel: *resp.ChannelID, SelectResponse: optionalItems(selected)}, nil
}

func (c *Client) CloseLogicalChannel(ctx context.Context, channel uint8) error {
	resp, err := Call(ctx, c, &uim.LogicalChannelRequest{Slot: c.LogicalSlot(), ChannelID: &channel})
	if err != nil {
		return fmt.Errorf("closing QMI UIM logical channel: %w", err)
	}
	return checkCard(resp.CardResult)
}

func (c *Client) SendAPDU(ctx context.Context, channel uint8, command []byte) ([]byte, error) {
	return c.SendAPDUWithOptions(ctx, uim.SendAPDURequest{ChannelID: &channel, APDU: command})
}

// SendAPDUWithOptions sends an APDU with an optional procedure-byte policy.
func (c *Client) SendAPDUWithOptions(ctx context.Context, req uim.SendAPDURequest) ([]byte, error) {
	if req.LongRequest != nil {
		return nil, errors.New("APDU fragmentation is managed by Client")
	}
	if len(req.APDU) > 0xffff {
		return nil, fmt.Errorf("sending QMI UIM APDU: command length %d exceeds 65535", len(req.APDU))
	}
	if req.ProcedureBytes != nil && (*req.ProcedureBytes < 0 || *req.ProcedureBytes > uim.APDUSkipProcedureBytes) {
		return nil, fmt.Errorf("sending QMI UIM APDU: procedure-byte policy %d is out of range", *req.ProcedureBytes)
	}
	long := len(req.APDU) > uim.APDUDataMax
	if long {
		// QCRIL UimModemQcci.cpp checks GET_CONFIGURATION before splitting
		// APDUs. A modem without long_request support could execute a prefix.
		cfg, err := Call(ctx, c, &uim.GetConfigurationRequest{ConfigurationMask: new(uint32(uim.GetConfigurationExtendedAPDU))})
		if err != nil {
			return nil, err
		}
		if cfg.ExtendedAPDU == nil || *cfg.ExtendedAPDU == 0 {
			return nil, errors.New("sending QMI UIM APDU: modem did not advertise extended APDU support")
		}
	}
	slot := c.LogicalSlot()
	var requests []tlv.TLVs
	for offset := 0; ; offset += uim.APDUDataMax {
		end := min(offset+uim.APDUDataMax, len(req.APDU))
		part := uim.SendAPDURequest{
			Slot:      slot,
			APDU:      req.APDU[offset:end],
			ChannelID: req.ChannelID,
		}
		part.ProcedureBytes = req.ProcedureBytes
		if long {
			// Like QCRIL, use token zero for the serialized outgoing request.
			part.LongRequest = &uim.SendAPDULongRequestType{
				TotalLength: uint16(len(req.APDU)), Offset: uint16(offset),
			}
		}
		fields, err := part.MarshalTLVs()
		if err != nil {
			return nil, err
		}
		requests = append(requests, fields)
		if end == len(req.APDU) {
			break
		}
	}
	result, err := c.uimTransfer(ctx, uim.MessageSendAPDU, requests)
	if err != nil {
		return nil, fmt.Errorf("sending QMI UIM APDU: %w", err)
	}
	return result.Data, nil
}
