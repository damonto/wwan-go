package qcom

import (
	"context"

	"github.com/damonto/wwan-go/qcom/idl/oma"
)

// OMAWatchEvents subscribes before enabling modem reports.
func (c *Client) OMAWatchEvents(ctx context.Context) (<-chan oma.EventReportIndication, error) {
	return watchFlag[oma.EventReportIndication](ctx, c, func(flag *uint8) *oma.SetEventReportRequest {
		return &oma.SetEventReportRequest{
			NetworkInitiatedAlertReporting: flag,
			SessionStateReporting:          flag,
		}
	})
}
