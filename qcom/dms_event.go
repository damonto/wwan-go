package qcom

import (
	"context"

	"github.com/damonto/wwan-go/qcom/idl/dms"
)

// DMSWatchEvents subscribes to common DMS power, UIM, activation, operating
// mode, hardware-radio-switch, and PRL initialization changes.
func (c *Client) DMSWatchEvents(ctx context.Context) (<-chan dms.EventReportIndication, error) {
	return watchFlag[dms.EventReportIndication](ctx, c, func(flag *uint8) *dms.SetEventReportRequest {
		return &dms.SetEventReportRequest{
			ReportPowerState:           flag,
			ReportPINState:             flag,
			ReportActivationState:      flag,
			ReportOprtModeState:        flag,
			ReportUIMState:             flag,
			ReportWirelessDisableState: flag,
			ReportPRLInit:              flag,
		}
	})
}
