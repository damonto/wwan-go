package ccid

import (
	"context"
	"errors"
	"testing"

	"github.com/telesma-app/pcsc"
)

func TestOpenRejectsEmptyReaderName(t *testing.T) {
	tests := []struct {
		name      string
		reader    string
		wantError string
	}{
		{name: "empty", wantError: "opening reader: reader name is empty"},
		{name: "blank", reader: "   ", wantError: "opening reader: reader name is empty"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Open(context.Background(), tt.reader)
			if err == nil || err.Error() != tt.wantError {
				t.Fatalf("Open() error = %v, want %q", err, tt.wantError)
			}
		})
	}
}

func TestOpenUsesCallerContext(t *testing.T) {
	tests := []struct {
		name    string
		context func() context.Context
		wantErr error
	}{
		{
			name: "canceled",
			context: func() context.Context {
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				return ctx
			},
			wantErr: context.Canceled,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Open(tt.context(), "reader")
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Open() error = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

func TestBackendErrorPreservesPCSCError(t *testing.T) {
	for _, tt := range []struct {
		name string
		err  error
		want error
	}{
		{"unknown reader", &pcsc.Error{Operation: "SCardConnect", Code: 0x80100009}, ErrReaderNotFound},
		{"missing runtime", pcsc.ErrUnavailable, ErrServiceUnavailable},
		{"service stopped", pcsc.ErrServiceStopped, ErrServiceUnavailable},
		{"no service", &pcsc.Error{Operation: "SCardEstablishContext", Code: 0x8010001d}, ErrServiceUnavailable},
		{"other PC/SC error", pcsc.ErrSharingViolation, pcsc.ErrSharingViolation},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := backendError(tt.err)
			if !errors.Is(err, tt.want) || !errors.Is(err, tt.err) {
				t.Fatalf("backendError(%v) = %v, want both %v and the original error", tt.err, err, tt.want)
			}
		})
	}
}

func TestResetRequiresExclusiveConnection(t *testing.T) {
	if err := new(Reader).ResetExclusive(t.Context()); err == nil {
		t.Fatal("ResetExclusive succeeded on a shared reader")
	}
}
