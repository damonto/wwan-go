package qmi

import (
	"context"

	"github.com/damonto/wwan-go/qcom"
)

func (b *Backend) CellInfo(ctx context.Context) ([]CellInfo, error) {
	network, err := b.NetworkStatus(ctx)
	if err != nil {
		return nil, err
	}
	signal, err := b.Signal(ctx)
	if err != nil {
		return nil, err
	}
	cell := CellInfo{
		Serving:          true,
		Technology:       network.Technology,
		OperatorID:       network.OperatorID,
		LocationAreaCode: network.LocationAreaCode,
		TrackingAreaCode: network.TrackingAreaCode,
		CellID:           network.CellID,
	}
	for _, radio := range signal.Radios {
		if radio.Technology&network.Technology != 0 {
			cell.Signal = radio
			break
		}
	}
	location, err := b.client.CellLocationInfo(ctx)
	if err == nil {
		applyCellLocation(&cell, location)
	} else if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return []CellInfo{cell}, nil
}

func applyCellLocation(cell *CellInfo, location qcom.NASCellLocationInfo) {
	if cell == nil {
		return
	}
	if location.LTEIntraEARFCNKnown {
		cell.ARFCN = location.LTEIntraEARFCN
		return
	}
	// Older Qualcomm firmware reports the serving EARFCN in the standard
	// LTE intrafrequency TLV but omits the newer standalone EARFCN TLV.
	if location.LTEIntraKnown {
		cell.ARFCN = uint32(location.LTEIntra.EARFCN)
	}
}
