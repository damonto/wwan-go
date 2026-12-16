package qmi

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestMetadataLoadLockHonorsContext(t *testing.T) {
	backend := &Backend{}
	if err := backend.lockMetadata(context.Background()); err != nil {
		t.Fatalf("lockMetadata() error = %v", err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if err := backend.lockMetadata(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("lockMetadata() error = %v, want context deadline exceeded", err)
	}

	backend.unlockMetadata()
	if err := backend.lockMetadata(t.Context()); err != nil {
		t.Fatalf("lockMetadata() after release error = %v", err)
	}
	backend.unlockMetadata()
}

func TestMergeSIMIdentity(t *testing.T) {
	tests := []struct {
		name   string
		result SIMInfo
		want   SIMInfo
	}{
		{
			name: "uses card values when DMS is unavailable",
			want: SIMInfo{ICCID: "8986001234567890123", IMSI: "460001234567890"},
		},
		{
			name:   "preserves DMS values",
			result: SIMInfo{ICCID: "8986000000000000000", IMSI: "460000000000000"},
			want:   SIMInfo{ICCID: "8986000000000000000", IMSI: "460000000000000"},
		},
	}
	card := SIMInfo{ICCID: "8986001234567890123", IMSI: "460001234567890"}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mergeSIMIdentity(&tt.result, card)
			if tt.result.ICCID != tt.want.ICCID || tt.result.IMSI != tt.want.IMSI {
				t.Fatalf("SIM identity = %+v, want %+v", tt.result, tt.want)
			}
		})
	}
}
