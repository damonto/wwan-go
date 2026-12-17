package qcom

import (
	"context"
	"errors"
	"fmt"
	"io"
)

// Acknowledgment is the immediate response to a token-bearing command.
type Acknowledgment interface {
	tlvUnmarshaler
	QMIAckToken() *uint32
}

// Completion is an asynchronous result correlated by a mandatory token.
type Completion interface {
	tlvUnmarshaler
	QMICompletionToken() uint32
}

// AsyncCommand associates a UIM or CAT2 request with both its immediate
// response and its token-bearing completion indication.
type AsyncCommand[R Acknowledgment, I Completion] interface {
	Command[R]
	QMICompletion() (*uint32, I)
}

// CallAsync waits for a UIM or CAT2 response in indication mode. Set
// IndicationToken to a unique value per outstanding request and supply a
// deadline. Cancellation stops the wait without undoing the modem operation.
// The response and matching completion are retained on protocol errors.
// Long file chunks are a separate stream. Use the client file helpers for
// automatic reassembly.
func CallAsync[R Acknowledgment, I Completion](ctx context.Context, c *Client, m AsyncCommand[R, I]) (R, I, error) {
	var noResponse R
	var noCompletion I
	req, out, err := prepareCommand(m)
	if err != nil {
		return noResponse, noCompletion, err
	}
	token, completion := m.QMICompletion()
	if token == nil {
		return noResponse, noCompletion, errors.New("missing QMI indication token")
	}
	want := *token
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	resp, input, err := c.ExchangeWithIndications(ctx, req.Service, req.MessageID, req.TLVs, req.MessageID)
	if err != nil && len(resp.TLVs) == 0 {
		return noResponse, noCompletion, err
	}
	if decodeErr := out.UnmarshalTLVs(resp.TLVs); decodeErr != nil {
		return noResponse, noCompletion, errors.Join(err, fmt.Errorf("decode QMI acknowledgment: %w", decodeErr))
	}
	if err != nil {
		return out, noCompletion, err
	}
	if echo := out.QMIAckToken(); echo == nil || *echo != want {
		return out, noCompletion, errors.New("missing or mismatched QMI acknowledgment token")
	}
	for {
		select {
		case <-ctx.Done():
			return out, noCompletion, ctx.Err()
		case ind, ok := <-input:
			if !ok {
				if err := ctx.Err(); err != nil {
					return out, noCompletion, err
				}
				return out, noCompletion, io.ErrUnexpectedEOF
			}
			if err := completion.UnmarshalTLVs(ind.TLVs); err != nil {
				return out, noCompletion, fmt.Errorf("decode QMI completion: %w", err)
			}
			if completion.QMICompletionToken() != want {
				continue
			}
			return out, completion, ResultError(ind.TLVs)
		}
	}
}
