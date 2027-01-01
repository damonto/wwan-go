package enumtext

import "testing"

func TestLabelLookup(t *testing.T) {
	names := map[uint8]string{1: "OK", 2: "status", 3: "sim", 4: "\uFFFD"}
	labels := New(names)
	names[1] = "changed"
	for _, tt := range []struct {
		input string
		want  uint8
		label string
	}{
		{"OK", 1, "OK"},
		{" oK\n", 1, "OK"},
		{"ſTaTuS", 2, "status"},
		{"SIM", 3, "sim"},
		{"\uFFFD", 4, "\uFFFD"},
	} {
		t.Run(tt.input, func(t *testing.T) {
			var code uint8
			if err := labels.ParseLabel([]byte(tt.input), &code); err != nil || code != tt.want {
				t.Fatalf("ParseLabel(%q) = %d, %v, want %d", tt.input, code, err, tt.want)
			}
			if got := labels.Format(code); got != tt.label {
				t.Errorf("Format(%d) = %q, want %q", code, got, tt.label)
			}
		})
	}
	for _, input := range []string{"changed", "sİm", "\xff"} {
		code := uint8(2)
		if err := labels.ParseLabel([]byte(input), &code); err == nil || code != 2 {
			t.Errorf("ParseLabel(%q) = %d, %v, want original code and an error", input, code, err)
		}
	}
}

func TestNewRejectsInvalidLabels(t *testing.T) {
	for _, tt := range []struct {
		name   string
		labels map[int8]string
	}{
		{"case equivalent", map[int8]string{1: "OK", 2: "oK"}},
		{"whitespace equivalent", map[int8]string{1: "ON", 2: " on\n"}},
		{"shadows a wire code", map[int8]string{1: "2"}},
		{"invalid UTF-8", map[int8]string{1: "\xff"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Errorf("New accepted labels %v", tt.labels)
				}
			}()
			New(tt.labels)
		})
	}
}
