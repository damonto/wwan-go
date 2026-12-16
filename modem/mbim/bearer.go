package mbim

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"sync"
	"time"

	mbimproto "github.com/damonto/wwan-go/mbim"
	"github.com/damonto/wwan-go/modem/contract"
)

const closeTimeout = 5 * time.Second

type session struct {
	disconnectMu sync.Mutex
	mu           sync.RWMutex
	backend      *Backend
	id           uint32
	infoValue    BearerInfo
	started      time.Time
	closed       bool
}

func (b *Backend) Connect(ctx context.Context, cfg ConnectConfig) (sessionBackend, error) {
	return b.ConnectPort(ctx, cfg, Port{Type: PortNetwork, Name: cfg.Interface})
}

// ConnectPort starts an MBIM data session on the selected network port.
func (b *Backend) ConnectPort(ctx context.Context, cfg ConnectConfig, _ Port) (sessionBackend, error) {
	ctx, stop, err := b.beginSessionOpen(ctx)
	if err != nil {
		return nil, err
	}
	defer stop()
	interfaceName := cfg.Interface
	if cfg.ProfileID != 0 {
		profile, err := b.profile(ctx, cfg.ProfileID)
		if err != nil {
			return nil, err
		}
		cfg.APN = profile.APN
		cfg.Authentication = profile.Authentication
		cfg.Username = profile.Username
		cfg.Password = profile.Password
		if cfg.IPFamily == IPFamilyUnknown {
			cfg.IPFamily = profile.IPFamily
		}
	}
	sessionID, err := b.reserveSession(ctx, b.client, cfg.SessionID, internetSession)
	if err != nil {
		return nil, err
	}
	release := true
	defer func() {
		if release {
			b.releaseSession(sessionID)
		}
	}()

	connect, err := b.client.SetConnect(ctx, mbimproto.ConnectConfig{
		SessionID:         mbimproto.SessionID(sessionID),
		ActivationCommand: mbimproto.ActivationCommandActivate,
		AccessString:      cfg.APN,
		UserName:          cfg.Username,
		Password:          cfg.Password,
		AuthProtocol:      authProtocol(cfg.Authentication),
		IPType:            contextIPType(cfg.IPFamily),
		ContextType:       mbimproto.ContextTypeInternet,
	})
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			err = errors.Join(err, b.rollbackInternetSession(ctx, sessionID))
		}
		return nil, fmt.Errorf("connecting data session %d: %w", sessionID, err)
	}
	if connect.ActivationState != mbimproto.ActivationStateActivated {
		err := fmt.Errorf("connecting data session %d: activation state is %d", sessionID, connect.ActivationState)
		return nil, errors.Join(err, b.rollbackInternetSession(ctx, sessionID))
	}
	ip, err := b.client.IPConfiguration(ctx, mbimproto.SessionID(sessionID))
	if err != nil {
		return nil, errors.Join(fmt.Errorf("reading session IP configuration: %w", err), b.rollbackInternetSession(ctx, sessionID))
	}
	if b.sessionCtx.Err() != nil {
		return nil, errors.Join(contract.ErrClosed, b.rollbackInternetSession(ctx, sessionID))
	}
	if err := ctx.Err(); err != nil {
		return nil, errors.Join(err, b.rollbackInternetSession(ctx, sessionID))
	}
	release = false
	return &session{
		backend: b,
		id:      sessionID,
		started: time.Now(),
		infoValue: BearerInfo{
			Connected: true,
			ProfileID: cfg.ProfileID,
			APN:       cfg.APN,
			Network:   networkConfig(interfaceName, ip),
		},
	}, nil
}

func (b *Backend) profile(ctx context.Context, id int32) (Profile, error) {
	profiles, err := b.Profiles(ctx)
	if err != nil {
		return Profile{}, err
	}
	for _, profile := range profiles {
		if profile.ID == id {
			return profile, nil
		}
	}
	return Profile{}, fmt.Errorf("connecting data session: profile %d not found", id)
}

func (b *Backend) rollbackInternetSession(ctx context.Context, id uint32) error {
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), closeTimeout)
	defer cancel()
	return disconnectInternetSession(cleanupCtx, b.client, id)
}

func (s *session) Info() BearerInfo {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := s.infoValue
	result.Network = contract.CloneNetworkConfig(result.Network)
	return result
}

func (s *session) Stats(ctx context.Context) (BearerStats, error) {
	stats, err := s.backend.client.PacketStatistics(ctx)
	if err != nil {
		return BearerStats{}, err
	}
	return BearerStats{
		RXBytes:   stats.InOctets,
		TXBytes:   stats.OutOctets,
		RXPackets: stats.InPackets,
		TXPackets: stats.OutPackets,
		Duration:  time.Since(s.started),
	}, nil
}

func (s *session) Watch(ctx context.Context) (<-chan Result[BearerEvent], error) {
	return contract.PollStream(ctx, 2*time.Second, func(ctx context.Context) (BearerEvent, error) {
		connect, err := s.backend.client.QueryConnect(ctx, mbimproto.SessionID(s.id))
		if err != nil {
			return BearerEvent{}, err
		}
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			return BearerEvent{}, contract.ErrClosed
		}
		s.infoValue.Connected = connect.ActivationState == mbimproto.ActivationStateActivated
		connected := s.infoValue.Connected
		interfaceName := s.infoValue.Network.Interface
		s.mu.Unlock()
		if connected {
			ip, err := s.backend.client.IPConfiguration(ctx, mbimproto.SessionID(s.id))
			if err != nil {
				return BearerEvent{}, err
			}
			s.mu.Lock()
			if s.closed {
				s.mu.Unlock()
				return BearerEvent{}, contract.ErrClosed
			}
			s.infoValue.Network = networkConfig(interfaceName, ip)
			s.mu.Unlock()
		}
		return BearerEvent{Info: s.Info()}, nil
	}), nil
}

func (s *session) Disconnect(ctx context.Context) error {
	return s.disconnect(ctx, false)
}

func (s *session) Closed() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.closed
}

func (s *session) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), closeTimeout)
	defer cancel()
	return s.disconnect(ctx, true)
}

func (s *session) disconnect(ctx context.Context, force bool) error {
	// Serialize deactivations without blocking Info during the device request.
	s.disconnectMu.Lock()
	defer s.disconnectMu.Unlock()
	if s.closed {
		return nil
	}

	err := disconnectInternetSession(ctx, s.backend.client, s.id)
	s.mu.Lock()
	if err != nil && !force && s.infoValue.Connected {
		s.mu.Unlock()
		return err
	}
	s.closed = true
	s.infoValue.Connected = false
	s.mu.Unlock()
	// Allocation queries the modem before reusing a locally released ID.
	s.backend.releaseSession(s.id)
	return err
}

func networkConfig(interfaceName string, info mbimproto.IPConfigurationInfo) NetworkConfig {
	result := NetworkConfig{Interface: interfaceName, MTU: max(info.IPv4MTU, info.IPv6MTU)}
	addresses := append(slices.Clone(info.IPv4Addresses), info.IPv6Addresses...)
	for _, address := range addresses {
		if addr, ok := netip.AddrFromSlice(address.IP); ok {
			result.Addresses = append(result.Addresses, netip.PrefixFrom(addr.Unmap(), int(address.PrefixLength)))
		}
	}
	for _, gateway := range []net.IP{info.IPv4Gateway, info.IPv6Gateway} {
		if addr, ok := netip.AddrFromSlice(gateway); ok {
			result.Gateways = append(result.Gateways, addr.Unmap())
		}
	}
	dnsServers := append(slices.Clone(info.IPv4DNSServers), info.IPv6DNSServers...)
	for _, dns := range dnsServers {
		if addr, ok := netip.AddrFromSlice(dns); ok {
			result.DNS = append(result.DNS, addr.Unmap())
		}
	}
	return result
}

func contextIPType(family IPFamily) mbimproto.ContextIPType {
	switch family {
	case IPFamilyIPv4:
		return mbimproto.ContextIPTypeIPv4
	case IPFamilyIPv6:
		return mbimproto.ContextIPTypeIPv6
	case IPFamilyIPv4v6:
		return mbimproto.ContextIPTypeIPv4v6
	default:
		return mbimproto.ContextIPTypeDefault
	}
}
