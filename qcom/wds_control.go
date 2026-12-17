package qcom

import (
	"context"
	"errors"
	"fmt"

	"github.com/damonto/wwan-go/qcom/idl/wds"
	"github.com/damonto/wwan-go/qcom/tlv"
)

// CallPDN runs a generated WDS command on this session's dedicated
// endpoint. The command cannot move to a new CID on a modem reset.
func CallPDN[R tlvUnmarshaler](ctx context.Context, s *PDNSession, m Command[R]) (R, error) {
	var zero R
	req, out, err := prepareCommand(m)
	if err != nil {
		return zero, err
	}
	if req.Service != wds.Service {
		return zero, errors.New("PDN operation requires a WDS command")
	}
	resp, err := s.wdsControlRequest(ctx, req.MessageID, req.TLVs)
	return decodeResponse(req, out, resp, err)
}

func (s *PDNSession) wdsControlRequest(ctx context.Context, id MessageID, requestTLVs tlv.TLVs) (Response, error) {
	if s == nil {
		return Response{}, errors.New("QMI WDS session is nil")
	}
	s.mu.RLock()
	client := s.client
	clientID := s.wdsClientID
	ready := s.wdsClientReady
	timeout := s.timeout
	s.mu.RUnlock()
	if client == nil || !ready {
		return Response{}, errors.New("QMI WDS session is closed")
	}
	resp, err := client.requestServiceWithTimeout(ctx, wds.Service, clientID, id, requestTLVs, timeout)
	if err != nil {
		return Response{}, err
	}
	return resp, resultOK(resp)
}

func validateWDSSubscription(subscription wds.BindSubscription) error {
	switch subscription {
	case wds.DefaultSubs,
		wds.PrimarySubs,
		wds.SecondarySubs,
		wds.TertiarySubs,
		wds.DontCareSubs:
		return nil
	default:
		return fmt.Errorf("encoding QMI WDS subscription: subscription %d is out of range", subscription)
	}
}
