package qcom

import (
	"context"

	"github.com/damonto/wwan-go/qcom/idl/imsa"
	"github.com/damonto/wwan-go/qcom/idl/imsdcm"
	"github.com/damonto/wwan-go/qcom/idl/imss"
)

// WatchIMSARegistrationStatus streams updates until cancellation or client close.
func (c *Client) WatchIMSARegistrationStatus(ctx context.Context) (<-chan imsa.RegistrationStatusIndication, error) {
	return watchFlag[imsa.RegistrationStatusIndication](ctx, c, func(flag *uint8) *imsa.IndRegRequest {
		return &imsa.IndRegRequest{RegStatusConfig: flag}
	})
}

// WatchIMSAServiceStatus streams updates until cancellation or client close.
func (c *Client) WatchIMSAServiceStatus(ctx context.Context) (<-chan imsa.ServiceStatusIndication, error) {
	return watchFlag[imsa.ServiceStatusIndication](ctx, c, func(flag *uint8) *imsa.IndRegRequest {
		return &imsa.IndRegRequest{ServiceStatusConfig: flag}
	})
}

// IMSWatchPolicyManagerSettings streams updates until cancellation or client close.
func (c *Client) IMSWatchPolicyManagerSettings(ctx context.Context) (<-chan imss.PolMgrConfigIndication, error) {
	return watchFlag[imss.PolMgrConfigIndication](ctx, c, func(flag *uint8) *imss.ConfigIndRegRequest {
		return &imss.ConfigIndRegRequest{PolMgrConfig: flag}
	})
}

// IMSWatchServicesEnabled streams updates until cancellation or client close.
func (c *Client) IMSWatchServicesEnabled(ctx context.Context) (<-chan imss.IMSServiceEnableConfigIndication, error) {
	return watchFlag[imss.IMSServiceEnableConfigIndication](ctx, c, func(flag *uint8) *imss.ConfigIndRegRequest {
		return &imss.ConfigIndRegRequest{IMSServiceEnableConfigEnabled: flag}
	})
}

// WatchIMSDCMPDPActivations streams updates until cancellation or client close.
func (c *Client) WatchIMSDCMPDPActivations(ctx context.Context) (<-chan imsdcm.PDPActivateIndication, error) {
	return watchEvent[imsdcm.PDPActivateIndication](ctx, c, nil)
}
