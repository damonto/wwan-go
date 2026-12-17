package cat2

import "fmt"

func (m ConfigMode) String() string {
	switch m {
	case ConfigModeDisabled:
		return "disabled"
	case ConfigModeGobi:
		return "gobi"
	case ConfigModeAndroid:
		return "android"
	case ConfigModeDecoded:
		return "decoded"
	case ConfigModeDecodedPullonly:
		return "decoded-pull"
	case ConfigModeCustomRaw:
		return "custom-raw"
	case ConfigModeCustomDecoded:
		return "custom-decoded"
	default:
		return fmt.Sprintf("unknown-0x%02X", uint8(m))
	}
}
