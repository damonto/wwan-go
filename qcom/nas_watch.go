package qcom

import (
	"context"

	"github.com/damonto/wwan-go/qcom/idl/nas"
)

// NASWatchServingSystem subscribes to registration and serving-cell changes.
func (c *Client) NASWatchServingSystem(ctx context.Context) (<-chan nas.ServingSystemIndication, error) {
	return watchFlag[nas.ServingSystemIndication](ctx, c, func(flag *uint8) *nas.IndicationRegisterRequest {
		return &nas.IndicationRegisterRequest{ReqServingSystem: flag}
	})
}

// NASWatchSignalInfo enables reporting until cancellation or client close.
func (c *Client) NASWatchSignalInfo(ctx context.Context) (<-chan nas.SigInfoIndication, error) {
	return watchFlag[nas.SigInfoIndication](ctx, c, func(flag *uint8) *nas.IndicationRegisterRequest {
		return &nas.IndicationRegisterRequest{SigInfo: flag}
	})
}

// NASWatchSystemInfo enables reporting until cancellation or client close.
func (c *Client) NASWatchSystemInfo(ctx context.Context) (<-chan nas.SysInfoIndication, error) {
	return watchFlag[nas.SysInfoIndication](ctx, c, func(flag *uint8) *nas.IndicationRegisterRequest {
		return &nas.IndicationRegisterRequest{SysInfo: flag}
	})
}

// NASWatchSystemSelection enables reporting until cancellation or client close.
func (c *Client) NASWatchSystemSelection(ctx context.Context) (<-chan nas.SystemSelectionPreferenceIndication, error) {
	return watchFlag[nas.SystemSelectionPreferenceIndication](ctx, c, func(flag *uint8) *nas.IndicationRegisterRequest {
		return &nas.IndicationRegisterRequest{RegSysSelPref: flag}
	})
}

// NASWatchOperatorName enables reporting until cancellation or client close.
func (c *Client) NASWatchOperatorName(ctx context.Context) (<-chan nas.OperatorNameDataIndication, error) {
	return watchFlag[nas.OperatorNameDataIndication](ctx, c, func(flag *uint8) *nas.IndicationRegisterRequest {
		return &nas.IndicationRegisterRequest{RegOperatorNameData: flag}
	})
}

// NASWatchNetworkTime enables reporting until cancellation or client close.
func (c *Client) NASWatchNetworkTime(ctx context.Context) (<-chan nas.NetworkTimeIndication, error) {
	return watchFlag[nas.NetworkTimeIndication](ctx, c, func(flag *uint8) *nas.IndicationRegisterRequest {
		return &nas.IndicationRegisterRequest{RegNetworkTime: flag}
	})
}

// NASWatchErrorRate enables reporting until cancellation or client close.
func (c *Client) NASWatchErrorRate(ctx context.Context) (<-chan nas.ErrRateIndication, error) {
	return watchFlag[nas.ErrRateIndication](ctx, c, func(flag *uint8) *nas.IndicationRegisterRequest {
		return &nas.IndicationRegisterRequest{ErrRate: flag}
	})
}

// NASWatchCurrentPLMNName enables reporting until cancellation or client close.
func (c *Client) NASWatchCurrentPLMNName(ctx context.Context) (<-chan nas.CurrentPLMNNameIndication, error) {
	return watchFlag[nas.CurrentPLMNNameIndication](ctx, c, func(flag *uint8) *nas.IndicationRegisterRequest {
		return &nas.IndicationRegisterRequest{RegCurrentPLMNName: flag}
	})
}

// NASWatchRFBandInfo enables reporting until cancellation or client close.
func (c *Client) NASWatchRFBandInfo(ctx context.Context) (<-chan nas.RFBandInfoIndication, error) {
	return watchFlag[nas.RFBandInfoIndication](ctx, c, func(flag *uint8) *nas.IndicationRegisterRequest {
		return &nas.IndicationRegisterRequest{RegRFBandInfo: flag}
	})
}

// NASWatchNetworkReject enables reporting until cancellation or client close.
func (c *Client) NASWatchNetworkReject(ctx context.Context) (<-chan nas.NetworkRejectIndication, error) {
	return watchFlag[nas.NetworkRejectIndication](ctx, c, func(flag *uint8) *nas.IndicationRegisterRequest {
		return &nas.IndicationRegisterRequest{NetworkReject: &nas.RegNetworkReject{RegNetworkReject: *flag}}
	})
}

// NASWatchEDRXParameters enables reporting until cancellation or client close.
func (c *Client) NASWatchEDRXParameters(ctx context.Context) (<-chan nas.EDRXChangeInfoIndication, error) {
	return watchFlag[nas.EDRXChangeInfoIndication](ctx, c, func(flag *uint8) *nas.IndicationRegisterRequest {
		return &nas.IndicationRegisterRequest{RegEDRXChangeInfoInd: flag}
	})
}
