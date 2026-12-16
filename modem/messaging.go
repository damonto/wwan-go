package modem

import (
	"context"
	"errors"
)

// ListMessages returns decodable stored messages. A MessageListError reports
// malformed records omitted from the result; callers may use the returned
// messages in that case. Other errors indicate an incomplete read operation.
func (m *Modem) ListMessages(ctx context.Context) ([]Message, error) {
	b, err := m.currentBackend()
	if err != nil {
		return nil, err
	}
	return b.ListMessages(ctx)
}

func (m *Modem) MessageStorages(ctx context.Context) (MessageStorageInfo, error) {
	b, err := m.currentBackend()
	if err != nil {
		return MessageStorageInfo{}, err
	}
	return b.MessageStorages(ctx)
}

func (m *Modem) ReadMessage(ctx context.Context, id uint32) (Message, error) {
	b, err := m.currentBackend()
	if err != nil {
		return Message{}, err
	}
	return b.ReadMessage(ctx, id)
}

func (m *Modem) ReadStoredMessage(ctx context.Context, ref MessageRef) (Message, error) {
	b, err := m.currentBackend()
	if err != nil {
		return Message{}, err
	}
	return b.ReadStoredMessage(ctx, ref)
}

func (m *Modem) SendMessage(ctx context.Context, cfg MessageConfig) (SendResult, error) {
	b, err := m.currentBackend()
	if err != nil {
		return SendResult{}, err
	}
	if err := validateMessageConfig(cfg); err != nil {
		return SendResult{}, err
	}
	return b.SendMessage(ctx, cfg)
}

func (m *Modem) StoreMessage(ctx context.Context, cfg MessageConfig) ([]Message, error) {
	b, err := m.currentBackend()
	if err != nil {
		return nil, err
	}
	if err := validateMessageConfig(cfg); err != nil {
		return nil, err
	}
	return b.StoreMessage(ctx, cfg)
}

func validateMessageConfig(cfg MessageConfig) error {
	if cfg.Number == "" {
		return errors.New("preparing SMS: destination number is empty")
	}
	if cfg.Text != "" && len(cfg.Data) != 0 {
		return errors.New("preparing SMS: text and binary data are mutually exclusive")
	}
	if cfg.Text == "" && len(cfg.Data) == 0 {
		return errors.New("preparing SMS: text and binary data are empty")
	}
	return nil
}

func (m *Modem) DeleteMessage(ctx context.Context, id uint32) error {
	b, err := m.currentBackend()
	if err != nil {
		return err
	}
	return b.DeleteMessage(ctx, id)
}

func (m *Modem) DeleteStoredMessage(ctx context.Context, ref MessageRef) error {
	b, err := m.currentBackend()
	if err != nil {
		return err
	}
	return b.DeleteStoredMessage(ctx, ref)
}

func (m *Modem) DeleteMessages(ctx context.Context, refs []MessageRef) error {
	var errs []error
	for _, ref := range refs {
		if err := m.DeleteStoredMessage(ctx, ref); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (m *Modem) SendPDU(ctx context.Context, pdu []byte) (uint32, error) {
	b, err := m.currentBackend()
	if err != nil {
		return 0, err
	}
	if len(pdu) == 0 {
		return 0, errors.New("sending SMS PDU: PDU is empty")
	}
	return b.SendPDU(ctx, pdu)
}

// WatchMessages streams incoming messages. A MessageDecodeError reports one
// malformed message and does not end the stream. Other errors are terminal.
func (m *Modem) WatchMessages(ctx context.Context) (<-chan Result[Message], error) {
	b, err := m.currentBackend()
	if err != nil {
		return nil, err
	}
	return startStream(ctx, m.lifetime, b.WatchMessages, nil)
}
