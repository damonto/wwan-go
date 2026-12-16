package qcom

import (
	"context"
	"fmt"

	"github.com/damonto/wwan-go/qcom/tlv"
)

const (
	nasTLVLocationGERAN            = 0x10
	nasTLVLocationUMTS             = 0x11
	nasTLVLocationCDMA             = 0x12
	nasTLVLocationLTEIntra         = 0x13
	nasTLVLocationLTEInter         = 0x14
	nasTLVLocationLTEGERAN         = 0x15
	nasTLVLocationLTEWCDMA         = 0x16
	nasTLVLocationUMTSCellID       = 0x17
	nasTLVLocationUMTSLTE          = 0x18
	nasTLVLocationLTETimingAdvance = 0x1E
	nasTLVLocationLTEIntraEARFCN   = 0x27
	nasTLVLocationLTEInterEARFCNs  = 0x28
	nasTLVLocationUMTSLTEEARFCNs   = 0x29
	nasTLVLocationNR5GARFCN        = 0x2E
	nasTLVLocationNR5GCell         = 0x2F
)

// NASGERANNeighborCell contains one measured GSM neighbor.
type NASGERANNeighborCell struct {
	CellID      uint32
	CellIDKnown bool
	PLMN        NASPLMN
	PLMNKnown   bool
	LAC         uint16
	ARFCN       uint16
	BSIC        uint8
	RXLevel     uint16
}

// NASGERANCellLocation contains the GSM serving cell and its neighbors.
type NASGERANCellLocation struct {
	CellID             uint32
	CellIDKnown        bool
	PLMN               NASPLMN
	PLMNKnown          bool
	LAC                uint16
	ARFCN              uint16
	BSIC               uint8
	TimingAdvance      uint32
	TimingAdvanceKnown bool
	RXLevel            uint16
	Neighbors          []NASGERANNeighborCell
}

// NASUMTSNeighborCell contains one monitored WCDMA cell.
type NASUMTSNeighborCell struct {
	UARFCN uint16
	PSC    uint16
	RSCP   int16
	ECIO   int16
}

// NASUMTSGERANNeighborCell contains one GSM neighbor measured by WCDMA.
type NASUMTSGERANNeighborCell struct {
	ARFCN uint16
	NCC   uint8
	BCC   uint8
	RSSI  int16
}

// NASUMTSCellLocation contains the WCDMA serving cell and its neighbors.
type NASUMTSCellLocation struct {
	CellID         uint16
	PLMN           NASPLMN
	PLMNKnown      bool
	LAC            uint16
	UARFCN         uint16
	PSC            uint16
	RSCP           int16
	ECIO           int16
	Neighbors      []NASUMTSNeighborCell
	GERANNeighbors []NASUMTSGERANNeighborCell
}

// NASCDMACellLocation contains the current CDMA base-station identity.
type NASCDMACellLocation struct {
	SystemID      uint16
	NetworkID     uint16
	BaseStationID uint16
	ReferencePN   uint16
	Latitude      uint32
	Longitude     uint32
}

// NASLTECellMeasurement contains one measured LTE cell.
type NASLTECellMeasurement struct {
	PhysicalCellID   uint16
	RSRQ             int16
	RSRP             int16
	RSSI             int16
	SelectionRXLevel int16
}

// NASLTEIntraFrequency contains the serving LTE frequency and measured cells.
type NASLTEIntraFrequency struct {
	UEInIdle                bool
	PLMN                    NASPLMN
	PLMNKnown               bool
	TrackingAreaCode        uint16
	GlobalCellID            uint32
	EARFCN                  uint16
	ServingCellID           uint16
	CellReselectionPriority uint8
	NonIntraSearchThreshold uint8
	ServingCellLowThreshold uint8
	IntraSearchThreshold    uint8
	Cells                   []NASLTECellMeasurement
}

// NASLTEInterFrequencyEntry contains cells measured on one other LTE frequency.
type NASLTEInterFrequencyEntry struct {
	EARFCN                  uint16
	LowThreshold            uint8
	HighThreshold           uint8
	CellReselectionPriority uint8
	Cells                   []NASLTECellMeasurement
}

// NASLTEInterFrequency contains LTE interfrequency measurements.
type NASLTEInterFrequency struct {
	UEInIdle    bool
	Frequencies []NASLTEInterFrequencyEntry
}

// NASLTEGERANCell contains one GSM cell measured by LTE.
type NASLTEGERANCell struct {
	ARFCN            uint16
	Band1900         bool
	CellIDValid      bool
	BSIC             uint8
	RSSI             int16
	SelectionRXLevel int16
}

// NASLTEGERANFrequency contains one LTE-to-GSM neighbor group.
type NASLTEGERANFrequency struct {
	CellReselectionPriority uint8
	HighThreshold           uint8
	LowThreshold            uint8
	NCCPermitted            uint8
	Cells                   []NASLTEGERANCell
}

// NASLTEGERANNeighbors contains GSM neighbors measured by LTE.
type NASLTEGERANNeighbors struct {
	UEInIdle    bool
	Frequencies []NASLTEGERANFrequency
}

// NASLTEWCDMACell contains one WCDMA cell measured by LTE.
type NASLTEWCDMACell struct {
	PSC              uint16
	CPICHRSCP        int16
	CPICHECNO        int16
	SelectionRXLevel int16
}

// NASLTEWCDMAFrequency contains one LTE-to-WCDMA neighbor group.
type NASLTEWCDMAFrequency struct {
	UARFCN                  uint16
	CellReselectionPriority uint8
	HighThreshold           uint16
	LowThreshold            uint16
	Cells                   []NASLTEWCDMACell
}

// NASLTEWCDMANeighbors contains WCDMA neighbors measured by LTE.
type NASLTEWCDMANeighbors struct {
	UEInIdle    bool
	Frequencies []NASLTEWCDMAFrequency
}

// NASWCDMARRCState identifies the current WCDMA RRC state.
type NASWCDMARRCState uint32

const (
	NASWCDMARRCDisconnected NASWCDMARRCState = iota
	NASWCDMARRCCellPCH
	NASWCDMARRCURAPCH
	NASWCDMARRCCellFACH
	NASWCDMARRCCellDCH
)

// NASUMTSLTENeighbor contains one LTE cell measured by WCDMA.
type NASUMTSLTENeighbor struct {
	EARFCN           uint16
	PhysicalCellID   uint16
	RSRP             float32
	RSRQ             float32
	SelectionRXLevel int16
	TDD              bool
}

// NASUMTSLTENeighbors contains LTE neighbors measured by WCDMA.
type NASUMTSLTENeighbors struct {
	RRCState NASWCDMARRCState
	Cells    []NASUMTSLTENeighbor
}

// NASNR5GCellLocation contains the current NR serving-cell measurements.
type NASNR5GCellLocation struct {
	PLMN             NASPLMN
	PLMNKnown        bool
	TrackingAreaCode [3]byte
	GlobalCellID     uint64
	PhysicalCellID   uint16
	RSRQ             int16
	RSRP             int16
	SNR              int16
}

// NASCellLocationInfo contains serving-cell and neighbor measurements by RAT.
type NASCellLocationInfo struct {
	GERAN      NASGERANCellLocation
	GERANKnown bool
	UMTS       NASUMTSCellLocation
	UMTSKnown  bool
	CDMA       NASCDMACellLocation
	CDMAKnown  bool

	LTEIntra      NASLTEIntraFrequency
	LTEIntraKnown bool
	LTEInter      NASLTEInterFrequency
	LTEInterKnown bool
	LTEGERAN      NASLTEGERANNeighbors
	LTEGERANKnown bool
	LTEWCDMA      NASLTEWCDMANeighbors
	LTEWCDMAKnown bool

	UMTSCellID      uint32
	UMTSCellIDKnown bool
	UMTSLTE         NASUMTSLTENeighbors
	UMTSLTEKnown    bool

	LTETimingAdvance      int32
	LTETimingAdvanceKnown bool
	LTEIntraEARFCN        uint32
	LTEIntraEARFCNKnown   bool
	LTEInterEARFCNs       []uint32
	LTEInterEARFCNsKnown  bool
	UMTSLTEEARFCNs        []uint32
	UMTSLTEEARFCNsKnown   bool

	NR5GARFCN      uint32
	NR5GARFCNKnown bool
	NR5G           NASNR5GCellLocation
	NR5GKnown      bool
}

// CellLocationInfo returns current serving-cell and neighbor measurements.
func (c *Client) CellLocationInfo(ctx context.Context) (NASCellLocationInfo, error) {
	var result NASCellLocationInfo
	if err := c.nasRead(ctx, MessageNASGetCellLocationInfo, &result); err != nil {
		return NASCellLocationInfo{}, fmt.Errorf("querying QMI NAS cell location information: %w", err)
	}
	return result, nil
}

// UnmarshalTLVs parses a QMI NAS Get Cell Location Info response.
func (i *NASCellLocationInfo) UnmarshalTLVs(tlvs tlv.TLVs) error {
	*i = NASCellLocationInfo{}
	if value, ok := tlv.Value(tlvs, nasTLVLocationGERAN); ok {
		if err := i.GERAN.UnmarshalBinary(value); err != nil {
			return fmt.Errorf("parsing QMI NAS GERAN location: %w", err)
		}
		i.GERANKnown = true
	}
	if value, ok := tlv.Value(tlvs, nasTLVLocationUMTS); ok {
		if err := i.UMTS.UnmarshalBinary(value); err != nil {
			return fmt.Errorf("parsing QMI NAS UMTS location: %w", err)
		}
		i.UMTSKnown = true
	}
	if value, ok := tlv.Value(tlvs, nasTLVLocationCDMA); ok {
		if err := i.CDMA.UnmarshalBinary(value); err != nil {
			return fmt.Errorf("parsing QMI NAS CDMA location: %w", err)
		}
		i.CDMAKnown = true
	}
	if value, ok := tlv.Value(tlvs, nasTLVLocationLTEIntra); ok {
		if err := i.LTEIntra.UnmarshalBinary(value); err != nil {
			return fmt.Errorf("parsing QMI NAS LTE intrafrequency location: %w", err)
		}
		i.LTEIntraKnown = true
	}
	if value, ok := tlv.Value(tlvs, nasTLVLocationLTEInter); ok {
		if err := i.LTEInter.UnmarshalBinary(value); err != nil {
			return fmt.Errorf("parsing QMI NAS LTE interfrequency location: %w", err)
		}
		i.LTEInterKnown = true
	}
	if value, ok := tlv.Value(tlvs, nasTLVLocationLTEGERAN); ok {
		if err := i.LTEGERAN.UnmarshalBinary(value); err != nil {
			return fmt.Errorf("parsing QMI NAS LTE GERAN-neighbor location: %w", err)
		}
		i.LTEGERANKnown = true
	}
	if value, ok := tlv.Value(tlvs, nasTLVLocationLTEWCDMA); ok {
		if err := i.LTEWCDMA.UnmarshalBinary(value); err != nil {
			return fmt.Errorf("parsing QMI NAS LTE WCDMA-neighbor location: %w", err)
		}
		i.LTEWCDMAKnown = true
	}
	if value, ok := tlv.Value(tlvs, nasTLVLocationUMTSCellID); ok {
		parsed, err := decodeNASLocationUint32(value)
		if err != nil {
			return fmt.Errorf("parsing QMI NAS UMTS cell ID: %w", err)
		}
		i.UMTSCellID, i.UMTSCellIDKnown = parsed, true
	}
	if value, ok := tlv.Value(tlvs, nasTLVLocationUMTSLTE); ok {
		if err := i.UMTSLTE.UnmarshalBinary(value); err != nil {
			return fmt.Errorf("parsing QMI NAS UMTS LTE-neighbor location: %w", err)
		}
		i.UMTSLTEKnown = true
	}
	if value, ok := tlv.Value(tlvs, nasTLVLocationLTETimingAdvance); ok {
		parsed, err := decodeNASLocationUint32(value)
		if err != nil {
			return fmt.Errorf("parsing QMI NAS LTE timing advance: %w", err)
		}
		i.LTETimingAdvance, i.LTETimingAdvanceKnown = int32(parsed), true
	}
	if value, ok := tlv.Value(tlvs, nasTLVLocationLTEIntraEARFCN); ok {
		parsed, err := decodeNASLocationUint32(value)
		if err != nil {
			return fmt.Errorf("parsing QMI NAS LTE intrafrequency EARFCN: %w", err)
		}
		i.LTEIntraEARFCN, i.LTEIntraEARFCNKnown = parsed, true
	}
	if value, ok := tlv.Value(tlvs, nasTLVLocationLTEInterEARFCNs); ok {
		parsed, err := decodeNASLocationUint32Array(value)
		if err != nil {
			return fmt.Errorf("parsing QMI NAS LTE interfrequency EARFCNs: %w", err)
		}
		i.LTEInterEARFCNs, i.LTEInterEARFCNsKnown = parsed, true
	}
	if value, ok := tlv.Value(tlvs, nasTLVLocationUMTSLTEEARFCNs); ok {
		parsed, err := decodeNASLocationUint32Array(value)
		if err != nil {
			return fmt.Errorf("parsing QMI NAS UMTS LTE-neighbor EARFCNs: %w", err)
		}
		i.UMTSLTEEARFCNs, i.UMTSLTEEARFCNsKnown = parsed, true
	}
	if value, ok := tlv.Value(tlvs, nasTLVLocationNR5GARFCN); ok {
		parsed, err := decodeNASLocationUint32(value)
		if err != nil {
			return fmt.Errorf("parsing QMI NAS NR5G ARFCN: %w", err)
		}
		i.NR5GARFCN, i.NR5GARFCNKnown = parsed, true
	}
	if value, ok := tlv.Value(tlvs, nasTLVLocationNR5GCell); ok {
		if err := i.NR5G.UnmarshalBinary(value); err != nil {
			return fmt.Errorf("parsing QMI NAS NR5G location: %w", err)
		}
		i.NR5GKnown = true
	}
	return nil
}
