//go:build linux

package modem

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type testFileInfo struct{}

func (testFileInfo) Name() string       { return "cdc-wdm0" }
func (testFileInfo) Size() int64        { return 0 }
func (testFileInfo) Mode() fs.FileMode  { return os.ModeDevice | os.ModeCharDevice }
func (testFileInfo) ModTime() time.Time { return time.Time{} }
func (testFileInfo) IsDir() bool        { return false }
func (testFileInfo) Sys() any           { return nil }

type testBackend struct {
	unsupportedBackend
}

func TestOpenUsesDeclaredPortProtocol(t *testing.T) {
	openErr := errors.New("open rejected")
	tests := []struct {
		name          string
		portType      PortType
		requested     Access
		selected      Access
		qmiErr        error
		mbimErr       error
		wantQMICalls  int
		wantMBIMCalls int
		wantErr       bool
	}{
		{name: "QMI direct", portType: PortQMI, requested: AccessDirect, selected: AccessDirect, wantQMICalls: 1},
		{name: "MBIM proxy", portType: PortMBIM, requested: AccessProxy, selected: AccessProxy, wantMBIMCalls: 1},
		{name: "QMI auto resolves proxy", portType: PortQMI, requested: AccessAuto, selected: AccessProxy, wantQMICalls: 1},
		{name: "MBIM auto resolves direct", portType: PortMBIM, requested: AccessAuto, selected: AccessDirect, wantMBIMCalls: 1},
		{name: "QMI error does not probe MBIM", portType: PortQMI, requested: AccessDirect, selected: AccessDirect, qmiErr: openErr, wantQMICalls: 1, wantErr: true},
		{name: "MBIM error does not probe QMI", portType: PortMBIM, requested: AccessDirect, selected: AccessDirect, mbimErr: openErr, wantMBIMCalls: 1, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			qmiCalls := 0
			mbimCalls := 0
			opener := modemOpener{
				stat: func(string) (os.FileInfo, error) { return testFileInfo{}, nil },
				openQMI: func(_ context.Context, device string, access Access) (backend, Access, error) {
					qmiCalls++
					if device != "/dev/cdc-wdm0" || access != tt.requested {
						t.Errorf("QMI endpoint = (%q, %s), want (/dev/cdc-wdm0, %s)", device, access, tt.requested)
					}
					return &testBackend{}, tt.selected, tt.qmiErr
				},
				openMBIM: func(_ context.Context, device string, access Access) (backend, Access, error) {
					mbimCalls++
					if device != "/dev/cdc-wdm0" || access != tt.requested {
						t.Errorf("MBIM endpoint = (%q, %s), want (/dev/cdc-wdm0, %s)", device, access, tt.requested)
					}
					return &testBackend{}, tt.selected, tt.mbimErr
				},
			}

			port := Port{Type: tt.portType, Name: "cdc-wdm0", Path: "/dev/cdc-wdm0"}
			got, err := opener.open(context.Background(), port, tt.requested)
			if (err != nil) != tt.wantErr {
				t.Fatalf("Open() error = %v, wantErr %t", err, tt.wantErr)
			}
			if tt.wantErr {
				if !errors.Is(err, openErr) {
					t.Fatalf("Open() error = %v, want %v", err, openErr)
				}
				if want := "opening modem port " + port.Path + ": " + openErr.Error(); err.Error() != want {
					t.Errorf("Open() error = %q, want %q", err, want)
				}
			} else {
				if got.Port() != port || got.Protocol() != port.Protocol() || got.Access() != tt.selected {
					t.Errorf("Open() = (%+v, %s, %s), want (%+v, %s, %s)", got.Port(), got.Protocol(), got.Access(), port, port.Protocol(), tt.selected)
				}
				if err := got.Close(); err != nil {
					t.Errorf("Close() error = %v", err)
				}
			}
			if qmiCalls != tt.wantQMICalls || mbimCalls != tt.wantMBIMCalls {
				t.Errorf("open calls = (QMI %d, MBIM %d), want (QMI %d, MBIM %d)", qmiCalls, mbimCalls, tt.wantQMICalls, tt.wantMBIMCalls)
			}
		})
	}
}

func TestOpenPortDisappearsAfterValidation(t *testing.T) {
	// Model a device removed between validation and the actual open.
	opener := modemOpener{
		stat:     func(string) (os.FileInfo, error) { return testFileInfo{}, nil },
		openQMI:  openQMI,
		openMBIM: openMBIM,
	}
	for _, kind := range []PortType{PortQMI, PortMBIM} {
		port := Port{Type: kind, Path: filepath.Join(t.TempDir(), "cdc-wdm0")}
		t.Run(port.Protocol().String(), func(t *testing.T) {
			_, err := opener.open(t.Context(), port, AccessDirect)
			pathErr, ok := errors.AsType[*os.PathError](err)
			if !ok || pathErr.Path != port.Path || !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("Open() error = %v, want a missing device at %s", err, port.Path)
			}
			if err.Error() != pathErr.Error() {
				t.Errorf("Open() error = %q, want %q", err, pathErr)
			}
		})
	}
}

func TestOpenInputValidation(t *testing.T) {
	regular, err := os.CreateTemp(t.TempDir(), "regular")
	if err != nil {
		t.Fatalf("os.CreateTemp() error = %v", err)
	}
	if err := regular.Close(); err != nil {
		t.Fatalf("closing temporary file: %v", err)
	}
	tests := []struct {
		name     string
		canceled bool
		port     Port
		access   Access
		wantIs   error
	}{
		{name: "canceled", canceled: true, port: Port{Type: PortQMI, Path: "/dev/null"}, access: AccessDirect, wantIs: context.Canceled},
		{name: "empty path", port: Port{Type: PortQMI}, access: AccessDirect},
		{name: "unknown protocol", port: Port{Type: PortUnknown, Path: "/dev/null"}, access: AccessDirect, wantIs: ErrProtocolUnknown},
		{name: "AT port", port: Port{Type: PortAT, Path: "/dev/null"}, access: AccessDirect, wantIs: ErrProtocolUnknown},
		{name: "network port", port: Port{Type: PortNetwork, Path: "/dev/null"}, access: AccessDirect, wantIs: ErrProtocolUnknown},
		{name: "invalid access", port: Port{Type: PortQMI, Path: "/dev/null"}, access: Access(99)},
		{name: "regular file", port: Port{Type: PortQMI, Path: regular.Name()}, access: AccessDirect},
		{name: "missing file", port: Port{Type: PortQMI, Path: regular.Name() + "-missing"}, access: AccessDirect},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			if tt.canceled {
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			_, err := Open(ctx, tt.port, tt.access)
			if err == nil {
				t.Fatal("Open() error = nil, want non-nil")
			}
			if tt.wantIs != nil && !errors.Is(err, tt.wantIs) {
				t.Errorf("Open() error = %v, want errors.Is(%v)", err, tt.wantIs)
			}
		})
	}
}

func TestOpenValidatesPortMetadata(t *testing.T) {
	tests := []struct {
		name             string
		manual           bool
		createMetadata   bool
		discoveredDriver string
		currentProtocol  string
		currentDriver    string
		wantErr          bool
		wantCalls        int
	}{
		{
			name:             "metadata matches",
			createMetadata:   true,
			discoveredDriver: "qmi_wwan",
			currentProtocol:  "QMI",
			currentDriver:    "qmi_wwan",
			wantCalls:        1,
		},
		{
			name:             "protocol changed",
			createMetadata:   true,
			discoveredDriver: "qmi_wwan",
			currentProtocol:  "MBIM",
			currentDriver:    "cdc_mbim",
			wantErr:          true,
		},
		{
			name:             "driver changed",
			createMetadata:   true,
			discoveredDriver: "qmi_wwan",
			currentProtocol:  "QMI",
			currentDriver:    "cdc_mbim",
			wantErr:          true,
		},
		{
			name:             "metadata disappeared",
			discoveredDriver: "qmi_wwan",
			wantErr:          true,
		},
		{
			name:             "explicit port skips kernel metadata",
			manual:           true,
			discoveredDriver: "qmi_wwan",
			wantCalls:        1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			entryPath := filepath.Join(t.TempDir(), "sys", "class", "usbmisc", "cdc-wdm0")
			if tt.createMetadata {
				writePortMetadata(t, entryPath, tt.currentProtocol, tt.currentDriver)
			}
			port := Port{
				Type:   PortQMI,
				Name:   "cdc-wdm0",
				Path:   "/dev/cdc-wdm0",
				Driver: tt.discoveredDriver,
			}
			if !tt.manual {
				port.SysPath = entryPath
			}

			calls := 0
			opener := modemOpener{
				stat: func(string) (os.FileInfo, error) { return testFileInfo{}, nil },
				openQMI: func(context.Context, string, Access) (backend, Access, error) {
					calls++
					return &testBackend{}, AccessDirect, nil
				},
			}

			got, err := opener.open(context.Background(), port, AccessDirect)
			if (err != nil) != tt.wantErr {
				t.Fatalf("Open() error = %v, wantErr %t", err, tt.wantErr)
			}
			if tt.wantErr && !errors.Is(err, ErrPortChanged) {
				t.Errorf("Open() error = %v, want errors.Is(ErrPortChanged)", err)
			}
			if calls != tt.wantCalls {
				t.Errorf("QMI open calls = %d, want %d", calls, tt.wantCalls)
			}
			if got != nil {
				if err := got.Close(); err != nil {
					t.Errorf("Close() error = %v", err)
				}
			}
		})
	}
}

func writePortMetadata(t *testing.T, entryPath, protocol, driver string) {
	t.Helper()
	devicePath := filepath.Join(entryPath, "device")
	if err := os.MkdirAll(devicePath, 0o755); err != nil {
		t.Fatalf("os.MkdirAll(%q) error = %v", devicePath, err)
	}
	if protocol != "" {
		typePath := filepath.Join(entryPath, "type")
		if err := os.WriteFile(typePath, []byte(protocol+"\n"), 0o644); err != nil {
			t.Fatalf("os.WriteFile(%q) error = %v", typePath, err)
		}
	}
	if driver == "" {
		return
	}
	driverPath := filepath.Join(t.TempDir(), driver)
	if err := os.MkdirAll(driverPath, 0o755); err != nil {
		t.Fatalf("os.MkdirAll(%q) error = %v", driverPath, err)
	}
	if err := os.Symlink(driverPath, filepath.Join(entryPath, "device", "driver")); err != nil {
		t.Fatalf("linking driver %q to %q: %v", driverPath, entryPath, err)
	}
}
