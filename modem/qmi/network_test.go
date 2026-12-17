package qmi

import (
	"bytes"
	"errors"
	"reflect"
	"testing"

	"github.com/damonto/wwan-go/qcom"
	"github.com/damonto/wwan-go/qcom/idl/nas"
	"github.com/damonto/wwan-go/qcom/tlv"
)

func TestNetworkStatusFromServing(t *testing.T) {
	tests := []struct {
		name    string
		serving nas.ServingSystemIndication
		want    NetworkStatus
	}{
		{
			name: "maps a roaming LTE serving system",
			serving: nas.ServingSystemIndication{
				ServingSystem:    nas.ServingSystemType{RegistrationState: nas.Registered, PsAttachState: nas.PsAttached, RadioIf: []nas.RadioIf{nas.RadioIfLTE}},
				RoamingIndicator: new(nas.RoamingIndOn), CurrentPLMN: &nas.PLMNType{MobileCountryCode: 460, MobileNetworkCode: 1, NetworkDescription: "carrier"},
				LAC: new(uint16(10)), TAC: new(uint16(20)), CellID: new(uint32(30)),
			},
			want: NetworkStatus{
				Registration:     RegistrationRoaming,
				PacketService:    PacketServiceAttached,
				Technology:       TechnologyLTE,
				Available:        TechnologyLTE,
				OperatorID:       "46001",
				OperatorName:     "carrier",
				RoamingText:      "roaming",
				LocationAreaCode: 10,
				TrackingAreaCode: 20,
				CellID:           30,
			},
		},
		{
			name: "decodes a packed GSM7 roaming operator name",
			serving: nas.ServingSystemIndication{
				ServingSystem: nas.ServingSystemType{RegistrationState: nas.Registered}, RoamingIndicator: new(nas.RoamingIndOn),
				CurrentPLMN: &nas.PLMNType{MobileCountryCode: 222, MobileNetworkCode: 50, NetworkDescription: string([]byte{0x49, 0x76, 0x3A, 0x4C, 0x06})},
			},
			want: NetworkStatus{
				Registration: RegistrationRoaming,
				OperatorID:   "22250",
				OperatorName: "Iliad",
				RoamingText:  "roaming",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := networkStatusFromServing(tt.serving); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("networkStatusFromServing() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestDecodeNetworkDescription(t *testing.T) {
	tests := []struct {
		name  string
		value []byte
		want  string
	}{
		{name: "ASCII", value: []byte("T-Mobile"), want: "T-Mobile"},
		{name: "UTF-8", value: []byte("中国移动"), want: "中国移动"},
		{name: "packed GSM7", value: []byte{0x49, 0x76, 0x3A, 0x4C, 0x06}, want: "Iliad"},
		{
			name: "UCS2 little endian",
			value: []byte{
				0x54, 0x00, 0x2D, 0x00, 0x4D, 0x00, 0x6F, 0x00,
				0x62, 0x00, 0x69, 0x00, 0x6C, 0x00, 0x65, 0x00,
			},
			want: "T-Mobile",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := decodeNetworkDescription(string(tt.value)); got != tt.want {
				t.Errorf("decodeNetworkDescription() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestNASRadioFromTechnology(t *testing.T) {
	tests := []struct {
		name       string
		technology Technology
		want       nas.RadioIf
	}{
		{name: "unset leaves the interface unchanged", technology: 0, want: nas.RadioIfNoChange},
		{name: "GSM", technology: TechnologyGSM, want: nas.RadioIfGSM},
		{name: "UMTS", technology: TechnologyUMTS, want: nas.RadioIfUMTS},
		{name: "LTE", technology: TechnologyLTE, want: nas.RadioIfLTE},
		{name: "5G SA", technology: TechnologyNR5GSA, want: nas.RadioIfNR5G},
		{name: "5G NSA registers on LTE", technology: TechnologyLTE | TechnologyNR5GNSA, want: nas.RadioIfLTE},
		{name: "unmappable leaves the interface unchanged", technology: TechnologyLTECatM, want: nas.RadioIfNoChange},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := nasRadioFromTechnology(tt.technology); got != tt.want {
				t.Errorf("nasRadioFromTechnology(%#x) = %#x, want %#x", tt.technology, got, tt.want)
			}
		})
	}
}

// expectRegisterSelection asserts the network-selection fields of a System
// Selection Preference write and reports err back to the caller.
func expectRegisterSelection(t *testing.T, wantSelection []byte, wantRadio []byte, err qcom.QMIError) radioTestCall {
	t.Helper()
	return func(req qcom.Request) (qcom.Response, error) {
		if req.Service != nas.Service || req.MessageID != nas.MessageSetSystemSelectionPreference {
			t.Fatalf("QMI request = service %#x message %#x, want NAS Set System Selection Preference", req.Service, req.MessageID)
		}
		selection, ok := tlv.Value(req.TLVs, 0x16)
		if !ok {
			t.Fatal("Set System Selection Preference is missing the network selection TLV")
		}
		if !bytes.Equal(selection, wantSelection) {
			t.Errorf("network selection = %#v, want %#v", selection, wantSelection)
		}
		radio, hasRadio := tlv.Value(req.TLVs, 0x22)
		if wantRadio == nil {
			if hasRadio {
				t.Errorf("radio interface = %#v, want no TLV", radio)
			}
		} else if !bytes.Equal(radio, wantRadio) {
			t.Errorf("radio interface = %#v, want %#v", radio, wantRadio)
		}
		if err != 0 {
			return failedStatusResponse(req, err), nil
		}
		return successfulStatusResponse(req), nil
	}
}

func TestBackendRegisterPrefersSystemSelectionPreference(t *testing.T) {
	// Manual registration without a requested technology must not constrain the
	// radio interface.
	backend := newRadioTestBackend(t,
		expectRegisterSelection(t, []byte{byte(nas.NetSelPrefManual), 0xCC, 0x01, 0x00, 0x00}, nil, 0),
	)

	if err := backend.Register(t.Context(), RegisterConfig{OperatorID: "46000"}); err != nil {
		t.Fatalf("Register() error = %v", err)
	}
}

func TestBackendRegisterConstrainsRequestedTechnology(t *testing.T) {
	backend := newRadioTestBackend(t,
		expectRegisterSelection(t,
			[]byte{byte(nas.NetSelPrefManual), 0xCC, 0x01, 0x01, 0x00},
			[]byte{byte(nas.RadioIfLTE)}, 0),
	)

	if err := backend.Register(t.Context(), RegisterConfig{OperatorID: "46001", Technology: TechnologyLTE}); err != nil {
		t.Fatalf("Register() error = %v", err)
	}
}

func TestBackendRegisterAutomaticClearsManualSelection(t *testing.T) {
	backend := newRadioTestBackend(t,
		expectRegisterSelection(t, []byte{byte(nas.NetSelPrefAutomatic), 0x00, 0x00, 0x00, 0x00}, nil, 0),
	)

	if err := backend.Register(t.Context(), RegisterConfig{}); err != nil {
		t.Fatalf("Register() error = %v", err)
	}
}

func TestBackendRegisterFallsBackToInitiateNetworkRegister(t *testing.T) {
	// Firmware without the network-selection field must still register, and the
	// deprecated message must carry "no change" rather than "no service".
	backend := newRadioTestBackend(t,
		expectRegisterSelection(t,
			[]byte{byte(nas.NetSelPrefManual), 0xCC, 0x01, 0x00, 0x00}, nil,
			qcom.QMIErrorNotSupported),
		func(req qcom.Request) (qcom.Response, error) {
			if req.Service != nas.Service || req.MessageID != nas.MessageInitiateNetworkRegister {
				t.Fatalf("QMI request = service %#x message %#x, want NAS Initiate Network Register", req.Service, req.MessageID)
			}
			action, ok := tlv.Value(req.TLVs, 0x01)
			if !ok || len(action) != 1 || action[0] != byte(nas.ManualRegister) {
				t.Errorf("register action = %#v, want manual", action)
			}
			manual, ok := tlv.Value(req.TLVs, 0x10)
			if !ok {
				t.Fatal("Initiate Network Register is missing the manual registration TLV")
			}
			want := []byte{0xCC, 0x01, 0x00, 0x00, 0xff}
			if !bytes.Equal(manual, want) {
				t.Errorf("manual registration = %#v, want %#v", manual, want)
			}
			return successfulStatusResponse(req), nil
		},
	)

	if err := backend.Register(t.Context(), RegisterConfig{OperatorID: "46000"}); err != nil {
		t.Fatalf("Register() error = %v", err)
	}
}

func TestBackendRegisterTreatsNoEffectAsRegistered(t *testing.T) {
	// "No effect" means the modem already uses the requested selection, so it
	// must not fall back and must not surface an error.
	backend := newRadioTestBackend(t,
		expectRegisterSelection(t,
			[]byte{byte(nas.NetSelPrefManual), 0xCC, 0x01, 0x00, 0x00}, nil,
			qcom.QMIErrorNoEffect),
	)

	if err := backend.Register(t.Context(), RegisterConfig{OperatorID: "46000"}); err != nil {
		t.Fatalf("Register() error = %v", err)
	}
}

func TestBackendRegisterPropagatesRegistrationFailure(t *testing.T) {
	backend := newRadioTestBackend(t,
		expectRegisterSelection(t,
			[]byte{byte(nas.NetSelPrefManual), 0xCC, 0x01, 0x00, 0x00}, nil,
			qcom.QMIErrorNetworkUnsupported),
	)

	err := backend.Register(t.Context(), RegisterConfig{OperatorID: "46000"})
	if !errors.Is(err, qcom.QMIErrorNetworkUnsupported) {
		t.Fatalf("Register() error = %v, want %v", err, qcom.QMIErrorNetworkUnsupported)
	}
}

func TestOperatorID(t *testing.T) {
	for _, id := range []string{"46001", "460001", "00101", "310260"} {
		t.Run(id, func(t *testing.T) {
			p, err := parseOperatorID(id)
			if err != nil {
				t.Fatal(err)
			}
			if got := operatorID(p.MCC, p.MNC, p); got != id {
				t.Fatalf("operator ID %s, want %s", got, id)
			}
		})
	}
	for _, id := range []string{"", "1234", "46001x", "1234567"} {
		if _, err := parseOperatorID(id); err == nil {
			t.Errorf("invalid operator %q accepted", id)
		}
	}
}

func TestPreferredNetworks(t *testing.T) {
	entries := []byte{2, 0, 0xcc, 1, 1, 0, 0, 0x40, 0x36, 1, 4, 1, 0, 0x08}
	digits := []byte{2, 0xcc, 1, 1, 0, 0, 0x36, 1, 4, 1, 1}
	b := newRadioTestBackend(t,
		expectRadioRequest(t, nas.Service, nas.MessageGetPreferredNetworks, tlv.Bytes(0x10, entries), tlv.Bytes(0x12, digits)),
		func(req qcom.Request) (qcom.Response, error) {
			if req.Service != nas.Service || req.MessageID != nas.MessageSetPreferredNetworks {
				t.Fatalf("request=%+v", req)
			}
			for tag, want := range map[byte][]byte{0x10: entries, 0x11: digits, 0x12: {1}} {
				got, ok := req.TLVs.Find(tag)
				if !ok || !bytes.Equal(got.Value, want) {
					t.Errorf("field %#x=%x, want %x", tag, got.Value, want)
				}
			}
			return successfulStatusResponse(req), nil
		},
		expectRadioRequest(t, nas.Service, nas.MessageGetPreferredNetworks, tlv.Bytes(0x10, entries), tlv.Bytes(0x14, []byte{1, 0xcc, 1, 1, 0, 0, 0x40}), tlv.Bytes(0x15, []byte{1, 0xcc, 1, 1, 0, 1})),
	)
	list, err := b.PreferredNetworks(t.Context())
	if err != nil || len(list) != 2 || list[0].OperatorID != "46001" || list[1].OperatorID != "310260" ||
		list[0].Technology != TechnologyLTE || list[1].Technology != TechnologyNR5GNSA|TechnologyNR5GSA {
		t.Fatalf("preferred networks=%+v, %v", list, err)
	}
	if err := b.SetPreferredNetworks(t.Context(), list); err != nil {
		t.Fatal(err)
	}
	list, err = b.PreferredNetworks(t.Context())
	if err != nil || len(list) != 1 || list[0].OperatorID != "460001" {
		t.Fatalf("extended networks=%+v, %v", list, err)
	}
	for _, invalid := range [][]PreferredNetwork{make([]PreferredNetwork, nas.X3GPPPreferredNetworksListMax+1), {{OperatorID: "460xyz"}}} {
		if err := b.SetPreferredNetworks(t.Context(), invalid); err == nil {
			t.Error("invalid networks accepted")
		}
	}
}

func TestScanOperators(t *testing.T) {
	b := newRadioTestBackend(t, expectRadioRequest(t, nas.Service, nas.MessagePerformNetworkScan,
		tlv.Bytes(0x10, []byte{1, 0, 0xcc, 1, 1, 0, nas.NetworkStatusAvailable, 1, 'A'}),
		tlv.Bytes(0x11, []byte{3, 0, 0xcc, 1, 1, 0, 8, 0xcc, 1, 1, 0, byte(nas.RadioIfNR5G), 0x36, 1, 4, 1, 8}),
		tlv.Bytes(0x12, []byte{2, 0, 0xcc, 1, 1, 0, 1, 1, 0, 1, 0, 1})))
	got, err := b.ScanNetworks(t.Context())
	want := []Operator{{ID: "460001", Name: "A", Available: true, Technology: TechnologyLTE | TechnologyNR5GSA | TechnologyNR5GNSA}, {ID: "310260", Technology: TechnologyLTE}, {ID: "001001"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("operators=%+v, %v", got, err)
	}
}
