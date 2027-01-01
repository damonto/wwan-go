package contract

import (
	"encoding"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestEnumText(t *testing.T) {
	type textCodec interface {
		encoding.TextMarshaler
		encoding.TextUnmarshaler
	}
	for _, tt := range []struct {
		value encoding.TextMarshaler
		dest  textCodec
		label string
	}{
		{ProtocolUnknown, new(Protocol), "unknown"},
		{ProtocolQMI, new(Protocol), "QMI"},
		{ProtocolMBIM, new(Protocol), "MBIM"},
		{AccessAuto, new(Access), "auto"},
		{AccessProxy, new(Access), "proxy"},
		{AccessDirect, new(Access), "direct"},
		{SIMLockUnknown, new(SIMLock), "unknown"},
		{SIMLockNone, new(SIMLock), "none"},
		{SIMLockPIN, new(SIMLock), "pin"},
		{SIMLockPUK, new(SIMLock), "puk"},
		{SIMLockBlocked, new(SIMLock), "permanently_blocked"},
		{SIMLockOther, new(SIMLock), "other"},
	} {
		t.Run(fmt.Sprintf("%T/%s", tt.value, tt.label), func(t *testing.T) {
			if text, err := tt.value.MarshalText(); err != nil || string(text) != tt.label {
				t.Fatalf("MarshalText() = %q, %v, want %q", text, err, tt.label)
			}
			if err := tt.dest.UnmarshalText([]byte(" " + strings.ToUpper(tt.label) + "\n")); err != nil {
				t.Fatal(err)
			}
			for _, input := range []string{"", "1", "unrecognized"} {
				if err := tt.dest.UnmarshalText([]byte(input)); err == nil {
					t.Errorf("UnmarshalText(%q) succeeded", input)
				}
				if text, err := tt.dest.MarshalText(); err != nil || string(text) != tt.label {
					t.Fatalf("after UnmarshalText(%q), value = %q, %v, want %q", input, text, err, tt.label)
				}
			}
		})
	}
	for _, invalid := range []encoding.TextMarshaler{Protocol(255), Access(255), SIMLock(255)} {
		if text, err := invalid.MarshalText(); err == nil {
			t.Errorf("MarshalText(%T(255)) = %q, want an error", invalid, text)
		}
	}
}

func TestEnumJSON(t *testing.T) {
	type config struct {
		ByProtocol map[Protocol]Access
		ByAccess   map[Access]Protocol
		Locks      map[SIMLock]SIMLock
	}
	value := config{
		ByProtocol: map[Protocol]Access{ProtocolQMI: AccessDirect},
		ByAccess:   map[Access]Protocol{AccessDirect: ProtocolQMI},
		Locks:      map[SIMLock]SIMLock{0: SIMLockPIN},
	}
	const wire = `{"ByProtocol":{"QMI":"direct"},"ByAccess":{"direct":"QMI"},"Locks":{"unknown":"pin"}}`
	data, err := json.Marshal(value)
	if err != nil || string(data) != wire {
		t.Fatalf("Marshal() = %s, %v, want %s", data, err, wire)
	}
	var decoded config
	if err := json.Unmarshal([]byte(wire), &decoded); err != nil || !reflect.DeepEqual(decoded, value) {
		t.Errorf("Unmarshal() = %#v, %v, want %#v", decoded, err, value)
	}
}

func TestPortProtocol(t *testing.T) {
	tests := []struct {
		name string
		port Port
		want Protocol
	}{
		{name: "QMI", port: Port{Type: PortQMI}, want: ProtocolQMI},
		{name: "MBIM", port: Port{Type: PortMBIM}, want: ProtocolMBIM},
		{name: "unknown", port: Port{Type: PortUnknown}, want: ProtocolUnknown},
		{name: "AT", port: Port{Type: PortAT}, want: ProtocolUnknown},
		{name: "network", port: Port{Type: PortNetwork}, want: ProtocolUnknown},
		{name: "GPS", port: Port{Type: PortGPS}, want: ProtocolUnknown},
		{name: "QCDM", port: Port{Type: PortQCDM}, want: ProtocolUnknown},
		{name: "debug", port: Port{Type: PortDebug}, want: ProtocolUnknown},
		{name: "audio", port: Port{Type: PortAudio}, want: ProtocolUnknown},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.port.Protocol(); got != tt.want {
				t.Errorf("Port.Protocol() = %s, want %s", got, tt.want)
			}
		})
	}
}
