package qmi

import (
	"testing"

	"github.com/damonto/wwan-go/qcom/idl/nas"
)

func TestApplyCellLocation(t *testing.T) {
	tests := []struct {
		name     string
		location nas.GetCellLocationInfoResponse
		want     uint32
	}{
		{name: "unknown frequency keeps existing value", location: nas.GetCellLocationInfoResponse{}, want: 900},
		{name: "known LTE frequency updates ARFCN", location: nas.GetCellLocationInfoResponse{LTEIntraEARFCN: new(uint32(1800))}, want: 1800},
		{
			name:     "embedded LTE frequency updates ARFCN",
			location: nas.GetCellLocationInfoResponse{LTEIntra: &nas.LTEIntraFreqType{EARFCN: 1650}},
			want:     1650,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cell := CellInfo{ARFCN: 900}
			applyCellLocation(&cell, tt.location)
			if cell.ARFCN != tt.want {
				t.Errorf("CellInfo.ARFCN = %d, want %d", cell.ARFCN, tt.want)
			}
		})
	}
}

func TestServingFrequencyByTechnology(t *testing.T) {
	location := nas.GetCellLocationInfoResponse{NR5GARFCN: new(uint32(620000)), LTEIntraEARFCN: new(uint32(1800))}
	for tech, want := range map[Technology]uint32{TechnologyLTE: 1800, TechnologyNR5GSA: 620000, TechnologyNR5GNSA: 620000} {
		cell := CellInfo{Technology: tech}
		applyCellLocation(&cell, location)
		if cell.ARFCN != want {
			t.Errorf("technology %v frequency = %d, want %d", tech, cell.ARFCN, want)
		}
	}
}
