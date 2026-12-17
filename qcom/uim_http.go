package qcom

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"

	"github.com/damonto/wwan-go/qcom/idl/uimhttp"
)

// UIMHTTPRequest is a complete modem-originated HTTP transaction. Treat the
// destination, custom headers and payload as untrusted device input.
type UIMHTTPRequest struct {
	TokenID uint32
	URL     *string
	Headers *uimhttp.ReqInfoType
	Body    []byte
}

// UIMHTTPResponse carries a uimhttp transaction result (not an HTTP status).
// Only the first fragment carries Headers.
type UIMHTTPResponse struct {
	Result  uimhttp.ResultType
	Headers []uimhttp.HeaderType
	Body    []byte
}

// WatchUIMHTTP installs the local HTTP handler before returning. Start it
// before UIMAddProfile when the modem needs a host HTTP bridge. No service
// reset or network access is performed by the library. The handler must
// enforce its own destination policy and honor context cancellation.
//
// maxBody limits both request and response bytes. One handler at a time can
// run on a Client. The returned channel receives one terminal error, including
// ctx.Err() on cancellation, and closes. The handler runs serially.
func (c *Client) WatchUIMHTTP(ctx context.Context, maxBody int, handle func(context.Context, UIMHTTPRequest) UIMHTTPResponse) (<-chan error, error) {
	if maxBody <= 0 || uint64(maxBody) > math.MaxUint32 || handle == nil {
		return nil, errors.New("UIM HTTP requires a handler and a positive 32-bit body limit")
	}
	if !c.uimHTTPMu.TryLock() {
		return nil, errors.New("a UIM HTTP handler is already active")
	}
	tr, err := c.indicationTransportContext(ctx)
	if err != nil {
		c.uimHTTPMu.Unlock()
		return nil, err
	}
	cid, err := c.serviceClientID(ctx, uimhttp.Service)
	if err != nil {
		c.uimHTTPMu.Unlock()
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	input, err := tr.Indications(ctx, uimhttp.Service, cid, uimhttp.MessageTransaction)
	if err != nil {
		cancel()
		c.uimHTTPMu.Unlock()
		return nil, err
	}

	done := make(chan error, 1)
	go func() {
		// Also interrupt a handler waiting on external I/O during Client.Close.
		select {
		case <-c.closingSignal():
			cancel()
		case <-ctx.Done():
		}
	}()
	go func() {
		err := c.serveUIMHTTP(ctx, cid, input, maxBody, handle)
		cancel()
		c.uimHTTPMu.Unlock()
		done <- err
		close(done)
	}()
	return done, nil
}

func (c *Client) serveUIMHTTP(ctx context.Context, cid uint8, input <-chan Indication, maxBody int, handle func(context.Context, UIMHTTPRequest) UIMHTTPResponse) error {
	var pending uimHTTPAssembly
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case ind, ok := <-input:
			if err := ctx.Err(); err != nil {
				return err
			}
			if !ok {
				return io.ErrUnexpectedEOF
			}
			var msg uimhttp.TransactionIndication
			if err := msg.UnmarshalTLVs(ind.TLVs); err != nil {
				return fmt.Errorf("decode UIM HTTP request: %w", err)
			}
			complete, err := pending.append(&msg, maxBody)
			if err != nil {
				// UimHttpModemEndPointModule.cpp reports an invalid transfer to
				// the modem. End this handler rather than guessing about later chunks.
				replyErr := c.sendUIMHTTP(ctx, cid, msg.TokenID, UIMHTTPResponse{Result: uimhttp.UnknownError})
				return errors.Join(err, replyErr)
			}
			if !complete {
				continue
			}
			response := handle(ctx, pending.request)
			if err := ctx.Err(); err != nil {
				return err
			}
			if len(response.Body) > maxBody || response.Result > uimhttp.NetworkError {
				return errors.Join(errors.New("invalid UIM HTTP response result or size"),
					c.sendUIMHTTP(ctx, cid, msg.TokenID, UIMHTTPResponse{Result: uimhttp.UnknownError}))
			}
			if err := c.sendUIMHTTP(ctx, cid, msg.TokenID, response); err != nil {
				return err
			}
			pending = uimHTTPAssembly{}
		}
	}
}

type uimHTTPAssembly struct {
	request UIMHTTPRequest
	total   uint32
}

// UIM HTTP v01 delivers one ordered transaction at a time. Never reserve
// memory based solely on the modem's 32-bit total.
func (a *uimHTTPAssembly) append(msg *uimhttp.TransactionIndication, limit int) (bool, error) {
	var body []byte
	if msg.PayloadBody != nil {
		body = *msg.PayloadBody
	}
	total, offset := uint32(len(body)), uint32(0)
	if s := msg.SegmentInfo; s != nil {
		total, offset = s.TotalSize, s.SegmentOffset
	}
	if uint64(total) > uint64(limit) || uint64(offset)+uint64(len(body)) > uint64(total) ||
		int(offset) != len(a.request.Body) || (len(body) == 0 && total != 0) {
		return false, fmt.Errorf("invalid UIM HTTP segment at %d, length %d, total %d", offset, len(body), total)
	}
	if offset == 0 {
		a.total = total
		a.request = UIMHTTPRequest{TokenID: msg.TokenID, URL: msg.URL, Headers: msg.Headers}
	} else if msg.TokenID != a.request.TokenID || total != a.total || msg.Headers != nil || msg.URL != nil {
		return false, errors.New("inconsistent UIM HTTP segment")
	}
	if msg.PayloadBody != nil && a.request.Body == nil {
		a.request.Body = []byte{}
	}
	a.request.Body = append(a.request.Body, body...)
	return len(a.request.Body) == int(total), nil
}

func (c *Client) sendUIMHTTP(ctx context.Context, cid uint8, token uint32, response UIMHTTPResponse) error {
	// QCRIL UimHttpModemEndPointModule.cpp sends each 2048-byte chunk
	// only after receiving the preceding transaction acknowledgment.
	const chunkSize = uimhttp.PayloadBodyChunkMaxLen
	for offset := 0; ; {
		m := uimhttp.TransactionRequest{TokenID: token, Result: response.Result}
		if offset == 0 && response.Headers != nil {
			m.Headers = &response.Headers
		}
		n := min(chunkSize, len(response.Body)-offset)
		if n != 0 {
			m.SegmentInfo = &uimhttp.SegmentInfoType{TotalSize: uint32(len(response.Body)), SegmentOffset: uint32(offset)}
			m.PayloadBody = new(response.Body[offset : offset+n])
		}
		fields, err := m.MarshalTLVs()
		if err != nil {
			return fmt.Errorf("encode UIM HTTP response: %w", err)
		}
		resp, err := c.requestService(ctx, uimhttp.Service, cid, uimhttp.MessageTransaction, fields)
		if err != nil {
			return err
		}
		if err := resultOK(resp); err != nil {
			return fmt.Errorf("UIM HTTP response at offset %d: %w", offset, err)
		}
		offset += n
		if offset == len(response.Body) {
			return nil
		}
	}
}
