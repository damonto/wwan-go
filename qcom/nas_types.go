package qcom

// NASRegistrationState is the network registration state reported by NAS.
type NASRegistrationState uint8

const (
	NASRegistrationNotRegistered NASRegistrationState = iota
	NASRegistrationRegistered
	NASRegistrationSearching
	NASRegistrationDenied
	NASRegistrationUnknown
)

// NASAttachState is a circuit-switched or packet-switched attach state.
type NASAttachState uint8

const (
	NASAttachUnknown NASAttachState = iota
	NASAttachAttached
	NASAttachDetached
)

// NASSelectedNetwork identifies the selected network family.
type NASSelectedNetwork uint8

const (
	NASSelectedNetworkUnknown NASSelectedNetwork = iota
	NASSelectedNetwork3GPP2
	NASSelectedNetwork3GPP
)

// NASRadioInterface identifies a radio interface currently in use.
type NASRadioInterface uint8

const (
	NASRadioInterfaceNoService NASRadioInterface = 0
	NASRadioInterfaceCDMA1X    NASRadioInterface = 1
	NASRadioInterfaceCDMAEVDO  NASRadioInterface = 2
	NASRadioInterfaceAMPS      NASRadioInterface = 3
	NASRadioInterfaceGSM       NASRadioInterface = 4
	NASRadioInterfaceUMTS      NASRadioInterface = 5
	NASRadioInterfaceWLAN      NASRadioInterface = 6
	NASRadioInterfaceGPS       NASRadioInterface = 7
	NASRadioInterfaceLTE       NASRadioInterface = 8
	NASRadioInterfaceTDSCDMA   NASRadioInterface = 9
	NASRadioInterfaceLTEM1     NASRadioInterface = 10
	NASRadioInterfaceLTENB1    NASRadioInterface = 11
	NASRadioInterfaceNR5G      NASRadioInterface = 12
	NASRadioInterfaceNoChange  NASRadioInterface = 0xFF
)

// NASServingSystem contains the fields from NAS Get Serving System.
type NASServingSystem struct {
	RegistrationState NASRegistrationState
	CSAttachState     NASAttachState
	PSAttachState     NASAttachState
	SelectedNetwork   NASSelectedNetwork
	RadioInterfaces   []NASRadioInterface

	RoamingIndicator      NASRoamingIndicator
	RoamingIndicatorKnown bool
	DataCapabilities      []NASDataCapability
	DataCapabilitiesKnown bool
	PLMN                  NASPLMN
	PLMNKnown             bool

	TimeZoneQuarterHours   int8
	TimeZoneKnown          bool
	DaylightSavingHours    uint8
	DaylightSavingKnown    bool
	LocationAreaCode       uint16
	LocationAreaKnown      bool
	CellID                 uint32
	CellIDKnown            bool
	TrackingAreaCode       uint16
	TrackingAreaKnown      bool
	NetworkNameSource      NASNetworkNameSource
	NetworkNameSourceKnown bool
}
