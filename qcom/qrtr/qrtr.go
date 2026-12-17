package qrtr

import (
	"context"
	"errors"

	"github.com/damonto/wwan-go/qcom"
	"github.com/damonto/wwan-go/qcom/idl/uim"
)

type Dialer interface {
	Dial(ctx context.Context, service qcom.ServiceType) (packetConn, error)
}

type DirectDialer struct{}

type Option func(*config)

type config struct {
	service   qcom.ServiceType
	dialer    Dialer
	instances instanceDialer
}

func WithDialer(d Dialer) Option {
	return func(c *config) {
		c.dialer = d
	}
}

func WithService(service qcom.ServiceType) Option {
	return func(c *config) {
		c.service = service
	}
}

// WithServiceInstance selects a specific QRTR version and instance for one
// service. Unspecified services still use the first matching announcement.
// It applies to the direct dialer, including subsequent service discovery.
func WithServiceInstance(service qcom.ServiceType, version uint8, instance uint32) Option {
	return func(c *config) {
		if c.instances == nil {
			c.instances = make(instanceDialer)
		}
		c.instances[service] = serverInstance{version, instance}
	}
}

type serverInstance struct {
	version  uint8
	instance uint32
}

type instanceDialer map[qcom.ServiceType]serverInstance

func (d instanceDialer) Dial(ctx context.Context, service qcom.ServiceType) (packetConn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if selection, ok := d[service]; ok {
		return openService(ctx, service, &selection)
	}
	return openService(ctx, service, nil)
}

func Open(ctx context.Context, opts ...Option) (*Transport, error) {
	cfg := config{
		service: uim.Service,
		dialer:  DirectDialer{},
	}
	for _, opt := range opts {
		opt(&cfg)
	}
	if cfg.dialer == nil {
		return nil, errors.New("opening QRTR transport: dialer is nil")
	}

	if len(cfg.instances) > 0 {
		switch cfg.dialer.(type) {
		case DirectDialer, *DirectDialer:
		default:
			return nil, errors.New("QRTR service instance selection requires the direct dialer")
		}
		for _, selection := range cfg.instances {
			if selection.instance > 0xffffff {
				return nil, errors.New("QRTR instance exceeds 24 bits")
			}
		}
		cfg.dialer = cfg.instances
	}
	conn, err := cfg.dialer.Dial(ctx, cfg.service)
	if err != nil {
		return nil, err
	}
	return newDialingTransport(cfg.dialer, cfg.service, conn), nil
}

func (d DirectDialer) Dial(ctx context.Context, service qcom.ServiceType) (packetConn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return openService(ctx, service, nil)
}

var (
	_ qcom.Transport           = (*Transport)(nil)
	_ qcom.IndicationTransport = (*Transport)(nil)
)
