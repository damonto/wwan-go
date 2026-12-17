package qcom

import (
	"context"
	"time"

	"github.com/damonto/wwan-go/qcom/tlv"
)

// ServiceType represents QMI service types. QRTR uses a 32-bit service ID;
// QMUX transports accept only the legacy 8-bit subset.
type ServiceType uint32

// MessageType represents QMI message types.
type MessageType uint8

const (
	MessageTypeRequest    MessageType = 0x00
	MessageTypeResponse   MessageType = 0x02
	MessageTypeIndication MessageType = 0x04
)

// MessageID represents QMI command message IDs.
type MessageID uint16

// QMIResult represents the result code in QMI responses.
type QMIResult uint16

type Request struct {
	Service       ServiceType
	ClientID      uint8
	TransactionID uint16
	MessageID     MessageID
	Timeout       time.Duration
	TLVs          tlv.TLVs
}

type Response struct {
	Service       ServiceType
	ClientID      uint8
	TransactionID uint16
	MessageID     MessageID
	TLVs          tlv.TLVs
}

// Indication is an unsolicited QMI message delivered outside a request/response
// transaction.
type Indication struct {
	Service       ServiceType
	ClientID      uint8
	TransactionID uint16
	MessageID     MessageID
	TLVs          tlv.TLVs
}

type Transport interface {
	Do(ctx context.Context, req Request) (Response, error)
	Close() error
}

// IndicationTransport extends Transport with indication delivery.
//
// Indications returns a channel for unsolicited messages matching service,
// clientID, and id. A QMUX broadcast matches every CID on the service and
// retains ClientID 0xff. The channel is closed when ctx is done or the transport
// closes. Transports preserve indication order and do not silently drop
// messages while the subscription is active.
type IndicationTransport interface {
	Transport
	Indications(ctx context.Context, service ServiceType, clientID uint8, id MessageID) (<-chan Indication, error)
}

// QMUX header constants
const (
	QMUXHeaderIfType             = 0x01
	QMUXHeaderControlFlagRequest = 0x00

	QMUXIfType             = QMUXHeaderIfType
	QMUXControlFlagRequest = QMUXHeaderControlFlagRequest
)

const (
	MaxEncodedMessageLength = 0xffff

	QMUXHeaderLength         = 1 + 5
	QMIControlHeaderLength   = 6
	QMIServiceHeaderLength   = 7
	QRTRInternalHeaderLength = 1 + 5

	MaxQMUXControlTLVLength = MaxEncodedMessageLength - QMUXHeaderLength - QMIControlHeaderLength
	MaxQMUXServiceTLVLength = MaxEncodedMessageLength - QMUXHeaderLength - QMIServiceHeaderLength
	MaxQRTRServiceTLVLength = MaxEncodedMessageLength - QRTRInternalHeaderLength - QMIServiceHeaderLength
	MaxQRTRQMIMessageLength = QMIServiceHeaderLength + MaxQRTRServiceTLVLength
)

// Preserve a present zero-length array separately from an omitted TLV.
func optionalArray[T any](items []T) *[]T {
	if items == nil {
		return nil
	}
	return &items
}

func optionalItems[T any](items *[]T) []T {
	if items == nil {
		return nil
	}
	return *items
}

func resultOK(resp Response) error {
	return ResultError(resp.TLVs)
}
