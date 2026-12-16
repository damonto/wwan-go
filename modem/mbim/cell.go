package mbim

import (
	"context"
	"math"

	mbimproto "github.com/damonto/wwan-go/mbim"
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
		if radio.Technology == 0 || radio.Technology&network.Technology != 0 {
			cell.Signal = radio
			break
		}
	}
	stations, err := b.client.BaseStationsInfo(ctx, mbimproto.BaseStationCounts{LTE: 1})
	if err == nil {
		applyLTEServingCell(&cell, stations.LTEServingCell)
	} else if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return []CellInfo{cell}, nil
}

func applyLTEServingCell(cell *CellInfo, serving *mbimproto.LTEServingCell) {
	if cell == nil || serving == nil {
		return
	}
	if serving.ProviderID != "" {
		cell.OperatorID = serving.ProviderID
	}
	if serving.CellID != math.MaxUint32 {
		cell.CellID = uint64(serving.CellID)
	}
	if serving.EARFCN != math.MaxUint32 {
		cell.ARFCN = serving.EARFCN
	}
	if serving.PhysicalCellID != math.MaxUint32 {
		cell.PhysicalCellID = serving.PhysicalCellID
	}
	if serving.TAC != math.MaxUint32 {
		cell.TrackingAreaCode = serving.TAC
	}
}
