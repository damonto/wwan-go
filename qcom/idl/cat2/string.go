package cat2

import "github.com/damonto/wwan-go/internal/enumtext"

var configModeLabels = enumtext.New(map[ConfigMode]string{
	ConfigModeDisabled:        "disabled",
	ConfigModeGobi:            "gobi",
	ConfigModeAndroid:         "android",
	ConfigModeDecoded:         "decoded",
	ConfigModeDecodedPullonly: "decoded-pull",
	ConfigModeCustomRaw:       "custom-raw",
	ConfigModeCustomDecoded:   "custom-decoded",
})

func (mode ConfigMode) String() string { return configModeLabels.Format(mode) }

// MarshalText encodes a CAT mode label or its decimal code if unlabelled.
func (mode ConfigMode) MarshalText() ([]byte, error) { return []byte(mode.String()), nil }

// UnmarshalText reads a mode label or a signed 8-bit decimal code.
func (mode *ConfigMode) UnmarshalText(text []byte) error {
	return configModeLabels.ParseCode(text, mode)
}
