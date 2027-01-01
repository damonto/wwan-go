package mbim

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"

	mbimproto "github.com/damonto/wwan-go/mbim"
)

type Backend struct {
	client *mbimproto.Client
	device string

	sessionCtx     context.Context
	cancelSessions context.CancelFunc
	allocation     *deviceSessions
	sessionMu      sync.Mutex
	sessions       map[uint32]io.Closer
	sessionOpenWG  sync.WaitGroup
	closeOnce      sync.Once
	closeErr       error

	notificationMu      sync.Mutex
	notificationEntries []mbimproto.DeviceServiceSubscribeEntry
	metadataMu          sync.Mutex
	metadataKey         string
	metadata            simFileMetadata
}

func New(client *mbimproto.Client, device string) *Backend {
	ctx, cancel := context.WithCancel(context.Background())
	return &Backend{
		client:         client,
		device:         device,
		sessionCtx:     ctx,
		cancelSessions: cancel,
		allocation:     sessionsForDevice(device),
		sessions:       make(map[uint32]io.Closer),
	}
}

func (b *Backend) Close() error {
	b.closeOnce.Do(func() {
		b.sessionMu.Lock()
		b.cancelSessions()
		b.sessionMu.Unlock()
		b.sessionOpenWG.Wait()
		b.sessionMu.Lock()
		sessions := b.sessions
		b.sessions = nil
		b.sessionMu.Unlock()
		for _, session := range sessions {
			b.closeErr = errors.Join(b.closeErr, session.Close())
		}
		if b.client != nil {
			b.closeErr = errors.Join(b.closeErr, b.client.Close())
		}
		b.allocation.detach()
	})
	return b.closeErr
}

func (b *Backend) Info(ctx context.Context) (Info, error) {
	caps, err := b.client.DeviceCaps(ctx)
	if err != nil {
		return Info{}, err
	}
	return Info{
		Revision:         caps.FirmwareInfo,
		HardwareRevision: caps.HardwareInfo,
		EquipmentID:      caps.DeviceID,
		DeviceID:         caps.DeviceID,
	}, nil
}

func (b *Backend) Status(ctx context.Context) (Status, error) {
	radio, err := b.client.RadioState(ctx)
	if err != nil {
		return Status{}, err
	}
	ready, err := b.client.SubscriberReadyStatus(ctx)
	if err != nil {
		return Status{}, err
	}
	sim, _, _ := resolveSubscriberSIMState(ctx, ready.ReadyState, b.client)
	registration, err := b.client.RegistrationState(ctx)
	if err != nil {
		return Status{}, err
	}
	packet, err := b.client.PacketService(ctx)
	if err != nil {
		return Status{}, err
	}
	signalState, err := b.client.SignalState(ctx)
	if err != nil {
		return Status{}, err
	}
	network := networkStatus(registration, packet)
	signal := signalFromState(signalState)
	return Status{
		Power:         powerState(radio),
		SIM:           sim,
		Registration:  network.Registration,
		PacketService: network.PacketService,
		Technology:    network.Technology,
		OperatorID:    network.OperatorID,
		OperatorName:  network.OperatorName,
		SignalQuality: signal.Quality,
	}, nil
}

func (b *Backend) FirmwareUpdateInfo(ctx context.Context) (FirmwareUpdateInfo, error) {
	caps, err := b.client.DeviceCaps(ctx)
	if err != nil {
		return FirmwareUpdateInfo{}, err
	}
	result := FirmwareUpdateInfo{Methods: []FirmwareUpdateMethod{FirmwareUpdateQDU}, Version: caps.FirmwareInfo, Ports: []string{b.device}}
	if id, idErr := b.client.FirmwareID(ctx); idErr == nil {
		result.DeviceIDs = []string{fmt.Sprintf("%x", id)}
	}
	return result, nil
}
