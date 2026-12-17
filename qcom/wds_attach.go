package qcom

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/damonto/wwan-go/qcom/idl/wds"
)

func attachRequest(profiles []uint16, action *wds.AttachPDNListActionEnumType) (Request, error) {
	if action != nil && (*action < wds.AttachPDNListActionNone || *action > wds.AttachPDNListActionDetachOrPDNDisconnect) {
		return Request{}, fmt.Errorf("invalid attach action %d", *action)
	}
	return NewRequest(&wds.SetLTEAttachPDNListRequest{AttachPDNList: profiles, Action: action})
}

// WDSSetLTEAttachPDNList replaces the ordered LTE attach profile list.
// It returns when the modem acknowledges the request, before any subsequent
// detach or disconnect action completes.
func (c *Client) WDSSetLTEAttachPDNList(ctx context.Context, profiles []uint16, action *wds.AttachPDNListActionEnumType) error {
	return c.setLTEAttachPDNList(ctx, profiles, action, false)
}

// ErrWDSAttachAction indicates the modem accepted the list but reported that
// the requested detach or disconnect failed.
var ErrWDSAttachAction = errors.New("WDS LTE attach PDN list action failed")

// WDSSetLTEAttachPDNListAndWait waits for the final action indication when
// DetachOrDisconnect is requested. NoAction requires only an acknowledgment.
// Canceling the wait does not undo an accepted update.
func (c *Client) WDSSetLTEAttachPDNListAndWait(ctx context.Context, profiles []uint16, action wds.AttachPDNListActionEnumType) error {
	return c.setLTEAttachPDNList(ctx, profiles, &action, action == wds.AttachPDNListActionDetachOrPDNDisconnect)
}

func (c *Client) setLTEAttachPDNList(ctx context.Context, profiles []uint16, action *wds.AttachPDNListActionEnumType, wait bool) error {
	req, err := attachRequest(profiles, action)
	if err != nil {
		return err
	}
	// The attach action result has no correlation token. Serialize changes on the
	// WDS client so concurrent callers cannot consume each other's indication.
	if err := c.wdsAttachMu.LockContext(ctx); err != nil {
		return err
	}
	defer c.wdsAttachMu.Unlock()
	if !wait {
		_, _, err := c.exchange(ctx, req, nil, true)
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	_, updates, err := c.exchange(ctx, req, &req.MessageID, true)
	if err != nil {
		return fmt.Errorf("setting QMI WDS LTE attach PDN list: %w", err)
	}
	timer := time.NewTimer(DefaultRequestTimeout)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return context.DeadlineExceeded
	case ind, ok := <-updates:
		if !ok {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return errors.New("WDS attach action indication stream closed")
		}
		var action wds.SetLTEAttachPDNListActionResultIndication
		if err := action.UnmarshalTLVs(ind.TLVs); err != nil {
			return fmt.Errorf("parsing WDS attach action result: %w", err)
		}
		if action.Result > 1 {
			return errors.New("invalid WDS attach action result")
		}
		if action.Result == 0 {
			return ErrWDSAttachAction
		}
		return nil
	}
}
