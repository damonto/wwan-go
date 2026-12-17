package qcom

import (
	"context"

	"github.com/damonto/wwan-go/qcom/idl/pds"
)

// PDSWatchEvents subscribes before enabling modem reports.
func (c *Client) PDSWatchEvents(ctx context.Context) (<-chan pds.EventReportIndication, error) {
	return watchFlag[pds.EventReportIndication](ctx, c, func(flag *uint8) *pds.SetEventReportRequest {
		return &pds.SetEventReportRequest{
			NMEAPositionReporting:         flag,
			ExtendedNMEAPositionReporting: flag,
		}
	})
}

// PDSWatchGPSReady subscribes to the legacy empty GPS Ready indication.
func (c *Client) PDSWatchGPSReady(ctx context.Context) (<-chan struct{}, error) {
	return watchMapped(ctx, c, nil, func(pds.GPSReadyIndication) struct{} { return struct{}{} })
}
