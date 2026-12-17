package qmi

import (
	"context"
	"fmt"
	"math"
	"slices"

	"github.com/damonto/wwan-go/qcom"
	"github.com/damonto/wwan-go/qcom/idl/ctl"
	"github.com/damonto/wwan-go/qcom/idl/dms"
	"github.com/damonto/wwan-go/qcom/idl/nas"
	"github.com/damonto/wwan-go/qcom/idl/sar"
	"github.com/damonto/wwan-go/qcom/idl/uim"
	"github.com/damonto/wwan-go/qcom/idl/voice"
	"github.com/damonto/wwan-go/qcom/idl/wds"
	"github.com/damonto/wwan-go/qcom/idl/wms"
)

func (b *Backend) Capabilities(ctx context.Context) (Capabilities, error) {
	caps, err := qcom.Call(ctx, b.client, &dms.GetDeviceCapRequest{})
	if err != nil {
		return Capabilities{}, err
	}
	versions, err := b.client.ServiceVersions(ctx)
	if err != nil {
		return Capabilities{}, fmt.Errorf("reading service versions: %w", err)
	}
	technologies := technologyFromDMSRadios(caps.DeviceCapabilities.RadioIfList)
	result := Capabilities{
		SupportedTechnologies: technologies,
		CurrentTechnologies:   technologies,
		SupportedIPFamilies:   IPFamilyIPv4v6,
		Features:              featuresFromVersions(versions),
		MaxBearers:            uint32(valueOrZero(caps.MaxActiveDataSubscriptions)),
		MaxActiveBearers:      uint32(valueOrZero(caps.MaxActiveDataSubscriptions)),
		MaxSIMSlots:           1,
	}
	if result.Features&FeatureFacilityLocks != 0 {
		if _, lockErr := qcom.Call(ctx, b.client, &dms.UIMGetCkStatusRequest{Facility: dms.PersoFacilityNetwork}); isUnsupported(lockErr) {
			result.Features &^= FeatureFacilityLocks
		}
	}
	if result.Features&FeatureSAR != 0 {
		if _, sarErr := qcom.Call(ctx, b.client, &sar.RFGetStateRequest{}); isSARUnsupported(sarErr) {
			result.Features &^= FeatureSAR
		}
	}
	if hasService(versions, uim.Service) {
		if slots, slotErr := b.SIMSlots(ctx); slotErr == nil && len(slots) > 0 {
			result.MaxSIMSlots = uint8(min(len(slots), math.MaxUint8))
			if len(slots) > 1 {
				result.Features |= FeatureMultiSIM
			}
		}
	}
	return result, nil
}

func featuresFromVersions(versions []ctl.ServiceVersionType) Feature {
	var features Feature
	for _, version := range versions {
		switch qcom.ServiceType(version.QMISvcType) {
		case dms.Service:
			features |= FeatureFirmwareUpdate | FeatureFacilityLocks
		case nas.Service:
			features |= FeatureSignalThresholds | FeatureCellInfo
		case wds.Service:
			features |= FeatureProfileManagement | FeatureInitialEPSBearer
		case wms.Service:
			features |= FeatureSMS
		case voice.Service:
			features |= FeatureUSSD
		case sar.Service:
			features |= FeatureSAR
		}
	}
	return features
}

func hasService(versions []ctl.ServiceVersionType, service qcom.ServiceType) bool {
	return slices.ContainsFunc(versions, func(version ctl.ServiceVersionType) bool {
		return qcom.ServiceType(version.QMISvcType) == service
	})
}

func technologyFromDMSRadios(radios []dms.RadioIf) Technology {
	var result Technology
	for _, radio := range radios {
		switch radio {
		case dms.RadioIfGSM:
			result |= TechnologyGSM
		case dms.RadioIfUMTS:
			result |= TechnologyUMTS
		case dms.RadioIfLTE:
			result |= TechnologyLTE
		case dms.RadioIfNR5G:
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
	duration := nas.Permanent
	if _, err := qcom.Call(ctx, b.client, &nas.SetSystemSelectionPreferenceRequest{
		ModePref:       &preference,
		ChangeDuration: &duration,
	}); err != nil {
		return err
	}
	if err := b.Reset(ctx); err != nil {
		return fmt.Errorf("resetting after setting capabilities: %w", err)
	}
	return nil
}
