package mbim

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

// NetworkDenylistState reports which lists currently prevent registration.
type NetworkDenylistState uint32

const (
	NetworkDenylistSIMActuated NetworkDenylistState = 1 << iota
	NetworkDenylistNetworkActuated
)

// NetworkDenylistType selects whether the provider identifies a SIM or a network.
type NetworkDenylistType uint32

const (
	NetworkDenylistSIM NetworkDenylistType = iota
	NetworkDenylistNetwork
)

// NetworkDenylistProvider is one MCC/MNC pair in the specified list.
type NetworkDenylistProvider struct {
	MCC  uint32
	MNC  uint32
	Type NetworkDenylistType
}

func (p NetworkDenylistProvider) validate() error {
	if p.MCC > 999 || p.MNC > 999 {
		return fmt.Errorf("invalid MCC/MNC %d/%d", p.MCC, p.MNC)
	}
	if p.Type > NetworkDenylistNetwork {
		return fmt.Errorf("reserved denylist type %d", p.Type)
	}
	return nil
}

// NetworkDenylistInfo carries both lists in query responses and indications.
// Microsoft MB Network Blacklist Operations defines one 12-byte record per OL pair.
type NetworkDenylistInfo struct {
	State     NetworkDenylistState
	Providers []NetworkDenylistProvider
}

func (i NetworkDenylistInfo) MarshalBinary() ([]byte, error) {
	if i.State&^(NetworkDenylistSIMActuated|NetworkDenylistNetworkActuated) != 0 {
		return nil, fmt.Errorf("reserved network denylist state bits %#x", i.State)
	}
	if uint64(len(i.Providers)) > (min(math.MaxUint32, uint64(math.MaxInt))-8)/20 {
		return nil, errors.New("network denylist exceeds maximum buffer size")
	}
	header := binary.LittleEndian.AppendUint32(nil, uint32(i.State))
	header = binary.LittleEndian.AppendUint32(header, uint32(len(i.Providers)))
	elements := make([][]byte, len(i.Providers))
	for n, p := range i.Providers {
		if err := p.validate(); err != nil {
			return nil, fmt.Errorf("network denylist provider %d: %w", n, err)
		}
		record := binary.LittleEndian.AppendUint32(nil, p.MCC)
		record = binary.LittleEndian.AppendUint32(record, p.MNC)
		elements[n] = binary.LittleEndian.AppendUint32(record, uint32(p.Type))
	}
	return appendOffsetSizeElements(header, elements), nil
}

func (i *NetworkDenylistInfo) UnmarshalBinary(data []byte) error {
	if len(data) < 8 {
		return errors.New("parsing MBIM network denylist: truncated header")
	}
	state := NetworkDenylistState(binary.LittleEndian.Uint32(data))
	if state&^(NetworkDenylistSIMActuated|NetworkDenylistNetworkActuated) != 0 {
		return fmt.Errorf("reserved network denylist state bits %#x", state)
	}
	refs, err := offsetSizeRefs(data, 8, binary.LittleEndian.Uint32(data[4:]))
	if err != nil {
		return fmt.Errorf("parsing MBIM network denylist: %w", err)
	}
	providers := make([]NetworkDenylistProvider, len(refs))
	for n, ref := range refs {
		if ref.size != 12 {
			return fmt.Errorf("network denylist provider %d: record length %d, want 12", n, ref.size)
		}
		record := data[ref.offset:]
		p := NetworkDenylistProvider{
			MCC:  binary.LittleEndian.Uint32(record),
			MNC:  binary.LittleEndian.Uint32(record[4:]),
			Type: NetworkDenylistType(binary.LittleEndian.Uint32(record[8:])),
		}
		if err := p.validate(); err != nil {
			return fmt.Errorf("network denylist provider %d: %w", n, err)
		}
		providers[n] = p
	}
	*i = NetworkDenylistInfo{State: state, Providers: providers}
	return nil
}

// NetworkDenylist queries the modem's SIM and network provider denylists.
func (c *Client) NetworkDenylist(ctx context.Context) (NetworkDenylistInfo, error) {
	return c.networkDenylist(ctx, CommandTypeQuery, nil)
}

// SetNetworkDenylist replaces both persistent provider lists. An empty list clears both.
func (c *Client) SetNetworkDenylist(ctx context.Context, providers []NetworkDenylistProvider) (NetworkDenylistInfo, error) {
	data, err := (NetworkDenylistInfo{Providers: providers}).MarshalBinary()
	if err != nil {
		return NetworkDenylistInfo{}, err
	}
	return c.networkDenylist(ctx, CommandTypeSet, data)
}

func (c *Client) networkDenylist(ctx context.Context, kind CommandType, data []byte) (NetworkDenylistInfo, error) {
	var info NetworkDenylistInfo
	request := &Request{
		MessageType:   MessageTypeCommand,
		TransactionID: c.nextTransactionID(),
		Timeout:       mbimCIDResponseTimeout,
		Command:       command(ServiceMSBasicConnectExtensions, CIDMSNetworkDenylist, kind, data),
		Response:      &info,
	}
	if err := c.transmit(ctx, request); err != nil {
		return NetworkDenylistInfo{}, fmt.Errorf("MBIM network denylist: %w", err)
	}
	return info, nil
}

// WatchNetworkDenylistResults decodes changes in denylist state and reports receiver errors.
func (c *Client) WatchNetworkDenylistResults(ctx context.Context) (<-chan WatchResult[NetworkDenylistInfo], error) {
	indications, err := c.WatchIndicationResults(ctx, ServiceMSBasicConnectExtensions, CIDMSNetworkDenylist)
	if err != nil {
		return nil, err
	}
	return watchDecoded(ctx, indications, "watching MBIM network denylist", func(data []byte) (NetworkDenylistInfo, error) {
		var info NetworkDenylistInfo
		err := info.UnmarshalBinary(data)
		return info, err
	}), nil
}
