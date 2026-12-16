package modem

import (
	"context"
	"errors"
)

func (m *Modem) InitiateUSSD(ctx context.Context, text string) (USSDMessage, error) {
	b, err := m.currentBackend()
	if err != nil {
		return USSDMessage{}, err
	}
	if text == "" {
		return USSDMessage{}, errors.New("initiating USSD: text is empty")
	}
	return b.InitiateUSSD(ctx, text)
}

func (m *Modem) RespondUSSD(ctx context.Context, text string) (USSDMessage, error) {
	b, err := m.currentBackend()
	if err != nil {
		return USSDMessage{}, err
	}
	if text == "" {
		return USSDMessage{}, errors.New("responding to USSD: text is empty")
	}
	return b.RespondUSSD(ctx, text)
}

func (m *Modem) CancelUSSD(ctx context.Context) error {
	b, err := m.currentBackend()
	if err != nil {
		return err
	}
	return b.CancelUSSD(ctx)
}

func (m *Modem) WatchUSSD(ctx context.Context) (<-chan Result[USSDMessage], error) {
	b, err := m.currentBackend()
	if err != nil {
		return nil, err
	}
	return startStream(ctx, m.lifetime, b.WatchUSSD, nil)
}
