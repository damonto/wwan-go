package qcom

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/damonto/wwan-go/qcom/idl/pdc"
	"github.com/damonto/wwan-go/qcom/tlv"
)

const pdcListEmptyTimeout = 2 * time.Second

type pdcResult interface {
	UnmarshalTLVs(tlv.TLVs) error
	PDCResult() (*uint32, int16)
}

// CallPDC waits for the first matching PDC result. Use PDCConfigurations for
// pagination and PDCLoadConfiguration for a complete upload. The client
// serializes requests because older devices may omit the token.
func CallPDC[R tlvUnmarshaler, I pdcResult, M Command[R]](ctx context.Context, c *Client, cmd interface{ PDCCompletion(uint32) (M, I) }) (I, error) {
	if err := c.pdcMu.LockContext(ctx); err != nil {
		var zero I
		return zero, err
	}
	defer c.pdcMu.Unlock()
	token := c.nextPDCTokenLocked()
	message, out := cmd.PDCCompletion(token)
	req, err := NewRequest(message)
	if err != nil {
		return out, err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	_, events, err := c.ExchangeWithIndications(ctx, req.Service, req.MessageID, req.TLVs, req.MessageID)
	if err != nil {
		return out, err
	}
	if err := waitPDCIndication(ctx, events, token, out); err != nil {
		if got, _ := out.PDCResult(); got != nil && *got != token {
			var zero I
			return zero, err
		}
		return out, err
	}
	return out, nil
}

func waitPDCIndication(ctx context.Context, events <-chan Indication, token uint32, out pdcResult) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case event, ok := <-events:
			if !ok {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				return errors.New("QMI PDC indication stream closed")
			}
			if err := out.UnmarshalTLVs(event.TLVs); err != nil {
				return err
			}
			got, status := out.PDCResult()
			if got != nil && *got != token {
				continue
			}
			if status != 0 {
				return QMIError(status)
			}
			return nil
		}
	}
}

// PDCConfigurations lists stored configurations of the requested type.
func (c *Client) PDCConfigurations(ctx context.Context, configType pdc.ConfigType) ([]pdc.ConfigInfoRespType, error) {
	if err := c.pdcMu.LockContext(ctx); err != nil {
		return nil, err
	}
	defer c.pdcMu.Unlock()

	transport, err := c.indicationTransport()
	if err != nil {
		return nil, fmt.Errorf("listing QMI PDC configurations: %w", err)
	}
	clientID, err := c.serviceClientID(ctx, pdc.Service)
	if err != nil {
		return nil, fmt.Errorf("listing QMI PDC configurations: %w", err)
	}
	token := c.nextPDCTokenLocked()
	waitCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	indications, err := transport.Indications(waitCtx, pdc.Service, clientID, pdc.MessageListConfigs)
	if err != nil {
		return nil, fmt.Errorf("listing QMI PDC configurations: subscribe result: %w", err)
	}
	req, err := NewRequest(&pdc.ListConfigsRequest{IndToken: &token, ConfigType: &configType, MultiSupport: new(uint8(1))})
	req.ClientID = clientID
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

	var configs []pdc.ConfigInfoRespType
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
			var parsed pdc.ListConfigsIndication
			if err := parsed.UnmarshalTLVs(indication.TLVs); err != nil {
				return nil, err
			}
			if parsed.IndToken != nil && *parsed.IndToken != token {
				continue
			}
			if emptyTimeout != nil {
				emptyTimer.Stop()
				emptyTimeout = nil
			}
			if err := QMIError(parsed.Error); err != 0 {
				return nil, fmt.Errorf("listing QMI PDC configurations: %w", err)
			}
			configs = append(configs, optionalItems(parsed.ConfigList)...)
			if parsed.MoreAvailable == nil || *parsed.MoreAvailable == 0 {
				return configs, nil
			}
		}
	}
}

// PDCWatchRefresh subscribes to modem configuration refresh events.
func (c *Client) PDCWatchRefresh(ctx context.Context) (<-chan pdc.RefreshIndication, error) {
	return watchEvent[pdc.RefreshIndication](ctx, c, sharedEvent(pdc.MessageRefresh, registerPDC))
}

// PDCWatchConfigChanges subscribes to selected-configuration changes.
func (c *Client) PDCWatchConfigChanges(ctx context.Context) (<-chan pdc.ConfigInfoRespType, error) {
	reg := sharedEvent(pdc.MessageConfigChange, registerPDC)
	return watchMapped(ctx, c, reg, func(event pdc.ConfigChangeIndication) pdc.ConfigInfoRespType {
		return event.NewConfigInfo
	})
}

func (c *Client) nextPDCTokenLocked() uint32 {
	c.pdcToken++
	if c.pdcToken == 0 {
		c.pdcToken++
	}
	return c.pdcToken
}

func registerPDC(ctx context.Context, ep *watchEndpoint, _ bool) error {
	c := ep.client
	if err := c.pdcMu.LockContext(ctx); err != nil {
		return err
	}
	defer c.pdcMu.Unlock()
	return registerCommand(ctx, ep, &pdc.IndicationRegisterRequest{
		RegConfigChange:  new(boolByte(ep.refs[pdc.MessageConfigChange] > 0)),
		RegClientRefresh: new(boolByte(ep.refs[pdc.MessageRefresh] > 0)),
	})
}

const pdcLoadChunkSize = 0x400

// PDCConfigLoad describes a complete upload across multiple frames.
type PDCConfigLoad struct {
	Config  pdc.ConfigInfoReqType
	Data    []byte
	Storage *pdc.Storage
}

// PDCDeleteConfiguration requires an ID to prevent accidental bulk deletion.
func (c *Client) PDCDeleteConfiguration(ctx context.Context, config pdc.ConfigInfoReqType) error {
	if err := validatePDCRequiredConfig(config); err != nil {
		return err
	}
	_, err := CallPDC(ctx, c, &pdc.DeleteConfigRequest{ConfigType: config.ConfigType, ConfigID: &config.ConfigID})
	return err
}

// PDCLoadConfiguration uploads one complete configuration in bounded frames.
func (c *Client) PDCLoadConfiguration(ctx context.Context, load PDCConfigLoad) error {
	if err := c.pdcLoadConfiguration(ctx, load); err != nil {
		return fmt.Errorf("loading QMI PDC configuration: %w", err)
	}
	return nil
}

func (c *Client) pdcLoadConfiguration(ctx context.Context, load PDCConfigLoad) error {
	if err := validatePDCRequiredConfig(load.Config); err != nil {
		return err
	}
	if len(load.Data) == 0 {
		return errors.New("configuration data is empty")
	}
	if uint64(len(load.Data)) > uint64(^uint32(0)) {
		return fmt.Errorf("configuration data length %d exceeds uint32", len(load.Data))
	}
	if load.Storage != nil {
		if err := validatePDCStorage(*load.Storage); err != nil {
			return err
		}
	}

	if err := c.pdcMu.LockContext(ctx); err != nil {
		return err
	}
	defer c.pdcMu.Unlock()
	transport, err := c.indicationTransport()
	if err != nil {
		return err
	}
	clientID, err := c.serviceClientID(ctx, pdc.Service)
	if err != nil {
		return err
	}
	waitCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	indications, err := transport.Indications(waitCtx, pdc.Service, clientID, pdc.MessageLoadConfig)
	if err != nil {
		return fmt.Errorf("subscribing QMI PDC load result: %w", err)
	}

	total := uint32(len(load.Data))
	for offset := 0; offset < len(load.Data); {
		end := min(offset+pdcLoadChunkSize, len(load.Data))
		token := c.nextPDCTokenLocked()
		req, err := NewRequest(&pdc.LoadConfigRequest{
			IndToken: &token,
			Storage:  load.Storage,
			LoadConfigInfo: pdc.LoadConfigInfoType{
				ConfigType:      load.Config.ConfigType,
				ConfigID:        load.Config.ConfigID,
				TotalConfigSize: total,
				ConfigFrame:     load.Data[offset:end],
			},
		})
		req.ClientID = clientID
		if err != nil {
			return err
		}
		resp, err := c.requestServiceWithTimeout(ctx, req.Service, req.ClientID, req.MessageID, req.TLVs, req.Timeout)
		if err != nil {
			return err
		}
		if err := resultOK(resp); err != nil {
			return err
		}
		var frameResponse pdc.LoadConfigResponse
		if err := frameResponse.UnmarshalTLVs(resp.TLVs); err != nil {
			return err
		}
		if frameResponse.FrameDataReset != nil && *frameResponse.FrameDataReset != 0 {
			return errors.New("modem reset accumulated configuration frame data")
		}

		var indication pdc.LoadConfigIndication
		if err := waitPDCIndication(ctx, indications, token, &indication); err != nil {
			return err
		}
		if indication.FrameDataReset != nil && *indication.FrameDataReset != 0 {
			return errors.New("modem reset accumulated configuration frame data")
		}
		if indication.RemainingConfigSize == nil {
			return errors.New("remaining configuration size is missing")
		}
		expectedRemaining := uint32(len(load.Data) - end)
		if *indication.RemainingConfigSize != expectedRemaining {
			return fmt.Errorf("remaining configuration size %d, want %d", *indication.RemainingConfigSize, expectedRemaining)
		}
		if indication.ReceivedConfigSize != nil && *indication.ReceivedConfigSize != uint32(end) {
			return fmt.Errorf("received configuration size %d, want %d", *indication.ReceivedConfigSize, end)
		}
		offset = end
	}
	return nil
}

func validatePDCRequiredConfig(config pdc.ConfigInfoReqType) error {
	switch config.ConfigType {
	case pdc.ConfigTypeModemPlatform, pdc.ConfigTypeModemSw, pdc.ConfigTypeModemDb:
	default:
		return fmt.Errorf("invalid configuration type %#x", config.ConfigType)
	}
	if len(config.ConfigID) == 0 {
		return errors.New("configuration ID is empty")
	}
	return nil
}
func validatePDCStorage(storage pdc.Storage) error {
	if storage > pdc.StorageRemote {
		return fmt.Errorf("invalid storage %d", storage)
	}
	return nil
}
