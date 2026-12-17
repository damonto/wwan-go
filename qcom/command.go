package qcom

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/damonto/wwan-go/qcom/tlv"
)

type tlvUnmarshaler interface {
	UnmarshalTLVs(tlv.TLVs) error
}

// Command binds a generated service request to its response.
type Command[R tlvUnmarshaler] interface {
	MarshalTLVs() (tlv.TLVs, error)
	QMICommand() (uint32, uint16, R)
}

// Call sends a generated command. It retries once when the modem explicitly
// rejects a stale client ID. A protocol failure can return a decoded response.
func Call[R tlvUnmarshaler](ctx context.Context, c *Client, m Command[R]) (R, error) {
	return call(ctx, c, m, true, DefaultRequestTimeout)
}

// CallOnce sends a command without replay, even on an invalid client ID.
func CallOnce[R tlvUnmarshaler](ctx context.Context, c *Client, m Command[R]) (R, error) {
	return call(ctx, c, m, false, DefaultRequestTimeout)
}

func call[R tlvUnmarshaler](ctx context.Context, c *Client, m Command[R], retry bool, timeout time.Duration) (R, error) {
	req, out, err := prepareCommand(m)
	if err != nil {
		return out, err
	}
	req.Timeout = timeout
	return exchangeCommand(ctx, c, req, out, retry)
}

func exchangeCommand[R tlvUnmarshaler](ctx context.Context, c *Client, req Request, out R, retry bool) (R, error) {
	resp, _, err := c.exchange(ctx, req, nil, retry)
	return decodeResponse(req, out, resp, err)
}

func decodeResponse[R tlvUnmarshaler](req Request, out R, resp Response, err error) (R, error) {
	var zero R
	if err != nil && len(resp.TLVs) == 0 {
		return zero, err
	}
	if e := out.UnmarshalTLVs(resp.TLVs); e != nil {
		return zero, errors.Join(err, fmt.Errorf("decode service %#x response %#x: %w", req.Service, req.MessageID, e))
	}
	return out, err
}

// NewRequest builds a frame for a caller-owned endpoint. The transport
// supplies the transaction ID and the session supplies its own client ID.
func NewRequest[R tlvUnmarshaler](m Command[R]) (Request, error) {
	req, _, err := prepareCommand(m)
	return req, err
}

func prepareCommand[R tlvUnmarshaler](m Command[R]) (Request, R, error) {
	values, err := m.MarshalTLVs()
	if err != nil {
		var zero R
		return Request{}, zero, err
	}
	service, id, out := m.QMICommand()
	return Request{Service: ServiceType(service), MessageID: MessageID(id), Timeout: DefaultRequestTimeout, TLVs: values}, out, nil
}

// Subscription reads ordered messages without starting a forwarding goroutine.
type Subscription[T any, P eventPointer[T]] struct {
	input  <-chan Indication
	cancel context.CancelFunc
}

// Subscribe installs a local subscription. Use the non-pointer indication
// type as T. The caller controls any required modem registration separately.
func Subscribe[T any, P eventPointer[T]](ctx context.Context, c *Client) (*Subscription[T, P], error) {
	service, id := P(new(T)).QMIIndication()
	ctx, cancel := context.WithCancel(ctx)
	input, err := c.ServiceIndications(ctx, ServiceType(service), MessageID(id))
	if err != nil {
		cancel()
		return nil, err
	}
	return &Subscription[T, P]{input: input, cancel: cancel}, nil
}

// Close cancels this local subscription. Repeated calls are safe.
func (s *Subscription[T, P]) Close() error {
	s.cancel()
	return nil
}

// Next reads one indication. It returns io.EOF when the subscription ends.
// A malformed message returns an error without losing the next indication.
func (s *Subscription[T, P]) Next(ctx context.Context) (P, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case ind, ok := <-s.input:
		if !ok {
			return nil, io.EOF
		}
		m := P(new(T))
		if err := m.UnmarshalTLVs(ind.TLVs); err != nil {
			return nil, fmt.Errorf("decode service %#x indication %#x: %w", ind.Service, ind.MessageID, err)
		}
		return m, nil
	}
}
