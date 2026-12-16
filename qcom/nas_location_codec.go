package qcom

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

func (l *NASGERANCellLocation) UnmarshalBinary(value []byte) error {
	c := nasLocationCursor{value: value}
	cellID, err := c.uint32()
	if err != nil {
		return err
	}
	rawPLMN, err := c.take(3)
	if err != nil {
		return err
	}
	plmn, plmnKnown, err := decodeNASLocationPLMN(rawPLMN)
	if err != nil && cellID != math.MaxUint32 {
		return fmt.Errorf("parsing QMI NAS GERAN information PLMN: %w", err)
	}
	lac, err := c.uint16()
	if err != nil {
		return err
	}
	arfcn, err := c.uint16()
	if err != nil {
		return err
	}
	bsic, err := c.uint8()
	if err != nil {
		return err
	}
	timingAdvance, err := c.uint32()
	if err != nil {
		return err
	}
	rxLevel, err := c.uint16()
	if err != nil {
		return err
	}
	count, err := c.uint8()
	if err != nil {
		return err
	}
	neighbors := make([]NASGERANNeighborCell, int(count))
	for index := range neighbors {
		neighborID, err := c.uint32()
		if err != nil {
			return err
		}
		neighborPLMNRaw, err := c.take(3)
		if err != nil {
			return err
		}
		neighborPLMN, neighborPLMNKnown, err := decodeNASLocationPLMN(neighborPLMNRaw)
		if err != nil && neighborID != math.MaxUint32 {
			return fmt.Errorf("parsing QMI NAS GERAN neighbor %d PLMN: %w", index, err)
		}
		neighborLAC, err := c.uint16()
		if err != nil {
			return err
		}
		neighborARFCN, err := c.uint16()
		if err != nil {
			return err
		}
		neighborBSIC, err := c.uint8()
		if err != nil {
			return err
		}
		neighborRXLevel, err := c.uint16()
		if err != nil {
			return err
		}
		neighbors[index] = NASGERANNeighborCell{
			CellID: neighborID, CellIDKnown: neighborID != math.MaxUint32,
			PLMN: neighborPLMN, PLMNKnown: neighborPLMNKnown && neighborID != math.MaxUint32,
			LAC: neighborLAC, ARFCN: neighborARFCN, BSIC: neighborBSIC, RXLevel: neighborRXLevel,
		}
	}
	if err := c.finish(); err != nil {
		return err
	}
	*l = NASGERANCellLocation{
		CellID: cellID, CellIDKnown: cellID != math.MaxUint32,
		PLMN: plmn, PLMNKnown: plmnKnown && cellID != math.MaxUint32,
		LAC: lac, ARFCN: arfcn, BSIC: bsic,
		TimingAdvance: timingAdvance, TimingAdvanceKnown: timingAdvance != math.MaxUint32,
		RXLevel: rxLevel, Neighbors: neighbors,
	}
	return nil
}

func (l *NASUMTSCellLocation) UnmarshalBinary(value []byte) error {
	c := nasLocationCursor{value: value}
	cellID, err := c.uint16()
	if err != nil {
		return err
	}
	rawPLMN, err := c.take(3)
	if err != nil {
		return err
	}
	plmn, plmnKnown, err := decodeNASLocationPLMN(rawPLMN)
	if err != nil {
		return fmt.Errorf("parsing QMI NAS UMTS information PLMN: %w", err)
	}
	lac, err := c.uint16()
	if err != nil {
		return err
	}
	uarfcn, err := c.uint16()
	if err != nil {
		return err
	}
	psc, err := c.uint16()
	if err != nil {
		return err
	}
	rscp, err := c.int16()
	if err != nil {
		return err
	}
	ecio, err := c.int16()
	if err != nil {
		return err
	}
	monitoredCount, err := c.uint8()
	if err != nil {
		return err
	}
	neighbors := make([]NASUMTSNeighborCell, int(monitoredCount))
	for index := range neighbors {
		neighbors[index], err = decodeNASUMTSNeighbor(&c)
		if err != nil {
			return err
		}
	}
	geranCount, err := c.uint8()
	if err != nil {
		return err
	}
	geranNeighbors := make([]NASUMTSGERANNeighborCell, int(geranCount))
	for index := range geranNeighbors {
		neighborARFCN, err := c.uint16()
		if err != nil {
			return err
		}
		ncc, err := c.uint8()
		if err != nil {
			return err
		}
		bcc, err := c.uint8()
		if err != nil {
			return err
		}
		rssi, err := c.int16()
		if err != nil {
			return err
		}
		geranNeighbors[index] = NASUMTSGERANNeighborCell{ARFCN: neighborARFCN, NCC: ncc, BCC: bcc, RSSI: rssi}
	}
	if err := c.finish(); err != nil {
		return err
	}
	*l = NASUMTSCellLocation{
		CellID: cellID, PLMN: plmn, PLMNKnown: plmnKnown, LAC: lac, UARFCN: uarfcn,
		PSC: psc, RSCP: rscp, ECIO: ecio, Neighbors: neighbors, GERANNeighbors: geranNeighbors,
	}
	return nil
}

func decodeNASUMTSNeighbor(c *nasLocationCursor) (NASUMTSNeighborCell, error) {
	uarfcn, err := c.uint16()
	if err != nil {
		return NASUMTSNeighborCell{}, err
	}
	psc, err := c.uint16()
	if err != nil {
		return NASUMTSNeighborCell{}, err
	}
	rscp, err := c.int16()
	if err != nil {
		return NASUMTSNeighborCell{}, err
	}
	ecio, err := c.int16()
	if err != nil {
		return NASUMTSNeighborCell{}, err
	}
	return NASUMTSNeighborCell{UARFCN: uarfcn, PSC: psc, RSCP: rscp, ECIO: ecio}, nil
}

func (l *NASCDMACellLocation) UnmarshalBinary(value []byte) error {
	if len(value) != 16 {
		return fmt.Errorf("parsing QMI NAS CDMA information: TLV length %d, want 16", len(value))
	}
	*l = NASCDMACellLocation{
		SystemID: binary.LittleEndian.Uint16(value[0:2]), NetworkID: binary.LittleEndian.Uint16(value[2:4]),
		BaseStationID: binary.LittleEndian.Uint16(value[4:6]), ReferencePN: binary.LittleEndian.Uint16(value[6:8]),
		Latitude: binary.LittleEndian.Uint32(value[8:12]), Longitude: binary.LittleEndian.Uint32(value[12:16]),
	}
	return nil
}

func (l *NASLTEIntraFrequency) UnmarshalBinary(value []byte) error {
	c := nasLocationCursor{value: value}
	idle, err := c.uint8()
	if err != nil {
		return err
	}
	rawPLMN, err := c.take(3)
	if err != nil {
		return err
	}
	plmn, plmnKnown, err := decodeNASLocationPLMN(rawPLMN)
	if err != nil {
		return fmt.Errorf("parsing QMI NAS LTE intrafrequency PLMN: %w", err)
	}
	tac, err := c.uint16()
	if err != nil {
		return err
	}
	globalCellID, err := c.uint32()
	if err != nil {
		return err
	}
	earfcn, err := c.uint16()
	if err != nil {
		return err
	}
	servingCellID, err := c.uint16()
	if err != nil {
		return err
	}
	priority, err := c.uint8()
	if err != nil {
		return err
	}
	nonIntra, err := c.uint8()
	if err != nil {
		return err
	}
	servingLow, err := c.uint8()
	if err != nil {
		return err
	}
	intra, err := c.uint8()
	if err != nil {
		return err
	}
	cells, err := decodeNASLTECells(&c)
	if err != nil {
		return err
	}
	if err := c.finish(); err != nil {
		return err
	}
	*l = NASLTEIntraFrequency{
		UEInIdle: idle != 0, PLMN: plmn, PLMNKnown: plmnKnown, TrackingAreaCode: tac,
		GlobalCellID: globalCellID, EARFCN: earfcn, ServingCellID: servingCellID,
		CellReselectionPriority: priority, NonIntraSearchThreshold: nonIntra,
		ServingCellLowThreshold: servingLow, IntraSearchThreshold: intra, Cells: cells,
	}
	return nil
}

func (l *NASLTEInterFrequency) UnmarshalBinary(value []byte) error {
	c := nasLocationCursor{value: value}
	idle, err := c.uint8()
	if err != nil {
		return err
	}
	count, err := c.uint8()
	if err != nil {
		return err
	}
	frequencies := make([]NASLTEInterFrequencyEntry, int(count))
	for index := range frequencies {
		earfcn, err := c.uint16()
		if err != nil {
			return err
		}
		low, err := c.uint8()
		if err != nil {
			return err
		}
		high, err := c.uint8()
		if err != nil {
			return err
		}
		priority, err := c.uint8()
		if err != nil {
			return err
		}
		cells, err := decodeNASLTECells(&c)
		if err != nil {
			return err
		}
		frequencies[index] = NASLTEInterFrequencyEntry{
			EARFCN: earfcn, LowThreshold: low, HighThreshold: high,
			CellReselectionPriority: priority, Cells: cells,
		}
	}
	if err := c.finish(); err != nil {
		return err
	}
	*l = NASLTEInterFrequency{UEInIdle: idle != 0, Frequencies: frequencies}
	return nil
}

func decodeNASLTECells(c *nasLocationCursor) ([]NASLTECellMeasurement, error) {
	count, err := c.uint8()
	if err != nil {
		return nil, err
	}
	cells := make([]NASLTECellMeasurement, int(count))
	for index := range cells {
		pci, err := c.uint16()
		if err != nil {
			return nil, err
		}
		rsrq, err := c.int16()
		if err != nil {
			return nil, err
		}
		rsrp, err := c.int16()
		if err != nil {
			return nil, err
		}
		rssi, err := c.int16()
		if err != nil {
			return nil, err
		}
		srxlev, err := c.int16()
		if err != nil {
			return nil, err
		}
		cells[index] = NASLTECellMeasurement{
			PhysicalCellID: pci, RSRQ: rsrq, RSRP: rsrp, RSSI: rssi, SelectionRXLevel: srxlev,
		}
	}
	return cells, nil
}

func (l *NASLTEGERANNeighbors) UnmarshalBinary(value []byte) error {
	c := nasLocationCursor{value: value}
	idle, err := c.uint8()
	if err != nil {
		return err
	}
	count, err := c.uint8()
	if err != nil {
		return err
	}
	frequencies := make([]NASLTEGERANFrequency, int(count))
	for index := range frequencies {
		priority, err := c.uint8()
		if err != nil {
			return err
		}
		high, err := c.uint8()
		if err != nil {
			return err
		}
		low, err := c.uint8()
		if err != nil {
			return err
		}
		ncc, err := c.uint8()
		if err != nil {
			return err
		}
		cellCount, err := c.uint8()
		if err != nil {
			return err
		}
		cells := make([]NASLTEGERANCell, int(cellCount))
		for cellIndex := range cells {
			arfcn, err := c.uint16()
			if err != nil {
				return err
			}
			band1900, err := c.uint8()
			if err != nil {
				return err
			}
			cellIDValid, err := c.uint8()
			if err != nil {
				return err
			}
			bsic, err := c.uint8()
			if err != nil {
				return err
			}
			rssi, err := c.int16()
			if err != nil {
				return err
			}
			srxlev, err := c.int16()
			if err != nil {
				return err
			}
			cells[cellIndex] = NASLTEGERANCell{
				ARFCN: arfcn, Band1900: band1900 != 0, CellIDValid: cellIDValid != 0,
				BSIC: bsic, RSSI: rssi, SelectionRXLevel: srxlev,
			}
		}
		frequencies[index] = NASLTEGERANFrequency{
			CellReselectionPriority: priority, HighThreshold: high,
			LowThreshold: low, NCCPermitted: ncc, Cells: cells,
		}
	}
	if err := c.finish(); err != nil {
		return err
	}
	*l = NASLTEGERANNeighbors{UEInIdle: idle != 0, Frequencies: frequencies}
	return nil
}

func (l *NASLTEWCDMANeighbors) UnmarshalBinary(value []byte) error {
	c := nasLocationCursor{value: value}
	idle, err := c.uint8()
	if err != nil {
		return err
	}
	count, err := c.uint8()
	if err != nil {
		return err
	}
	frequencies := make([]NASLTEWCDMAFrequency, int(count))
	for index := range frequencies {
		uarfcn, err := c.uint16()
		if err != nil {
			return err
		}
		priority, err := c.uint8()
		if err != nil {
			return err
		}
		high, err := c.uint16()
		if err != nil {
			return err
		}
		low, err := c.uint16()
		if err != nil {
			return err
		}
		cellCount, err := c.uint8()
		if err != nil {
			return err
		}
		cells := make([]NASLTEWCDMACell, int(cellCount))
		for cellIndex := range cells {
			psc, err := c.uint16()
			if err != nil {
				return err
			}
			rscp, err := c.int16()
			if err != nil {
				return err
			}
			ecno, err := c.int16()
			if err != nil {
				return err
			}
			srxlev, err := c.int16()
			if err != nil {
				return err
			}
			cells[cellIndex] = NASLTEWCDMACell{PSC: psc, CPICHRSCP: rscp, CPICHECNO: ecno, SelectionRXLevel: srxlev}
		}
		frequencies[index] = NASLTEWCDMAFrequency{
			UARFCN: uarfcn, CellReselectionPriority: priority,
			HighThreshold: high, LowThreshold: low, Cells: cells,
		}
	}
	if err := c.finish(); err != nil {
		return err
	}
	*l = NASLTEWCDMANeighbors{UEInIdle: idle != 0, Frequencies: frequencies}
	return nil
}

func (l *NASUMTSLTENeighbors) UnmarshalBinary(value []byte) error {
	c := nasLocationCursor{value: value}
	rrc, err := c.uint32()
	if err != nil {
		return err
	}
	count, err := c.uint8()
	if err != nil {
		return err
	}
	cells := make([]NASUMTSLTENeighbor, int(count))
	for index := range cells {
		earfcn, err := c.uint16()
		if err != nil {
			return err
		}
		pci, err := c.uint16()
		if err != nil {
			return err
		}
		rsrp, err := c.float32()
		if err != nil {
			return err
		}
		rsrq, err := c.float32()
		if err != nil {
			return err
		}
		srxlev, err := c.int16()
		if err != nil {
			return err
		}
		tdd, err := c.uint8()
		if err != nil {
			return err
		}
		cells[index] = NASUMTSLTENeighbor{
			EARFCN: earfcn, PhysicalCellID: pci, RSRP: rsrp, RSRQ: rsrq,
			SelectionRXLevel: srxlev, TDD: tdd != 0,
		}
	}
	if err := c.finish(); err != nil {
		return err
	}
	*l = NASUMTSLTENeighbors{RRCState: NASWCDMARRCState(rrc), Cells: cells}
	return nil
}

func (l *NASNR5GCellLocation) UnmarshalBinary(value []byte) error {
	if len(value) != 22 {
		return fmt.Errorf("parsing QMI NAS NR5G cell information: TLV length %d, want 22", len(value))
	}
	plmn, plmnKnown, err := decodeNASLocationPLMN(value[:3])
	if err != nil {
		return fmt.Errorf("parsing QMI NAS NR5G cell PLMN: %w", err)
	}
	*l = NASNR5GCellLocation{
		PLMN: plmn, PLMNKnown: plmnKnown,
		TrackingAreaCode: [3]byte(value[3:6]),
		GlobalCellID:     binary.LittleEndian.Uint64(value[6:14]),
		PhysicalCellID:   binary.LittleEndian.Uint16(value[14:16]),
		RSRQ:             int16(binary.LittleEndian.Uint16(value[16:18])),
		RSRP:             int16(binary.LittleEndian.Uint16(value[18:20])),
		SNR:              int16(binary.LittleEndian.Uint16(value[20:22])),
	}
	return nil
}

func decodeNASLocationPLMN(value []byte) (NASPLMN, bool, error) {
	if len(value) != 3 {
		return NASPLMN{}, false, fmt.Errorf("BCD PLMN length %d, want 3", len(value))
	}
	if value[0] == 0xFF && value[1] == 0xFF && value[2] == 0xFF {
		return NASPLMN{}, false, nil
	}
	mcc1, mcc2, mcc3 := value[0]&0x0F, value[0]>>4, value[1]&0x0F
	mnc1, mnc2, mnc3 := value[2]&0x0F, value[2]>>4, value[1]>>4
	if mcc1 > 9 || mcc2 > 9 || mcc3 > 9 || mnc1 > 9 || mnc2 > 9 || (mnc3 > 9 && mnc3 != 0x0F) {
		return NASPLMN{}, false, fmt.Errorf("invalid BCD digits % X", value)
	}
	mnc := uint16(mnc1)*10 + uint16(mnc2)
	threeDigits := mnc3 != 0x0F
	if threeDigits {
		mnc = uint16(mnc1)*100 + uint16(mnc2)*10 + uint16(mnc3)
	}
	return NASPLMN{
		MCC: uint16(mcc1)*100 + uint16(mcc2)*10 + uint16(mcc3), MNC: mnc,
		MNCThreeDigits: threeDigits, MNCThreeDigitsKnown: true,
	}, true, nil
}

func decodeNASLocationUint32(value []byte) (uint32, error) {
	if len(value) != 4 {
		return 0, fmt.Errorf("TLV length %d, want 4", len(value))
	}
	return binary.LittleEndian.Uint32(value), nil
}

func decodeNASLocationUint32Array(value []byte) ([]uint32, error) {
	if len(value) == 0 {
		return nil, errors.New("count is missing")
	}
	count := int(value[0])
	want := 1 + count*4
	if len(value) != want {
		return nil, fmt.Errorf("TLV length %d, want %d", len(value), want)
	}
	values := make([]uint32, count)
	for index := range values {
		offset := 1 + index*4
		values[index] = binary.LittleEndian.Uint32(value[offset : offset+4])
	}
	return values, nil
}

type nasLocationCursor struct {
	value  []byte
	offset int
}

func (c *nasLocationCursor) take(length int) ([]byte, error) {
	if len(c.value)-c.offset < length {
		return nil, fmt.Errorf(
			"data truncated at byte %d: need %d, have %d",
			c.offset, length, len(c.value)-c.offset,
		)
	}
	value := c.value[c.offset : c.offset+length]
	c.offset += length
	return value, nil
}

func (c *nasLocationCursor) uint8() (uint8, error) {
	value, err := c.take(1)
	if err != nil {
		return 0, err
	}
	return value[0], nil
}

func (c *nasLocationCursor) uint16() (uint16, error) {
	value, err := c.take(2)
	if err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint16(value), nil
}

func (c *nasLocationCursor) int16() (int16, error) {
	value, err := c.uint16()
	return int16(value), err
}

func (c *nasLocationCursor) uint32() (uint32, error) {
	value, err := c.take(4)
	if err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint32(value), nil
}

func (c *nasLocationCursor) float32() (float32, error) {
	value, err := c.uint32()
	if err != nil {
		return 0, err
	}
	return math.Float32frombits(value), nil
}

func (c *nasLocationCursor) finish() error {
	if c.offset != len(c.value) {
		return fmt.Errorf("%d trailing bytes", len(c.value)-c.offset)
	}
	return nil
}
