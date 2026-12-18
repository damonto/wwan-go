package mbim

import (
	"bytes"
	"context"
	"encoding/binary"
	"net"
	"slices"
	"testing"
	"time"
)

func TestNetworkDenylistCommandsAndIndications(t *testing.T) {
	providers := []NetworkDenylistProvider{
		{MCC: 310, MNC: 260, Type: NetworkDenylistSIM},
		{MCC: 1, MNC: 2, Type: NetworkDenylistNetwork},
	}
	setPayload := []byte{
		0, 0, 0, 0, 2, 0, 0, 0,
		24, 0, 0, 0, 12, 0, 0, 0, 36, 0, 0, 0, 12, 0, 0, 0,
		0x36, 1, 0, 0, 4, 1, 0, 0, 0, 0, 0, 0,
		1, 0, 0, 0, 2, 0, 0, 0, 1, 0, 0, 0,
	}
	response := bytes.Clone(setPayload)
	response[0] = 3
	conn, server := net.Pipe()
	defer conn.Close()
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	client := &Client{conn: conn}
	results, err := client.WatchNetworkDenylistResults(ctx)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		defer server.Close()
		for n, op := range []struct {
			kind        CommandType
			data, reply []byte
		}{
			{CommandTypeQuery, nil, response},
			{CommandTypeSet, setPayload, response},
			{CommandTypeSet, make([]byte, 8), make([]byte, 8)},
		} {
			tid := uint32(n + 1)
			if err := expectMBIMCommandWithService(server, tid, ServiceMSBasicConnectExtensions, 2, op.kind, op.data); err != nil {
				done <- err
				return
			}
			if _, err := server.Write(mbimCommandDone(tid, ServiceMSBasicConnectExtensions, 2, op.reply)); err != nil {
				done <- err
				return
			}
		}
		_, err := server.Write(mbimIndication(ServiceMSBasicConnectExtensions, 2, response))
		done <- err
	}()
	check := func(info NetworkDenylistInfo, err error) {
		t.Helper()
		if err != nil || info.State != NetworkDenylistSIMActuated|NetworkDenylistNetworkActuated || !slices.Equal(info.Providers, providers) {
			t.Fatalf("network denylist = %+v, %v", info, err)
		}
	}
	check(client.NetworkDenylist(ctx))
	check(client.SetNetworkDenylist(ctx, providers))
	empty, err := client.SetNetworkDenylist(ctx, nil)
	if err != nil || empty.State != 0 || len(empty.Providers) != 0 {
		t.Fatalf("clear = %+v, %v", empty, err)
	}
	select {
	case result := <-results:
		check(result.Value, result.Err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestNetworkDenylistMalformed(t *testing.T) {
	for _, tc := range []struct {
		name  string
		field int
		value uint32
	}{
		{"reserved state", 0, 4}, {"bad count", 4, 0xffffffff}, {"unaligned reference", 8, 17},
		{"short record", 12, 11}, {"invalid MCC", 16, 1000}, {"invalid MNC", 20, 1000},
		{"reserved list type", 24, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := []byte{0, 0, 0, 0, 1, 0, 0, 0, 16, 0, 0, 0, 12, 0, 0, 0, 1, 0, 0, 0, 2, 0, 0, 0, 1, 0, 0, 0}
			binary.LittleEndian.PutUint32(data[tc.field:], tc.value)
			var info NetworkDenylistInfo
			if info.UnmarshalBinary(data) == nil {
				t.Fatal("accepted malformed denylist")
			}
		})
	}
}
