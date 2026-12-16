package mbim

import (
	"testing"

	mbimproto "github.com/damonto/wwan-go/mbim"
)

func TestAPNTypeMapping(t *testing.T) {
	tests := []struct {
		name     string
		value    APNType
		want     mbimproto.ContextType
		wantBack APNType
	}{
		{name: "default", value: APNTypeDefault, want: mbimproto.ContextTypeInternet, wantBack: APNTypeDefault},
		{name: "IMS", value: APNTypeIMS, want: mbimproto.ContextTypeIMS, wantBack: APNTypeIMS},
		{name: "MMS", value: APNTypeMMS, want: mbimproto.ContextTypeMMS, wantBack: APNTypeMMS},
		{name: "tethering", value: APNTypeTethering, want: mbimproto.ContextTypeTethering, wantBack: APNTypeTethering},
		{name: "SUPL", value: APNTypeSUPL, want: mbimproto.ContextTypeSUPL, wantBack: APNTypeSUPL},
		{name: "emergency", value: APNTypeEmergency, want: mbimproto.ContextTypeEmergencyCalling, wantBack: APNTypeEmergency},
		{name: "best mask match", value: APNTypeDefault | APNTypeIMS, want: mbimproto.ContextTypeInternet, wantBack: APNTypeDefault},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			value := contextType(tt.value)
			if value != tt.want {
				t.Errorf("contextType() = %x, want %x", value, tt.want)
			}
			if got := apnType(value); got != tt.wantBack {
				t.Errorf("apnType() = %#x, want %#x", got, tt.wantBack)
			}
		})
	}
}
