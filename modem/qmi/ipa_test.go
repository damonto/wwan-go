package qmi

import (
	"context"
	"encoding"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"testing"

	"github.com/damonto/wwan-go/qcom"
	"github.com/damonto/wwan-go/qcom/idl/common"
	"github.com/damonto/wwan-go/qcom/idl/dpm"
	"github.com/damonto/wwan-go/qcom/idl/wda"
	"github.com/damonto/wwan-go/qcom/idl/wds"
	"github.com/damonto/wwan-go/qcom/tlv"
)

var (
	_ encoding.TextMarshaler   = ipaMAPv4
	_ encoding.TextUnmarshaler = (*ipaOffload)(nil)
)

func TestIPADPMConfig(t *testing.T) {
	endpoint := wds.DataEpIDType{EpType: common.DataEpTypeEmbedded, IfaceID: 1}
	tests := []struct {
		name   string
		tx     string
		rx     string
		wantOK bool
		want   dpm.HardwareAcclPortDetails
	}{
		{name: "missing endpoint IDs"},
		{name: "zero endpoint ID", tx: "0\n", rx: "22\n"},
		{name: "invalid endpoint ID", tx: "not-a-number\n", rx: "22\n"},
		{
			name:   "maps IPA pipes",
			tx:     "11\n",
			rx:     "22\n",
			wantOK: true,
			want: dpm.HardwareAcclPortDetails{
				EpID: dpm.DataEpIDType{EpType: endpoint.EpType, IfaceID: endpoint.IfaceID}, HardwareEpPair: dpm.EpPairType{ConsumerPipeNum: 11, ProducerPipeNum: 22},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sysPath := t.TempDir()
			writeIPASysfs(t, sysPath, "device/modem/tx_endpoint_id", tt.tx)
			writeIPASysfs(t, sysPath, "device/modem/rx_endpoint_id", tt.rx)

			config, ok := ipaDPMConfig(sysPath, endpoint)
			if ok != tt.wantOK {
				t.Fatalf("ipaDPMConfig() ok = %v, want %v", ok, tt.wantOK)
			}
			if !tt.wantOK {
				return
			}
			if len((*config.HardwareDataPortList)) != 1 || !reflect.DeepEqual((*config.HardwareDataPortList)[0], tt.want) {
				t.Fatalf("HardwareDataPorts = %#v, want %#v", (*config.HardwareDataPortList), []dpm.HardwareAcclPortDetails{tt.want})
			}
		})
	}
}

func TestIPAOffloadText(t *testing.T) {
	for _, tt := range []struct {
		version ipaOffload
		label   string
	}{
		{ipaMAPv4, "MAPv4"},
		{ipaMAPv5, "MAPv5"},
	} {
		t.Run(tt.label, func(t *testing.T) {
			text, err := tt.version.MarshalText()
			if err != nil || string(text) != tt.label {
				t.Fatalf("MarshalText() = %q, %v, want %q", text, err, tt.label)
			}
			for _, input := range []string{tt.label, tt.label + "\n", tt.label + "-extra\n"} {
				var offload ipaOffload
				if err := offload.UnmarshalText([]byte(input)); err != nil || offload != tt.version {
					t.Errorf("UnmarshalText(%q) = %q, %v, want %q", input, offload, err, tt.version)
				}
			}
		})
	}
	t.Run("unrecognized version", func(t *testing.T) {
		for _, input := range []string{"", "MAPv6", "mapv5", " MAPv4"} {
			offload := ipaMAPv5
			if err := offload.UnmarshalText([]byte(input)); err == nil || offload != ipaMAPv5 {
				t.Errorf("UnmarshalText(%q) = %q, %v, want an error and the previous version", input, offload, err)
			}
		}
		for _, offload := range []ipaOffload{ipaOffloadUnknown, "MAPv6", "MAPv5-extra"} {
			if text, err := offload.MarshalText(); err == nil {
				t.Errorf("MarshalText(%q) = %q, want an error", offload, text)
			}
		}
	})
}

func TestIPARMNetFlags(t *testing.T) {
	tests := []struct {
		name string
		rx   string
		tx   string
		want uint32
	}{
		{name: "missing offload files", want: rmnetFlagIngressDeaggregation},
		{
			name: "MAPv4 offload",
			rx:   "MAPv4\n",
			tx:   "MAPv4\n",
			want: rmnetFlagIngressDeaggregation | rmnetFlagIngressMAPChecksumV4 | rmnetFlagEgressMAPChecksumV4,
		},
		{
			name: "MAPv5 offload",
			rx:   "MAPv5\n",
			tx:   "MAPv5\n",
			want: rmnetFlagIngressDeaggregation | rmnetFlagIngressMAPChecksumV5 | rmnetFlagEgressMAPChecksumV5,
		},
		{
			name: "mixed and unknown offload",
			rx:   "MAPv5-extra\n",
			tx:   "unknown\n",
			want: rmnetFlagIngressDeaggregation | rmnetFlagIngressMAPChecksumV5,
		},
		{
			name: "unrecognized receive offload leaves transmit enabled",
			rx:   "mapv4\n",
			tx:   "MAPv4-extra\n",
			want: rmnetFlagIngressDeaggregation | rmnetFlagEgressMAPChecksumV4,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sysPath := t.TempDir()
			writeIPASysfs(t, sysPath, "device/feature/rx_offload", tt.rx)
			writeIPASysfs(t, sysPath, "device/feature/tx_offload", tt.tx)
			if got := ipaRMNetFlags(sysPath); got != tt.want {
				t.Errorf("ipaRMNetFlags() = %#x, want %#x", got, tt.want)
			}
		})
	}
}

func TestIPAWDADataFormatConfig(t *testing.T) {
	endpoint := wds.DataEpIDType{EpType: common.DataEpTypeEmbedded, IfaceID: 1}
	tests := []struct {
		name         string
		protocol     wda.UlDataAggProtocol
		useEndpoint  bool
		wantEndpoint bool
	}{
		{name: "QMAPv5", protocol: wda.UlDataAggQmapV5Enabled},
		{name: "QMAPv4 with endpoint", protocol: wda.UlDataAggQmapV4Enabled, useEndpoint: true, wantEndpoint: true},
		{name: "QMAP", protocol: wda.UlDataAggQmapEnabled},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := ipaWDADataFormatConfig(endpoint, tt.protocol, tt.useEndpoint)
			if config.LinkProt == nil || *config.LinkProt != wda.LinkLayerIPMode {
				t.Errorf("LinkLayerProtocol = %#v, want raw IP", config.LinkProt)
			}
			if config.UlDataAggregationProtocol == nil || *config.UlDataAggregationProtocol != tt.protocol {
				t.Errorf("UplinkAggregation = %#v, want %d", config.UlDataAggregationProtocol, tt.protocol)
			}
			if config.DlDataAggregationProtocol == nil || *config.DlDataAggregationProtocol != wda.DlDataAggProtocol(tt.protocol) {
				t.Errorf("DownlinkAggregation = %#v, want %d", config.DlDataAggregationProtocol, tt.protocol)
			}
			if config.DlDataAggregationMaxDatagrams == nil || *config.DlDataAggregationMaxDatagrams != ipaDownlinkMaxDatagrams {
				t.Errorf("DownlinkMaxDatagrams = %#v, want %d", config.DlDataAggregationMaxDatagrams, ipaDownlinkMaxDatagrams)
			}
			if config.DlDataAggregationMaxSize == nil || *config.DlDataAggregationMaxSize != ipaDownlinkMaxSize {
				t.Errorf("DownlinkMaxSize = %#v, want %d", config.DlDataAggregationMaxSize, ipaDownlinkMaxSize)
			}
			if (config.EpID != nil) != tt.wantEndpoint {
				t.Fatalf("Endpoint present = %v, want %v", config.EpID != nil, tt.wantEndpoint)
			}
			if config.EpID != nil && *config.EpID != (wda.DataEpIDType{EpType: endpoint.EpType, IfaceID: endpoint.IfaceID}) {
				t.Errorf("Endpoint = %#v, want %#v", *config.EpID, endpoint)
			}
		})
	}
}

func TestConfigureIPAWDA(t *testing.T) {
	errUnsupported := errors.New("aggregation is unsupported")
	tests := []struct {
		name             string
		current          wda.UlDataAggProtocol
		setErrors        map[wda.UlDataAggProtocol]error
		requireEndpoint  bool
		wantSets         []wda.UlDataAggProtocol
		wantGets         []bool
		wantSetEndpoints []bool
		wantErr          bool
	}{
		{name: "keeps QMAPv5", current: wda.UlDataAggQmapV5Enabled, wantGets: []bool{false}},
		{
			name:             "upgrades QMAPv4",
			current:          wda.UlDataAggQmapV4Enabled,
			wantSets:         []wda.UlDataAggProtocol{wda.UlDataAggQmapV5Enabled},
			wantGets:         []bool{false},
			wantSetEndpoints: []bool{false},
		},
		{
			name:             "requeries QMAPv4 after QMAPv5 error",
			current:          wda.UlDataAggQmapV4Enabled,
			setErrors:        map[wda.UlDataAggProtocol]error{wda.UlDataAggQmapV5Enabled: errUnsupported},
			wantSets:         []wda.UlDataAggProtocol{wda.UlDataAggQmapV5Enabled},
			wantGets:         []bool{false, false},
			wantSetEndpoints: []bool{false},
		},
		{
			name:    "falls back to QMAP",
			current: wda.UlDataAggDisabled,
			setErrors: map[wda.UlDataAggProtocol]error{
				wda.UlDataAggQmapV5Enabled: errUnsupported,
				wda.UlDataAggQmapV4Enabled: errUnsupported,
			},
			wantSets: []wda.UlDataAggProtocol{
				wda.UlDataAggQmapV5Enabled,
				wda.UlDataAggQmapV4Enabled,
				wda.UlDataAggQmapEnabled,
			},
			wantGets:         []bool{false, false, false},
			wantSetEndpoints: []bool{false, false, false},
		},
		{
			name:             "retries with endpoint when required",
			current:          wda.UlDataAggDisabled,
			requireEndpoint:  true,
			wantSets:         []wda.UlDataAggProtocol{wda.UlDataAggQmapV5Enabled},
			wantGets:         []bool{false, true},
			wantSetEndpoints: []bool{true},
		},
		{
			name:    "reports exhaustion",
			current: wda.UlDataAggDisabled,
			setErrors: map[wda.UlDataAggProtocol]error{
				wda.UlDataAggQmapV5Enabled: errUnsupported,
				wda.UlDataAggQmapV4Enabled: errUnsupported,
				wda.UlDataAggQmapEnabled:   errUnsupported,
			},
			wantSets: []wda.UlDataAggProtocol{
				wda.UlDataAggQmapV5Enabled,
				wda.UlDataAggQmapV4Enabled,
				wda.UlDataAggQmapEnabled,
			},
			wantGets:         []bool{false, false, false, false},
			wantSetEndpoints: []bool{false, false, false},
			wantErr:          true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &wdaNegotiationTransport{
				current:         tt.current,
				setErrors:       tt.setErrors,
				requireEndpoint: tt.requireEndpoint,
			}
			client, err := qcom.NewClient(transport)
			if err != nil {
				t.Fatalf("NewClient() error = %v", err)
			}
			defer func() {
				if err := client.Close(); err != nil {
					t.Errorf("Close() error = %v", err)
				}
			}()

			backend := New(client, "")
			err = backend.configureIPAWDA(context.Background(), wds.DataEpIDType{EpType: common.DataEpTypeEmbedded, IfaceID: 1})
			if (err != nil) != tt.wantErr {
				t.Fatalf("configureIPAWDA() error = %v, want error %v", err, tt.wantErr)
			}
			if !slices.Equal(transport.sets, tt.wantSets) {
				t.Errorf("Set protocols = %v, want %v", transport.sets, tt.wantSets)
			}
			if !slices.Equal(transport.getEndpoints, tt.wantGets) {
				t.Errorf("Get endpoint flags = %v, want %v", transport.getEndpoints, tt.wantGets)
			}
			if !slices.Equal(transport.setEndpoints, tt.wantSetEndpoints) {
				t.Errorf("Set endpoint flags = %v, want %v", transport.setEndpoints, tt.wantSetEndpoints)
			}
		})
	}
}

func TestResetInvalidatesIPAReady(t *testing.T) {
	errReset := errors.New("reset rejected")
	tests := []struct {
		name      string
		resetErr  error
		wantErr   bool
		wantReady bool
	}{
		{name: "successful reset invalidates cache"},
		{name: "failed reset preserves cache", resetErr: errReset, wantErr: true, wantReady: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &resetTransport{err: tt.resetErr}
			client, err := qcom.NewClient(transport)
			if err != nil {
				t.Fatalf("NewClient() error = %v", err)
			}
			defer func() {
				if err := client.Close(); err != nil {
					t.Errorf("Close() error = %v", err)
				}
			}()

			backend := New(client, "")
			backend.ipaReady = map[string]struct{}{"rmnet_ipa0": {}}
			err = backend.Reset(context.Background())
			if (err != nil) != tt.wantErr {
				t.Fatalf("Reset() error = %v, want error %v", err, tt.wantErr)
			}
			_, ready := backend.ipaReady["rmnet_ipa0"]
			if ready != tt.wantReady {
				t.Errorf("IPA cache ready = %v, want %v", ready, tt.wantReady)
			}
		})
	}
}

func TestConnectPortIPALifecycle(t *testing.T) {
	errBind := errors.New("bind rejected")
	errLink := errors.New("link creation rejected")
	tests := []struct {
		name          string
		bindErr       error
		linkErr       error
		wantErr       error
		wantInterface string
		wantTail      []string
		wantNoWDS     bool
	}{
		{
			name:          "successful session stops WDS before deleting link",
			wantInterface: "qmap1.2",
			wantTail:      []string{"wds-stop", "link-close"},
		},
		{
			name:     "WDS failure deletes link",
			bindErr:  errBind,
			wantErr:  errBind,
			wantTail: []string{"wds-bind", "link-close"},
		},
		{
			name:      "link failure skips WDS",
			linkErr:   errLink,
			wantErr:   errLink,
			wantTail:  []string{"wda-get", "link-create"},
			wantNoWDS: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			events := &ipaEventLog{}
			transport := &ipaBearerTransport{events: events, bindErr: tt.bindErr}
			client, err := qcom.NewClient(transport)
			if err != nil {
				t.Fatalf("NewClient() error = %v", err)
			}
			defer func() {
				if err := client.Close(); err != nil {
					t.Errorf("Close() error = %v", err)
				}
			}()

			backend := New(client, "")
			backend.newRMNetLink = func(context.Context, string, uint32) (*rmnetLink, error) {
				events.add("link-create")
				if tt.linkErr != nil {
					return nil, tt.linkErr
				}
				return &rmnetLink{
					Name:  "qmap1.2",
					MuxID: 3,
					Index: 10,
					close: func(context.Context) error {
						events.add("link-close")
						return nil
					},
				}, nil
			}

			session, err := backend.ConnectPort(context.Background(), ConnectConfig{
				APN:       "internet",
				IPFamily:  IPFamilyIPv4,
				Interface: "rmnet_ipa0",
			}, Port{
				Type:    PortNetwork,
				Name:    "rmnet_ipa0",
				SysPath: t.TempDir(),
				QMIEndpoint: QMIEndpoint{
					Type:            QMIEndpointEmbedded,
					InterfaceNumber: 1,
				},
			})
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("ConnectPort() error = %v, want %v", err, tt.wantErr)
				}
			} else {
				if err != nil {
					t.Fatalf("ConnectPort() error = %v", err)
				}
				if got := session.Info().Network.Interface; got != tt.wantInterface {
					t.Errorf("Network.Interface = %q, want %q", got, tt.wantInterface)
				}
				assertIPABindRequest(t, transport.requests, 3)
				if err := session.Close(); err != nil {
					t.Errorf("Session.Close() error = %v", err)
				}
			}

			gotEvents := events.values()
			if !hasSuffix(gotEvents, tt.wantTail) {
				t.Errorf("events = %v, want suffix %v", gotEvents, tt.wantTail)
			}
			if tt.wantNoWDS && slices.ContainsFunc(gotEvents, func(event string) bool {
				return len(event) >= 4 && event[:4] == "wds-"
			}) {
				t.Errorf("events = %v, want no WDS requests", gotEvents)
			}
		})
	}
}

func writeIPASysfs(t *testing.T, sysPath, relativePath, value string) {
	t.Helper()
	if value == "" {
		return
	}
	path := filepath.Join(sysPath, filepath.FromSlash(relativePath))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll(%q) error = %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(value), 0o644); err != nil {
		t.Fatalf("WriteFile(%q) error = %v", path, err)
	}
}

type wdaNegotiationTransport struct {
	current         wda.UlDataAggProtocol
	setErrors       map[wda.UlDataAggProtocol]error
	requireEndpoint bool
	sets            []wda.UlDataAggProtocol
	getEndpoints    []bool
	setEndpoints    []bool
}

func (t *wdaNegotiationTransport) Do(_ context.Context, req qcom.Request) (qcom.Response, error) {
	switch req.MessageID {
	case wda.MessageGetDataFormat:
		_, hasEndpoint := tlv.Value(req.TLVs, 0x10)
		t.getEndpoints = append(t.getEndpoints, hasEndpoint)
		if t.requireEndpoint && !hasEndpoint {
			return testErrorResponse(req, qcom.QMIErrorMissingArgument), nil
		}
		return testResponse(req, wdaFormatTLVs(t.current)...), nil
	case wda.MessageSetDataFormat:
		_, hasEndpoint := tlv.Value(req.TLVs, 0x17)
		t.setEndpoints = append(t.setEndpoints, hasEndpoint)
		value, ok := tlv.Value(req.TLVs, 0x12)
		if !ok || len(value) != 4 {
			return qcom.Response{}, errors.New("WDA uplink aggregation TLV is missing")
		}
		protocol := wda.UlDataAggProtocol(binary.LittleEndian.Uint32(value))
		t.sets = append(t.sets, protocol)
		if err := t.setErrors[protocol]; err != nil {
			return qcom.Response{}, err
		}
		t.current = protocol
		return testResponse(req, wdaFormatTLVs(protocol)...), nil
	default:
		return qcom.Response{}, fmt.Errorf("unexpected QMI message 0x%04X", req.MessageID)
	}
}

func (*wdaNegotiationTransport) ClientID(context.Context, qcom.ServiceType) (uint8, error) {
	return 7, nil
}

func (*wdaNegotiationTransport) Close() error { return nil }

type resetTransport struct {
	err error
}

func (t *resetTransport) Do(_ context.Context, req qcom.Request) (qcom.Response, error) {
	if t.err != nil {
		return qcom.Response{}, t.err
	}
	return testResponse(req), nil
}

func (*resetTransport) ClientID(context.Context, qcom.ServiceType) (uint8, error) {
	return 7, nil
}

func (*resetTransport) Close() error { return nil }

type ipaEventLog struct {
	mu     sync.Mutex
	events []string
}

func (l *ipaEventLog) add(event string) {
	l.mu.Lock()
	l.events = append(l.events, event)
	l.mu.Unlock()
}

func (l *ipaEventLog) values() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.events)
}

type ipaBearerTransport struct {
	events   *ipaEventLog
	bindErr  error
	requests []qcom.Request
}

func (t *ipaBearerTransport) Do(_ context.Context, req qcom.Request) (qcom.Response, error) {
	t.requests = append(t.requests, req)
	switch {
	case req.Service == wda.Service && req.MessageID == wda.MessageGetDataFormat:
		t.events.add("wda-get")
		return testResponse(req, wdaFormatTLVs(wda.UlDataAggQmapV5Enabled)...), nil
	case req.Service == wds.Service && req.MessageID == wds.MessageSetClientIPFamilyPref:
		t.events.add("wds-family")
	case req.Service == wds.Service && req.MessageID == wds.MessageBindMuxDataPort:
		t.events.add("wds-bind")
		if t.bindErr != nil {
			return qcom.Response{}, t.bindErr
		}
	case req.Service == wds.Service && req.MessageID == wds.MessageStartNetworkInterface:
		t.events.add("wds-start")
		return testResponse(req, tlv.Uint(0x01, uint32(0x01020304))), nil
	case req.Service == wds.Service && req.MessageID == wds.MessageGetRuntimeSettings:
		t.events.add("wds-runtime")
	case req.Service == wds.Service && req.MessageID == wds.MessageStopNetworkInterface:
		t.events.add("wds-stop")
	default:
		return qcom.Response{}, fmt.Errorf("unexpected QMI request service=0x%02X message=0x%04X", req.Service, req.MessageID)
	}
	return testResponse(req), nil
}

func (*ipaBearerTransport) ClientID(context.Context, qcom.ServiceType) (uint8, error) {
	return 7, nil
}

func (*ipaBearerTransport) Close() error { return nil }

func testResponse(req qcom.Request, extra ...tlv.TLV) qcom.Response {
	result := tlv.Bytes(0x02, []byte{0, 0, 0, 0})
	return qcom.Response{
		Service:       req.Service,
		ClientID:      req.ClientID,
		TransactionID: req.TransactionID,
		MessageID:     req.MessageID,
		TLVs:          append(tlv.TLVs{result}, extra...),
	}
}

func testErrorResponse(req qcom.Request, code qcom.QMIError) qcom.Response {
	result := binary.LittleEndian.AppendUint16(nil, uint16(qcom.QMIResultFailure))
	result = binary.LittleEndian.AppendUint16(result, uint16(code))
	return qcom.Response{
		Service:       req.Service,
		ClientID:      req.ClientID,
		TransactionID: req.TransactionID,
		MessageID:     req.MessageID,
		TLVs:          tlv.TLVs{tlv.Bytes(0x02, result)},
	}
}

func wdaFormatTLVs(protocol wda.UlDataAggProtocol) []tlv.TLV {
	return []tlv.TLV{
		tlv.Uint(0x11, uint32(wda.LinkLayerIPMode)),
		tlv.Uint(0x12, uint32(protocol)),
		tlv.Uint(0x13, uint32(protocol)),
	}
}

func assertIPABindRequest(t *testing.T, requests []qcom.Request, wantMuxID uint8) {
	t.Helper()
	index := slices.IndexFunc(requests, func(req qcom.Request) bool {
		return req.Service == wds.Service && req.MessageID == wds.MessageBindMuxDataPort
	})
	if index < 0 {
		t.Fatal("WDS Bind Mux Data Port request is missing")
	}
	req := requests[index]
	endpoint, ok := tlv.Value(req.TLVs, 0x10)
	if !ok || len(endpoint) != 8 {
		t.Fatalf("endpoint TLV = % X, want 8 bytes", endpoint)
	}
	if got := uint32(binary.LittleEndian.Uint32(endpoint[:4])); got != uint32(common.DataEpTypeEmbedded) {
		t.Errorf("endpoint type = %d, want embedded", got)
	}
	if got := binary.LittleEndian.Uint32(endpoint[4:]); got != 1 {
		t.Errorf("endpoint interface = %d, want 1", got)
	}
	muxID, ok := tlv.Value(req.TLVs, 0x11)
	if !ok || len(muxID) != 1 || muxID[0] != wantMuxID {
		t.Errorf("mux ID TLV = % X, want %d", muxID, wantMuxID)
	}
}

func hasSuffix[T comparable](values, suffix []T) bool {
	return len(values) >= len(suffix) && slices.Equal(values[len(values)-len(suffix):], suffix)
}
