package qcom

import (
	"context"
	"time"

	"github.com/damonto/wwan-go/qcom/tlv"
)

// ServiceType represents QMI service types. QRTR uses a 32-bit service ID;
// QMUX transports accept only the legacy 8-bit subset.
type ServiceType uint32

const (
	ServiceControl ServiceType = 0x00        // Control service
	ServiceWDS     ServiceType = 0x01        // Wireless Data Service
	ServiceDMS     ServiceType = 0x02        // Device Management Service
	ServiceNAS     ServiceType = 0x03        // Network Access Service
	ServiceQoS     ServiceType = 0x04        // Quality of Service service
	ServiceWMS     ServiceType = 0x05        // Wireless Messaging Service
	ServicePDS     ServiceType = 0x06        // Position Determination Service
	ServiceAUTH    ServiceType = 0x07        // Authentication service
	ServiceEAP     ServiceType = ServiceAUTH // Deprecated: use ServiceAUTH.
	ServiceVoice   ServiceType = 0x09        // Voice service
	ServiceCAT2    ServiceType = 0x0A        // Card Application Toolkit service v2
	ServiceUIM     ServiceType = 0x0B        // UIM service
	ServiceSAR     ServiceType = 0x11        // Specific Absorption Rate service
	ServiceIMS     ServiceType = 0x12        // IMS Settings service
	ServiceIMSS    ServiceType = ServiceIMS  // Deprecated: use ServiceIMS.
	ServicePBM     ServiceType = 0x0C        // Phonebook Manager service
	ServiceLOC     ServiceType = 0x10        // Location service
	ServiceWDA     ServiceType = 0x1A        // Wireless Data Administrative service
	ServiceIMSP    ServiceType = 0x1F        // IMS Presence service
	ServicePDC     ServiceType = 0x24        // Persistent Device Configuration service
	ServiceDSD     ServiceType = 0x2A        // Data System Determination service
	ServiceDPM     ServiceType = 0x2F        // Data Port Mapper service
	ServiceIMSA    ServiceType = 0x21        // IMS Application service
	ServiceCAT     ServiceType = 0xE0        // Card Application Toolkit service v1
	ServiceOMA     ServiceType = 0xE2        // Open Mobile Alliance device management service
	ServiceSSC     ServiceType = 0x190       // Snapdragon Sensor Core service
	ServiceIMSDCM  ServiceType = 0x302       // IMS DCM service
)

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

const (
	QMIResultSuccess QMIResult = 0x0000 // Success
	QMIResultFailure QMIResult = 0x0001 // Failure
)

// DataEndpointType identifies the physical data transport endpoint.
type DataEndpointType uint32

const (
	DataEndpointReserved DataEndpointType = iota
	DataEndpointHSIC
	DataEndpointHSUSB
	DataEndpointPCIe
	DataEndpointEmbedded
	DataEndpointBAMDMUX
)

// DataEndpoint identifies a physical data channel exposed by the modem.
type DataEndpoint struct {
	Type        DataEndpointType
	InterfaceID uint32
}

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
// clientID, and id. The channel is closed when ctx is done or the transport
// closes. Transports preserve indication order and do not silently drop
// messages while the subscription is active.
type IndicationTransport interface {
	Transport
	Indications(ctx context.Context, service ServiceType, clientID uint8, id MessageID) (<-chan Indication, error)
}
