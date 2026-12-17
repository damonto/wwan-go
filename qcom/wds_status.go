package qcom

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/damonto/wwan-go/qcom/idl/wds"
)

// WDSPacketServiceStatus contains connection state and optional addressing
// information returned by Get Packet Service Status or its indication.
type WDSPacketServiceStatus struct {
	ConnectionStatus          wds.ConnectionStatus
	ReconfigurationRequired   bool
	IPFamily                  wds.IPFamilyPreference
	IPFamilyKnown             bool
	Technology                wds.TechnologyName
	TechnologyKnown           bool
	BearerID                  uint8
	BearerIDKnown             bool
	XLATCapable               bool
	XLATCapableKnown          bool
	ChangedIPConfiguration    WDSRuntimeSettingsMask
	CallEndReason             wds.CallEndReason
	CallEndReasonKnown        bool
	VerboseCallEndReason      WDSVerboseCallEndReason
	VerboseCallEndReasonKnown bool
	Runtime                   WDSRuntimeSettings
}

// WDSPacketServiceEvent is one connection update. RefreshError reports a
// follow-up status/runtime-settings query error without hiding the indication.
type WDSPacketServiceEvent struct {
	Status       WDSPacketServiceStatus
	RefreshError error
}

func packetStatus(raw *wds.PktSrvcStatusIndication) (WDSPacketServiceStatus, error) {
	status := WDSPacketServiceStatus{
		ConnectionStatus:        raw.Status.ConnectionStatus,
		ReconfigurationRequired: raw.Status.ReconfigurationRequired != 0,
	}
	if v := raw.IPFamily; v != nil {
		status.IPFamily = wds.IPFamilyPreference(*v)
		status.IPFamilyKnown = true
		if status.IPFamily == wds.IPFamilyPrefIPv4 || status.IPFamily == wds.IPFamilyPrefIPv6 {
			status.Runtime.IPFamily = *v
		}
	}
	if v := raw.TechName; v != nil {
		status.TechnologyKnown = true
		status.Technology = *v
	}
	if v := raw.BearerID; v != nil {
		status.BearerIDKnown = true
		status.BearerID = *v
	}
	if v := raw.XlatCapable; v != nil {
		status.XLATCapableKnown = true
		status.XLATCapable = *v != 0
	}
	if v := raw.ChangedIPConfigMask; v != nil {
		status.ChangedIPConfiguration = WDSRuntimeSettingsMask(*v)
	}
	if v := raw.CallEndReason; v != nil {
		status.CallEndReasonKnown = true
		status.CallEndReason = *v
	}
	if v := raw.VerboseCallEndReason; v != nil {
		status.VerboseCallEndReasonKnown = true
		status.VerboseCallEndReason = verboseReason(v)
	}
	err := status.Runtime.addresses(&wds.GetRuntimeSettingsResponse{
		IPv4AddressPreference:             raw.IPv4Address,
		IPv6Addr:                          raw.IPv6Addr,
		IPv4GatewayAddr:                   raw.IPv4GatewayAddr,
		IPv4SubnetMask:                    raw.IPv4SubnetMask,
		IPv6GatewayAddr:                   raw.IPv6GatewayAddr,
		PrimaryDNSIPv4AddressPreference:   raw.PrimaryDNSIPv4Address,
		SecondaryDNSIPv4AddressPreference: raw.SecondaryDNSIPv4Address,
		PrimaryDNSIPv6Address:             raw.PrimaryDNSIPv6Address,
		SecondaryDNSIPv6Address:           raw.SecondaryDNSIPv6Address,
		MTU:                               raw.MTU,
		OperatorReservedPCO:               raw.OperatorReservedPCO,
	})
	return status, err
}

func packetStatusResponse(raw *wds.GetPktSrvcStatusResponse) (WDSPacketServiceStatus, error) {
	return packetStatus(&wds.PktSrvcStatusIndication{
		Status:                  wds.PacketServiceStatusType{ConnectionStatus: raw.ConnectionStatus},
		IPFamily:                (*wds.IPFamily)(raw.IPFamily),
		IPv4Address:             raw.IPv4Address,
		IPv6Addr:                raw.IPv6Addr,
		IPv4GatewayAddr:         raw.IPv4GatewayAddr,
		IPv4SubnetMask:          raw.IPv4SubnetMask,
		IPv6GatewayAddr:         raw.IPv6GatewayAddr,
		PrimaryDNSIPv4Address:   raw.PrimaryDNSIPv4Address,
		SecondaryDNSIPv4Address: raw.SecondaryDNSIPv4Address,
		PrimaryDNSIPv6Address:   raw.PrimaryDNSIPv6Address,
		SecondaryDNSIPv6Address: raw.SecondaryDNSIPv6Address,
		MTU:                     raw.MTU,
		OperatorReservedPCO:     raw.OperatorReservedPCO,
	})
}

func (c *Client) wdsPacketServiceStatus(ctx context.Context, clientID uint8, mask WDSRuntimeSettingsMask, timeout time.Duration) (WDSPacketServiceStatus, error) {
	var req wds.GetPktSrvcStatusRequest
	if mask != 0 {
		req.IPConfigReqMask = new(uint32(mask))
	}
	values, err := req.MarshalTLVs()
	if err != nil {
		return WDSPacketServiceStatus{}, err
	}
	resp, err := c.requestServiceWithTimeout(ctx, wds.Service, clientID, wds.MessageGetPktSrvcStatus, values, timeout)
	if err != nil {
		return WDSPacketServiceStatus{}, err
	}
	if err := resultOK(resp); err != nil {
		return WDSPacketServiceStatus{}, err
	}
	var parsed wds.GetPktSrvcStatusResponse
	if err := parsed.UnmarshalTLVs(resp.TLVs); err != nil {
		return WDSPacketServiceStatus{}, err
	}
	return packetStatusResponse(&parsed)
}

// Status reads the current state and refreshes negotiated runtime settings for
// a connected PDN.
func (s *PDNSession) Status(ctx context.Context) (WDSPacketServiceStatus, error) {
	if s == nil {
		return WDSPacketServiceStatus{}, errors.New("reading QMI WDS packet service status: session is nil")
	}
	s.mu.RLock()
	clientID := s.wdsClientID
	ready := s.wdsClientReady
	timeout := s.timeout
	requested := s.requestedSettings
	s.mu.RUnlock()
	if !ready {
		return WDSPacketServiceStatus{}, errors.New("reading QMI WDS packet service status: session is closed")
	}

	status, err := s.client.wdsPacketServiceStatus(ctx, clientID, 0, timeout)
	if err != nil {
		return WDSPacketServiceStatus{}, fmt.Errorf("reading QMI WDS packet service status: %w", err)
	}
	if status.ConnectionStatus == wds.ConnectionStatusConnected {
		runtime, err := s.runtimeSettings(ctx, requested)
		if err != nil {
			return status, fmt.Errorf("refreshing QMI WDS runtime settings: %w", err)
		}
		status.Runtime = runtime
	}
	s.applyPacketServiceStatus(status)
	return cloneWDSPacketServiceStatus(status), nil
}

// WatchStatus emits an initial snapshot followed by packet-service and
// extended-IP-configuration updates for this PDN.
func (s *PDNSession) WatchStatus(ctx context.Context) (<-chan WDSPacketServiceEvent, error) {
	if s == nil {
		return nil, errors.New("watching QMI WDS packet service status: session is nil")
	}
	s.mu.RLock()
	clientID := s.wdsClientID
	ready := s.wdsClientReady
	s.mu.RUnlock()
	if !ready {
		return nil, errors.New("watching QMI WDS packet service status: session is closed")
	}

	watchCtx, cancel := context.WithCancel(ctx)
	go cancelPDNWatch(watchCtx, s.done, cancel)
	transport, err := s.client.indicationTransportContext(watchCtx)
	if err != nil {
		cancel()
		return nil, err
	}
	statuses, err := transport.Indications(watchCtx, wds.Service, clientID, wds.MessageGetPktSrvcStatus)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("watching QMI WDS packet service status: %w", err)
	}
	extended, err := transport.Indications(watchCtx, wds.Service, clientID, wds.MessageExtendedIPConfig)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("watching QMI WDS extended IP configuration: %w", err)
	}
	if err := s.acquireStatusIndications(watchCtx); err != nil {
		cancel()
		return nil, err
	}
	initial, err := s.Status(watchCtx)
	if err != nil {
		s.releaseStatusIndications()
		cancel()
		return nil, err
	}

	out := make(chan WDSPacketServiceEvent, 8)
	go func() {
		defer close(out)
		defer cancel()
		defer s.releaseStatusIndications()
		if !sendWatch(watchCtx, s.client, out, WDSPacketServiceEvent{Status: initial}) {
			return
		}

		for statuses != nil || extended != nil {
			var event WDSPacketServiceEvent
			select {
			case ind, ok := <-statuses:
				if !ok {
					statuses = nil
					continue
				}
				var parsed wds.PktSrvcStatusIndication
				if err := parsed.UnmarshalTLVs(ind.TLVs); err != nil {
					return
				}
				status, err := packetStatus(&parsed)
				if err != nil {
					return
				}
				if status.ConnectionStatus == wds.ConnectionStatusConnected &&
					(!s.packetDataReady() || status.ReconfigurationRequired || status.ChangedIPConfiguration != 0) {
					refreshed, refreshErr := s.Status(watchCtx)
					if refreshErr == nil {
						refreshed.ReconfigurationRequired = status.ReconfigurationRequired
						refreshed.ChangedIPConfiguration = status.ChangedIPConfiguration
						status = refreshed
					}
					event.RefreshError = refreshErr
				} else {
					s.applyPacketServiceStatus(status)
					status.Runtime = s.runtimeSnapshot()
				}
				event.Status = cloneWDSPacketServiceStatus(status)
			case ind, ok := <-extended:
				if !ok {
					extended = nil
					continue
				}
				var parsed wds.ExtendedIPConfigIndication
				if err := parsed.UnmarshalTLVs(ind.TLVs); err != nil {
					return
				}
				status, refreshErr := s.Status(watchCtx)
				status.ReconfigurationRequired = true
				if parsed.ChangedIPConfig != nil {
					status.ChangedIPConfiguration = WDSRuntimeSettingsMask(*parsed.ChangedIPConfig)
				}
				event = WDSPacketServiceEvent{Status: status, RefreshError: refreshErr}
			case <-watchCtx.Done():
				return
			}
			if !sendWatch(watchCtx, s.client, out, event) {
				return
			}
		}
	}()
	return out, nil
}

func (s *PDNSession) acquireStatusIndications(ctx context.Context) error {
	if err := s.watchMu.LockContext(ctx); err != nil {
		return err
	}
	defer s.watchMu.Unlock()
	if s.statusWatchers > 0 {
		s.statusWatchers++
		return nil
	}
	if err := s.setStatusIndications(ctx, true); err != nil {
		return err
	}
	s.statusWatchers = 1
	return nil
}

func (s *PDNSession) releaseStatusIndications() {
	ctx, cancel := context.WithTimeout(context.Background(), monitorCleanupTimeout)
	defer cancel()

	s.watchMu.Lock()
	defer s.watchMu.Unlock()
	// Once teardown begins, CloseContext handles the final registration
	// before it releases the WDS client.
	select {
	case <-s.done:
		return
	default:
	}
	if s.statusWatchers == 0 {
		return
	}
	s.statusWatchers--
	if s.statusWatchers == 0 {
		// Deregistration is best effort during watcher cleanup.
		_ = s.setStatusIndications(ctx, false)
	}
}

func (s *PDNSession) setStatusIndications(ctx context.Context, enabled bool) error {
	s.mu.RLock()
	clientID := s.wdsClientID
	ready := s.wdsClientReady
	timeout := s.timeout
	s.mu.RUnlock()
	if !ready {
		return errors.New("configuring QMI WDS packet service indications: session is closed")
	}
	req := wds.IndicationRegisterRequest{
		SuppressPktSrvcInd:           new(boolByte(!enabled)),
		ReportExtendedIPConfigChange: new(boolByte(enabled)),
	}
	values, err := req.MarshalTLVs()
	if err != nil {
		return err
	}
	resp, err := s.client.requestServiceWithTimeout(ctx, wds.Service, clientID, wds.MessageIndicationRegister, values, timeout)
	if err != nil {
		return fmt.Errorf("configuring QMI WDS packet service indications: %w", err)
	}
	if err := resultOK(resp); err != nil {
		return fmt.Errorf("configuring QMI WDS packet service indications: %w", err)
	}
	return nil
}

func (s *PDNSession) applyPacketServiceStatus(status WDSPacketServiceStatus) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.wdsClientReady {
		return
	}
	s.connectionStatus = status.ConnectionStatus
	if status.ConnectionStatus != wds.ConnectionStatusConnected {
		s.runtime = WDSRuntimeSettings{}
		s.info = PDNInfo{}
		return
	}
	if hasWDSRuntimeSettings(status.Runtime) {
		s.runtime = cloneWDSRuntimeSettings(status.Runtime)
	}
	s.info = pdnInfo(s.runtime, true)
}

func (s *PDNSession) packetDataReady() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.info.PacketDataReady
}

func (s *PDNSession) runtimeSnapshot() WDSRuntimeSettings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneWDSRuntimeSettings(s.runtime)
}

func cancelPDNWatch(ctx context.Context, done <-chan struct{}, cancel context.CancelFunc) {
	select {
	case <-done:
		cancel()
	case <-ctx.Done():
	}
}

func hasWDSRuntimeSettings(settings WDSRuntimeSettings) bool {
	return len(settings.LocalIPv4) > 0 || len(settings.LocalIPv6) > 0 ||
		len(settings.IPv4Gateway) > 0 || len(settings.IPv6Gateway) > 0 ||
		len(settings.DNS) > 0 || settings.MTU != 0 || len(settings.PCSCFIPs) > 0 ||
		settings.IPFamily != 0 || settings.IMCN
}

func cloneWDSRuntimeSettings(settings WDSRuntimeSettings) WDSRuntimeSettings {
	settings.LocalIPv4 = slices.Clone(settings.LocalIPv4)
	settings.LocalIPv6 = slices.Clone(settings.LocalIPv6)
	settings.IPv4Gateway = slices.Clone(settings.IPv4Gateway)
	settings.IPv4SubnetMask = slices.Clone(settings.IPv4SubnetMask)
	settings.IPv6Gateway = slices.Clone(settings.IPv6Gateway)
	settings.DNS = cloneIPs(settings.DNS)
	settings.PCSCFIPs = cloneIPs(settings.PCSCFIPs)
	return settings
}

func cloneWDSPacketServiceStatus(status WDSPacketServiceStatus) WDSPacketServiceStatus {
	status.Runtime = cloneWDSRuntimeSettings(status.Runtime)
	return status
}
