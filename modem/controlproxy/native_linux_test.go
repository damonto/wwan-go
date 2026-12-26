//go:build proxyinterop

package controlproxy

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/damonto/wwan-go/mbim"
	"github.com/damonto/wwan-go/modem/contract"
	"github.com/damonto/wwan-go/qcom"
	"github.com/damonto/wwan-go/qcom/idl/ctl"
	"github.com/damonto/wwan-go/qcom/qmi"
)

// TestNativeClients uses the unmodified command-line clients. Run with
// go test -tags proxyinterop ./modem/controlproxy on Linux.
func TestNativeClients(t *testing.T) {
	ns, err := os.Readlink("/proc/self/ns/net")
	if err != nil {
		t.Fatal(err)
	}
	parent := os.Getenv("SIGMO_PROXY_TEST_PARENT_NETNS")
	if parent == "" {
		exe, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(t.Context(), "unshare", "--user", "--map-root-user", "--net", exe, "-test.run=^TestNativeClients$", "-test.v", "-test.timeout=30s")
		cmd.Env = append(os.Environ(), "SIGMO_PROXY_TEST_PARENT_NETNS="+ns)
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("isolated native clients: %v\n%s", err, output)
		}
		t.Log(string(output))
		return
	}
	if ns == parent {
		t.Fatal("native clients require a private network namespace")
	}
	t.Run("qmicli", func(t *testing.T) {
		path := startNativeProxy(t, contract.PortQMI, simulateQMIVersion)
		transport, err := qmi.Open(t.Context(), qmi.WithProxy(path))
		if err != nil {
			t.Fatal(err)
		}
		client, err := qcom.NewClient(transport)
		if err != nil {
			_ = transport.Close()
			t.Fatal(err)
		}
		defer client.Close()
		runNativeQuery(t, "ctl (1.0)", "qmicli", "-p", "-d", path, "--device-open-qmi", "--get-service-version-info")
		version, err := qcom.Call(t.Context(), client, &ctl.GetVersionInfoRequest{})
		if err != nil {
			t.Fatal(err)
		}
		if len(version.ServiceVersionList) != 1 || version.ServiceVersionList[0] != (ctl.ServiceVersionType{MajorVer: 1}) {
			t.Fatalf("wwan-go query after qmicli exit: %+v", version.ServiceVersionList)
		}
	})
	t.Run("mbimcli", func(t *testing.T) {
		path := startNativeProxy(t, contract.PortMBIM, simulateMBIMRadio)
		client, err := mbim.Open(t.Context(), mbim.WithProxy(path))
		if err != nil {
			t.Fatal(err)
		}
		defer client.Close()
		runNativeQuery(t, "'on'", "mbimcli", "-p", "-d", path, "--query-radio-state")
		state, err := client.RadioState(t.Context())
		if err != nil || state.SwRadioState != mbim.RadioSwitchStateOn {
			t.Fatalf("wwan-go query after mbimcli exit: %+v, %v", state, err)
		}
	})
}

func startNativeProxy(t *testing.T, kind contract.PortType, respond func(net.Conn) error) string {
	t.Helper()
	device, simulation := net.Pipe()
	manager := Manager{openDevice: func(string) (io.ReadWriteCloser, error) { return device, nil }}
	done := make(chan error, 1)
	go func() {
		defer simulation.Close()
		done <- respond(simulation)
	}()
	t.Cleanup(func() {
		if err := manager.Close(); err != nil {
			t.Error(err)
		}
		_ = device.Close() // Interrupt the simulation even when no proxy client connected.
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	port := contract.Port{Type: kind, Path: "/dev/null"}
	if err := manager.Prepare(t.Context(), port); err != nil {
		t.Fatal(err)
	}
	return port.Path
}

func runNativeQuery(t *testing.T, want, tool string, args ...string) {
	t.Helper()
	output, err := exec.CommandContext(t.Context(), tool, args...).CombinedOutput()
	if err != nil || !strings.Contains(string(output), want) {
		t.Fatalf("%s %v: %v\n%s", tool, args, err, output)
	}
	t.Log(strings.TrimSpace(string(output)))
}

func simulateQMIVersion(conn net.Conn) error {
	for {
		f, err := readQMIFrame(conn)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if !f.control() || f.message() != ctl.MessageGetVersionInfo {
			return fmt.Errorf("unexpected QMI message %#x", f.message())
		}
		response := append(f.result(0), 1, 6, 0, 1, 0, 1, 0, 0, 0)
		binary.LittleEndian.PutUint16(response[1:], uint16(len(response)-1))
		binary.LittleEndian.PutUint16(response[10:], uint16(len(response)-12))
		if _, err := conn.Write(response); err != nil {
			return err
		}
	}
}

func simulateMBIMRadio(conn net.Conn) error {
	parts := make(mbimFragments)
	for {
		f, err := readMBIMMessage(conn, parts)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		var reply mbimFrame
		switch {
		case f.kind() == mbim.MessageTypeOpen:
			reply = mbimDone(mbim.MessageTypeOpenDone, f.tid(), 0)
		case f.kind() == mbim.MessageTypeClose:
			reply = mbimDone(mbim.MessageTypeCloseDone, f.tid(), 0)
		case f.kind() == mbim.MessageTypeCommand && f.service() == mbim.ServiceBasicConnect && f.cid() == mbim.CIDDeviceServices:
			reply = f.reply(mbim.StatusNone, make([]byte, 8))
		case f.kind() == mbim.MessageTypeCommand && f.service() == mbim.ServiceMSBasicConnectExtensions && f.cid() == mbim.CIDDeviceSlotMappings:
			reply = f.reply(mbim.StatusNoDeviceSupport, nil)
		case f.kind() == mbim.MessageTypeCommand && f.service() == mbim.ServiceBasicConnect && f.cid() == mbim.CIDRadioState:
			reply = f.reply(mbim.StatusNone, []byte{1, 0, 0, 0, 1, 0, 0, 0})
		default:
			return fmt.Errorf("unexpected MBIM message %x", f)
		}
		if err := writeMBIMFrame(conn, reply); err != nil {
			return err
		}
	}
}
