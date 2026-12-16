package qcom

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"
)

const DefaultIMSPDNAPN = "ims"

// IMSPDNConfig describes the modem-side IMS PDN request.
type IMSPDNConfig struct {
	APN               string
	IPPreference      WDSIPPreference
	ProfileIndex      uint8
	RequestTimeout    time.Duration
	MuxDataPort       *WDSMuxDataPort
	LegacyMuxDataPort WDSSIOPort
	LegacyMuxFallback *WDSMuxDataPort
}

// IMSPDNInfo contains IMS-specific state in addition to the underlying PDN.
type IMSPDNInfo struct {
	PDNInfo
	PCSCFIPs      []net.IP
	IMCN          bool
	VoPSKnown     bool
	VoPSSupported bool
}

// IMSPDNSession owns an IMS PDN and the NAS client used for VoPS state.
type IMSPDNSession struct {
	pdn  *PDNSession
	info IMSPDNInfo

	closeOnce        sync.Once
	closeErr         error
	nasClientID      uint8
	releaseNASClient bool
}

// OpenIMSPDN starts an IMS PDN and reads the matching NAS voice state. When
// IPPreference leaves the family to the modem, a 3GPP IPv4-only or IPv6-only
// response starts one new WDS call with that family. Info reports the family
// negotiated by the successful call.
func (c *Client) OpenIMSPDN(ctx context.Context, cfg IMSPDNConfig) (*IMSPDNSession, error) {
	if c == nil {
		return nil, errors.New("opening IMS PDN: client is nil")
	}
	cfg.APN = strings.TrimSpace(cfg.APN)
	if cfg.APN == "" {
		cfg.APN = DefaultIMSPDNAPN
	}
	callType := WDSCallTypeEmbedded
	pdnCfg := pdnOpenConfig{
		PDNConfig: PDNConfig{
			APN:               cfg.APN,
			IPPreference:      cfg.IPPreference,
			ProfileIndex:      cfg.ProfileIndex,
			RequestTimeout:    cfg.RequestTimeout,
			MuxDataPort:       cfg.MuxDataPort,
			LegacyMuxDataPort: cfg.LegacyMuxDataPort,
			LegacyMuxFallback: cfg.LegacyMuxFallback,
			CallType:          &callType,
		},
		technology: WDSTechnologyPreference3GPP,
		requestedSettings: WDSRuntimeRequestedIMSSettings |
			WDSRuntimeRequestedNetworkSettings,
		profileIPFamily: cfg.LegacyMuxDataPort != 0,
	}
	pdn, err := c.openPDN(ctx, pdnCfg)
	if err != nil && !pdnCfg.profileIPFamily &&
		(cfg.IPPreference == WDSIPPreferenceDefault || cfg.IPPreference == WDSIPPreferenceUnspecified) {
		if restricted, ok := wdsRestrictedIPPreference(err); ok {
			initialErr := err
			pdnCfg.IPPreference = restricted
			pdn, err = c.openPDN(ctx, pdnCfg)
			if err != nil {
				return nil, errors.Join(
					fmt.Errorf("opening IMS PDN: %w", initialErr),
					fmt.Errorf("opening IMS PDN with network IP family %s: %w", restricted, err),
				)
			}
		}
	}
	if err != nil {
		return nil, fmt.Errorf("opening IMS PDN: %w", err)
	}

	session := &IMSPDNSession{pdn: pdn}
	nasClientID, releaseNASClient, err := c.sessionServiceClientID(ctx, ServiceNAS)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("opening IMS PDN: open NAS client: %w", err), pdn.Close())
	}
	session.nasClientID = nasClientID
	session.releaseNASClient = releaseNASClient

	sys, err := session.nasSysInfo(ctx)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("opening IMS PDN: read NAS system info: %w", err), session.Close())
	}
	pdn.mu.RLock()
	pcscfIPs := cloneIPs(pdn.runtime.PCSCFIPs)
	imcn := pdn.runtime.IMCN
	pdn.mu.RUnlock()
	session.info = IMSPDNInfo{
		PDNInfo:       pdn.Info(),
		PCSCFIPs:      pcscfIPs,
		IMCN:          imcn,
		VoPSKnown:     sys.VoPSKnown,
		VoPSSupported: sys.VoPSSupported,
	}
	return session, nil
}

func wdsRestrictedIPPreference(err error) (WDSIPPreference, bool) {
	switch {
	case errors.Is(err, ErrWDSIPv4Only):
		return WDSIPPreferenceIPv4, true
	case errors.Is(err, ErrWDSIPv6Only):
		return WDSIPPreferenceIPv6, true
	default:
		return 0, false
	}
}

// Info returns a defensive copy of the IMS PDN state.
func (s *IMSPDNSession) Info() IMSPDNInfo {
	if s == nil {
		return IMSPDNInfo{}
	}
	info := s.info
	info.PDNInfo = clonePDNInfo(info.PDNInfo)
	info.PCSCFIPs = cloneIPs(info.PCSCFIPs)
	return info
}

// Close stops the IMS PDN and releases its NAS client.
func (s *IMSPDNSession) Close() error {
	if s == nil {
		return nil
	}
	s.closeOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), defaultCloseTimeout)
		defer cancel()

		var err error
		if s.pdn != nil {
			err = errors.Join(err, s.pdn.Close())
		}
		if s.releaseNASClient && s.pdn != nil {
			err = errors.Join(err, s.pdn.client.releaseServiceClientID(ctx, ServiceNAS, s.nasClientID))
		}
		s.nasClientID = 0
		s.releaseNASClient = false
		s.closeErr = err
	})
	return s.closeErr
}

func (s *IMSPDNSession) nasSysInfo(ctx context.Context) (NASSysInfo, error) {
	req := NASGetSysInfoRequest{ClientID: s.nasClientID, Timeout: s.pdn.timeout}.Request()
	resp, err := s.pdn.client.requestServiceWithTimeout(ctx, req.Service, req.ClientID, req.MessageID, req.TLVs, req.Timeout)
	if err != nil {
		return NASSysInfo{}, err
	}
	if err := resultOK(resp); err != nil {
		return NASSysInfo{}, err
	}
	var parsed NASGetSysInfoResponse
	if err := parsed.UnmarshalTLVs(resp.TLVs); err != nil {
		return NASSysInfo{}, err
	}
	return parsed.SysInfo, nil
}
