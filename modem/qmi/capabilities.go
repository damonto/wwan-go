package qmi

import (
	"context"
	"fmt"
	"math"
	"slices"

	"github.com/damonto/wwan-go/qcom"
)

func (b *Backend) Capabilities(ctx context.Context) (Capabilities, error) {
	caps, err := b.client.DeviceCapabilities(ctx)
	if err != nil {
		return Capabilities{}, err
	}
	versions, err := b.client.ServiceVersions(ctx)
	if err != nil {
		return Capabilities{}, fmt.Errorf("reading service versions: %w", err)
	}
	technologies := technologyFromDMSRadios(caps.RadioInterfaces)
	result := Capabilities{
		SupportedTechnologies: technologies,
		CurrentTechnologies:   technologies,
		SupportedIPFamilies:   IPFamilyIPv4v6,
		Features:              featuresFromVersions(versions),
		MaxBearers:            uint32(caps.MaxActiveDataSubscriptions),
		MaxActiveBearers:      uint32(caps.MaxActiveDataSubscriptions),
		MaxSIMSlots:           1,
	}
	if result.Features&FeatureFacilityLocks != 0 {
		if _, lockErr := b.client.DMSGetCKStatus(ctx, qcom.DMSUIMFacilityNetwork); isUnsupported(lockErr) {
			result.Features &^= FeatureFacilityLocks
		}
	}
	if result.Features&FeatureSAR != 0 {
		if _, sarErr := b.client.SARRFState(ctx); isSARUnsupported(sarErr) {
			result.Features &^= FeatureSAR
		}
	}
	if hasService(versions, qcom.ServiceUIM) {
		if slots, slotErr := b.SIMSlots(ctx); slotErr == nil && len(slots) > 0 {
			result.MaxSIMSlots = uint8(min(len(slots), math.MaxUint8))
			if len(slots) > 1 {
				result.Features |= FeatureMultiSIM
			}
		}
	}
	return result, nil
}

func featuresFromVersions(versions []qcom.ServiceVersion) Feature {
	var features Feature
	for _, version := range versions {
		switch version.Service {
		case qcom.ServiceDMS:
			features |= FeatureFirmwareUpdate | FeatureFacilityLocks
		case qcom.ServiceNAS:
			features |= FeatureSignalThresholds | FeatureCellInfo
		case qcom.ServiceWDS:
			features |= FeatureProfileManagement | FeatureInitialEPSBearer
		case qcom.ServiceWMS:
			features |= FeatureSMS
		case qcom.ServiceVoice:
			features |= FeatureUSSD
		case qcom.ServiceSAR:
			features |= FeatureSAR
		}
	}
	return features
}

func hasService(versions []qcom.ServiceVersion, service qcom.ServiceType) bool {
	return slices.ContainsFunc(versions, func(version qcom.ServiceVersion) bool {
		return version.Service == service
	})
}

func technologyFromDMSRadios(radios []qcom.DMSRadioInterface) Technology {
	var result Technology
	for _, radio := range radios {
		switch radio {
		case qcom.DMSRadioInterfaceGSM:
			result |= TechnologyGSM
		case qcom.DMSRadioInterfaceUMTS:
			result |= TechnologyUMTS
		case qcom.DMSRadioInterfaceLTE:
			result |= TechnologyLTE
		case qcom.DMSRadioInterfaceNR5G:
			result |= TechnologyNR5GNSA | TechnologyNR5GSA
		}
	}
	return result
}

func (b *Backend) SetCapabilities(ctx context.Context, technologies Technology) error {
	if technologies == 0 || technologies&^TechnologyAny != 0 {
		return fmt.Errorf("setting capabilities: technologies %#x are invalid", technologies)
	}
	preference := modePreferenceFromTechnology(technologies)
	duration := qcom.NASChangePermanent
	if err := b.client.SetSystemSelectionPreference(ctx, qcom.NASSystemSelectionConfig{
		ModePreference: &preference,
		ChangeDuration: &duration,
	}); err != nil {
		return err
	}
	if err := b.Reset(ctx); err != nil {
		return fmt.Errorf("resetting after setting capabilities: %w", err)
	}
	return nil
}
