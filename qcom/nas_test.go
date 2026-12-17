package qcom

import (
	"context"
	"reflect"
	"testing"

	"github.com/damonto/wwan-go/qcom/idl/ctl"
	"github.com/damonto/wwan-go/qcom/idl/nas"
	"github.com/damonto/wwan-go/qcom/tlv"
)

func TestNASGetServingSystemResponseUnmarshalTLVs(t *testing.T) {
	tests := []struct {
		name    string
		tlvs    tlv.TLVs
		want    nas.GetServingSystemResponse
		wantErr bool
	}{
		{name: "missing", wantErr: true},
		{name: "truncated aggregate", tlvs: tlv.TLVs{tlv.Bytes(0x01, []byte{1, 1})}, wantErr: true},
		{name: "truncated radio list", tlvs: tlv.TLVs{tlv.Bytes(0x01, []byte{1, 1, 1, 2, 2, 8})}, wantErr: true},
		{name: "trailing radio data", tlvs: tlv.TLVs{tlv.Bytes(0x01, []byte{1, 1, 1, 2, 1, 8, 9})}, wantErr: true},
		{
			name: "registered LTE",
			tlvs: tlv.TLVs{tlv.Bytes(0x01, []byte{1, 1, 1, 2, 1, 8})},
			want: nas.GetServingSystemResponse{ServingSystem: nas.ServingSystemType{
				RegistrationState: nas.Registered,
				CsAttachState:     nas.CsAttached,
				PsAttachState:     nas.PsAttached,
				SelectedNetwork:   nas.SelectedNetwork3GPP,
				RadioIf:           []nas.RadioIf{nas.RadioIfLTE}},
			},
		},
		{
			name: "multiple radios",
			tlvs: tlv.TLVs{tlv.Bytes(0x01, []byte{1, 2, 1, 2, 2, 5, 8})},
			want: nas.GetServingSystemResponse{ServingSystem: nas.ServingSystemType{
				RegistrationState: nas.Registered,
				CsAttachState:     nas.CsDetached,
				PsAttachState:     nas.PsAttached,
				SelectedNetwork:   nas.SelectedNetwork3GPP,
				RadioIf:           []nas.RadioIf{nas.RadioIfUMTS, nas.RadioIfLTE}},
			},
		},
		{
			name: "3GPP optional fields",
			tlvs: tlv.TLVs{
				tlv.Bytes(0x01, []byte{1, 1, 1, 2, 1, 8}),
				tlv.Bytes(0x10, []byte{1}),
				tlv.Bytes(0x11, []byte{2, 0x0B, 0x02}),
				tlv.Bytes(0x12, []byte{0xCC, 0x01, 0x01, 0x00, 7, 'C', 'a', 'r', 'r', 'i', 'e', 'r'}),
				tlv.Bytes(0x1A, []byte{0xFC}),
				tlv.Bytes(0x1B, []byte{1}),
				tlv.Bytes(0x1C, []byte{0x34, 0x12}),
				tlv.Bytes(0x1D, []byte{0x78, 0x56, 0x34, 0x12}),
				tlv.Bytes(0x24, []byte{0xCD, 0xAB}),
				tlv.Bytes(0x27, []byte{0xCC, 0x01, 0x01, 0x00, 1}),
				tlv.Bytes(0x29, []byte{3, 0, 0, 0}),
			},
			want: nas.GetServingSystemResponse{ServingSystem: nas.ServingSystemType{
				RegistrationState: nas.Registered,
				CsAttachState:     nas.CsAttached,
				PsAttachState:     nas.PsAttached,
				SelectedNetwork:   nas.SelectedNetwork3GPP,
				RadioIf:           []nas.RadioIf{nas.RadioIfLTE}},
				RoamingIndicator:    new(nas.RoamingIndOff),
				DataCapabilities:    &[]nas.DataCapabilites{nas.DataCapabilitiesLTE, nas.DataCapabilitiesEdge},
				CurrentPLMN:         &nas.PLMNType{MobileCountryCode: 460, MobileNetworkCode: 1, NetworkDescription: "Carrier"},
				MNCIncludesPCSDigit: &nas.MNCPCSDigitIncludeStatusType{MCC: 460, MNC: 1, MNCIncludesPCSDigit: 1},
				TimeZone:            new(int8(-4)), Adj: new(uint8(1)), LAC: new(uint16(0x1234)), CellID: new(uint32(0x12345678)), TAC: new(uint16(0xabcd)),
				NAS3GPPNwNameSource: new(nas.NwNameSourceNitz),
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got nas.GetServingSystemResponse
			err := got.UnmarshalTLVs(append(tlv.TLVs{tlv.Uint(2, uint32(0))}, tt.tlvs...))
			if tt.wantErr {
				if err == nil {
					t.Fatal("UnmarshalTLVs() error = nil, want non-nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("UnmarshalTLVs() error = %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestNASGetServingSystemResponseRejectsMalformedOptionalTLVs(t *testing.T) {
	mandatory := tlv.Bytes(0x01, []byte{1, 1, 1, 2, 1, 8})
	tests := []struct {
		name string
		tlv  tlv.TLV
	}{
		{name: "roaming indicator", tlv: tlv.Bytes(0x10, nil)},
		{name: "data capabilities count", tlv: tlv.Bytes(0x11, nil)},
		{name: "data capabilities list", tlv: tlv.Bytes(0x11, []byte{2, 0x0B})},
		{name: "too many data capabilities", tlv: tlv.Bytes(0x11, []byte{10 + 1})},
		{name: "current PLMN", tlv: tlv.Bytes(0x12, []byte{0xCC, 0x01})},
		{name: "time zone", tlv: tlv.Bytes(0x1A, nil)},
		{name: "daylight saving", tlv: tlv.Bytes(0x1B, nil)},
		{name: "location area", tlv: tlv.Bytes(0x1C, []byte{1})},
		{name: "cell ID", tlv: tlv.Bytes(0x1D, []byte{1, 2, 3})},
		{name: "tracking area", tlv: tlv.Bytes(0x24, []byte{1})},
		{name: "MNC digit", tlv: tlv.Bytes(0x27, []byte{1, 2, 3, 4})},
		{name: "network name source", tlv: tlv.Bytes(0x29, []byte{1, 2, 3})},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got nas.GetServingSystemResponse
			if err := got.UnmarshalTLVs(tlv.TLVs{tlv.Uint(2, uint32(0)), mandatory, tt.tlv}); err == nil {
				t.Fatal("UnmarshalTLVs() error = nil, want non-nil")
			}
		})
	}
}

func TestClientNASServingSystem(t *testing.T) {
	transport := &fakeTransport{t: t, calls: []transportCall{
		{resp: successResponse(ctl.MessageGetClientID, tlv.Bytes(0x01, []byte{byte(nas.Service), 5}))},
		{
			check: func(req Request) {
				if req.Service != nas.Service || req.ClientID != 5 || req.MessageID != nas.MessageGetServingSystem {
					t.Fatalf("unexpected NAS request: %+v", req)
				}
			},
			resp: successResponse(nas.MessageGetServingSystem, tlv.Bytes(0x01, []byte{1, 1, 1, 2, 1, 8})),
		},
		{resp: successResponse(ctl.MessageReleaseClientID)},
	}}
	reader := &Client{transport: transport, slot: 1}

	got, err := Call(context.Background(), reader, &nas.GetServingSystemRequest{})
	if err != nil {
		t.Fatalf("NASServingSystem() error = %v", err)
	}
	if got.ServingSystem.RegistrationState != nas.Registered || got.ServingSystem.PsAttachState != nas.PsAttached {
		t.Fatalf("NASServingSystem() = %+v", got)
	}
}

func TestNASServingSystemUnmarshalIndicationTLVs(t *testing.T) {
	// Wire IDs come from Qualcomm nas_serving_system_ind_msg_data_v01,
	// independently of the response constants used by the implementation.
	tests := []struct {
		name    string
		tlvs    tlv.TLVs
		want    nas.ServingSystemIndication
		wantErr bool
	}{
		{name: "mandatory fields only"},
		{
			name: "MNC digits and network name source",
			tlvs: tlv.TLVs{
				tlv.Bytes(0x12, []byte{0xCC, 0x01, 1, 0, 0}),
				tlv.Bytes(0x29, []byte{0xCC, 0x01, 1, 0, 1}),
				tlv.Uint(0x2B, uint32(3)),
			},
			want: nas.ServingSystemIndication{
				CurrentPLMN:         &nas.PLMNType{MobileCountryCode: 460, MobileNetworkCode: 1},
				MNCIncludesPCSDigit: &nas.MNCPCSDigitIncludeStatusType{MCC: 460, MNC: 1, MNCIncludesPCSDigit: 1},
				NAS3GPPNwNameSource: new(nas.NwNameSourceNitz),
			},
		},
		{
			name: "time aggregate is not LAC",
			tlvs: tlv.TLVs{tlv.Bytes(0x1C, []byte{0xEA, 7, 9, 29, 10, 25, 0, 32})},
		},
		{
			name: "LAC and cell ID",
			tlvs: tlv.TLVs{tlv.Uint(0x1D, uint16(0x1234)), tlv.Uint(0x1E, uint32(0x12345678))},
			want: nas.ServingSystemIndication{
				LAC:    new(uint16(0x1234)),
				CellID: new(uint32(0x12345678)),
			},
		},
		{
			name: "HDR personality and TAC",
			tlvs: tlv.TLVs{tlv.Uint(0x24, uint8(1)), tlv.Uint(0x25, uint16(0xABCD))},
			want: nas.ServingSystemIndication{TAC: new(uint16(0xabcd))},
		},
		{
			name: "unconsumed indication fields",
			tlvs: tlv.TLVs{
				tlv.Uint(0x27, uint8(1)),    // Serving system unchanged.
				tlv.Uint(0x28, uint16(100)), // UMTS PSC.
				tlv.Uint(0x2A, uint8(1)),    // HS call status.
				tlv.Bytes(0xFE, []byte{1, 2, 3}),
			},
		},
		{name: "truncated LAC", tlvs: tlv.TLVs{tlv.Bytes(0x1D, []byte{1})}, wantErr: true},
		{name: "truncated cell ID", tlvs: tlv.TLVs{tlv.Bytes(0x1E, []byte{1, 2})}, wantErr: true},
		{name: "truncated TAC", tlvs: tlv.TLVs{tlv.Bytes(0x25, []byte{1})}, wantErr: true},
		{name: "truncated MNC digits", tlvs: tlv.TLVs{tlv.Bytes(0x29, make([]byte, 4))}, wantErr: true},
		{name: "truncated name source", tlvs: tlv.TLVs{tlv.Bytes(0x2B, make([]byte, 3))}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tlvs := append(tlv.TLVs{tlv.Bytes(0x01, []byte{1, 1, 1, 2, 1, 8})}, tt.tlvs...)
			var got nas.ServingSystemIndication
			err := got.UnmarshalTLVs(tlvs)
			if (err != nil) != tt.wantErr {
				t.Fatalf("UnmarshalIndicationTLVs() error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr {
				return
			}
			checkServingIndication(t, got, tt.want)
		})
	}
}

func checkServingIndication(t *testing.T, got, want nas.ServingSystemIndication) {
	t.Helper()
	mandatory := nas.ServingSystemType{RegistrationState: nas.Registered, CsAttachState: nas.CsAttached, PsAttachState: nas.PsAttached, SelectedNetwork: nas.SelectedNetwork3GPP, RadioIf: []nas.RadioIf{nas.RadioIfLTE}}
	if !reflect.DeepEqual(got.ServingSystem, mandatory) || !reflect.DeepEqual(got.CurrentPLMN, want.CurrentPLMN) ||
		!reflect.DeepEqual(got.MNCIncludesPCSDigit, want.MNCIncludesPCSDigit) || !reflect.DeepEqual(got.NAS3GPPNwNameSource, want.NAS3GPPNwNameSource) ||
		!reflect.DeepEqual(got.LAC, want.LAC) || !reflect.DeepEqual(got.TAC, want.TAC) || !reflect.DeepEqual(got.CellID, want.CellID) {
		t.Fatalf("indication %+v, want %+v", got, want)
	}
}
