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
	mu        sync.RWMutex
	backend   *Backend
	id        uint32
	infoValue BearerInfo
	started   time.Time
	closed    bool
}

func (b *Backend) Connect(ctx context.Context, cfg ConnectConfig) (sessionBackend, error) {
	return b.ConnectPort(ctx, cfg, Port{Type: PortNetwork, Name: cfg.Interface})
}

// ConnectPort starts an MBIM data session on the selected network port.
func (b *Backend) ConnectPort(ctx context.Context, cfg ConnectConfig, _ Port) (sessionBackend, error) {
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
	sessionID, err := b.reserveInternetSession(ctx, b.client, cfg.SessionID)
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

type sessionControl interface {
	DeviceCaps(context.Context) (mbimproto.DeviceCapsInfo, error)
	QueryConnect(context.Context, mbimproto.SessionID) (mbimproto.ConnectInfo, error)
	SetConnect(context.Context, mbimproto.ConnectConfig) (mbimproto.ConnectInfo, error)
}

func (b *Backend) reserveInternetSession(ctx context.Context, client sessionControl, requested *uint32) (uint32, error) {
	ctx, stop := b.sessionContext(ctx)
	defer stop()

	b.sessionMu.Lock()
	defer b.sessionMu.Unlock()
	return b.reserveSessionLocked(ctx, client, requested, false)
}

type sessionSlot uint8

const (
	sessionReserved sessionSlot = iota + 1
	// A former IMS slot still needs a modem query before reuse. Keep it
	// outside Internet recovery even if a modem reports it as Internet.
	sessionFormerIMS
)

// reserveSessionLocked selects and reserves an ID before activation.
func (b *Backend) reserveSessionLocked(ctx context.Context, client sessionControl, requested *uint32, ims bool) (uint32, error) {
	if b.sessionCtx.Err() != nil {
		return 0, contract.ErrClosed
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	var minimum uint32
	if ims {
		minimum = 1 // IMS must have its own nonzero session ID.
	}
	caps, err := client.DeviceCaps(ctx)
	if err != nil {
		return 0, fmt.Errorf("allocating session: %w", err)
	}
	maximum := max(caps.MaxSessions, 1)
	if requested != nil && (*requested < minimum || *requested >= maximum) {
		return 0, fmt.Errorf("allocating session: ID %d is outside [%d, %d)", *requested, minimum, maximum)
	}
	if minimum >= maximum {
		return 0, fmt.Errorf("allocating session: no supported ID at or above %d", minimum)
	}

	start, end := minimum, maximum
	if requested != nil {
		start, end = *requested, *requested+1
	}
	if !ims && !b.internetSessionsPrepared {
		if err := cleanupStaleInternetSessions(ctx, client, start, end, b.slots); err != nil {
			return 0, fmt.Errorf("preparing data sessions: %w", err)
		}
		b.internetSessionsPrepared = true
	}

	for id := start; id < end; id++ {
		if b.slots[id] == sessionReserved {
			continue
		}
		info, err := querySession(ctx, client, id)
		if err != nil {
			return 0, fmt.Errorf("querying session %d before allocation: %w", id, err)
		}
		if sessionActive(info) {
			continue
		}
		if b.slots == nil {
			b.slots = make(map[uint32]sessionSlot)
		}
		b.slots[id] = sessionReserved
		return id, nil
	}
	if requested != nil {
		return 0, fmt.Errorf("allocating session: ID %d is already in use", *requested)
	}
	return 0, errors.New("allocating session: no free session IDs")
}

func cleanupStaleInternetSessions(ctx context.Context, client sessionControl, start, end uint32, slots map[uint32]sessionSlot) error {
	for id := start; id < end; id++ {
		if slots[id] != 0 {
			continue
		}
		info, err := querySession(ctx, client, id)
		if err != nil {
			return fmt.Errorf("querying session %d before first connection: %w", id, err)
		}
		// An IMS or other PDN can belong to the modem or another client.
		if info.ContextType != mbimproto.ContextTypeInternet || !sessionActive(info) {
			continue
		}
		if err := disconnectInternetSession(ctx, client, id); err != nil {
			return fmt.Errorf("cleaning stale Internet session: %w", err)
		}
	}
	return nil
}

func disconnectInternetSession(ctx context.Context, client sessionControl, id uint32) error {
	_, err := client.SetConnect(ctx, mbimproto.ConnectConfig{
		SessionID:         mbimproto.SessionID(id),
		ActivationCommand: mbimproto.ActivationCommandDeactivate,
		ContextType:       mbimproto.ContextTypeInternet,
	})
	if err != nil && !errors.Is(err, mbimproto.StatusContextNotActivated) {
		return fmt.Errorf("disconnecting Internet session %d: %w", id, err)
	}
	return nil
}

func querySession(ctx context.Context, client sessionControl, id uint32) (mbimproto.ConnectInfo, error) {
	info, err := client.QueryConnect(ctx, mbimproto.SessionID(id))
	if errors.Is(err, mbimproto.StatusContextNotActivated) {
		return mbimproto.ConnectInfo{}, nil
	}
	return info, err
}

func sessionActive(info mbimproto.ConnectInfo) bool {
	return info.ActivationState != mbimproto.ActivationStateUnknown &&
		info.ActivationState != mbimproto.ActivationStateDeactivated
}

func (b *Backend) releaseSession(id uint32) {
	b.sessionMu.Lock()
	delete(b.slots, id)
	b.sessionMu.Unlock()
}

func (s *session) Info() BearerInfo {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := s.infoValue
	result.Network = cloneNetworkConfig(result.Network)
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
			s.infoValue.Network = networkConfig(interfaceName, ip)
			s.mu.Unlock()
		}
		return BearerEvent{Info: s.Info()}, nil
	}), nil
}

func (s *session) Disconnect(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	if err := disconnectInternetSession(ctx, s.backend.client, s.id); err != nil {
		return err
	}
	s.closed = true
	s.infoValue.Connected = false
	s.backend.releaseSession(s.id)
	return nil
}

func (s *session) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), closeTimeout)
	defer cancel()
	return s.Disconnect(ctx)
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

func cloneNetworkConfig(config NetworkConfig) NetworkConfig {
	config.Addresses = slices.Clone(config.Addresses)
	config.Gateways = slices.Clone(config.Gateways)
	config.DNS = slices.Clone(config.DNS)
	return config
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

func sendStreamResult[T any](ctx context.Context, out chan<- Result[T], result Result[T]) bool {
	if ctx.Err() != nil {
		return false
	}
	select {
	case out <- result:
		return true
	case <-ctx.Done():
		return false
	}
}
