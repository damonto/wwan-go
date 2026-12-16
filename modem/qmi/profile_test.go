package qmi

import (
	"testing"

	"github.com/damonto/wwan-go/qcom"
)

func TestAPNTypeMapping(t *testing.T) {
	tests := []struct {
		name  string
		value APNType
		want  qcom.WDSAPNTypeMask
	}{
		{name: "default", value: APNTypeDefault, want: qcom.WDSAPNTypeDefault},
		{name: "IMS", value: APNTypeIMS, want: qcom.WDSAPNTypeIMS},
		{name: "MMS", value: APNTypeMMS, want: qcom.WDSAPNTypeMMS},
		{name: "tethering", value: APNTypeTethering, want: qcom.WDSAPNTypeDUN},
		{name: "SUPL", value: APNTypeSUPL, want: qcom.WDSAPNTypeSUPL},
		{name: "emergency", value: APNTypeEmergency, want: qcom.WDSAPNTypeEmergency},
		{name: "mask", value: APNTypeDefault | APNTypeIMS, want: qcom.WDSAPNTypeDefault | qcom.WDSAPNTypeIMS},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			value := apnTypeMask(tt.value)
			if value != tt.want {
				t.Errorf("apnTypeMask() = %#x, want %#x", value, tt.want)
			}
			if got := apnTypeFromMask(value); got != tt.value {
				t.Errorf("apnTypeFromMask() = %#x, want %#x", got, tt.value)
			}
		})
	}
}
