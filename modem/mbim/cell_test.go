package mbim

import (
	"math"
	"reflect"
	"testing"

	mbimproto "github.com/damonto/wwan-go/mbim"
)

func TestApplyLTEServingCell(t *testing.T) {
	tests := []struct {
		name    string
		serving *mbimproto.LTEServingCell
		want    CellInfo
	}{
		{name: "missing serving cell keeps network values", want: CellInfo{OperatorID: "00101", CellID: 1, TrackingAreaCode: 2, PhysicalCellID: 3, ARFCN: 4}},
		{
			name: "serving cell supplies LTE identity and frequency",
			serving: &mbimproto.LTEServingCell{
				ProviderID: "46000", CellID: 0x12345, TAC: 0x2345, PhysicalCellID: 321, EARFCN: 38950,
			},
			want: CellInfo{OperatorID: "46000", CellID: 0x12345, TrackingAreaCode: 0x2345, PhysicalCellID: 321, ARFCN: 38950},
		},
		{
			name: "unavailable values keep network identity",
			serving: &mbimproto.LTEServingCell{
				CellID: math.MaxUint32, TAC: math.MaxUint32, PhysicalCellID: math.MaxUint32, EARFCN: math.MaxUint32,
			},
			want: CellInfo{OperatorID: "00101", CellID: 1, TrackingAreaCode: 2, PhysicalCellID: 3, ARFCN: 4},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cell := CellInfo{OperatorID: "00101", CellID: 1, TrackingAreaCode: 2, PhysicalCellID: 3, ARFCN: 4}
			applyLTEServingCell(&cell, tt.serving)
			if !reflect.DeepEqual(cell, tt.want) {
				t.Errorf("CellInfo = %+v, want %+v", cell, tt.want)
			}
		})
	}
}
