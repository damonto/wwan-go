package qcom

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/damonto/wwan-go/qcom/idl/common"
	"github.com/damonto/wwan-go/qcom/idl/ctl"
	"github.com/damonto/wwan-go/qcom/idl/dms"
)

// SupportedMessages is the QMI message-ID bit mask returned by a service.
type SupportedMessages struct {
	mask []byte
}

// Supports reports whether the service advertises id.
func (s SupportedMessages) Supports(id MessageID) bool {
	index := int(id) / 8
	return index < len(s.mask) && s.mask[index]&(1<<uint(id%8)) != 0
}

// Mask returns a copy of the raw QMI message-ID bit mask.
func (s SupportedMessages) Mask() []byte {
	return slices.Clone(s.mask)
}

// ServiceSupportedMessages queries the message IDs implemented by a modem
// service. This is useful when the same application must support several modem
// firmware generations.
func (c *Client) ServiceSupportedMessages(ctx context.Context, service ServiceType) (SupportedMessages, error) {
	raw, err := queryCapabilities(ctx, c, service, &dms.GetSupportedMsgsRequest{})
	if err != nil {
		return SupportedMessages{}, fmt.Errorf("reading QMI service 0x%02X supported messages: %w", service, err)
	}
	if raw.SupportedMsgs == nil {
		return SupportedMessages{}, errors.New("parsing QMI supported messages: message mask TLV missing")
	}
	return SupportedMessages{mask: *raw.SupportedMsgs}, nil
}

// SupportedFields contains the optional TLV masks advertised for one message.
// A nil mask means the modem omitted it. An empty mask advertises no fields.
type SupportedFields struct {
	Request, Response, Indication FieldMask
}

// FieldMask uses bit zero for optional TLV 0x10 (Qualcomm common_v01).
type FieldMask []byte

// Supports reports whether the modem advertises the optional TLV.
func (m FieldMask) Supports(kind byte) bool {
	if kind < 0x10 {
		return false
	}
	bit := int(kind) - 0x10
	return bit/8 < len(m) && m[bit/8]&(1<<uint(bit%8)) != 0
}

// ServiceSupportedFields queries the optional TLVs of a single QMI message.
func (c *Client) ServiceSupportedFields(ctx context.Context, service ServiceType, id MessageID) (SupportedFields, error) {
	raw, err := queryCapabilities(ctx, c, service, &dms.GetSupportedFieldsRequest{MsgID: uint16(id)})
	if err != nil {
		return SupportedFields{}, fmt.Errorf("reading QMI service 0x%02X message 0x%04X supported fields: %w", service, id, err)
	}
	return SupportedFields{
		Request:    optionalItems(raw.RequestFields),
		Response:   optionalItems(raw.ResponseFields),
		Indication: optionalItems(raw.IndicationFields),
	}, nil
}

// The supported-message and supported-field layouts are shared. Reuse
// the generated DMS commands only for services declaring the same queries.
func queryCapabilities[R tlvUnmarshaler](ctx context.Context, c *Client, service ServiceType, cmd Command[R]) (R, error) {
	if !common.HasCapabilityQueries(uint32(service)) {
		var zero R
		return zero, fmt.Errorf("service %#x does not define common capability queries", service)
	}
	req, out, err := prepareCommand(cmd)
	if err != nil {
		return out, err
	}
	req.Service = service
	return exchangeCommand(ctx, c, req, out, true)
}

// ServiceVersions returns the QMI services advertised by the device.
func (c *Client) ServiceVersions(ctx context.Context) ([]ctl.ServiceVersionType, error) {
	if err := c.mu.LockContext(ctx); err != nil {
		return nil, err
	}
	defer c.mu.Unlock()
	if !c.isOpenLocked() {
		return nil, errClientClosed
	}
	return c.serviceVersionsLocked(ctx)
}

func (c *Client) serviceVersionsLocked(ctx context.Context) ([]ctl.ServiceVersionType, error) {
	resp, err := c.sendRequest(ctx, ctl.Service, 0, ctl.MessageGetVersionInfo, nil, DefaultRequestTimeout)
	if err != nil {
		return nil, err
	}
	if err := resultOK(resp); err != nil {
		return nil, err
	}
	var versions ctl.GetVersionInfoResponse
	if err := versions.UnmarshalTLVs(resp.TLVs); err != nil {
		return nil, err
	}
	return versions.ServiceVersionList, nil
}

// CTLWatchSync subscribes to modem-initiated CTL synchronization events.
func (c *Client) CTLWatchSync(ctx context.Context) (<-chan struct{}, error) {
	transport, err := c.indicationTransport()
	if err != nil {
		return nil, fmt.Errorf("watching QMI CTL synchronization: %w", err)
	}
	indications, err := transport.Indications(ctx, ctl.Service, 0, ctl.MessageSync)
	if err != nil {
		return nil, fmt.Errorf("watching QMI CTL synchronization: %w", err)
	}

	out := make(chan struct{}, 8)
	go func() {
		defer close(out)
		for range indications {
			if !sendWatch(ctx, c, out, struct{}{}) {
				return
			}
		}
	}()
	return out, nil
}
