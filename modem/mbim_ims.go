package modem

import (
	"context"

	mbimproto "github.com/damonto/wwan-go/mbim"
	modemmbim "github.com/damonto/wwan-go/modem/mbim"
)

// OpenMBIMIMSPDN opens a caller-owned IMS session on the modem's MBIM backend.
// The session reserves its ID alongside Internet bearers until it is closed.
func (m *Modem) OpenMBIMIMSPDN(ctx context.Context, cfg mbimproto.IMSPDNConfig) (*modemmbim.IMSPDNSession, error) {
	b, err := m.currentBackend()
	if err != nil {
		return nil, err
	}
	backend, ok := b.(*modemmbim.Backend)
	if !ok {
		return nil, ErrNotSupported
	}
	ctx, cancel := withLifetime(ctx, m.lifetime)
	defer cancel()
	return backend.OpenIMSPDN(ctx, cfg)
}
