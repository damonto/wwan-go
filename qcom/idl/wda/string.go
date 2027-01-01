package wda

import "github.com/damonto/wwan-go/internal/enumtext"

// WDA assigns the same aggregation protocol codes to both link directions.
var aggregationLabels = enumtext.New(map[uint32]string{
	uint32(UlDataAggDisabled):      "disabled",
	uint32(UlDataAggTlpEnabled):    "TLP",
	uint32(UlDataAggQcNcmEnabled):  "QC-NCM",
	uint32(UlDataAggMbimEnabled):   "MBIM",
	uint32(UlDataAggRndisEnabled):  "RNDIS",
	uint32(UlDataAggQmapEnabled):   "QMAP",
	uint32(UlDataAggQmapV2Enabled): "QMAPv2",
	uint32(UlDataAggQmapV3Enabled): "QMAPv3",
	uint32(UlDataAggQmapV4Enabled): "QMAPv4",
	uint32(UlDataAggQmapV5Enabled): "QMAPv5",
})

func (protocol UlDataAggProtocol) String() string { return aggregationLabels.Format(uint32(protocol)) }

// MarshalText encodes the aggregation label or its decimal code if unlabelled.
func (protocol UlDataAggProtocol) MarshalText() ([]byte, error) {
	return []byte(protocol.String()), nil
}

// UnmarshalText reads an aggregation label or an unsigned 32-bit decimal code.
func (protocol *UlDataAggProtocol) UnmarshalText(text []byte) error {
	return aggregationLabels.ParseCode(text, (*uint32)(protocol))
}

func (protocol DlDataAggProtocol) String() string { return aggregationLabels.Format(uint32(protocol)) }

// MarshalText uses the same aggregation labels as the uplink protocol.
func (protocol DlDataAggProtocol) MarshalText() ([]byte, error) {
	return []byte(protocol.String()), nil
}

// UnmarshalText reads an aggregation label or an unsigned 32-bit decimal code.
func (protocol *DlDataAggProtocol) UnmarshalText(text []byte) error {
	return aggregationLabels.ParseCode(text, (*uint32)(protocol))
}
