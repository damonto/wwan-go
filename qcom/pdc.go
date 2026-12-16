package qcom

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/damonto/wwan-go/qcom/tlv"
)

const (
	pdcConfigIDMax          = 124
	pdcConfigListMax        = 25
	pdcConfigDescriptionMax = 255
	pdcConfigPathMax        = 255
	pdcConfigHeaderMax      = 255
	pdcListEmptyTimeout     = 2 * time.Second
)

type pdcIndicationRegistration uint8

const (
	pdcIndicationConfigChange pdcIndicationRegistration = iota
	pdcIndicationClientRefresh
)

// PDCSelectionQuery selects the subscription and slot whose active and
// pending configuration IDs should be queried.
type PDCSelectionQuery struct {
	Type         PDCConfigurationType
	Subscription *uint32
	Slot         *uint32
}

// PDCConfigSelection identifies a configuration to make pending.
type PDCConfigSelection struct {
	Config       PDCConfig
	Subscription *uint32
	Slot         *uint32
}

// PDCConfigActivation describes a pending-configuration activation.
type PDCConfigActivation struct {
	Type         PDCConfigurationType
	Activation   *PDCActivationType
	Subscription *uint32
	Slot         *uint32
}

// PDCRegister updates selected PDC indication settings.
func (c *Client) PDCRegister(ctx context.Context, config PDCIndicationConfig) error {
	c.pdcMu.Lock()
	defer c.pdcMu.Unlock()

	err := c.withServiceClient(ctx, ServicePDC, func(clientID uint8) error {
		req := PDCRegisterRequest{
			ClientID: clientID,
			Timeout:  DefaultRequestTimeout,
			Config:   config,
		}.Request()
		resp, err := c.requestServiceWithTimeout(ctx, req.Service, req.ClientID, req.MessageID, req.TLVs, req.Timeout)
		if err != nil {
			return err
		}
		return resultOK(resp)
	})
	if err != nil {
		return fmt.Errorf("registering QMI PDC indications: %w", err)
	}
	return nil
}

// PDCSelectedConfiguration returns active and pending configuration IDs.
func (c *Client) PDCSelectedConfiguration(ctx context.Context, query PDCSelectionQuery) (PDCSelectedConfig, error) {
	indicationTLVs, err := c.pdcSingleIndication(ctx, MessagePDCGetSelectedConfig, func(clientID uint8, token uint32) (Request, error) {
		return (PDCGetSelectedConfigRequest{
			ClientID:     clientID,
			Timeout:      DefaultRequestTimeout,
			Type:         query.Type,
			Token:        &token,
			Subscription: query.Subscription,
			Slot:         query.Slot,
		}).Request()
	})
	if err != nil {
		return PDCSelectedConfig{}, fmt.Errorf("reading QMI PDC selected configuration: %w", err)
	}
	var indication PDCGetSelectedConfigIndication
	if err := indication.UnmarshalTLVs(indicationTLVs); err != nil {
		return PDCSelectedConfig{}, err
	}
	if err := indication.Result.Err(); err != nil {
		return PDCSelectedConfig{}, fmt.Errorf("reading QMI PDC selected configuration: %w", err)
	}
	return indication.Selected, nil
}

// PDCSelectConfiguration makes one stored configuration pending.
func (c *Client) PDCSelectConfiguration(ctx context.Context, selection PDCConfigSelection) error {
	indicationTLVs, err := c.pdcSingleIndication(ctx, MessagePDCSetSelectedConfig, func(clientID uint8, token uint32) (Request, error) {
		return (PDCSetSelectedConfigRequest{
			ClientID:     clientID,
			Timeout:      DefaultRequestTimeout,
			Config:       selection.Config,
			Token:        &token,
			Subscription: selection.Subscription,
			Slot:         selection.Slot,
		}).Request()
	})
	if err != nil {
		return fmt.Errorf("selecting QMI PDC configuration: %w", err)
	}
	var indication PDCSetSelectedConfigIndication
	if err := indication.UnmarshalTLVs(indicationTLVs); err != nil {
		return err
	}
	if err := indication.Result.Err(); err != nil {
		return fmt.Errorf("selecting QMI PDC configuration: %w", err)
	}
	return nil
}

// PDCActivateConfiguration activates the pending configuration for a store.
// A regular activation may reboot the modem before it emits its completion
// indication; callers should treat transport removal according to device
// lifecycle policy.
func (c *Client) PDCActivateConfiguration(ctx context.Context, activation PDCConfigActivation) error {
	indicationTLVs, err := c.pdcSingleIndication(ctx, MessagePDCActivateConfig, func(clientID uint8, token uint32) (Request, error) {
		return (PDCActivateConfigRequest{
			ClientID:     clientID,
			Timeout:      DefaultRequestTimeout,
			Type:         activation.Type,
			Token:        &token,
			Activation:   activation.Activation,
			Subscription: activation.Subscription,
			Slot:         activation.Slot,
		}).Request()
	})
	if err != nil {
		return fmt.Errorf("activating QMI PDC configuration: %w", err)
	}
	var indication PDCActivateConfigIndication
	if err := indication.UnmarshalTLVs(indicationTLVs); err != nil {
		return err
	}
	if err := indication.Result.Err(); err != nil {
		return fmt.Errorf("activating QMI PDC configuration: %w", err)
	}
	return nil
}

// PDCConfigurationInfo returns metadata for one stored configuration.
func (c *Client) PDCConfigurationInfo(ctx context.Context, config PDCConfig) (PDCConfigInfo, error) {
	indicationTLVs, err := c.pdcSingleIndication(ctx, MessagePDCGetConfigInfo, func(clientID uint8, token uint32) (Request, error) {
		return (PDCGetConfigInfoRequest{
			ClientID: clientID,
			Timeout:  DefaultRequestTimeout,
			Config:   config,
			Token:    &token,
		}).Request()
	})
	if err != nil {
		return PDCConfigInfo{}, fmt.Errorf("reading QMI PDC configuration info: %w", err)
	}
	var indication PDCGetConfigInfoIndication
	if err := indication.UnmarshalTLVs(indicationTLVs); err != nil {
		return PDCConfigInfo{}, err
	}
	if err := indication.Result.Err(); err != nil {
		return PDCConfigInfo{}, fmt.Errorf("reading QMI PDC configuration info: %w", err)
	}
	return indication.Info, nil
}

// PDCConfigurations lists stored configurations of the requested type.
func (c *Client) PDCConfigurations(ctx context.Context, configType PDCConfigurationType) ([]PDCConfig, error) {
	c.pdcMu.Lock()
	defer c.pdcMu.Unlock()

	transport, err := c.indicationTransport()
	if err != nil {
		return nil, fmt.Errorf("listing QMI PDC configurations: %w", err)
	}
	clientID, err := c.serviceClientID(ctx, ServicePDC)
	if err != nil {
		return nil, fmt.Errorf("listing QMI PDC configurations: %w", err)
	}
	token := c.nextPDCTokenLocked()
	waitCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	indications, err := transport.Indications(waitCtx, ServicePDC, clientID, MessagePDCListConfigs)
	if err != nil {
		return nil, fmt.Errorf("listing QMI PDC configurations: subscribe result: %w", err)
	}
	multiSupport := true
	req, err := (PDCListConfigsRequest{
		ClientID:     clientID,
		Timeout:      DefaultRequestTimeout,
		Token:        &token,
		Type:         configType,
		MultiSupport: &multiSupport,
	}).Request()
	if err != nil {
		return nil, err
	}
	resp, err := c.requestServiceWithTimeout(ctx, req.Service, req.ClientID, req.MessageID, req.TLVs, req.Timeout)
	if err != nil {
		return nil, fmt.Errorf("listing QMI PDC configurations: %w", err)
	}
	if err := resultOK(resp); err != nil {
		return nil, fmt.Errorf("listing QMI PDC configurations: %w", err)
	}

	var configs []PDCConfig
	emptyTimer := time.NewTimer(pdcListEmptyTimeout)
	defer emptyTimer.Stop()
	emptyTimeout := emptyTimer.C
	for {
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("listing QMI PDC configurations: %w", ctx.Err())
		case <-emptyTimeout:
			return configs, nil
		case indication, ok := <-indications:
			if !ok {
				return nil, errors.New("listing QMI PDC configurations: indication stream closed")
			}
			var parsed PDCListConfigsIndication
			if err := parsed.UnmarshalTLVs(indication.TLVs); err != nil {
				return nil, err
			}
			if parsed.Result.TokenKnown && parsed.Result.Token != token {
				continue
			}
			if emptyTimeout != nil {
				emptyTimer.Stop()
				emptyTimeout = nil
			}
			if err := parsed.Result.Err(); err != nil {
				return nil, fmt.Errorf("listing QMI PDC configurations: %w", err)
			}
			configs = append(configs, parsed.Configs...)
			if !parsed.MoreAvailableKnown || !parsed.MoreAvailable {
				return configs, nil
			}
		}
	}
}

// PDCWatchRefresh subscribes to modem configuration refresh events.
func (c *Client) PDCWatchRefresh(ctx context.Context) (<-chan PDCRefreshEvent, error) {
	transport, err := c.indicationTransport()
	if err != nil {
		return nil, err
	}
	clientID, err := c.serviceClientID(ctx, ServicePDC)
	if err != nil {
		return nil, fmt.Errorf("watching QMI PDC refresh events: %w", err)
	}
	watchCtx, cancel := context.WithCancel(ctx)
	indications, err := transport.Indications(watchCtx, ServicePDC, clientID, MessagePDCRefresh)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("watching QMI PDC refresh events: %w", err)
	}
	if err := c.acquirePDCIndication(ctx, pdcIndicationClientRefresh); err != nil {
		cancel()
		return nil, fmt.Errorf("watching QMI PDC refresh events: %w", err)
	}

	out := make(chan PDCRefreshEvent, 8)
	go func() {
		defer close(out)
		defer cancel()
		defer c.releasePDCIndication(pdcIndicationClientRefresh)
		for indication := range indications {
			var parsed PDCRefreshIndication
			if err := parsed.UnmarshalTLVs(indication.TLVs); err != nil {
				return
			}
			select {
			case out <- parsed.Event:
			case <-watchCtx.Done():
				return
			}
		}
	}()
	return out, nil
}

// PDCWatchConfigChanges subscribes to selected-configuration changes.
func (c *Client) PDCWatchConfigChanges(ctx context.Context) (<-chan PDCConfig, error) {
	transport, err := c.indicationTransport()
	if err != nil {
		return nil, err
	}
	clientID, err := c.serviceClientID(ctx, ServicePDC)
	if err != nil {
		return nil, fmt.Errorf("watching QMI PDC configuration changes: %w", err)
	}
	watchCtx, cancel := context.WithCancel(ctx)
	indications, err := transport.Indications(watchCtx, ServicePDC, clientID, MessagePDCConfigChange)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("watching QMI PDC configuration changes: %w", err)
	}
	if err := c.acquirePDCIndication(ctx, pdcIndicationConfigChange); err != nil {
		cancel()
		return nil, fmt.Errorf("watching QMI PDC configuration changes: %w", err)
	}

	out := make(chan PDCConfig, 8)
	go func() {
		defer close(out)
		defer cancel()
		defer c.releasePDCIndication(pdcIndicationConfigChange)
		for indication := range indications {
			var parsed PDCConfigChangeIndication
			if err := parsed.UnmarshalTLVs(indication.TLVs); err != nil {
				return
			}
			select {
			case out <- parsed.Config:
			case <-watchCtx.Done():
				return
			}
		}
	}()
	return out, nil
}

func (c *Client) pdcSingleIndication(
	ctx context.Context,
	message MessageID,
	build func(uint8, uint32) (Request, error),
) (tlv.TLVs, error) {
	c.pdcMu.Lock()
	defer c.pdcMu.Unlock()

	transport, err := c.indicationTransport()
	if err != nil {
		return nil, err
	}
	clientID, err := c.serviceClientID(ctx, ServicePDC)
	if err != nil {
		return nil, err
	}
	token := c.nextPDCTokenLocked()
	waitCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	indications, err := transport.Indications(waitCtx, ServicePDC, clientID, message)
	if err != nil {
		return nil, fmt.Errorf("subscribing QMI PDC result: %w", err)
	}
	req, err := build(clientID, token)
	if err != nil {
		return nil, err
	}
	resp, err := c.requestServiceWithTimeout(ctx, req.Service, req.ClientID, req.MessageID, req.TLVs, req.Timeout)
	if err != nil {
		return nil, err
	}
	if err := resultOK(resp); err != nil {
		return nil, err
	}
	return waitPDCIndication(ctx, indications, token)
}

func waitPDCIndication(ctx context.Context, indications <-chan Indication, token uint32) (tlv.TLVs, error) {
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case indication, ok := <-indications:
			if !ok {
				return nil, errors.New("QMI PDC indication stream closed")
			}
			gotToken, known, err := decodePDCIndicationToken(indication.TLVs)
			if err != nil {
				return nil, err
			}
			if known && gotToken != token {
				continue
			}
			return indication.TLVs, nil
		}
	}
}

func (c *Client) nextPDCTokenLocked() uint32 {
	c.pdcToken++
	if c.pdcToken == 0 {
		c.pdcToken++
	}
	return c.pdcToken
}

func (c *Client) acquirePDCIndication(ctx context.Context, registration pdcIndicationRegistration) error {
	c.watchMu.Lock()
	defer c.watchMu.Unlock()
	if c.pdcIndicationRefs == nil {
		c.pdcIndicationRefs = make(map[pdcIndicationRegistration]int)
	}
	if c.pdcIndicationRefs[registration] > 0 {
		c.pdcIndicationRefs[registration]++
		return nil
	}
	c.pdcIndicationRefs[registration] = 1
	if err := c.syncPDCIndications(ctx); err != nil {
		delete(c.pdcIndicationRefs, registration)
		return err
	}
	return nil
}

func (c *Client) releasePDCIndication(registration pdcIndicationRegistration) {
	ctx, cancel := context.WithTimeout(context.Background(), monitorCleanupTimeout)
	defer cancel()

	c.watchMu.Lock()
	defer c.watchMu.Unlock()
	count := c.pdcIndicationRefs[registration]
	if count == 0 {
		return
	}
	if count > 1 {
		c.pdcIndicationRefs[registration]--
		return
	}
	delete(c.pdcIndicationRefs, registration)
	// Deregistration is best effort during watcher cleanup.
	_ = c.syncPDCIndications(ctx)
}

func (c *Client) syncPDCIndications(ctx context.Context) error {
	configChange := c.pdcIndicationRefs[pdcIndicationConfigChange] > 0
	clientRefresh := c.pdcIndicationRefs[pdcIndicationClientRefresh] > 0
	return c.PDCRegister(ctx, PDCIndicationConfig{
		ConfigChange:  configChange,
		ClientRefresh: &clientRefresh,
	})
}
