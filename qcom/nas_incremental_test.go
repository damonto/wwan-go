package qcom

import (
	"bytes"
	"context"
	"encoding/binary"
	"testing"
	"time"

	"github.com/damonto/wwan-go/qcom/idl/nas"
	"github.com/damonto/wwan-go/qcom/tlv"
)

type boundNASScanTransport struct {
	nasIndicationTransport
}

func TestIncrementalNetworkScan(t *testing.T) {
	tests := []struct {
		name    string
		partial nas.ScanStatus
	}{
		{name: "partial then complete", partial: nas.ScanStatusPartial},
		{name: "periodic partial then complete", partial: nas.ScanStatusPartialPeriodic},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			scanType := nas.ScanTypePLMN
			transport := &boundNASScanTransport{
				nasIndicationTransport: nasIndicationTransport{
					fakeTransport: fakeTransport{
						t: t,
						calls: []transportCall{{
							check: func(req Request) {
								if req.Service != nas.Service || req.ClientID != 0 || req.MessageID != nas.MessagePerformIncrementalNetworkScan {
									t.Fatalf("request = %+v, want incremental NAS scan", req)
								}
								assertTLV(t, req.TLVs, 0x11, []byte{0, 0, 0, 0})
							},
							resp: successResponse(nas.MessagePerformIncrementalNetworkScan),
						}},
					},
				},
			}
			client := &Client{transport: transport}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			updates, err := client.IncrementalNetworkScan(ctx, nas.PerformIncrementalNetworkScanRequest{ScanType: &scanType})
			if err != nil {
				t.Fatalf("IncrementalNetworkScan() error = %v", err)
			}
			if transport.messageID != nas.MessagePerformIncrementalNetworkScan {
				t.Fatalf("Indications() message = 0x%04X, want incremental scan", transport.messageID)
			}

			networks := binary.LittleEndian.AppendUint16(nil, 1)
			networks = binary.LittleEndian.AppendUint16(networks, 460)
			networks = binary.LittleEndian.AppendUint16(networks, 1)
			networks = append(networks, byte(nas.NetworkStatusAvailable), byte(nas.RadioIfLTE), 0, 7)
			networks = append(networks, []byte("Carrier")...)
			transport.emit(Indication{Service: nas.Service, MessageID: nas.MessagePerformIncrementalNetworkScan, TLVs: tlv.TLVs{
				tlv.Uint(0x01, uint32(tt.partial)),
				tlv.Bytes(0x10, networks),
			}})
			transport.emit(Indication{Service: nas.Service, MessageID: nas.MessagePerformIncrementalNetworkScan, TLVs: tlv.TLVs{
				tlv.Uint(0x01, uint32(nas.ScanStatusComplete)),
			}})

			select {
			case update := <-updates:
				if update.ScanStatus != tt.partial ||
					len(optionalItems(update.NASNetworkScanInfo)) != 1 ||
					(*update.NASNetworkScanInfo)[0].NetworkDescription != "Carrier" {
					t.Fatalf("partial update = %+v", update)
				}
			case <-time.After(time.Second):
				t.Fatal("timed out waiting for partial scan update")
			}
			select {
			case update := <-updates:
				if update.ScanStatus != nas.ScanStatusComplete {
					t.Fatalf("terminal update = %+v", update)
				}
			case <-time.After(time.Second):
				t.Fatal("timed out waiting for terminal scan update")
			}
			select {
			case _, ok := <-updates:
				if ok {
					t.Fatal("updates channel is open after terminal status")
				}
			case <-time.After(time.Second):
				t.Fatal("timed out waiting for scan channel close")
			}
		})
	}
}

func TestIncrementalNetworkScanRejectsMalformedData(t *testing.T) {
	tests := []struct {
		name string
		fn   func() error
	}{
		{name: "scan type out of range", fn: func() error {
			scanType := nas.NwScanType(5)
			_, err := incrementalScanFields(&nas.PerformIncrementalNetworkScanRequest{ScanType: &scanType})
			return err
		}},
		{name: "status missing", fn: func() error {
			var update nas.PerformIncrementalNetworkScanIndication
			return update.UnmarshalTLVs(nil)
		}},
		{name: "status truncated", fn: func() error {
			var update nas.PerformIncrementalNetworkScanIndication
			return update.UnmarshalTLVs(tlv.TLVs{tlv.Bytes(0x01, []byte{0})})
		}},
		{name: "network truncated", fn: func() error {
			var update nas.PerformIncrementalNetworkScanIndication
			return update.UnmarshalTLVs(tlv.TLVs{
				tlv.Uint(0x01, uint32(nas.ScanStatusPartial)),
				tlv.Bytes(0x10, []byte{1, 0}),
			})
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.fn(); err == nil {
				t.Fatal("call() error = nil, want error")
			}
		})
	}
}

func TestIncrementalNetworkScanAbortsOnCancellation(t *testing.T) {
	tests := []struct {
		name   string
		wireID uint16
	}{
		{name: "context cancellation"}, {name: "shared QMUX transaction", wireID: 0x1234},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var targetTransactionID uint16
			scanResponse := successResponse(nas.MessagePerformIncrementalNetworkScan)
			scanResponse.TransactionID = tt.wireID
			transport := &boundNASScanTransport{
				nasIndicationTransport: nasIndicationTransport{
					fakeTransport: fakeTransport{
						t: t,
						calls: []transportCall{
							{
								check: func(req Request) {
									targetTransactionID = req.TransactionID
									if tt.wireID != 0 {
										targetTransactionID = tt.wireID
									}
								},
								resp: scanResponse,
							},
							{
								check: func(req Request) {
									if req.MessageID != nas.MessageAbort {
										t.Fatalf("MessageID = 0x%04X, want NAS Abort", req.MessageID)
									}
									assertTLV(t, req.TLVs, 0x01, binary.LittleEndian.AppendUint16(nil, targetTransactionID))
								},
								resp: successResponse(nas.MessageAbort),
							},
						},
					},
				},
			}
			client := &Client{transport: transport}
			ctx, cancel := context.WithCancel(context.Background())
			updates, err := client.IncrementalNetworkScan(ctx, nas.PerformIncrementalNetworkScanRequest{})
			if err != nil {
				t.Fatalf("IncrementalNetworkScan() error = %v", err)
			}
			cancel()
			select {
			case _, ok := <-updates:
				if ok {
					t.Fatal("updates channel remained open after cancellation")
				}
			case <-time.After(time.Second):
				t.Fatal("timed out waiting for scan cancellation")
			}
			transport.waitCalls(t, 2)
		})
	}
}

func TestIncrementalScanTypeWire(t *testing.T) {
	// NAS 0x112, nas_perform_incremental_network_scan_req_msg_data_v01.
	scan := nas.ScanTypeCellSearch
	fields, err := incrementalScanFields(&nas.PerformIncrementalNetworkScanRequest{ScanType: &scan})
	if err != nil {
		t.Fatal(err)
	}
	got, err := fields.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	want := []byte{0x11, 4, 0, 4, 0, 0, 0}
	if !bytes.Equal(got, want) {
		t.Errorf("CellSearch TLV = % X, want % X", got, want)
	}
}

func TestIncrementalScanFilters(t *testing.T) {
	config := nas.PerformIncrementalNetworkScanRequest{
		NetworkType: new(uint8(nas.NetworkTypeNR5GOnly | nas.NetworkTypeLTEOnly)),
		WCDMAARFCN:  &[]uint16{0x1234}, LTEARFCN: &[]uint32{0x12345},
		SearchPeriodicity: new(uint8(10)), MaxSearchTime: new(uint16(300)),
		IncrementalResults: new(uint8(0)), IncrementalResultsPeriodicity: new(uint8(7)),
		PreferredPLMNList: &[]nas.PLMNIDExtType{{MCC: 460, MNC: 1, MNCIncludesPCSDigit: 1}},
		NR5GBandPref:      &nas.NR5GBandPrefMaskType{Bits65To128: 1}, NR5GARFCN: &[]uint32{0x123456},
		LTEBandPrefExt: &nas.LTEBandPrefMaskExtType{Bits1To64: 1}, SearchPeriodicityExt: new(uint16(256)),
	}
	fields, err := incrementalScanFields(&config)
	if err != nil {
		t.Fatal(err)
	}
	assertTLV(t, fields, 0x10, []byte{0x14})
	assertTLV(t, fields, 0x15, []byte{1, 0x34, 0x12})
	assertTLV(t, fields, 0x16, []byte{1, 0x45, 0x23, 1, 0})
	assertTLV(t, fields, 0x17, []byte{10})
	assertTLV(t, fields, 0x18, []byte{0x2c, 1})
	assertTLV(t, fields, 0x19, []byte{0})
	assertTLV(t, fields, 0x1a, []byte{7})
	assertTLV(t, fields, 0x1b, []byte{1, 0xcc, 1, 1, 0, 1})
	nr := make([]byte, 64)
	nr[8] = 1
	assertTLV(t, fields, 0x1c, nr)
	assertTLV(t, fields, 0x1d, []byte{1, 0x56, 0x34, 0x12, 0})
	assertTLV(t, fields, 0x1e, append([]byte{1}, make([]byte, 31)...))
	assertTLV(t, fields, 0x1f, []byte{0, 1})
	for name, bad := range map[string]nas.PerformIncrementalNetworkScanRequest{
		"channels":          {NR5GARFCN: new(make([]uint32, 11))},
		"plmns":             {PreferredPLMNList: new(make([]nas.PLMNIDExtType, 41))},
		"mcc":               {PreferredPLMNList: &[]nas.PLMNIDExtType{{MCC: 1000}}},
		"regular time":      {MaxSearchTime: new(uint16(255))},
		"extended override": {SearchPeriodicity: new(uint8(1)), SearchPeriodicityExt: new(uint16(0)), MaxSearchTime: new(uint16(300))},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := incrementalScanFields(&bad); err == nil {
				t.Fatal("invalid config accepted")
			}
		})
	}
}

func TestIncrementalScanDetails(t *testing.T) {
	fields := tlv.TLVs{
		tlv.Uint(1, uint32(1)), tlv.Bytes(0x10, []byte{1, 0, 0xcc, 1, 1, 0, 0, 8, 0, 0}),
		tlv.Bytes(0x11, []byte{1, 0xcc, 1, 1, 0, 2, 0, 0, 0, 3, 0, 0, 0, 1, 0x2d, 0x4e}),
		tlv.Bytes(0x12, []byte{1, 3, 0, 0, 0}), tlv.Bytes(0x13, []byte{1, 0, 0, 0, 0}),
		tlv.Bytes(0x14, []byte{1, 0x9c, 0xff, 0xff, 0xff}), tlv.Bytes(0x15, []byte{1, 0}),
	}
	var update nas.PerformIncrementalNetworkScanIndication
	if err := update.UnmarshalTLVs(fields); err != nil {
		t.Fatal(err)
	}
	if err := validateIncrementalScan(&update); err != nil {
		t.Fatal(err)
	}
	if (*update.NwNameSource)[0] != 3 ||
		(*update.SignalQuality)[0] != nas.SysSignalQualityLow ||
		(*update.SignalStrength)[0] != -100 ||
		(*update.SIB2UprLayerIndValue)[0] != 0 {
		t.Fatalf("update=%+v", update)
	}
	if g := (*update.CSGInfo)[0]; g.CSGListCAT != 2 || g.CSGInfo.ID != 3 || g.CSGInfo.Name[0] != 0x4e2d {
		t.Fatalf("group=%+v", g)
	}
	for name, field := range map[string]tlv.TLV{
		"truncated group": tlv.Bytes(0x11, []byte{1}), "group count": tlv.Bytes(0x11, []byte{41}),
		"signal count": tlv.Bytes(0x13, []byte{0}), "strength length": tlv.Bytes(0x14, []byte{1, 1}),
		"empty sib": tlv.Bytes(0x15, nil),
	} {
		t.Run(name, func(t *testing.T) {
			var u nas.PerformIncrementalNetworkScanIndication
			if err := u.UnmarshalTLVs(tlv.TLVs{fields[0], fields[1], field}); err == nil && validateIncrementalScan(&u) == nil {
				t.Fatal("invalid scan accepted")
			}
		})
	}
}

func TestIncrementalNetworkScanCloseWithFullOutput(t *testing.T) {
	tr := &boundNASScanTransport{}
	tr.t = t
	tr.calls = []transportCall{{resp: successResponse(nas.MessagePerformIncrementalNetworkScan)}}
	c, err := NewClient(tr)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	updates, err := c.IncrementalNetworkScan(ctx, nas.PerformIncrementalNetworkScanRequest{})
	if err != nil {
		t.Fatal(err)
	}
	// Fill both queues and force the forwarding goroutine to hold one
	// extra update. The subscription must be canceled without draining updates.
	ind := Indication{Service: nas.Service, MessageID: nas.MessagePerformIncrementalNetworkScan,
		TLVs: tlv.TLVs{tlv.Uint(1, uint32(nas.ScanStatusPartial))}}
	for range cap(updates) + cap(tr.indications) + 1 {
		select {
		case tr.indications <- ind:
		case <-time.After(time.Second):
			t.Fatal("scan did not start forwarding")
		}
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	for {
		select {
		case _, ok := <-tr.indications:
			if !ok {
				return
			}
		case <-time.After(time.Second):
			t.Fatal("subscription was not canceled by Client.Close")
		}
	}
}

func TestIncrementalScanEmptyFilters(t *testing.T) {
	config := nas.PerformIncrementalNetworkScanRequest{
		WCDMAARFCN: &[]uint16{}, NR5GARFCN: &[]uint32{}, PreferredPLMNList: &[]nas.PLMNIDExtType{},
	}
	values, err := incrementalScanFields(&config)
	if err != nil {
		t.Fatal(err)
	}
	if len(values) != 3 {
		t.Fatalf("expected three empty filters, got %+v", values)
	}
	for _, tag := range []byte{0x15, 0x1b, 0x1d} {
		assertTLV(t, values, tag, []byte{0})
	}
}

func (t *boundNASScanTransport) QMIService() ServiceType {
	return nas.Service
}
