package qmi

import (
	"context"
	"fmt"
	"slices"

	"github.com/damonto/wwan-go/modem/contract"
	"github.com/damonto/wwan-go/modem/sms"
	"github.com/damonto/wwan-go/qcom"
	"github.com/damonto/wwan-go/qcom/idl/wms"
)

const deviceStorageBit = uint32(1 << 31)

func (*Backend) MessageStorages(context.Context) (MessageStorageInfo, error) {
	return MessageStorageInfo{
		Supported: []MessageStorage{MessageStorageDevice, MessageStorageSIM},
		Default:   MessageStorageDevice,
	}, nil
}

// ListMessages returns decodable messages and a MessageListError if any stored
// PDUs are malformed. Transport errors abort the operation.
func (b *Backend) ListMessages(ctx context.Context) ([]Message, error) {
	mode := wms.MessageModeGW
	var parts []sms.Part
	var decodeErrors []*MessageDecodeError
	for _, storage := range []wms.StorageType{wms.StorageTypeUIM, wms.StorageTypeNv} {
		listed, err := qcom.Call(ctx, b.client, &wms.ListMessagesRequest{StorageType: storage, MessageMode: &mode})
		if err != nil {
			return nil, err
		}
		for _, entry := range listed.MessageTuple {
			reference := wms.MessageMemoryStorageIdentificationType{StorageType: storage, StorageIndex: entry.MessageIndex}
			read, err := qcom.Call(ctx, b.client, &wms.RawReadRequest{MessageMemoryStorageIdentification: reference, MessageMode: &mode})
			if err != nil {
				return nil, fmt.Errorf("reading message %d: %w", reference.StorageIndex, err)
			}
			raw := read.RawMessageData
			if raw.Format != wms.MessageFormatGWPp {
				continue
			}
			var part sms.Part
			if err := part.UnmarshalBinary(raw.Data); err != nil {
				decodeErrors = append(decodeErrors, &MessageDecodeError{
					Ref: storedMessageRef(reference), PDU: slices.Clone(raw.Data), Err: err,
				})
				continue
			}
			part.Message.ID = messageID(reference)
			part.Message.Storage = messageStorage(reference.StorageType)
			part.Message.Refs = []MessageRef{storedMessageRef(reference)}
			part.Message.State = messageState(entry.TagType)
			parts = append(parts, part)
		}
	}
	messages := sms.Assemble(parts)
	if len(decodeErrors) != 0 {
		return messages, &MessageListError{Errors: decodeErrors}
	}
	return messages, nil
}

func (b *Backend) ReadStoredMessage(ctx context.Context, ref MessageRef) (Message, error) {
	reference, err := storedReference(ref)
	if err != nil {
		return Message{}, err
	}
	return b.readStoredMessage(ctx, reference)
}

func (b *Backend) ReadMessage(ctx context.Context, id uint32) (Message, error) {
	return b.readStoredMessage(ctx, messageReference(id))
}

func (b *Backend) readStoredMessage(ctx context.Context, reference wms.MessageMemoryStorageIdentificationType) (Message, error) {
	mode := wms.MessageModeGW
	read, err := qcom.Call(ctx, b.client, &wms.RawReadRequest{MessageMemoryStorageIdentification: reference, MessageMode: &mode})
	if err != nil {
		return Message{}, fmt.Errorf("reading message %d: %w", reference.StorageIndex, err)
	}
	raw := read.RawMessageData
	if raw.Format != wms.MessageFormatGWPp {
		return Message{}, ErrNotSupported
	}
	var part sms.Part
	if err := part.UnmarshalBinary(raw.Data); err != nil {
		return Message{}, &MessageDecodeError{
			Ref: storedMessageRef(reference), PDU: slices.Clone(raw.Data), Err: err,
		}
	}
	part.Message.ID = messageID(reference)
	part.Message.Storage = messageStorage(reference.StorageType)
	part.Message.Refs = []MessageRef{storedMessageRef(reference)}
	part.Message.State = messageState(raw.TagType)
	return sms.CloneMessage(part.Message), nil
}

func (b *Backend) SendMessage(ctx context.Context, cfg MessageConfig) (SendResult, error) {
	pdus, err := sms.EncodePDUs(cfg)
	if err != nil {
		return SendResult{}, err
	}
	result := SendResult{References: make([]uint32, 0, len(pdus)), Messages: make([]Message, 0, len(pdus))}
	for _, pdu := range pdus {
		sent, err := qcom.Call(ctx, b.client, &wms.RawSendRequest{
			RawMessageData: wms.SendRawMessageDataType{Format: wms.MessageFormatGWPp, RawMessage: pdu},
		})
		if err != nil {
			return SendResult{}, fmt.Errorf("sending message part %d: %w", len(result.References)+1, err)
		}
		reference := uint32(sent.MessageID)
		result.References = append(result.References, reference)
		var part sms.Part
		if err := part.UnmarshalBinary(pdu); err != nil {
			return SendResult{}, fmt.Errorf("decoding sent message part %d: %w", len(result.References), err)
		}
		part.Message.MessageReference = reference
		part.Message.State = MessageStateStoredSent
		result.Messages = append(result.Messages, sms.CloneMessage(part.Message))
	}
	return result, nil
}

func (b *Backend) StoreMessage(ctx context.Context, cfg MessageConfig) ([]Message, error) {
	pdus, err := sms.EncodePDUs(cfg)
	if err != nil {
		return nil, err
	}
	tag := wms.TagTypeMoNotSent
	storage, err := wmsStorage(cfg.Storage)
	if err != nil {
		return nil, err
	}
	result := make([]Message, 0, len(pdus))
	for _, pdu := range pdus {
		written, err := qcom.Call(ctx, b.client, &wms.RawWriteRequest{
			RawMessageWriteData: wms.RawMessageWriteDataType{
				StorageType: storage,
				Format:      wms.MessageFormatGWPp,
				RawMessage:  pdu,
			},
			TagType: &tag,
		})
		if err != nil {
			return nil, fmt.Errorf("storing message part %d: %w", len(result)+1, err)
		}
		reference := wms.MessageMemoryStorageIdentificationType{StorageType: storage, StorageIndex: written.StorageIndex}
		var part sms.Part
		if err := part.UnmarshalBinary(pdu); err != nil {
			return nil, fmt.Errorf("decoding stored message part %d: %w", len(result)+1, err)
		}
		part.Message.ID = messageID(reference)
		part.Message.Storage = messageStorage(reference.StorageType)
		part.Message.Refs = []MessageRef{storedMessageRef(reference)}
		part.Message.State = MessageStateStoredUnsent
		result = append(result, sms.CloneMessage(part.Message))
	}
	return result, nil
}

func (b *Backend) DeleteMessage(ctx context.Context, id uint32) error {
	return b.deleteStoredMessage(ctx, messageReference(id))
}

func (b *Backend) DeleteStoredMessage(ctx context.Context, ref MessageRef) error {
	reference, err := storedReference(ref)
	if err != nil {
		return err
	}
	return b.deleteStoredMessage(ctx, reference)
}

func (b *Backend) deleteStoredMessage(ctx context.Context, reference wms.MessageMemoryStorageIdentificationType) error {
	mode := wms.MessageModeGW
	if _, err := qcom.Call(ctx, b.client, &wms.DeleteRequest{
		StorageType: reference.StorageType,
		Index:       &reference.StorageIndex,
		MessageMode: &mode,
	}); err != nil {
		return fmt.Errorf("deleting message %d: %w", reference.StorageIndex, err)
	}
	return nil
}

func (b *Backend) SendPDU(ctx context.Context, pdu []byte) (uint32, error) {
	result, err := qcom.Call(ctx, b.client, &wms.RawSendRequest{
		RawMessageData: wms.SendRawMessageDataType{Format: wms.MessageFormatGWPp, RawMessage: pdu},
	})
	if err != nil {
		return 0, err
	}
	return uint32(result.MessageID), nil
}

// WatchMessages reports malformed PDUs as MessageDecodeError results and keeps
// watching. Transport errors and failed positive acknowledgements are terminal.
func (b *Backend) WatchMessages(ctx context.Context) (<-chan Result[Message], error) {
	incoming, err := b.client.WMSWatchIncoming(ctx)
	if err != nil {
		return nil, err
	}
	out := make(chan Result[Message], 8)
	go func() {
		defer close(out)
		assembler := sms.Assembler{}
		for raw := range incoming {
			if raw.ReadError != nil {
				contract.SendStreamResult(ctx, out, Result[Message]{Err: raw.ReadError})
				return
			}
			if raw.Format != wms.MessageFormatGWPp {
				continue
			}
			needsACK := raw.ACKIndicatorKnown && raw.ACKIndicator == wms.ACKIndicatorSendACK
			ack := wms.SendACKRequest{
				ACKInformation: wms.ACKInformationType{
					TransactionID:   raw.TransactionID,
					MessageProtocol: wms.MessageProtocolWCDMA,
				},
			}
			if raw.SMSOnIMSKnown {
				ack.SMSOnIMS = new(uint8(0))
				if raw.SMSOnIMS {
					*ack.SMSOnIMS = 1
				}
			}
			pdu := raw.Data
			if !raw.Stored {
				// Transfer-route data is a TPDU. The shared decoder expects the
				// TS 27.005 PDU form, so prepend an absent SMSC, as QCRIL does.
				pdu = append([]byte{0}, pdu...)
			}
			var part sms.Part
			if err := part.UnmarshalBinary(pdu); err != nil {
				if needsACK {
					// The decode error is authoritative; the negative ACK is best effort.
					_ = b.client.WMSAcknowledge(ctx, ack)
				}
				decodeErr := &MessageDecodeError{PDU: slices.Clone(raw.Data), Err: err}
				if raw.Stored {
					decodeErr.Ref = storedMessageRef(raw.Reference)
				}
				if !contract.SendStreamResult(ctx, out, Result[Message]{Err: decodeErr}) {
					return
				}
				continue
			}
			if raw.Stored {
				part.Message.ID = messageID(raw.Reference)
				part.Message.Storage = messageStorage(raw.Reference.StorageType)
				part.Message.Refs = []MessageRef{storedMessageRef(raw.Reference)}
			}
			part.Message.State = messageState(raw.Tag)
			if needsACK {
				ack.ACKInformation.Success = 1
				if err := b.client.WMSAcknowledge(ctx, ack); err != nil {
					contract.SendStreamResult(ctx, out, Result[Message]{Err: err})
					return
				}
			}
			message, complete := assembler.Add(part)
			if complete && !contract.SendStreamResult(ctx, out, Result[Message]{Value: message}) {
				return
			}
		}
	}()
	return out, nil
}

func storedMessageRef(reference wms.MessageMemoryStorageIdentificationType) MessageRef {
	return MessageRef{Storage: messageStorage(reference.StorageType), ID: reference.StorageIndex}
}

func storedReference(ref MessageRef) (wms.MessageMemoryStorageIdentificationType, error) {
	storage, err := wmsStorage(ref.Storage)
	if err != nil {
		return wms.MessageMemoryStorageIdentificationType{}, err
	}
	return wms.MessageMemoryStorageIdentificationType{StorageType: storage, StorageIndex: ref.ID}, nil
}

func wmsStorage(storage MessageStorage) (wms.StorageType, error) {
	switch storage {
	case MessageStorageUnknown, MessageStorageDevice:
		return wms.StorageTypeNv, nil
	case MessageStorageSIM:
		return wms.StorageTypeUIM, nil
	default:
		return 0, fmt.Errorf("using message storage: storage %d is invalid", storage)
	}
}

func messageID(reference wms.MessageMemoryStorageIdentificationType) uint32 {
	if reference.StorageType == wms.StorageTypeNv {
		return reference.StorageIndex | deviceStorageBit
	}
	return reference.StorageIndex
}

func messageReference(id uint32) wms.MessageMemoryStorageIdentificationType {
	if id&deviceStorageBit != 0 {
		return wms.MessageMemoryStorageIdentificationType{StorageType: wms.StorageTypeNv, StorageIndex: id &^ deviceStorageBit}
	}
	return wms.MessageMemoryStorageIdentificationType{StorageType: wms.StorageTypeUIM, StorageIndex: id}
}

func messageStorage(storage wms.StorageType) MessageStorage {
	if storage == wms.StorageTypeUIM {
		return MessageStorageSIM
	}
	return MessageStorageDevice
}

func messageState(tag wms.MessageTagTypeEnum) MessageState {
	switch tag {
	case wms.TagTypeMtRead:
		return MessageStateReceivedRead
	case wms.TagTypeMtNotRead:
		return MessageStateReceivedUnread
	case wms.TagTypeMoSent:
		return MessageStateStoredSent
	case wms.TagTypeMoNotSent:
		return MessageStateStoredUnsent
	default:
		return MessageStateUnknown
	}
}
