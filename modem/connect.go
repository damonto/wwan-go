package modem

import (
	"context"
	"errors"
	"fmt"
	"time"
)

const connectPollInterval = 250 * time.Millisecond

// Connect prepares the modem and starts a data session on the selected port.
// The returned bearer is owned by the modem until disconnected or closed.
func (m *Modem) Connect(ctx context.Context, cfg ConnectConfig) (*Bearer, error) {
	if err := validateConnectConfig(cfg); err != nil {
		return nil, err
	}
	b, err := m.beginConnect()
	if err != nil {
		return nil, err
	}
	defer m.connects.Done()
	ctx, cancel := withLifetime(ctx, m.lifetime)
	defer cancel()

	networkPort, err := selectNetworkPort(ctx, m.port.Path, cfg.Interface)
	if err != nil {
		return nil, err
	}
	cfg.Interface = networkPort.Name
	if err := unlockSIM(ctx, b, cfg.PIN); err != nil {
		return nil, err
	}
	if err := m.ensureRadioOn(ctx, b); err != nil {
		return nil, err
	}
	network, err := ensureRegistered(ctx, b, cfg.OperatorID)
	if err != nil {
		return nil, err
	}
	if network.PacketService != PacketServiceAttached {
		if err := attachPacketService(ctx, b); err != nil {
			return nil, err
		}
	}
	session, err := establishSession(ctx, b, cfg, networkPort)
	if err != nil {
		return nil, err
	}
	return m.registerBearer(ctx, session)
}

// beginConnect adds a waiter under the same lock that prevents new
// connections once Close starts waiting for pending activations.
func (m *Modem) beginConnect() (backend, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.closed || m.backend == nil {
		return nil, ErrClosed
	}
	m.connects.Add(1)
	return m.backend, nil
}

func unlockSIM(ctx context.Context, b simBackend, pin string) error {
	if pin == "" {
		return nil
	}
	info, err := b.SIMInfo(ctx)
	if err != nil || info.State != SIMStateLocked {
		return err
	}
	if err := b.SendPIN(ctx, pin); err != nil {
		return err
	}
	if _, err := pollUntil(ctx, connectPollInterval, b.SIMInfo, func(info SIMInfo) bool {
		return info.State == SIMStateReady
	}); err != nil {
		return fmt.Errorf("waiting for SIM readiness: %w", err)
	}
	return nil
}

func (m *Modem) ensureRadioOn(ctx context.Context, b coreBackend) error {
	power, err := b.PowerState(ctx)
	if err != nil || power == PowerStateOn {
		return err
	}
	return m.setPowerState(ctx, b, PowerStateOn)
}

func ensureRegistered(ctx context.Context, b networkBackend, operatorID string) (NetworkStatus, error) {
	registered := func(status NetworkStatus) bool {
		ready := status.Registration == RegistrationHome || status.Registration == RegistrationRoaming
		return ready && (operatorID == "" || status.OperatorID == operatorID)
	}
	network, err := b.NetworkStatus(ctx)
	if err != nil || registered(network) {
		return network, err
	}
	if err := b.Register(ctx, RegisterConfig{OperatorID: operatorID}); err != nil {
		return NetworkStatus{}, err
	}
	network, err = pollUntil(ctx, connectPollInterval, b.NetworkStatus, registered)
	if err != nil {
		return NetworkStatus{}, fmt.Errorf("waiting for network registration: %w", err)
	}
	return network, nil
}

func attachPacketService(ctx context.Context, b networkBackend) error {
	if err := b.SetPacketServiceState(ctx, PacketServiceAttached); err != nil {
		return err
	}
	if _, err := pollUntil(ctx, connectPollInterval, b.NetworkStatus, func(status NetworkStatus) bool {
		return status.PacketService == PacketServiceAttached
	}); err != nil {
		return fmt.Errorf("waiting for packet service attachment: %w", err)
	}
	return nil
}

func establishSession(ctx context.Context, b bearerBackend, cfg ConnectConfig, port Port) (sessionBackend, error) {
	if dataPortBackend, ok := b.(dataPortBearerBackend); ok {
		return dataPortBackend.ConnectPort(ctx, cfg, port)
	}
	return b.Connect(ctx, cfg)
}

func (m *Modem) registerBearer(ctx context.Context, session sessionBackend) (*Bearer, error) {
	m.mu.Lock()
	err := ctx.Err()
	if m.closed {
		err = ErrClosed
	}
	if err != nil {
		m.mu.Unlock()
		if closeErr := session.Close(); closeErr != nil {
			return nil, errors.Join(err, closeErr)
		}
		return nil, err
	}
	m.nextID++
	bearer := newBearer(m, m.nextID, session)
	m.bearers[bearer.id] = bearer
	m.notifyBearersChangedLocked()
	m.mu.Unlock()
	return bearer, nil
}

func pollUntil[T any](ctx context.Context, interval time.Duration, query func(context.Context) (T, error), ready func(T) bool) (T, error) {
	var zero T
	for {
		if err := ctx.Err(); err != nil {
			return zero, err
		}
		value, err := query(ctx)
		if err != nil {
			return value, err
		}
		if err := ctx.Err(); err != nil {
			return value, err
		}
		if ready(value) {
			return value, nil
		}

		timer := time.NewTimer(interval)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return value, ctx.Err()
		}
	}
}

func validateConnectConfig(cfg ConnectConfig) error {
	if cfg.ProfileID < 0 {
		return errors.New("connecting modem: profile ID is negative")
	}
	if cfg.ProfileID != 0 && (cfg.APN != "" || cfg.Username != "" || cfg.Password != "" || cfg.Authentication != 0) {
		return errors.New("connecting modem: profile ID and inline APN settings are mutually exclusive")
	}
	if cfg.IPFamily != 0 && cfg.IPFamily&^IPFamilyIPv4v6 != 0 {
		return fmt.Errorf("connecting modem: IP family %#x is invalid", cfg.IPFamily)
	}
	return nil
}
