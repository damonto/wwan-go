package qmi

import (
	"errors"

	"github.com/damonto/wwan-go/qcom"
)

func isSignalV2Unsupported(err error) bool {
	var protocolErr qcom.QMIError
	if !errors.As(err, &protocolErr) {
		return false
	}
	return protocolErr == qcom.QMIErrorInvalidQMICommand || protocolErr == qcom.QMIErrorNotSupported
}

func isUnsupported(err error) bool {
	return errors.Is(err, qcom.QMIErrorNotSupported) ||
		errors.Is(err, qcom.QMIErrorDeviceUnsupported) ||
		errors.Is(err, qcom.QMIErrorInvalidQMICommand)
}

func isSARUnsupported(err error) bool {
	return isUnsupported(err) || errors.Is(err, qcom.QMIErrorNoMemory)
}

func isRadioUnavailable(err error) bool {
	return errors.Is(err, qcom.QMIErrorInformationUnavailable) ||
		errors.Is(err, qcom.QMIErrorNoRadio) ||
		errors.Is(err, qcom.QMIErrorNoNetworkFound) ||
		errors.Is(err, qcom.QMIErrorHardwareRestricted)
}
