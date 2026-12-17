package qcom

import (
	"context"
	"errors"
	"fmt"

	"github.com/damonto/wwan-go/qcom/idl/wms"
	"github.com/damonto/wwan-go/qcom/tlv"
)

// WMSAcknowledge preserves failure diagnostics for a routed SMS.
func (c *Client) WMSAcknowledge(ctx context.Context, req wms.SendACKRequest) error {
	resp, err := Call(ctx, c, &req)
	if err == nil || resp == nil {
		return err
	}
	e := &WMSACKError{Err: err}
	if resp.FailureCause != nil {
		e.FailureCauseKnown = true
		e.FailureCause = *resp.FailureCause
	}
	return e
}

// WMSWatchIncoming subscribes to incoming SMS events. Stored messages are read
// before being sent to the returned channel.
func (c *Client) WMSWatchIncoming(ctx context.Context) (<-chan WMSIncomingMessage, error) {
	reg := eventFlag(wms.MessageSetEventReport, func(flag *uint8) *wms.SetEventReportRequest {
		return &wms.SetEventReportRequest{
			ReportMtMessage: flag,
		}
	})
	watchCtx, streams, err := c.startWatch(ctx, wms.Service, reg, wms.MessageSetEventReport)
	if err != nil {
		return nil, fmt.Errorf("watching QMI WMS messages: %w", err)
	}
	indications := streams.inputs[0]
	out := make(chan WMSIncomingMessage, 8)
	go func() {
		defer close(out)
		defer streams.release()
		for indication := range indications {
			message, err := decodeIncomingSMS(indication.TLVs)
			if err != nil {
				return
			}
			if message.Stored {
				// Some firmware requires the message mode to disambiguate the
				// storage index even though the QMI IDL marks this TLV optional.
				mode := wms.MessageModeGW
				if message.MessageModeKnown {
					mode = message.MessageMode
				}
				readReq := wms.RawReadRequest{MessageMemoryStorageIdentification: message.Reference, MessageMode: &mode}
				if message.SMSOnIMSKnown {
					readReq.SMSOnIMS = new(boolByte(message.SMSOnIMS))
				}
				resp, readErr := Call(watchCtx, c, &readReq)
				message.ReadError = readErr
				if readErr == nil {
					raw := resp.RawMessageData
					message.Tag = raw.TagType
					message.Format = raw.Format
					message.Data = raw.Data
				}
			}
			if !sendWatch(watchCtx, c, out, message) {
				return
			}
		}
	}()
	return out, nil
}

// WMSWatchBroadcastConfig enables reporting until cancellation or client close.
func (c *Client) WMSWatchBroadcastConfig(ctx context.Context) (<-chan wms.BroadcastConfigIndication, error) {
	return watchFlag[wms.BroadcastConfigIndication](ctx, c, func(flag *uint8) *wms.IndicationRegisterRequest {
		return &wms.IndicationRegisterRequest{RegBroadcastConfigEvents: flag}
	})
}

// WMSWatchCallStatus enables reporting until cancellation or client close.
func (c *Client) WMSWatchCallStatus(ctx context.Context) (<-chan wms.CallStatusIndication, error) {
	return watchFlag[wms.CallStatusIndication](ctx, c, func(flag *uint8) *wms.IndicationRegisterRequest {
		return &wms.IndicationRegisterRequest{RegCallStatusInfoEvents: flag}
	})
}

// WMSWatchMemoryFull enables reporting until cancellation or client close.
func (c *Client) WMSWatchMemoryFull(ctx context.Context) (<-chan wms.MemoryFullIndication, error) {
	return watchFlag[wms.MemoryFullIndication](ctx, c, func(flag *uint8) *wms.IndicationRegisterRequest {
		return &wms.IndicationRegisterRequest{MemFullIndEvents: flag}
	})
}

// WMSWatchSMSCAddress enables reporting until cancellation or client close.
func (c *Client) WMSWatchSMSCAddress(ctx context.Context) (<-chan wms.SMSCAddressIndication, error) {
	return watchFlag[wms.SMSCAddressIndication](ctx, c, func(flag *uint8) *wms.IndicationRegisterRequest {
		return &wms.IndicationRegisterRequest{RegSMSCAddrInfoEvents: flag}
	})
}

// WMSWatchServiceReady enables reporting until cancellation or client close.
func (c *Client) WMSWatchServiceReady(ctx context.Context) (<-chan wms.ServiceReadyIndication, error) {
	return watchFlag[wms.ServiceReadyIndication](ctx, c, func(flag *uint8) *wms.IndicationRegisterRequest {
		return &wms.IndicationRegisterRequest{RegServiceReadyEvents: flag}
	})
}

// WMSWatchTransportLayer enables reporting until cancellation or client close.
func (c *Client) WMSWatchTransportLayer(ctx context.Context) (<-chan wms.TransportLayerInfoIndication, error) {
	return watchFlag[wms.TransportLayerInfoIndication](ctx, c, func(flag *uint8) *wms.IndicationRegisterRequest {
		return &wms.IndicationRegisterRequest{RegTransportLayerInfoEvents: flag}
	})
}

// WMSWatchTransportNetwork enables reporting until cancellation or client close.
func (c *Client) WMSWatchTransportNetwork(ctx context.Context) (<-chan wms.TransportNwRegInfoIndication, error) {
	return watchFlag[wms.TransportNwRegInfoIndication](ctx, c, func(flag *uint8) *wms.IndicationRegisterRequest {
		return &wms.IndicationRegisterRequest{RegTransportNwRegInfoEvents: flag}
	})
}

// WMSWatchMessageWaiting enables reporting until cancellation or client close.
func (c *Client) WMSWatchMessageWaiting(ctx context.Context) (<-chan wms.MessageWaitingIndication, error) {
	return watchFlag[wms.MessageWaitingIndication](ctx, c, func(flag *uint8) *wms.SetEventReportRequest {
		return &wms.SetEventReportRequest{
			ReportMwiMessage: flag,
		}
	})
}

// WMSWatchTransportMWI enables reporting until cancellation or client close.
func (c *Client) WMSWatchTransportMWI(ctx context.Context) (<-chan wms.TransportLayerMwiIndication, error) {
	return watchFlag[wms.TransportLayerMwiIndication](ctx, c, func(flag *uint8) *wms.IndicationRegisterRequest {
		return &wms.IndicationRegisterRequest{RegTransportLayerMwiInfoEvents: flag}
	})
}

// WMSACKError preserves the QMI error and the optional modem ACK failure cause.
type WMSACKError struct {
	Err               error
	FailureCause      wms.ACKFailureCause
	FailureCauseKnown bool
}

func (e *WMSACKError) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.FailureCauseKnown {
		return fmt.Sprintf("%v: ACK failure cause %d", e.Err, e.FailureCause)
	}
	return e.Err.Error()
}

func (e *WMSACKError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

type WMSIncomingMessage struct {
	Stored            bool
	Reference         wms.MessageMemoryStorageIdentificationType
	Tag               wms.MessageTagTypeEnum
	Format            wms.MessageFormat
	Data              []byte
	ACKIndicator      wms.ACKIndicator
	ACKIndicatorKnown bool
	TransactionID     uint32
	SMSOnIMS          bool
	SMSOnIMSKnown     bool
	MessageMode       wms.MessageMode
	MessageModeKnown  bool
	ETWSNotification  wms.EtwsNotificationType
	ETWSData          []byte
	ETWSKnown         bool
	ETWSPLMN          wms.EtwsPLMNInfoType
	ETWSPLMNKnown     bool
	SMSCAddress       string
	SMSCAddressKnown  bool
	ReadError         error
}

// Transfer-route delivery takes precedence over a storage reference.
func decodeIncomingSMS(values tlv.TLVs) (WMSIncomingMessage, error) {
	var event wms.EventReportIndication
	if err := event.UnmarshalTLVs(values); err != nil {
		return WMSIncomingMessage{}, err
	}
	var out WMSIncomingMessage
	if t := event.TransferRouteMtMessage; t != nil {
		out.ACKIndicatorKnown = true
		out.ACKIndicator = t.ACKIndicator
		out.TransactionID = t.TransactionID
		out.Format = t.Format
		out.Data = t.Data
	} else if ref := event.MtMessage; ref != nil {
		out.Stored = true
		out.Reference = wms.MessageMemoryStorageIdentificationType(*ref)
	} else if event.EtwsMessage == nil {
		return WMSIncomingMessage{}, errors.New("missing WMS message")
	}
	if event.MessageMode != nil {
		out.MessageModeKnown = true
		out.MessageMode = *event.MessageMode
	}
	if event.SMSOnIMS != nil {
		out.SMSOnIMSKnown = true
		out.SMSOnIMS = *event.SMSOnIMS != 0
	}
	if v := event.EtwsMessage; v != nil {
		out.ETWSKnown = true
		out.ETWSNotification = v.NotificationType
		out.ETWSData = v.Data
	}
	if v := event.EtwsPLMNInfo; v != nil {
		out.ETWSPLMNKnown = true
		out.ETWSPLMN = *v
	}
	if v := event.MtMessageSMSCAddress; v != nil {
		out.SMSCAddressKnown = true
		out.SMSCAddress = string(v.Data)
	}
	return out, nil
}
