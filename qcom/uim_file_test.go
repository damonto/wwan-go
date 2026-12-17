package qcom

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/damonto/wwan-go/qcom/idl/uim"
	"github.com/damonto/wwan-go/qcom/tlv"
)

func TestWriteRecord(t *testing.T) {
	tests := []struct {
		name string
		req  RecordWrite
	}{
		{
			name: "USIM MSISDN record",
			req: RecordWrite{
				File: File{
					Session: uim.SessionTypePrimaryGW,
					Path:    []byte{0x3F, 0x00, 0x7F, 0xFF, 0x6F, 0x40},
				},
				Record: 1,
				Data:   []byte{0xFF, 0x07, 0x91, 0x68, 0x31, 0x08, 0x10, 0x83, 0x00, 0xF8, 0xFF, 0xFF},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &fakeTransport{
				t: t,
				calls: []transportCall{{
					check: func(req Request) {
						if req.Service != uim.Service || req.MessageID != uim.MessageWriteRecord {
							t.Fatalf("request = service 0x%02X message 0x%04X", req.Service, req.MessageID)
						}
						assertTLV(t, req.TLVs, 0x01, []byte{byte(tt.req.File.Session), 0x00})
						assertTLV(t, req.TLVs, 0x02, []byte{0x40, 0x6F, 0x04, 0x00, 0x3F, 0xFF, 0x7F})

						value, ok := tlv.Value(req.TLVs, 0x03)
						if !ok {
							t.Fatal("write record TLV missing")
						}
						want := []byte{0x01, 0x00, byte(len(tt.req.Data)), 0x00}
						want = append(want, tt.req.Data...)
						if !bytes.Equal(value, want) {
							t.Fatalf("write record TLV = % X, want % X", value, want)
						}
					},
					resp: successResponse(uim.MessageWriteRecord, tlv.Bytes(0x10, []byte{0x90, 0x00})),
				}},
			}
			reader := &Client{transport: transport, slot: 1, clientIDs: map[ServiceType]uint8{uim.Service: 7}}

			if err := reader.WriteRecord(context.Background(), tt.req); err != nil {
				t.Fatalf("WriteRecord() error = %v", err)
			}
		})
	}
}

func TestCardErrorRejectsMalformedResult(t *testing.T) {
	tests := []struct {
		name  string
		value []byte
	}{
		{name: "truncated", value: []byte{0x90}},
		{name: "trailing byte", value: []byte{0x90, 0x00, 0x00}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var resp uim.WriteRecordResponse
			err := resp.UnmarshalTLVs(withResultTLV(tlv.TLVs{tlv.Bytes(0x10, tt.value)}))
			if err == nil {
				t.Fatal("cardError() error = nil, want non-nil")
			}
		})
	}
}

func TestWriteTransparent(t *testing.T) {
	tests := []struct {
		name string
		req  TransparentWrite
	}{
		{
			name: "USIM transparent EF",
			req: TransparentWrite{
				File:   File{Session: uim.SessionTypePrimaryGW, Path: []byte{0x3F, 0x00, 0x7F, 0xFF, 0x6F, 0x07}},
				Offset: 2,
				Data:   []byte{0x11, 0x22, 0x33},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &fakeTransport{t: t, calls: []transportCall{{
				check: func(req Request) {
					if req.Service != uim.Service || req.MessageID != uim.MessageWriteTransparent {
						t.Fatalf("request = service 0x%02X message 0x%04X", req.Service, req.MessageID)
					}
					assertTLV(t, req.TLVs, 0x01, []byte{byte(tt.req.File.Session), 0})
					assertTLV(t, req.TLVs, 0x02, []byte{0x07, 0x6F, 0x04, 0x00, 0x3F, 0xFF, 0x7F})
					assertTLV(t, req.TLVs, 0x03, []byte{2, 0, 3, 0, 0x11, 0x22, 0x33})
				},
				resp: successResponse(uim.MessageWriteTransparent, tlv.Bytes(0x10, []byte{0x90, 0x00})),
			}}}
			client := &Client{transport: transport, clientIDs: map[ServiceType]uint8{uim.Service: 7}}
			if err := client.WriteTransparent(context.Background(), tt.req); err != nil {
				t.Fatalf("WriteTransparent() error = %v", err)
			}
		})
	}
}

func TestWriteRecordValidation(t *testing.T) {
	tests := []struct {
		name    string
		req     RecordWrite
		wantErr string
	}{
		{
			name: "zero record",
			req: RecordWrite{
				File: File{Path: []byte{0x6F, 0x40}},
			},
			wantErr: "record number is zero",
		},
		{
			name: "content too long",
			req: RecordWrite{
				File:   File{Path: []byte{0x6F, 0x40}},
				Record: 1,
				Data:   bytes.Repeat([]byte{0xFF}, uim.ContentRecordMax+1),
			},
			wantErr: "exceeds QMI UIM limit",
		},
		{
			name: "invalid path",
			req: RecordWrite{
				File:   File{Path: []byte{0x6F}},
				Record: 1,
			},
			wantErr: "path length must be an even number of bytes",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reader := &Client{transport: &fakeTransport{t: t}, slot: 1, clientIDs: map[ServiceType]uint8{uim.Service: 7}}
			err := reader.WriteRecord(context.Background(), tt.req)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("WriteRecord() error = %v, want text %q", err, tt.wantErr)
			}
		})
	}
}

func TestWriteRecordRejectsResponseIndication(t *testing.T) {
	tests := []struct {
		name string
		tlvs tlv.TLVs
	}{
		{
			name: "indication token",
			tlvs: tlv.TLVs{tlv.Uint(0x11, uint32(7))},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reader := &Client{
				transport: &fakeTransport{t: t, calls: []transportCall{{
					resp: successResponse(uim.MessageWriteRecord, tt.tlvs...),
				}}},
				slot:      1,
				clientIDs: map[ServiceType]uint8{uim.Service: 7},
			}

			err := reader.WriteRecord(context.Background(), RecordWrite{
				File:   File{Path: []byte{0x6F, 0x40}},
				Record: 1,
			})
			if err == nil || !strings.Contains(err.Error(), "response indication is not supported") {
				t.Fatalf("WriteRecord() error = %v, want indication error", err)
			}
		})
	}
}

func TestUIMReadExtensions(t *testing.T) {
	tests := []struct {
		name  string
		call  func(*testing.T, *Client)
		check func(*testing.T, Request)
		resp  Response
	}{
		{
			name: "encrypted transparent data",
			call: func(t *testing.T, client *Client) {
				got, err := client.ReadTransparentResult(context.Background(), TransparentRead{
					File:        File{Path: []byte{0x6F, 0x07}},
					Length:      2,
					EncryptData: true,
				})
				if err != nil {
					t.Fatalf("ReadTransparentResult() error = %v", err)
				}
				if !bytes.Equal(got.Data, []byte{0xAA, 0xBB}) || !got.EncryptedKnown || !got.Encrypted {
					t.Fatalf("ReadTransparentResult() = %+v", got)
				}
			},
			check: func(t *testing.T, req Request) {
				assertTLV(t, req.TLVs, 0x11, []byte{1})
			},
			resp: successResponse(
				uim.MessageReadTransparent,
				tlv.Bytes(0x11, encodeLengthPrefixed([]byte{0xAA, 0xBB})),
				tlv.Bytes(0x13, []byte{1}),
			),
		},
		{
			name: "record range",
			call: func(t *testing.T, client *Client) {
				got, err := client.ReadRecords(context.Background(), RecordRead{
					File:       File{Path: []byte{0x6F, 0x40}},
					Record:     2,
					LastRecord: 4,
					Length:     2,
				})
				if err != nil {
					t.Fatalf("ReadRecords() error = %v", err)
				}
				want := [][]byte{{1, 2}, {3, 4}, {5, 6}}
				if len(got) != len(want) {
					t.Fatalf("ReadRecords() count = %d, want %d", len(got), len(want))
				}
				for i := range want {
					if !bytes.Equal(got[i], want[i]) {
						t.Fatalf("ReadRecords()[%d] = % X, want % X", i, got[i], want[i])
					}
				}
			},
			check: func(t *testing.T, req Request) {
				assertTLV(t, req.TLVs, 0x10, []byte{4, 0})
			},
			resp: successResponse(
				uim.MessageReadRecord,
				tlv.Bytes(0x11, encodeLengthPrefixed([]byte{1, 2})),
				tlv.Bytes(0x12, encodeLengthPrefixed([]byte{3, 4, 5, 6})),
			),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &fakeTransport{t: t, calls: []transportCall{{
				check: func(req Request) { tt.check(t, req) },
				resp:  tt.resp,
			}}}
			client := &Client{transport: transport, clientIDs: map[ServiceType]uint8{uim.Service: 7}}
			tt.call(t, client)
		})
	}
}

func TestRawFileAttributes(t *testing.T) {
	value := encodeFileAttributes(10, 0x2FE2, byte(uim.FileTypeTransparent), 0, 0, []byte{0x62, 0x00})
	value[9] = byte(uim.SecConditionSingleCond)
	value[10] = byte(uim.SecurityAttributePIN1 | uim.SecurityAttributeAdm)
	tests := []struct {
		name    string
		value   []byte
		wantErr bool
	}{
		{name: "security and raw data", value: value},
		{name: "trailing data", value: append(bytes.Clone(value), 0), wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var r uim.GetFileAttributesResponse
			err := r.UnmarshalTLVs(withResultTLV(tlv.TLVs{tlv.Bytes(0x11, tt.value)}))
			got := r.FileAttributes
			if (err != nil) != tt.wantErr {
				t.Fatalf("UnmarshalBinary() error = %v, wantErr %t", err, tt.wantErr)
			}
			if err != nil {
				return
			}
			if got.FileID != 0x2FE2 || got.SecRead != 4 || got.SecReadMask != 9 {
				t.Fatalf("attributes = %+v", got)
			}
			if !bytes.Equal(got.RawValue, []byte{0x62, 0x00}) {
				t.Fatalf("raw = % X", got.RawValue)
			}
		})
	}
}

func TestReadRecordLength(t *testing.T) {
	for _, tc := range []struct {
		name string
		typ  uim.FileType
		size uint16
	}{
		{"linear inferred", uim.FileTypeLinearFixed, 0},
		{"cyclic explicit", uim.FileTypeCyclic, 2},
		{"cyclic inferred", uim.FileTypeCyclic, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			attrs := encodeFileAttributes(6, 0x6f44, byte(tc.typ), 2, 3, nil)
			tr := &fakeTransport{t: t}
			if tc.size == 0 {
				tr.calls = append(tr.calls, transportCall{resp: successResponse(uim.MessageGetFileAttributes, tlv.Bytes(0x11, attrs))})
			}
			tr.calls = append(tr.calls, transportCall{check: func(req Request) {
				if req.MessageID != uim.MessageReadRecord {
					t.Fatalf("got message %x, want ReadRecord", req.MessageID)
				}
				assertTLV(t, req.TLVs, 0x03, []byte{1, 0, 2, 0})
			}, resp: successResponse(uim.MessageReadRecord, tlv.Bytes(0x11, []byte{2, 0, 0xaa, 0xbb}))})
			c := &Client{transport: tr, clientIDs: map[ServiceType]uint8{uim.Service: 7}}
			data, err := c.ReadRecord(t.Context(), RecordRead{File: File{Path: []byte{0x6f, 0x44}}, Record: 1, Length: tc.size})
			if err != nil {
				t.Fatalf("after %d requests: %v", tr.callCount(), err)
			}
			if !bytes.Equal(data, []byte{0xaa, 0xbb}) {
				t.Errorf("record = % X", data)
			}
		})
	}
}

func TestPutSessionValueAIDLimit(t *testing.T) {
	tests := []struct {
		name    string
		aid     []byte
		wantErr bool
	}{
		{
			name: "maximum AID",
			aid:  bytes.Repeat([]byte{0xA0}, uim.AIDMax),
		},
		{
			name:    "AID too long",
			aid:     bytes.Repeat([]byte{0xA0}, uim.AIDMax+1),
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fields, err := refreshOKTLVs(uim.SessionTypeCardOnSlot1, tt.aid, true)
			got, _ := tlv.Value(fields, 1)
			if (err != nil) != tt.wantErr {
				t.Fatalf("putSessionValue() error = %v, wantErr %t", err, tt.wantErr)
			}
			if err != nil {
				return
			}
			if len(got) != 2+len(tt.aid) || got[0] != byte(uim.SessionTypeCardOnSlot1) || got[1] != byte(len(tt.aid)) {
				t.Fatalf("putSessionValue() = % X", got)
			}
		})
	}
}

func TestPutFileValuePathLimit(t *testing.T) {
	tests := []struct {
		name           string
		directoryBytes int
		wantErr        bool
	}{
		{
			name:           "maximum path",
			directoryBytes: uim.PathMax,
		},
		{
			name:           "path too long",
			directoryBytes: uim.PathMax + 2,
			wantErr:        true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := bytes.Repeat([]byte{0x3F, 0x00}, tt.directoryBytes/2)
			path = append(path, 0x6F, 0x07)
			session, id, err := uimReadTarget(File{Path: path})
			if err != nil {
				t.Fatal(err)
			}
			fields, err := (&uim.GetFileAttributesRequest{SessionInformation: session, FileID: id}).MarshalTLVs()
			got, _ := tlv.Value(fields, 2)
			if (err != nil) != tt.wantErr {
				t.Fatalf("putFileValue() error = %v, wantErr %t", err, tt.wantErr)
			}
			if err != nil {
				return
			}
			if len(got) != 3+tt.directoryBytes || got[2] != byte(tt.directoryBytes) {
				t.Fatalf("putFileValue() = % X", got)
			}
		})
	}
}
