package qcom

import (
	"context"
	"testing"

	"github.com/damonto/wwan-go/qcom/idl/dms"
)

func TestDMSDeleteStoredImageRequest(t *testing.T) {
	var uniqueID [16]byte
	for i := range uniqueID {
		uniqueID[i] = byte(i)
	}
	tests := []struct {
		name    string
		image   dms.DeleteStoredImageRequestImageDetailsType
		want    []byte
		wantErr bool
	}{
		{
			name:  "modem image",
			image: dms.DeleteStoredImageRequestImageDetailsType{Type: dms.FirmwareImageTypeModem, UniqueID: uniqueID, BuildID: "build"},
			want:  append(append([]byte{byte(dms.FirmwareImageTypeModem)}, uniqueID[:]...), 5, 'b', 'u', 'i', 'l', 'd'),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request, err := NewRequest(&dms.DeleteStoredImageRequest{ImageDetails: tt.image})
			if tt.wantErr {
				if err == nil {
					t.Fatal("Request() error = nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("Request() error = %v", err)
			}
			if request.Service != dms.Service || request.MessageID != dms.MessageDeleteStoredImage {
				t.Fatalf("Request() = %+v", request)
			}
			assertTLV(t, request.TLVs, 1, tt.want)
		})
	}
}

func TestClientDeleteStoredImage(t *testing.T) {
	var uniqueID [16]byte
	uniqueID[0] = 0xAA
	image := dms.DeleteStoredImageRequestImageDetailsType{Type: dms.FirmwareImageTypePRI, UniqueID: uniqueID, BuildID: "pri"}
	tests := []struct {
		name string
		resp Response
	}{
		{name: "success", resp: successResponse(dms.MessageDeleteStoredImage)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &fakeTransport{t: t, calls: []transportCall{{
				check: func(req Request) {
					if req.Service != dms.Service || req.ClientID != 7 || req.MessageID != dms.MessageDeleteStoredImage {
						t.Fatalf("request = %+v", req)
					}
				},
				resp: tt.resp,
			}}}
			client := &Client{transport: transport, clientIDs: map[ServiceType]uint8{dms.Service: 7}}
			if _, err := Call(context.Background(), client, &dms.DeleteStoredImageRequest{ImageDetails: image}); err != nil {
				t.Fatalf("DeleteStoredImage() error = %v", err)
			}
		})
	}
}
