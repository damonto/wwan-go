package qcom

import (
	"context"

	"github.com/damonto/wwan-go/qcom/idl/dsd"
)

// DSDWatchSystemStatus streams updates until cancellation or client close.
func (c *Client) DSDWatchSystemStatus(ctx context.Context) (<-chan dsd.SystemStatusIndication, error) {
	return watchFlag[dsd.SystemStatusIndication](ctx, c, func(flag *uint8) *dsd.SystemStatusChangeRequest {
		return &dsd.SystemStatusChangeRequest{ReportDataSystemStatusChanges: flag}
	})
}

// DSDWatchCurrentDDS streams updates until cancellation or client close.
func (c *Client) DSDWatchCurrentDDS(ctx context.Context) (<-chan dsd.CurrentDdsIndication, error) {
	return watchFlag[dsd.CurrentDdsIndication](ctx, c, func(flag *uint8) *dsd.IndicationRegisterRequest {
		return &dsd.IndicationRegisterRequest{ReportCurrentDds: flag}
	})
}

// DSDSwitchDDS waits for the result of a default data subscription switch.
// Results have no token. A canceled wait does not cancel the switch.
func (c *Client) DSDSwitchDDS(ctx context.Context, cmd dsd.SwitchDdsRequest) (dsd.SwitchDdsIndication, error) {
	var result dsd.SwitchDdsIndication
	ctx, cancel := context.WithTimeout(ctx, DefaultRequestTimeout)
	defer cancel()
	if err := c.ddsMu.LockContext(ctx); err != nil {
		return result, err
	}
	defer c.ddsMu.Unlock()
	req, err := NewRequest(&cmd)
	if err != nil {
		return result, err
	}
	values, err := c.operationResult(ctx, req)
	if err != nil {
		return result, err
	}
	err = result.UnmarshalTLVs(values)
	return result, err
}
