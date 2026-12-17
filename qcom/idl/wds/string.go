package wds

import "fmt"

func (p IPFamilyPreference) String() string {
	switch p {
	case 0:
		return "default"
	case IPFamilyPrefIPv4:
		return "ipv4"
	case IPFamilyPrefIPv6:
		return "ipv6"
	case IPFamilyPrefUnspec:
		return "unspecified"
	default:
		return fmt.Sprintf("preference-%d", p)
	}
}

func (r CallEndReason) String() string {
	if text, ok := wdsCallEndReasonText[r]; ok {
		return text
	}
	return fmt.Sprintf("WDS call end reason %d", r)
}

func (t VerboseCallEndReasonTypeEnum) String() string {
	if text, ok := wdsVerboseCallEndReasonTypeText[t]; ok {
		return text
	}
	return fmt.Sprintf("type-%d", t)
}

var wdsCallEndReasonText = map[CallEndReason]string{
	CerUnspecified: "generic-unspecified",
}

var wdsVerboseCallEndReasonTypeText = map[VerboseCallEndReasonTypeEnum]string{
	VcerTypeMobileIP:           "mip",
	VcerTypeInternal:           "internal",
	VcerTypeCallManagerDefined: "cm",
	VcerType3GPPSpecDefined:    "3gpp",
	VcerTypePpp:                "ppp",
	VcerTypeEhrpd:              "ehrpd",
	VcerTypeIPv6:               "ipv6",
}
