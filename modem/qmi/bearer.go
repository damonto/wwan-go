package qmi

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/damonto/wwan-go/modem/contract"
	"github.com/damonto/wwan-go/qcom"
	"github.com/damonto/wwan-go/qcom/idl/common"
	"github.com/damonto/wwan-go/qcom/idl/wds"
)

type session struct {
	mu        sync.RWMutex
	sessions  []*qcom.PDNSession
	link      *rmnetLink
	connected []bool
	infoValue BearerInfo
	started   time.Time
	closed    bool
	closeOnce sync.Once
	closeErr  error
}

func (b *Backend) Connect(ctx context.Context, cfg ConnectConfig) (sessionBackend, error) {
	return b.ConnectPort(ctx, cfg, Port{Type: PortNetwork, Name: cfg.Interface})
}

// ConnectPort starts a QMI data session using discovery metadata associated
// with the selected network port.
func (b *Backend) ConnectPort(ctx context.Context, cfg ConnectConfig, port Port) (sessionBackend, error) {
	interfaceName := cfg.Interface
	if cfg.ProfileID > 255 {
		return nil, fmt.Errorf("connecting data session: profile ID %d exceeds 255", cfg.ProfileID)
	}
	var link *rmnetLink
	if port.QMIEndpoint.Type == QMIEndpointEmbedded {
		var err error
		link, err = b.prepareIPALink(ctx, port)
		if err != nil {
			return nil, fmt.Errorf("connecting data session: %w", err)
		}
		interfaceName = link.Name
	}
	preferences := ipPreferences(cfg.IPFamily)
	sessions := make([]*qcom.PDNSession, 0, len(preferences))
	infos := make([]qcom.PDNInfo, 0, len(preferences))
	connected := make([]bool, 0, len(preferences))
	for _, preference := range preferences {
		var muxID uint8
		if link != nil {
			muxID = link.MuxID
		}
		pdnCfg := pdnConfig(cfg, preference, port, muxID)
		pdn, err := b.client.OpenPDN(ctx, pdnCfg)
		if err != nil {
			closeErr := closeSessions(context.Background(), sessions)
			linkErr := link.Close()
			return nil, errors.Join(
				fmt.Errorf("connecting %s data session: %w", preference, err),
				closeErr,
				linkErr,
			)
		}
		info := pdn.Info()
		sessions = append(sessions, pdn)
		infos = append(infos, info)
		connected = append(connected, info.PacketDataReady)
	}
	return &session{
		sessions:  sessions,
		link:      link,
		connected: connected,
		started:   time.Now(),
		infoValue: BearerInfo{
			Connected: slices.Contains(connected, true),
			ProfileID: cfg.ProfileID,
			APN:       cfg.APN,
			Network:   mergeNetworkConfigs(interfaceName, infos),
		},
	}, nil
}

func pdnConfig(cfg ConnectConfig, preference wds.IPFamilyPreference, port Port, muxID uint8) qcom.PDNConfig {
	result := qcom.PDNConfig{
		APN:            cfg.APN,
		Authentication: authenticationMask(cfg.Authentication),
		Username:       cfg.Username,
		Password:       cfg.Password,
		IPPreference:   preference,
		ProfileIndex:   uint8(cfg.ProfileID),
	}
	if muxID != 0 {
		result.MuxDataPort = &qcom.WDSMuxDataPort{
			Endpoint: &wds.DataEpIDType{
				EpType:  common.DataEpTypeEmbedded,
				IfaceID: port.QMIEndpoint.InterfaceNumber,
			},
			MuxID: muxID,
		}
	} else if port.QMIEndpoint.SIOPort != 0 {
		result.LegacyMuxDataPort = qcom.WDSSIOPort(port.QMIEndpoint.SIOPort)
		if port.QMIEndpoint.Type == QMIEndpointBAMDMUX {
			result.LegacyMuxFallback = &qcom.WDSMuxDataPort{
				Endpoint: &wds.DataEpIDType{
					EpType:  common.DataEpTypeBamDmux,
					IfaceID: port.QMIEndpoint.InterfaceNumber,
				},
				MuxID: 0,
			}
		}
	}
	return result
}

func (s *session) Info() BearerInfo {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := s.infoValue
	result.Network = contract.CloneNetworkConfig(result.Network)
	return result
}

func (s *session) Stats(ctx context.Context) (BearerStats, error) {
	s.mu.RLock()
	sessions := slices.Clone(s.sessions)
	s.mu.RUnlock()

	result := BearerStats{Duration: time.Since(s.started)}
	var errs []error
	for i, session := range sessions {
		stats, err := qcom.CallPDN(ctx, session, &wds.GetPktStatisticsRequest{
			StatsMask: wds.MaskStatsTxBytesOK | wds.MaskStatsRxBytesOK | wds.MaskStatsTxPacketsOK | wds.MaskStatsRxPacketsOK,
		})
		if err != nil {
			errs = append(errs, fmt.Errorf("reading bearer session %d statistics: %w", i, err))
			continue
		}
		result.RXBytes += valueOrZero(stats.RxOKBytesCount)
		result.TXBytes += valueOrZero(stats.TxOKBytesCount)
		result.RXPackets += uint64(valueOrZero(stats.RxOKCount))
		result.TXPackets += uint64(valueOrZero(stats.TxOKCount))
	}
	return result, errors.Join(errs...)
}

func (s *session) Watch(ctx context.Context) (<-chan Result[BearerEvent], error) {
	s.mu.RLock()
	sessions := slices.Clone(s.sessions)
	s.mu.RUnlock()

	watchCtx, cancel := context.WithCancel(ctx)
	streams := make([]<-chan qcom.WDSPacketServiceEvent, 0, len(sessions))
	for i, session := range sessions {
		stream, err := session.WatchStatus(watchCtx)
		if err != nil {
			cancel()
			return nil, fmt.Errorf("watching bearer session %d: %w", i, err)
		}
		streams = append(streams, stream)
	}

	type sessionUpdate struct {
		index int
		value qcom.WDSPacketServiceEvent
	}
	updates := make(chan sessionUpdate, len(streams))
	var forwarders sync.WaitGroup
	forwarders.Add(len(streams))
	for i, stream := range streams {
		go func() {
			defer forwarders.Done()
			for update := range stream {
				select {
				case updates <- sessionUpdate{index: i, value: update}:
				case <-watchCtx.Done():
					return
				}
			}
		}()
	}
	go func() {
		forwarders.Wait()
		close(updates)
	}()

	out := make(chan Result[BearerEvent], 1)
	go func() {
		defer close(out)
		defer cancel()
		for update := range updates {
			if update.value.RefreshError != nil {
				contract.SendStreamResult(ctx, out, Result[BearerEvent]{Err: update.value.RefreshError})
				return
			}
			infos := make([]qcom.PDNInfo, len(sessions))
			for i, session := range sessions {
				infos[i] = session.Info()
			}
			s.mu.Lock()
			if s.closed {
				s.mu.Unlock()
				return
			}
			s.connected[update.index] = update.value.Status.ConnectionStatus == wds.ConnectionStatusConnected
			s.infoValue.Connected = slices.Contains(s.connected, true)
			s.infoValue.Network = mergeNetworkConfigs(s.infoValue.Network.Interface, infos)
			s.mu.Unlock()
			if !contract.SendStreamResult(ctx, out, Result[BearerEvent]{Value: BearerEvent{Info: s.Info()}}) {
				return
			}
		}
	}()
	return out, nil
}

func (s *session) Closed() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.closed
}

func (s *session) Close() error {
	return s.Disconnect(context.Background())
}

func (s *session) Disconnect(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.closeOnce.Do(func() {
		s.mu.RLock()
		sessions := slices.Clone(s.sessions)
		s.mu.RUnlock()
		sessionErr := closeSessions(ctx, sessions)
		linkErr := s.link.Close()
		s.closeErr = errors.Join(sessionErr, linkErr)
		s.mu.Lock()
		s.closed = true
		s.infoValue.Connected = false
		clear(s.connected)
		s.mu.Unlock()
	})
	return s.closeErr
}

func closeSessions(ctx context.Context, sessions []*qcom.PDNSession) error {
	var errs []error
	for i, session := range sessions {
		// Once a dual-stack teardown begins, finish the remaining family
		// even if the caller canceled the first Stop Network request.
		if ctx.Err() != nil {
			ctx = context.WithoutCancel(ctx)
		}
		if err := session.CloseContext(ctx); err != nil {
			errs = append(errs, fmt.Errorf("closing bearer session %d: %w", i, err))
		}
	}
	return errors.Join(errs...)
}

func networkConfig(interfaceName string, info qcom.PDNInfo) NetworkConfig {
	result := NetworkConfig{Interface: interfaceName, MTU: info.MTU}
	if addr, ok := netip.AddrFromSlice(info.LocalIPv4); ok && addr.Unmap().Is4() {
		addr = addr.Unmap()
		prefix := 32
		if mask := info.IPv4SubnetMask.To4(); mask != nil {
			if ones, bits := net.IPMask(mask).Size(); bits == 32 {
				prefix = ones
			}
		}
		result.Addresses = append(result.Addresses, netip.PrefixFrom(addr, prefix))
	}
	if addr, ok := netip.AddrFromSlice(info.LocalIPv6); ok && addr.Is6() {
		result.Addresses = append(result.Addresses, netip.PrefixFrom(addr, int(info.IPv6PrefixLength)))
	}
	for _, gateway := range []net.IP{info.IPv4Gateway, info.IPv6Gateway} {
		if addr, ok := netip.AddrFromSlice(gateway); ok {
			result.Gateways = append(result.Gateways, addr.Unmap())
		}
	}
	for _, dns := range info.DNS {
		if addr, ok := netip.AddrFromSlice(dns); ok {
			result.DNS = append(result.DNS, addr.Unmap())
		}
	}
	return result
}

func mergeNetworkConfigs(interfaceName string, infos []qcom.PDNInfo) NetworkConfig {
	result := NetworkConfig{Interface: interfaceName}
	for _, info := range infos {
		config := networkConfig(interfaceName, info)
		result.Addresses = appendUnique(result.Addresses, config.Addresses...)
		result.Gateways = appendUnique(result.Gateways, config.Gateways...)
		result.DNS = appendUnique(result.DNS, config.DNS...)
		if config.MTU != 0 && (result.MTU == 0 || config.MTU < result.MTU) {
			result.MTU = config.MTU
		}
	}
	return result
}

func appendUnique[T comparable](values []T, candidates ...T) []T {
	for _, candidate := range candidates {
		if !slices.Contains(values, candidate) {
			values = append(values, candidate)
		}
	}
	return values
}

func ipPreferences(family IPFamily) []wds.IPFamilyPreference {
	switch family {
	case IPFamilyIPv4:
		return []wds.IPFamilyPreference{wds.IPFamilyPrefIPv4}
	case IPFamilyIPv6:
		return []wds.IPFamilyPreference{wds.IPFamilyPrefIPv6}
	case IPFamilyIPv4v6:
		return []wds.IPFamilyPreference{wds.IPFamilyPrefIPv4, wds.IPFamilyPrefIPv6}
	default:
		return []wds.IPFamilyPreference{qcom.WDSIPPreferenceDefault}
	}
}
