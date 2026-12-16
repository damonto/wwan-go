package qmi

import (
	"context"
	"sync"
	"time"

	"github.com/damonto/wwan-go/qcom"
)

type Backend struct {
	client           *qcom.Client
	device           string
	metadataMu       sync.RWMutex
	metadataLoadOnce sync.Once
	metadataLoad     chan struct{}
	metadataKey      string
	metadata         SIMInfo
	enrichDelay      time.Duration
	ipaMu            sync.Mutex
	ipaReady         map[string]struct{}
	newRMNetLink     func(context.Context, string, uint32) (*rmnetLink, error)
}

func New(client *qcom.Client, device string) *Backend {
	return &Backend{client: client, device: device, enrichDelay: defaultSIMEnrichmentDelay}
}

func (b *Backend) Close() error { return b.client.Close() }

func (b *Backend) Info(ctx context.Context) (Info, error) {
	manufacturer, err := b.client.Manufacturer(ctx)
	if err != nil {
		return Info{}, err
	}
	model, err := b.client.ModelID(ctx)
	if err != nil {
		return Info{}, err
	}
	revision, err := b.client.RevisionInfo(ctx)
	if err != nil {
		return Info{}, err
	}
	hardware, err := b.client.HardwareRevision(ctx)
	if err != nil {
		return Info{}, err
	}
	serials, err := b.client.SerialNumbers(ctx)
	if err != nil {
		return Info{}, err
	}
	result := Info{
		Manufacturer:     manufacturer,
		Model:            model,
		Revision:         revision.Revision,
		HardwareRevision: hardware,
		EquipmentID:      serials.IMEI,
		DeviceID:         serials.ESN,
	}
	if numbers, err := b.client.MSISDN(ctx); err == nil && numbers.VoiceNumber != "" {
		result.OwnNumbers = []string{numbers.VoiceNumber}
	}
	return result, nil
}

func (b *Backend) Status(ctx context.Context) (Status, error) {
	info, err := b.client.OperatingModeInfo(ctx)
	if err != nil {
		return Status{}, err
	}
	card, err := b.client.CardStatus(ctx)
	if err != nil {
		return Status{}, err
	}
	status := Status{
		Power: powerStateFromInfo(info),
		SIM:   simStateFromCardStatus(card),
	}
	if status.Power != PowerStateOn {
		applyPowerState(&status, status.Power)
		return status, nil
	}
	network, err := b.NetworkStatus(ctx)
	if err != nil && !isRadioUnavailable(err) {
		return Status{}, err
	}
	signal, err := b.Signal(ctx)
	if err != nil {
		return Status{}, err
	}
	applyNetworkStatus(&status, network)
	status.SignalQuality = signal.Quality
	return status, nil
}

func (b *Backend) FirmwareUpdateInfo(ctx context.Context) (FirmwareUpdateInfo, error) {
	revision, err := b.client.RevisionInfo(ctx)
	if err != nil {
		return FirmwareUpdateInfo{}, err
	}
	return FirmwareUpdateInfo{Methods: []FirmwareUpdateMethod{FirmwareUpdateQDL}, Version: revision.Revision, Ports: []string{b.device}}, nil
}
