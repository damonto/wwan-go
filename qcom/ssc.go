package qcom

import (
	"context"
	"fmt"

	"github.com/damonto/wwan-go/qcom/idl/ssc"
)

type SSCReport struct {
	ClientID uint64
	Data     []byte
	Err      error
}

func (c *Client) WatchSSCReports(ctx context.Context, reportType uint8) (<-chan SSCReport, error) {
	if reportType > ssc.ReportTypeLarge {
		return nil, fmt.Errorf("watching QMI SSC reports: report type %d is out of range", reportType)
	}
	transport, err := c.indicationTransport()
	if err != nil {
		return nil, fmt.Errorf("watching QMI SSC reports: %w", err)
	}
	clientID, err := c.serviceClientID(ctx, ssc.Service)
	if err != nil {
		return nil, fmt.Errorf("watching QMI SSC reports: %w", err)
	}
	var messageID MessageID = ssc.MessageReportSmall
	if reportType == ssc.ReportTypeLarge {
		messageID = ssc.MessageReportLarge
	}
	watchCtx, cancel := context.WithCancel(ctx)
	indications, err := transport.Indications(watchCtx, ssc.Service, clientID, messageID)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("watching QMI SSC reports: subscribe: %w", err)
	}

	out := make(chan SSCReport)
	go func() {
		defer close(out)
		defer cancel()
		for {
			select {
			case indication, ok := <-indications:
				if !ok {
					return
				}
				var report SSCReport
				if reportType == ssc.ReportTypeSmall {
					var v ssc.ReportSmallIndication
					report.Err = v.UnmarshalTLVs(indication.TLVs)
					report.ClientID, report.Data = v.ClientID, v.Data
				} else {
					var v ssc.ReportLargeIndication
					report.Err = v.UnmarshalTLVs(indication.TLVs)
					report.ClientID, report.Data = v.ClientID, v.Data
				}
				if !sendWatch(watchCtx, c, out, report) {
					return
				}
			case <-watchCtx.Done():
				return
			}
		}
	}()
	return out, nil
}
