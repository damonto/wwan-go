package qcom

import (
	"context"
	"errors"
	"fmt"

	"github.com/damonto/wwan-go/qcom/idl/cat2"
)

func (c *Client) SendEnvelope(ctx context.Context, envelope []byte) (EnvelopeResponse, error) {
	return c.sendCATEnvelope(ctx, envelope, cat2.EnvelopeCmdTypeSMSPpDataDl)
}

func (c *Client) catClient(ctx context.Context) (ServiceType, uint8, error) {
	service, err := c.cachedCATService(ctx)
	if err != nil {
		return 0, 0, err
	}
	clientID, err := c.serviceClientID(ctx, service)
	return service, clientID, err
}

func (c *Client) cachedCATService(ctx context.Context) (ServiceType, error) {
	unlock, err := c.lockService(ctx, cat2.Service)
	if err != nil {
		return 0, err
	}
	defer unlock()

	if c.catService != 0 {
		return c.catService, nil
	}
	if service, ok := boundQMIService(c.transport); ok {
		if _, managed := c.transport.(transportClientIDProvider); !managed {
			return 0, fmt.Errorf("running QMI CAT envelope: transport is bound to service 0x%02X and cannot switch to CAT/CAT2", service)
		}
	}
	service, err := c.catServiceType(ctx)
	if err != nil {
		return 0, err
	}
	c.catService = service
	return service, nil
}

func (c *Client) releaseCATClient(ctx context.Context, service ServiceType, clientID uint8) error {
	unlock, err := c.lockService(ctx, service)
	if errors.Is(err, errClientClosed) {
		return nil
	}
	if err != nil {
		return err
	}
	defer unlock()
	if c.catService != service || c.clientIDs[service] != clientID {
		return nil
	}

	if !transportManagesClientIDs(c.transport) {
		if err := c.releaseServiceClientIDLocked(ctx, service, clientID); err != nil {
			return err
		}
	}
	delete(c.clientIDs, service)
	return nil
}

func (c *Client) catServiceType(ctx context.Context) (ServiceType, error) {
	if transport, ok := c.transport.(transportClientIDProvider); ok {
		for _, service := range [...]ServiceType{cat2.Service, ServiceCAT} {
			_, err := c.transportClientIDLocked(ctx, transport, service)
			if err == nil {
				return service, nil
			}
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, errClientClosed) {
				return 0, err
			}
		}
		return 0, errors.New("detecting QMI CAT service: CAT2/CAT service is not exposed")
	}

	versions, err := c.serviceVersionsLocked(ctx)
	if err != nil {
		return 0, err
	}
	for _, version := range versions {
		if ServiceType(version.QMISvcType) == cat2.Service {
			return cat2.Service, nil
		}
	}
	for _, version := range versions {
		if ServiceType(version.QMISvcType) == ServiceCAT {
			return ServiceCAT, nil
		}
	}
	return 0, errors.New("detecting QMI CAT service: CAT2/CAT service is not exposed")
}
