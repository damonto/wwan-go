package qcom

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/damonto/wwan-go/qcom/idl/auth"
)

// RunAKA runs AUTH AKA v1 or v2. Check AKAAlgoResult.AKAStatus for
// authentication success, synchronization failure or rejection. A successful
// QMI exchange can carry any of these outcomes. Supply a deadline for ctx.
func (c *Client) RunAKA(ctx context.Context, req auth.RunAKAAlgoRequest) (auth.AKAAlgoResultIndication, error) {
	var empty auth.AKAAlgoResultIndication
	if req.AKAVer != auth.AKAVerV1 && req.AKAVer != auth.AKAVerV2 {
		return empty, fmt.Errorf("unsupported AUTH AKA version %d", req.AKAVer)
	}
	fields, err := req.MarshalTLVs()
	if err != nil {
		return empty, err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	resp, input, err := c.ExchangeWithIndications(ctx, auth.Service, auth.MessageRunAKAAlgo, fields, auth.MessageAKAAlgoResult)
	if err != nil {
		return empty, err
	}
	var ack auth.RunAKAAlgoResponse
	if err := ack.UnmarshalTLVs(resp.TLVs); err != nil {
		return empty, fmt.Errorf("decode AUTH AKA handle: %w", err)
	}
	for {
		select {
		case <-ctx.Done():
			return empty, ctx.Err()
		case msg, ok := <-input:
			if err := ctx.Err(); err != nil {
				return empty, err
			}
			if !ok {
				return empty, io.ErrUnexpectedEOF
			}
			var result auth.AKAAlgoResultIndication
			if err := result.UnmarshalTLVs(msg.TLVs); err != nil {
				return empty, fmt.Errorf("decode AUTH AKA result: %w", err)
			}
			if result.AKAAlgoResult.AKAHandle == ack.AKAHandle {
				return result, nil
			}
		}
	}
}

// EAPSession owns a single modem EAP exchange and its AUTH result stream.
// Call Close before closing the client, including after rejection.
type EAPSession struct {
	client   *Client
	cid      uint8
	release  bool
	started  bool
	input    <-chan Indication
	cancel   context.CancelFunc
	done     chan struct{}
	once     sync.Once
	closeErr error
}

// StartEAPSession subscribes before starting AUTH. The context controls
// setup only. AUTH 0x0E has no session identifier in the result indication,
// so only one managed session may be active per client.
func (c *Client) StartEAPSession(ctx context.Context, req auth.StartEAPSessionRequest) (*EAPSession, error) {
	fields, err := req.MarshalTLVs()
	if err != nil {
		return nil, err
	}
	tr, err := c.indicationTransportContext(ctx)
	if err != nil {
		return nil, err
	}
	if !c.eapMu.TryLock() {
		return nil, errors.New("AUTH EAP session already active")
	}
	cid, release, err := c.sessionServiceClientID(ctx, auth.Service)
	if err != nil {
		c.eapMu.Unlock()
		return nil, err
	}
	watch, cancel := context.WithCancel(context.Background())
	s := &EAPSession{client: c, cid: cid, release: release, cancel: cancel, done: make(chan struct{})}
	s.input, err = tr.Indications(watch, auth.Service, cid, auth.MessageEAPSessionResult)
	if err != nil {
		return nil, errors.Join(err, s.Close())
	}
	resp, err := c.requestService(ctx, auth.Service, cid, auth.MessageStartEAPSession, fields)
	if err == nil {
		err = resultOK(resp)
	}
	if err != nil {
		return nil, errors.Join(fmt.Errorf("start AUTH EAP session: %w", err), s.Close())
	}
	s.started = true
	if err := ctx.Err(); err != nil {
		return nil, errors.Join(err, s.Close())
	}
	return s, nil
}

// SendPacket exchanges one lengthless EAP packet using AUTH 0x002C (up to
// 4096 bytes). Use SendLegacyPacket for firmware requiring 0x0021.
func (s *EAPSession) SendPacket(ctx context.Context, packet []byte) ([]byte, error) {
	out, err := callEAP(ctx, s, &auth.SendEAPPacketExtRequest{EAPRequestExtPkt: packet})
	if err != nil {
		return nil, err
	}
	return out.EAPResponseExtPkt, nil
}

// SendLegacyPacket uses the deprecated 256-byte AUTH packet command.
func (s *EAPSession) SendLegacyPacket(ctx context.Context, packet []byte) ([]byte, error) {
	out, err := callEAP(ctx, s, &auth.SendEAPPacketRequest{EAPRequestPkt: packet})
	if err != nil {
		return nil, err
	}
	return out.EAPResponsePkt, nil
}

// Credentials queries the requested AUTH credential mask on this session.
func (s *EAPSession) Credentials(ctx context.Context, mask uint32) (auth.GetEAPAuthCredentialsResponse, error) {
	out, err := callEAP(ctx, s, &auth.GetEAPAuthCredentialsRequest{CredRequestMask: mask})
	if err != nil {
		return auth.GetEAPAuthCredentialsResponse{}, err
	}
	return *out, nil
}

// LegacySessionKeys queries the deprecated AUTH session key command.
func (s *EAPSession) LegacySessionKeys(ctx context.Context) ([]byte, error) {
	out, err := callEAP(ctx, s, &auth.GetEAPSessionKeysRequest{})
	if err != nil {
		return nil, err
	}
	return out.SessionKey, nil
}

func callEAP[R tlvUnmarshaler](ctx context.Context, s *EAPSession, cmd Command[R]) (R, error) {
	var zero R
	req, out, err := prepareCommand(cmd)
	if err != nil {
		return zero, err
	}
	if req.Service != auth.Service {
		return zero, errors.New("EAP operation requires an AUTH command")
	}
	// Check after acquiring the client lock so Close cannot recycle the CID
	// while a previously queued command is waiting for its turn.
	c := s.client
	if err := c.mu.LockContext(ctx); err != nil {
		return zero, err
	}
	defer c.mu.Unlock()
	select {
	case <-s.done:
		return zero, io.ErrClosedPipe
	default:
	}
	if !c.isOpenLocked() {
		return zero, errClientClosed
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		select {
		case <-s.done:
			cancel()
		case <-ctx.Done():
		}
	}()
	resp, err := c.sendRequest(ctx, req.Service, s.cid, req.MessageID, req.TLVs, req.Timeout)
	if err == nil {
		err = resultOK(resp)
	}
	return decodeResponse(req, out, resp, err)
}

// WaitResult consumes one session result. A false result with nil error
// means the modem explicitly reported authentication failure.
func (s *EAPSession) WaitResult(ctx context.Context) (bool, error) {
	select {
	case <-ctx.Done():
		return false, ctx.Err()
	case <-s.done:
		return false, io.ErrClosedPipe
	case ind, ok := <-s.input:
		if !ok {
			return false, io.ErrClosedPipe
		}
		var m auth.EAPSessionResultIndication
		if err := m.UnmarshalTLVs(ind.TLVs); err != nil {
			return false, err
		}
		if m.EAPResult > 1 {
			return false, fmt.Errorf("invalid AUTH EAP result %d", m.EAPResult)
		}
		return m.EAPResult == 0, nil
	}
}

// Close interrupts the session, ends EAP and releases any dedicated CID.
// Repeated calls return the same teardown result.
func (s *EAPSession) Close() error {
	s.once.Do(func() {
		defer s.client.eapMu.Unlock()
		close(s.done)
		s.cancel()
		ctx, cancel := context.WithTimeout(context.Background(), defaultCloseTimeout)
		defer cancel()
		if s.started {
			resp, err := s.client.requestService(ctx, auth.Service, s.cid, auth.MessageEndEAPSession, nil)
			if err == nil {
				err = resultOK(resp)
			}
			s.closeErr = err
		}
		if s.release {
			s.closeErr = errors.Join(s.closeErr, s.client.releaseServiceClientID(ctx, auth.Service, s.cid))
		}
	})
	return s.closeErr
}
