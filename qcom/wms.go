package qcom

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"

	"github.com/damonto/wwan-go/qcom/tlv"
)

const wmsMessageLengthMax = 255

type wmsIndicationRegistration uint8

const (
	wmsIndicationNone wmsIndicationRegistration = iota
	wmsIndicationMT
	wmsIndicationTransportLayer
	wmsIndicationTransportNetwork
	wmsIndicationServiceReady
	wmsIndicationSMSCAddress
	wmsIndicationMemoryFull
	wmsIndicationMessageWaiting
	wmsIndicationCallStatus
	wmsIndicationBroadcastConfig
	wmsIndicationTransportMWI
)

// WMSSetSMSCAddress updates the SMS service-center address. A nil index lets
// the modem select the default EF-SMSP record.
func (c *Client) WMSSetSMSCAddress(ctx context.Context, address WMSSMSCAddress, index *uint8) error {
	if len(address.Digits) > 21 {
		return fmt.Errorf("setting QMI WMS SMSC address: digits length %d exceeds 21", len(address.Digits))
	}
	if strings.IndexByte(address.Digits, 0) >= 0 {
		return errors.New("setting QMI WMS SMSC address: digits contain NUL")
	}
	if len(address.Type) > 3 {
		return fmt.Errorf("setting QMI WMS SMSC address: type length %d exceeds 3", len(address.Type))
	}
	if strings.IndexByte(address.Type, 0) >= 0 {
		return errors.New("setting QMI WMS SMSC address: type contains NUL")
	}

	tlvs := tlv.TLVs{tlv.Bytes(0x01, []byte(address.Digits))}
	if address.Type != "" {
		tlvs = append(tlvs, tlv.Bytes(0x10, []byte(address.Type)))
	}
	if index != nil {
		tlvs = append(tlvs, tlv.Uint(0x11, *index))
	}
	if err := c.wmsResultRequest(ctx, MessageWMSSetSMSCAddress, tlvs); err != nil {
		return fmt.Errorf("setting QMI WMS SMSC address: %w", err)
	}
	return nil
}

// WMSSendRaw sends an already encoded CDMA or 3GPP SMS PDU.
func (c *Client) WMSSendRaw(ctx context.Context, format WMSMessageFormat, data []byte, options WMSSendOptions) (WMSSendResult, error) {
	value, err := encodeWMSRawMessage(format, data)
	if err != nil {
		return WMSSendResult{}, err
	}

	tlvs := tlv.TLVs{tlv.Bytes(0x01, value)}
	if options.ForceOnDC != nil {
		force, err := options.ForceOnDC.MarshalBinary()
		if err != nil {
			return WMSSendResult{}, fmt.Errorf("encoding QMI WMS force-on-DC: %w", err)
		}
		tlvs = append(tlvs, tlv.Bytes(0x10, force))
	}
	if options.FollowOnDC {
		tlvs = append(tlvs, tlv.Uint(0x11, uint8(1)))
	}
	if options.LinkTimer != nil {
		tlvs = append(tlvs, tlv.Uint(0x12, *options.LinkTimer))
	}
	if options.SMSOnIMS != nil {
		tlvs = append(tlvs, tlv.Uint(0x13, boolByte(*options.SMSOnIMS)))
	}
	if options.RetryMessageID != nil {
		tlvs = append(tlvs,
			tlv.Uint(0x14, uint8(1)),
			tlv.Uint(0x15, *options.RetryMessageID),
		)
	}
	if options.CommandTPDU != nil {
		tlvs = append(tlvs, tlv.Uint(0x18, boolByte(*options.CommandTPDU)))
	}

	var parsed wmsRawSendResponse
	err = c.withServiceClient(ctx, ServiceWMS, func(clientID uint8) error {
		resp, err := c.requestService(ctx, ServiceWMS, clientID, MessageWMSRawSend, tlvs)
		if err != nil {
			return err
		}
		if err := parsed.UnmarshalTLVs(resp.TLVs); err != nil {
			return err
		}
		if err := resultOK(resp); err != nil {
			return err
		}
		if !parsed.Result.MessageIDKnown && options.RetryMessageID == nil {
			return errors.New("parsing QMI WMS raw send response: message ID TLV missing")
		}
		return nil
	})
	if err != nil {
		return parsed.Result, fmt.Errorf("sending QMI WMS raw message: %w", err)
	}
	return parsed.Result, nil
}

// WMSWriteRaw writes an already encoded SMS to modem storage.
func (c *Client) WMSWriteRaw(ctx context.Context, req WMSWriteRequest) (WMSMessageReference, error) {
	value, err := encodeWMSStoredRawMessage(req.Storage, req.Format, req.Data)
	if err != nil {
		return WMSMessageReference{}, err
	}
	tlvs := tlv.TLVs{tlv.Bytes(0x01, value)}
	if req.Tag != nil {
		tlvs = append(tlvs, tlv.Uint(0x10, uint8(*req.Tag)))
	}

	reference := WMSMessageReference{Storage: req.Storage}
	err = c.withServiceClient(ctx, ServiceWMS, func(clientID uint8) error {
		resp, err := c.requestService(ctx, ServiceWMS, clientID, MessageWMSRawWrite, tlvs)
		if err != nil {
			return err
		}
		if err := resultOK(resp); err != nil {
			return err
		}
		value, ok := tlv.Value(resp.TLVs, 0x01)
		if !ok {
			return errors.New("parsing QMI WMS raw write response: storage index TLV missing")
		}
		if len(value) != 4 {
			return fmt.Errorf("parsing QMI WMS raw write response: storage index TLV length %d, want 4", len(value))
		}
		reference.Index = binary.LittleEndian.Uint32(value)
		return nil
	})
	if err != nil {
		return WMSMessageReference{}, fmt.Errorf("writing QMI WMS raw message: %w", err)
	}
	return reference, nil
}

// WMSReadRaw reads one SMS from modem storage.
func (c *Client) WMSReadRaw(ctx context.Context, req WMSReadRequest) (WMSRawMessage, error) {
	value, err := req.Reference.MarshalBinary()
	if err != nil {
		return WMSRawMessage{}, fmt.Errorf("reading QMI WMS raw message: %w", err)
	}
	tlvs := tlv.TLVs{tlv.Bytes(0x01, value)}
	if req.MessageMode != nil {
		tlvs = append(tlvs, tlv.Uint(0x10, uint8(*req.MessageMode)))
	}
	if req.SMSOnIMS != nil {
		tlvs = append(tlvs, tlv.Uint(0x11, boolByte(*req.SMSOnIMS)))
	}

	var message WMSRawMessage
	err = c.withServiceClient(ctx, ServiceWMS, func(clientID uint8) error {
		resp, err := c.requestService(ctx, ServiceWMS, clientID, MessageWMSRawRead, tlvs)
		if err != nil {
			return err
		}
		if err := resultOK(resp); err != nil {
			return err
		}
		value, ok := tlv.Value(resp.TLVs, 0x01)
		if !ok {
			return errors.New("parsing QMI WMS raw read response: raw message TLV missing")
		}
		return message.UnmarshalBinary(value)
	})
	if err != nil {
		return WMSRawMessage{}, fmt.Errorf("reading QMI WMS raw message: %w", err)
	}
	return message, nil
}

// WMSDelete deletes stored messages matching req.
func (c *Client) WMSDelete(ctx context.Context, req WMSDeleteRequest) error {
	tlvs := tlv.TLVs{tlv.Uint(0x01, uint8(req.Storage))}
	if req.Index != nil {
		tlvs = append(tlvs, tlv.Uint(0x10, *req.Index))
	}
	if req.Tag != nil {
		tlvs = append(tlvs, tlv.Uint(0x11, uint8(*req.Tag)))
	}
	if req.MessageMode != nil {
		tlvs = append(tlvs, tlv.Uint(0x12, uint8(*req.MessageMode)))
	}

	err := c.withServiceClient(ctx, ServiceWMS, func(clientID uint8) error {
		resp, err := c.requestService(ctx, ServiceWMS, clientID, MessageWMSDelete, tlvs)
		if err != nil {
			return err
		}
		return resultOK(resp)
	})
	if err != nil {
		return fmt.Errorf("deleting QMI WMS messages: %w", err)
	}
	return nil
}

// WMSListMessages lists stored SMS indices and tags.
func (c *Client) WMSListMessages(ctx context.Context, req WMSListRequest) ([]WMSListedMessage, error) {
	tlvs := tlv.TLVs{tlv.Uint(0x01, uint8(req.Storage))}
	if req.Tag != nil {
		tlvs = append(tlvs, tlv.Uint(0x10, uint8(*req.Tag)))
	}
	if req.MessageMode != nil {
		tlvs = append(tlvs, tlv.Uint(0x11, uint8(*req.MessageMode)))
	}

	var messages []WMSListedMessage
	err := c.withServiceClient(ctx, ServiceWMS, func(clientID uint8) error {
		resp, err := c.requestService(ctx, ServiceWMS, clientID, MessageWMSListMessages, tlvs)
		if err != nil {
			return err
		}
		if err := resultOK(resp); err != nil {
			return err
		}
		value, ok := tlv.Value(resp.TLVs, 0x01)
		if !ok {
			return errors.New("parsing QMI WMS message list: message list TLV missing")
		}
		messages, err = decodeWMSMessageList(req.Storage, value)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("listing QMI WMS messages: %w", err)
	}
	return messages, nil
}

// WMSSetEventReport configures WMS event-report indications.
func (c *Client) WMSSetEventReport(ctx context.Context, config WMSEventReportConfig) error {
	var tlvs tlv.TLVs
	if config.MTMessages != nil {
		tlvs = append(tlvs, tlv.Uint(0x10, boolByte(*config.MTMessages)))
	}
	if config.CallControlInfo != nil {
		tlvs = append(tlvs, tlv.Uint(0x11, boolByte(*config.CallControlInfo)))
	}
	if config.MessageWaiting != nil {
		tlvs = append(tlvs, tlv.Uint(0x12, boolByte(*config.MessageWaiting)))
	}
	if config.LowerLayerErrors != nil {
		tlvs = append(tlvs, tlv.Uint(0x13, boolByte(*config.LowerLayerErrors)))
	}

	err := c.withServiceClient(ctx, ServiceWMS, func(clientID uint8) error {
		resp, err := c.requestService(ctx, ServiceWMS, clientID, MessageWMSSetEventReport, tlvs)
		if err != nil {
			return err
		}
		return resultOK(resp)
	})
	if err != nil {
		return fmt.Errorf("configuring QMI WMS event reports: %w", err)
	}
	return nil
}

// WMSAcknowledge sends the network ACK required by a transfer-route message.
func (c *Client) WMSAcknowledge(ctx context.Context, req WMSACKRequest) error {
	value, err := (wmsACKInfo{
		TransactionID: req.TransactionID,
		Protocol:      req.Protocol,
		Success:       req.Success,
	}).MarshalBinary()
	if err != nil {
		return fmt.Errorf("acknowledging QMI WMS message: encoding ACK info: %w", err)
	}
	tlvs := tlv.TLVs{tlv.Bytes(0x01, value)}
	if req.Failure3GPP2 != nil {
		failure, err := req.Failure3GPP2.MarshalBinary()
		if err != nil {
			return fmt.Errorf("acknowledging QMI WMS message: encoding 3GPP2 failure: %w", err)
		}
		tlvs = append(tlvs, tlv.Bytes(0x10, failure))
	}
	if req.Failure3GPP != nil {
		failure, err := req.Failure3GPP.MarshalBinary()
		if err != nil {
			return fmt.Errorf("acknowledging QMI WMS message: encoding 3GPP failure: %w", err)
		}
		tlvs = append(tlvs, tlv.Bytes(0x11, failure))
	}
	if req.SMSOnIMS != nil {
		tlvs = append(tlvs, tlv.Uint(0x12, boolByte(*req.SMSOnIMS)))
	}

	err = c.withServiceClient(ctx, ServiceWMS, func(clientID uint8) error {
		resp, err := c.requestService(ctx, ServiceWMS, clientID, MessageWMSSendACK, tlvs)
		if err != nil {
			return err
		}
		resultErr := resultOK(resp)
		value, ok := tlv.Value(resp.TLVs, 0x10)
		if ok && len(value) != 1 {
			return fmt.Errorf("parsing QMI WMS ACK response: failure cause TLV length %d, want 1", len(value))
		}
		if resultErr == nil {
			return nil
		}
		ackErr := &WMSACKError{Err: resultErr}
		if ok {
			ackErr.FailureCause = WMSACKFailureCause(value[0])
			ackErr.FailureCauseKnown = true
		}
		return ackErr
	})
	if err != nil {
		return fmt.Errorf("acknowledging QMI WMS message: %w", err)
	}
	return nil
}

// WMSWatchIncoming subscribes to incoming SMS events. Stored messages are read
// before being sent to the returned channel.
func (c *Client) WMSWatchIncoming(ctx context.Context) (<-chan WMSIncomingMessage, error) {
	transport, err := c.indicationTransport()
	if err != nil {
		return nil, err
	}
	clientID, err := c.serviceClientID(ctx, ServiceWMS)
	if err != nil {
		return nil, fmt.Errorf("watching QMI WMS messages: %w", err)
	}

	watchCtx, cancel := context.WithCancel(ctx)
	indications, err := transport.Indications(watchCtx, ServiceWMS, clientID, MessageWMSEventReport)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("watching QMI WMS messages: %w", err)
	}
	if err := c.acquireWMSIndication(ctx, wmsIndicationMT); err != nil {
		cancel()
		return nil, err
	}

	out := make(chan WMSIncomingMessage, 8)
	go func() {
		defer close(out)
		defer cancel()
		defer c.releaseWMSIndication(wmsIndicationMT)
		for indication := range indications {
			var message WMSIncomingMessage
			if err := message.UnmarshalTLVs(indication.TLVs); err != nil {
				return
			}
			if message.Stored {
				// Some firmware requires the message mode to disambiguate the
				// storage index even though the QMI IDL marks this TLV optional.
				mode := WMSMessageModeGW
				if message.MessageModeKnown {
					mode = message.MessageMode
				}
				readReq := WMSReadRequest{
					Reference:   message.Reference,
					MessageMode: &mode,
				}
				if message.SMSOnIMSKnown {
					readReq.SMSOnIMS = &message.SMSOnIMS
				}
				raw, readErr := c.WMSReadRaw(watchCtx, readReq)
				message.ReadError = readErr
				if readErr == nil {
					message.Tag = raw.Tag
					message.Format = raw.Format
					message.Data = raw.Data
				}
			}
			select {
			case out <- message:
			case <-watchCtx.Done():
				return
			}
		}
	}()
	return out, nil
}

func (c *Client) acquireWMSIndication(ctx context.Context, registration wmsIndicationRegistration) error {
	c.watchMu.Lock()
	defer c.watchMu.Unlock()
	if c.wmsIndicationRefs == nil {
		c.wmsIndicationRefs = make(map[wmsIndicationRegistration]int)
	}
	if c.wmsIndicationRefs[registration] > 0 {
		c.wmsIndicationRefs[registration]++
		return nil
	}
	c.wmsIndicationRefs[registration] = 1
	if err := c.setWMSIndication(ctx, registration, true); err != nil {
		delete(c.wmsIndicationRefs, registration)
		return err
	}
	return nil
}

func (c *Client) releaseWMSIndication(registration wmsIndicationRegistration) {
	ctx, cancel := context.WithTimeout(context.Background(), monitorCleanupTimeout)
	defer cancel()

	c.watchMu.Lock()
	defer c.watchMu.Unlock()
	count := c.wmsIndicationRefs[registration]
	if count == 0 {
		return
	}
	if count > 1 {
		c.wmsIndicationRefs[registration]--
		return
	}
	delete(c.wmsIndicationRefs, registration)
	// Deregistration is best effort during watcher cleanup.
	_ = c.setWMSIndication(ctx, registration, false)
}

func (c *Client) setWMSIndication(ctx context.Context, registration wmsIndicationRegistration, enabled bool) error {
	switch registration {
	case wmsIndicationMT:
		return c.WMSSetEventReport(ctx, WMSEventReportConfig{MTMessages: &enabled})
	case wmsIndicationMessageWaiting:
		return c.WMSSetEventReport(ctx, WMSEventReportConfig{MessageWaiting: &enabled})
	case wmsIndicationTransportLayer:
		return c.WMSSetIndicationRegistration(ctx, WMSIndicationConfig{TransportLayer: &enabled})
	case wmsIndicationTransportNetwork:
		return c.WMSSetIndicationRegistration(ctx, WMSIndicationConfig{TransportNetwork: &enabled})
	case wmsIndicationCallStatus:
		return c.WMSSetIndicationRegistration(ctx, WMSIndicationConfig{CallStatus: &enabled})
	case wmsIndicationServiceReady:
		return c.WMSSetIndicationRegistration(ctx, WMSIndicationConfig{ServiceReady: &enabled})
	case wmsIndicationBroadcastConfig:
		return c.WMSSetIndicationRegistration(ctx, WMSIndicationConfig{BroadcastConfig: &enabled})
	case wmsIndicationTransportMWI:
		return c.WMSSetIndicationRegistration(ctx, WMSIndicationConfig{TransportMWI: &enabled})
	case wmsIndicationSMSCAddress:
		return c.WMSSetIndicationRegistration(ctx, WMSIndicationConfig{SMSCAddress: &enabled})
	case wmsIndicationMemoryFull:
		return c.WMSSetIndicationRegistration(ctx, WMSIndicationConfig{MemoryFull: &enabled})
	default:
		return fmt.Errorf("setting QMI WMS indication: registration %d is out of range", registration)
	}
}
