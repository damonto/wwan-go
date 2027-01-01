package qmi

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/damonto/wwan-go/qcom"
	"github.com/damonto/wwan-go/qcom/idl/common"
	"github.com/damonto/wwan-go/qcom/idl/dpm"
	"github.com/damonto/wwan-go/qcom/idl/wda"
	"github.com/damonto/wwan-go/qcom/idl/wds"
)

const (
	ipaDownlinkMaxDatagrams uint32 = 32
	ipaDownlinkMaxSize      uint32 = 32768
)

var ipaAggregationProtocols = [...]wda.UlDataAggProtocol{
	wda.UlDataAggQmapV5Enabled,
	wda.UlDataAggQmapV4Enabled,
	wda.UlDataAggQmapEnabled,
}

func (b *Backend) prepareIPALink(ctx context.Context, port Port) (*rmnetLink, error) {
	if port.Name == "" {
		return nil, errors.New("preparing IPA data port: base interface is empty")
	}

	b.ipaMu.Lock()
	defer b.ipaMu.Unlock()

	endpoint := wds.DataEpIDType{
		EpType:  common.DataEpTypeEmbedded,
		IfaceID: port.QMIEndpoint.InterfaceNumber,
	}
	if _, ready := b.ipaReady[port.Name]; !ready {
		if err := b.openIPADPMPort(ctx, port.SysPath, endpoint); err != nil {
			return nil, err
		}
		if err := b.configureIPAWDA(ctx, endpoint); err != nil {
			return nil, err
		}
		if b.ipaReady == nil {
			b.ipaReady = make(map[string]struct{})
		}
		b.ipaReady[port.Name] = struct{}{}
	}

	newLink := b.newRMNetLink
	if newLink == nil {
		newLink = createRMNetLink
	}
	link, err := newLink(ctx, port.Name, ipaRMNetFlags(port.SysPath))
	if err != nil {
		return nil, fmt.Errorf("creating IPA rmnet link on %s: %w", port.Name, err)
	}
	return link, nil
}

func (b *Backend) openIPADPMPort(ctx context.Context, sysPath string, endpoint wds.DataEpIDType) error {
	config, ok := ipaDPMConfig(sysPath, endpoint)
	if !ok {
		return nil
	}
	if _, err := qcom.Call(ctx, b.client, &config); err != nil {
		return fmt.Errorf("opening IPA DPM port: %w", err)
	}
	return nil
}

func ipaDPMConfig(sysPath string, endpoint wds.DataEpIDType) (dpm.OpenPortRequest, bool) {
	if sysPath == "" {
		return dpm.OpenPortRequest{}, false
	}
	txID, txOK := readIPASysfsUint32(filepath.Join(sysPath, "device", "modem", "tx_endpoint_id"))
	rxID, rxOK := readIPASysfsUint32(filepath.Join(sysPath, "device", "modem", "rx_endpoint_id"))
	if !txOK || !rxOK || txID == 0 || rxID == 0 {
		return dpm.OpenPortRequest{}, false
	}
	return dpm.OpenPortRequest{HardwareDataPortList: &[]dpm.HardwareAcclPortDetails{{
		EpID: dpm.DataEpIDType{EpType: endpoint.EpType, IfaceID: endpoint.IfaceID}, HardwareEpPair: dpm.EpPairType{ConsumerPipeNum: txID, ProducerPipeNum: rxID},
	}}}, true
}

func readIPASysfsUint32(path string) (uint32, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	value, err := strconv.ParseUint(strings.TrimSpace(string(data)), 10, 32)
	if err != nil {
		return 0, false
	}
	return uint32(value), true
}

func (b *Backend) configureIPAWDA(ctx context.Context, endpoint wds.DataEpIDType) error {
	current, useEndpoint, err := b.readIPAWDADataFormat(ctx, endpoint, false)
	if err != nil {
		return fmt.Errorf("reading IPA WDA data format: %w", err)
	}

	var attempts []error
	for _, protocol := range ipaAggregationProtocols {
		if ipaWDAFormatMatches(current, protocol) {
			return nil
		}

		updated, err := qcom.Call(ctx, b.client, ipaWDADataFormatConfig(endpoint, protocol, useEndpoint))
		if err != nil {
			if ctx.Err() != nil {
				return fmt.Errorf("setting IPA WDA data format: %w", ctx.Err())
			}
			setErr := fmt.Errorf("setting %s aggregation: %w", protocol, err)
			current, useEndpoint, err = b.readIPAWDADataFormat(ctx, endpoint, useEndpoint)
			if err != nil {
				return errors.Join(
					setErr,
					fmt.Errorf("checking IPA WDA data format after setting %s: %w", protocol, err),
				)
			}
			if ipaWDAFormatMatches(current, protocol) {
				return nil
			}
			attempts = append(attempts, setErr)
			continue
		}
		if ipaWDAFormatMatches((*wda.GetDataFormatResponse)(updated), protocol) {
			return nil
		}

		current, useEndpoint, err = b.readIPAWDADataFormat(ctx, endpoint, useEndpoint)
		if err != nil {
			return fmt.Errorf("checking IPA WDA data format after setting %s: %w", protocol, err)
		}
		if ipaWDAFormatMatches(current, protocol) {
			return nil
		}
		attempts = append(attempts, fmt.Errorf(
			"setting %s aggregation: modem reported link=%d uplink=%d downlink=%d",
			protocol,
			valueOrZero(current.LinkProt),
			valueOrZero(current.UlDataAggregationProtocol),
			valueOrZero(current.DlDataAggregationProtocol),
		))
	}
	return fmt.Errorf("negotiating IPA WDA data format: %w", errors.Join(attempts...))
}

func (b *Backend) readIPAWDADataFormat(
	ctx context.Context,
	endpoint wds.DataEpIDType,
	useEndpoint bool,
) (*wda.GetDataFormatResponse, bool, error) {
	if useEndpoint {
		format, err := qcom.Call(ctx, b.client, &wda.GetDataFormatRequest{
			EpID: &wda.DataEpIDType{EpType: endpoint.EpType, IfaceID: endpoint.IfaceID},
		})
		return format, true, err
	}
	format, err := qcom.Call(ctx, b.client, &wda.GetDataFormatRequest{})
	if !errors.Is(err, qcom.QMIErrorMissingArgument) {
		return format, false, err
	}
	format, err = qcom.Call(ctx, b.client, &wda.GetDataFormatRequest{
		EpID: &wda.DataEpIDType{EpType: endpoint.EpType, IfaceID: endpoint.IfaceID},
	})
	return format, true, err
}

func ipaWDADataFormatConfig(
	endpoint wds.DataEpIDType,
	protocol wda.UlDataAggProtocol,
	useEndpoint bool,
) *wda.SetDataFormatRequest {
	linkLayer := wda.LinkLayerIPMode
	uplink := protocol
	downlink := wda.DlDataAggProtocol(protocol)
	maxDatagrams := ipaDownlinkMaxDatagrams
	maxSize := ipaDownlinkMaxSize
	config := &wda.SetDataFormatRequest{
		LinkProt:                      &linkLayer,
		UlDataAggregationProtocol:     &uplink,
		DlDataAggregationProtocol:     &downlink,
		DlDataAggregationMaxDatagrams: &maxDatagrams,
		DlDataAggregationMaxSize:      &maxSize,
	}
	if useEndpoint {
		config.EpID = &wda.DataEpIDType{EpType: endpoint.EpType, IfaceID: endpoint.IfaceID}
	}
	return config
}

func ipaWDAFormatMatches(format *wda.GetDataFormatResponse, protocol wda.UlDataAggProtocol) bool {
	return format.LinkProt != nil && *format.LinkProt == wda.LinkLayerIPMode &&
		format.UlDataAggregationProtocol != nil && *format.UlDataAggregationProtocol == protocol &&
		format.DlDataAggregationProtocol != nil && *format.DlDataAggregationProtocol == wda.DlDataAggProtocol(protocol)
}

type ipaOffload string

const (
	ipaOffloadUnknown ipaOffload = ""
	ipaMAPv4          ipaOffload = "MAPv4"
	ipaMAPv5          ipaOffload = "MAPv5"
)

var ipaOffloadVersions = []ipaOffload{ipaMAPv4, ipaMAPv5}

var errUnknownIPAOffload = errors.New("unknown IPA offload version")

func (offload ipaOffload) MarshalText() ([]byte, error) {
	if !slices.Contains(ipaOffloadVersions, offload) {
		return nil, errUnknownIPAOffload
	}
	return []byte(offload), nil
}

// UnmarshalText accepts the version prefix followed by any kernel feature suffix.
func (offload *ipaOffload) UnmarshalText(text []byte) error {
	for _, version := range ipaOffloadVersions {
		if bytes.HasPrefix(text, []byte(version)) {
			*offload = version
			return nil
		}
	}
	return errUnknownIPAOffload
}

func readIPAOffload(path string) ipaOffload {
	var offload ipaOffload
	data, err := os.ReadFile(path)
	if err != nil || offload.UnmarshalText(data) != nil {
		return ipaOffloadUnknown
	}
	return offload
}

func ipaRMNetFlags(sysPath string) uint32 {
	flags := uint32(rmnetFlagIngressDeaggregation)
	if sysPath == "" {
		return flags
	}
	features := filepath.Join(sysPath, "device", "feature")
	switch readIPAOffload(filepath.Join(features, "rx_offload")) {
	case ipaMAPv4:
		flags |= rmnetFlagIngressMAPChecksumV4
	case ipaMAPv5:
		flags |= rmnetFlagIngressMAPChecksumV5
	}
	switch readIPAOffload(filepath.Join(features, "tx_offload")) {
	case ipaMAPv4:
		flags |= rmnetFlagEgressMAPChecksumV4
	case ipaMAPv5:
		flags |= rmnetFlagEgressMAPChecksumV5
	}
	return flags
}
