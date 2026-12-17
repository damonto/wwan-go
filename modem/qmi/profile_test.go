package qmi

import (
	"testing"

	"github.com/damonto/wwan-go/qcom/idl/wds"
)

func TestAPNTypeMapping(t *testing.T) {
	tests := []struct {
		name  string
		value APNType
		want  uint64
	}{
		{name: "default", value: APNTypeDefault, want: wds.APNTypeMaskDefault},
		{name: "IMS", value: APNTypeIMS, want: wds.APNTypeMaskIMS},
		{name: "MMS", value: APNTypeMMS, want: wds.APNTypeMaskMms},
		{name: "tethering", value: APNTypeTethering, want: wds.APNTypeMaskDun},
		{name: "SUPL", value: APNTypeSUPL, want: wds.APNTypeMaskSupl},
		{name: "emergency", value: APNTypeEmergency, want: wds.APNTypeMaskEmergency},
		{name: "mask", value: APNTypeDefault | APNTypeIMS, want: wds.APNTypeMaskDefault | wds.APNTypeMaskIMS},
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
