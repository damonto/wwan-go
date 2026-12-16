package mbim

import (
	"context"
	"errors"
	"testing"

	mbimproto "github.com/damonto/wwan-go/mbim"
)

func TestFeaturesFromServices(t *testing.T) {
	all := mbimproto.DeviceServicesResponse{Services: []mbimproto.DeviceService{
		{ServiceID: mbimproto.ServiceBasicConnect, CIDs: []uint32{
			mbimproto.CIDProvisionedContexts, mbimproto.CIDSignalState, mbimproto.CIDPIN, mbimproto.CIDPINList,
		}},
		{ServiceID: mbimproto.ServiceSMS, CIDs: []uint32{mbimproto.CIDSMSRead, mbimproto.CIDSMSSend, mbimproto.CIDSMSDelete}},
		{ServiceID: mbimproto.ServiceUSSD, CIDs: []uint32{mbimproto.CIDUSSD}},
		{ServiceID: mbimproto.ServiceMSSAR, CIDs: []uint32{mbimproto.CIDMSSARConfig}},
		{ServiceID: mbimproto.ServiceMSFirmwareID, CIDs: []uint32{mbimproto.CIDMSFirmwareIDGet}},
		{ServiceID: mbimproto.ServiceMSBasicConnectExtensions, CIDs: []uint32{
			mbimproto.CIDMSBaseStationsInfo, mbimproto.CIDMSLTEAttachConfiguration, mbimproto.CIDMSLTEAttachInfo,
			mbimproto.CIDMSSystemCapabilities, mbimproto.CIDDeviceSlotMappings, mbimproto.CIDMSSlotInfoStatus,
		}},
	}}
	tests := []struct {
		name     string
		services mbimproto.DeviceServicesResponse
		want     Feature
	}{
		{name: "none"},
		{
			name:     "advertised CIDs only",
			services: all,
			want: FeatureProfileManagement | FeatureSignalThresholds | FeatureFacilityLocks |
				FeatureSMS | FeatureUSSD | FeatureSAR | FeatureFirmwareUpdate | FeatureCellInfo |
				FeatureInitialEPSBearer | FeatureMultiSIM,
		},
		{
			name: "partial SMS service",
			services: mbimproto.DeviceServicesResponse{Services: []mbimproto.DeviceService{
				{ServiceID: mbimproto.ServiceSMS, CIDs: []uint32{mbimproto.CIDSMSRead, mbimproto.CIDSMSSend}},
			}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := featuresFromServices(tt.services); got != tt.want {
				t.Errorf("featuresFromServices() = %#x, want %#x", got, tt.want)
			}
		})
	}
}

func TestSetCapabilities(t *testing.T) {
	tests := []struct {
		name string
	}{
		{name: "native MBIM does not switch capabilities"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := new(Backend).SetCapabilities(context.Background(), TechnologyLTE)
			if !errors.Is(err, ErrNotSupported) {
				t.Fatalf("SetCapabilities() error = %v, want ErrNotSupported", err)
			}
		})
	}
}
