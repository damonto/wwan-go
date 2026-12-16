package mbim

import (
	"context"
	"math"

	mbimproto "github.com/damonto/wwan-go/mbim"
)

func (b *Backend) Capabilities(ctx context.Context) (Capabilities, error) {
	caps, err := b.client.DeviceCaps(ctx)
	if err != nil {
		return Capabilities{}, err
	}
	services, err := b.client.DeviceServices(ctx)
	if err != nil {
		return Capabilities{}, err
	}
	features := featuresFromServices(services)
	pduSMS := mbimproto.SMSCapsPDUReceive | mbimproto.SMSCapsPDUSend
	if caps.SMSCaps&pduSMS != pduSMS {
		features &^= FeatureSMS
	}
	technologies := technologyFromDataClass(caps.DataClass)
	result := Capabilities{
		SupportedTechnologies: technologies,
		CurrentTechnologies:   technologies,
		SupportedIPFamilies:   IPFamilyIPv4v6,
		Features:              features,
		MaxBearers:            caps.MaxSessions,
		MaxActiveBearers:      caps.MaxSessions,
		MaxSIMSlots:           1,
	}
	if features&FeatureMultiSIM != 0 {
		system, systemErr := b.client.SystemCapabilities(ctx)
		if systemErr != nil {
			return Capabilities{}, systemErr
		}
		if system.Slots > 0 {
			result.MaxSIMSlots = uint8(min(system.Slots, math.MaxUint8))
		}
		if result.MaxSIMSlots < 2 {
			result.Features &^= FeatureMultiSIM
		}
	}
	return result, nil
}

func featuresFromServices(services mbimproto.DeviceServicesResponse) Feature {
	supports := services.SupportsCID
	var features Feature
	if supports(mbimproto.ServiceBasicConnect, mbimproto.CIDProvisionedContexts) {
		features |= FeatureProfileManagement
	}
	if supports(mbimproto.ServiceBasicConnect, mbimproto.CIDSignalState) {
		features |= FeatureSignalThresholds
	}
	if supports(mbimproto.ServiceBasicConnect, mbimproto.CIDPIN) &&
		supports(mbimproto.ServiceBasicConnect, mbimproto.CIDPINList) {
		features |= FeatureFacilityLocks
	}
	if supports(mbimproto.ServiceSMS, mbimproto.CIDSMSRead) &&
		supports(mbimproto.ServiceSMS, mbimproto.CIDSMSSend) &&
		supports(mbimproto.ServiceSMS, mbimproto.CIDSMSDelete) {
		features |= FeatureSMS
	}
	if supports(mbimproto.ServiceUSSD, mbimproto.CIDUSSD) {
		features |= FeatureUSSD
	}
	if supports(mbimproto.ServiceMSSAR, mbimproto.CIDMSSARConfig) {
		features |= FeatureSAR
	}
	if supports(mbimproto.ServiceMSFirmwareID, mbimproto.CIDMSFirmwareIDGet) {
		features |= FeatureFirmwareUpdate
	}
	if supports(mbimproto.ServiceMSBasicConnectExtensions, mbimproto.CIDMSBaseStationsInfo) {
		features |= FeatureCellInfo
	}
	if supports(mbimproto.ServiceMSBasicConnectExtensions, mbimproto.CIDMSLTEAttachConfiguration) &&
		supports(mbimproto.ServiceMSBasicConnectExtensions, mbimproto.CIDMSLTEAttachInfo) {
		features |= FeatureInitialEPSBearer
	}
	if supports(mbimproto.ServiceMSBasicConnectExtensions, mbimproto.CIDMSSystemCapabilities) &&
		supports(mbimproto.ServiceMSBasicConnectExtensions, mbimproto.CIDDeviceSlotMappings) &&
		supports(mbimproto.ServiceMSBasicConnectExtensions, mbimproto.CIDMSSlotInfoStatus) {
		features |= FeatureMultiSIM
	}
	return features
}

func technologyFromDataClass(class mbimproto.DataClass) Technology {
	var result Technology
	if class&mbimproto.DataClassGPRS != 0 || class&mbimproto.DataClassEDGE != 0 {
		result |= TechnologyGSM
	}
	if class&mbimproto.DataClassUMTS != 0 || class&mbimproto.DataClassHSDPA != 0 || class&mbimproto.DataClassHSUPA != 0 {
		result |= TechnologyUMTS
	}
	if class&mbimproto.DataClassLTE != 0 {
		result |= TechnologyLTE
	}
	if class&(mbimproto.DataClass5GNSA|mbimproto.DataClass5GSA) != 0 {
		result |= TechnologyNR5GNSA | TechnologyNR5GSA
	}
	return result
}

func (b *Backend) SetCapabilities(context.Context, Technology) error {
	return ErrNotSupported
}
