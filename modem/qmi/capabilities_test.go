package qmi

import (
	"context"
	"reflect"
	"testing"

	"github.com/damonto/wwan-go/qcom"
	"github.com/damonto/wwan-go/qcom/tlv"
)

type capabilityTransport struct {
	requests []qcom.Request
}

func (t *capabilityTransport) Do(_ context.Context, req qcom.Request) (qcom.Response, error) {
	t.requests = append(t.requests, req)
	return qcom.Response{
		Service: req.Service, ClientID: req.ClientID, TransactionID: req.TransactionID, MessageID: req.MessageID,
		TLVs: tlv.TLVs{tlv.Bytes(0x02, []byte{0, 0, 0, 0})},
	}, nil
}

func (*capabilityTransport) ClientID(context.Context, qcom.ServiceType) (uint8, error) {
	return 7, nil
}

func (*capabilityTransport) Close() error { return nil }

func TestFeaturesFromVersions(t *testing.T) {
	tests := []struct {
		name     string
		services []qcom.ServiceVersion
		want     Feature
	}{
		{name: "none"},
		{
			name: "advertised services only",
			services: []qcom.ServiceVersion{
				{Service: qcom.ServiceDMS}, {Service: qcom.ServiceWDS}, {Service: qcom.ServiceWMS},
				{Service: qcom.ServiceVoice}, {Service: qcom.ServiceSAR}, {Service: qcom.ServiceNAS},
			},
			want: FeatureFirmwareUpdate | FeatureFacilityLocks | FeatureProfileManagement |
				FeatureInitialEPSBearer | FeatureSMS | FeatureUSSD | FeatureSAR |
				FeatureSignalThresholds | FeatureCellInfo,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := featuresFromVersions(tt.services); got != tt.want {
				t.Errorf("featuresFromVersions() = %#x, want %#x", got, tt.want)
			}
		})
	}
}

func TestSetCapabilities(t *testing.T) {
	tests := []struct {
		name         string
		technologies Technology
		wantErr      bool
		wantMessages []qcom.MessageID
	}{
		{
			name:         "sets a permanent preference then resets",
			technologies: TechnologyLTE | TechnologyNR5GSA,
			wantMessages: []qcom.MessageID{qcom.MessageNASSetSystemSelectionPreference, qcom.MessageDMSReset},
		},
		{name: "rejects empty capabilities", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := new(capabilityTransport)
			client, err := qcom.NewClient(transport)
			if err != nil {
				t.Fatalf("NewClient() error = %v", err)
			}
			backend := New(client, "/dev/test")
			err = backend.SetCapabilities(context.Background(), tt.technologies)
			if (err != nil) != tt.wantErr {
				t.Fatalf("SetCapabilities() error = %v, wantErr %t", err, tt.wantErr)
			}
			var messages []qcom.MessageID
			for _, request := range transport.requests {
				messages = append(messages, request.MessageID)
			}
			if !reflect.DeepEqual(messages, tt.wantMessages) {
				t.Errorf("SetCapabilities() messages = %v, want %v", messages, tt.wantMessages)
			}
			if !tt.wantErr {
				if _, ok := transport.requests[0].TLVs.Find(0x17); !ok {
					t.Error("SetCapabilities() omitted permanent change duration")
				}
			}
		})
	}
}
