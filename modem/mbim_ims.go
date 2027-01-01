package modem

import (
	"context"

	mbimproto "github.com/damonto/wwan-go/mbim"
	modemmbim "github.com/damonto/wwan-go/modem/mbim"
)

func (m *Modem) mbimBackend() (*modemmbim.Backend, error) {
	b, err := m.currentBackend()
	if err != nil {
		return nil, err
	}
	backend, ok := b.(*modemmbim.Backend)
	if !ok {
		return nil, ErrNotSupported
	}
	return backend, nil
}

// RecoverMBIMInternetSession deactivates a specific abandoned Internet session.
// Use it only when the previous owner no longer uses that session ID.
func (m *Modem) RecoverMBIMInternetSession(ctx context.Context, id uint32) error {
	backend, err := m.mbimBackend()
	if err != nil {
		return err
	}
	ctx, cancel := withLifetime(ctx, m.lifetime)
	defer cancel()
	return backend.RecoverInternetSession(ctx, id)
}

// OpenMBIMIMSPDN opens a caller-owned IMS session on the modem's MBIM backend.
// The session reserves its ID alongside Internet bearers until it is closed.
func (m *Modem) OpenMBIMIMSPDN(ctx context.Context, cfg mbimproto.IMSPDNConfig) (*modemmbim.IMSPDNSession, error) {
	backend, err := m.mbimBackend()
	if err != nil {
		return nil, err
	}
	ctx, cancel := withLifetime(ctx, m.lifetime)
	defer cancel()
	return backend.OpenIMSPDN(ctx, cfg)
}
