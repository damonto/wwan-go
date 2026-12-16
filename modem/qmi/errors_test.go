package qmi

import (
	"context"
	"fmt"
	"testing"

	"github.com/damonto/wwan-go/qcom"
)

func TestErrorClassification(t *testing.T) {
	tests := []struct {
		name                    string
		err                     error
		wantUnsupported         bool
		wantSignalV2Unsupported bool
		wantSARUnsupported      bool
		wantRadioUnavailable    bool
	}{
		{name: "not supported", err: fmt.Errorf("query: %w", qcom.QMIErrorNotSupported), wantUnsupported: true, wantSARUnsupported: true, wantSignalV2Unsupported: true},
		{name: "invalid command", err: qcom.QMIErrorInvalidQMICommand, wantUnsupported: true, wantSARUnsupported: true, wantSignalV2Unsupported: true},
		{name: "device unsupported", err: qcom.QMIErrorDeviceUnsupported, wantUnsupported: true, wantSARUnsupported: true},
		{name: "SAR no memory", err: qcom.QMIErrorNoMemory, wantSARUnsupported: true},
		{name: "information unavailable", err: qcom.QMIErrorInformationUnavailable, wantRadioUnavailable: true},
		{name: "no radio", err: qcom.QMIErrorNoRadio, wantRadioUnavailable: true},
		{name: "no network", err: qcom.QMIErrorNoNetworkFound, wantRadioUnavailable: true},
		{name: "hardware restricted", err: qcom.QMIErrorHardwareRestricted, wantRadioUnavailable: true},
		{name: "transport", err: context.DeadlineExceeded},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := isUnsupported(test.err); got != test.wantUnsupported {
				t.Errorf("isUnsupported() = %t, want %t", got, test.wantUnsupported)
			}
			if got := isSignalV2Unsupported(test.err); got != test.wantSignalV2Unsupported {
				t.Errorf("isSignalV2Unsupported() = %t, want %t", got, test.wantSignalV2Unsupported)
			}
			if got := isSARUnsupported(test.err); got != test.wantSARUnsupported {
				t.Errorf("isSARUnsupported() = %t, want %t", got, test.wantSARUnsupported)
			}
			if got := isRadioUnavailable(test.err); got != test.wantRadioUnavailable {
				t.Errorf("isRadioUnavailable() = %t, want %t", got, test.wantRadioUnavailable)
			}
		})
	}
}
