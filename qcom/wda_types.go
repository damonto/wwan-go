package qcom

// WDALinkLayerProtocol identifies the frames exchanged on the modem data port.
type WDALinkLayerProtocol uint32

const (
	WDALinkLayerEthernet WDALinkLayerProtocol = 0x01
	WDALinkLayerRawIP    WDALinkLayerProtocol = 0x02
)

// WDAAggregationProtocol identifies a modem data aggregation format.
type WDAAggregationProtocol uint32

const (
	WDAAggregationDisabled WDAAggregationProtocol = iota
	WDAAggregationTLP
	WDAAggregationQCNCM
	WDAAggregationMBIM
	WDAAggregationRNDIS
	WDAAggregationQMAP
	WDAAggregationQMAPv2
	WDAAggregationQMAPv3
	WDAAggregationQMAPv4
	WDAAggregationQMAPv5
)

// WDAQoSHeaderFormat identifies the optional uplink QoS header layout.
type WDAQoSHeaderFormat uint32

const (
	WDAQoSHeaderReserved WDAQoSHeaderFormat = iota
	WDAQoSHeader6Bytes
	WDAQoSHeader8Bytes
)

// WDAEthernetHardwareConfig identifies the modem's Ethernet PDU layout.
type WDAEthernetHardwareConfig uint32

const (
	WDAEthernetHardwareDefault WDAEthernetHardwareConfig = iota
	WDAEthernetHardwareVLANIP
	WDAEthernetHardwareNonVLANIP
)

// WDADataFormatConfig selects fields for WDA Set Data Format.
// Nil fields are omitted because every WDA data-format TLV is optional.
type WDADataFormatConfig struct {
	QoSEnabled                   *bool
	LinkLayerProtocol            *WDALinkLayerProtocol
	UplinkAggregation            *WDAAggregationProtocol
	DownlinkAggregation          *WDAAggregationProtocol
	NDPSignature                 *uint32
	DownlinkMaxDatagrams         *uint32
	DownlinkMaxSize              *uint32
	Endpoint                     *DataEndpoint
	QoSHeaderFormat              *WDAQoSHeaderFormat
	DownlinkMinimumPadding       *uint32
	TerminalEquipmentFlowControl *bool
}

// WDADataFormat contains data-format fields returned by the modem.
// A Known flag distinguishes an absent optional TLV from a zero value.
type WDADataFormat struct {
	QoSEnabled                        bool
	QoSEnabledKnown                   bool
	LinkLayerProtocol                 WDALinkLayerProtocol
	LinkLayerProtocolKnown            bool
	UplinkAggregation                 WDAAggregationProtocol
	UplinkAggregationKnown            bool
	DownlinkAggregation               WDAAggregationProtocol
	DownlinkAggregationKnown          bool
	NDPSignature                      uint32
	NDPSignatureKnown                 bool
	DownlinkMaxDatagrams              uint32
	DownlinkMaxDatagramsKnown         bool
	DownlinkMaxSize                   uint32
	DownlinkMaxSizeKnown              bool
	UplinkMaxDatagrams                uint32
	UplinkMaxDatagramsKnown           bool
	UplinkMaxSize                     uint32
	UplinkMaxSizeKnown                bool
	QoSHeaderFormat                   WDAQoSHeaderFormat
	QoSHeaderFormatKnown              bool
	DownlinkMinimumPadding            uint32
	DownlinkMinimumPaddingKnown       bool
	TerminalEquipmentFlowControl      bool
	TerminalEquipmentFlowControlKnown bool
}
