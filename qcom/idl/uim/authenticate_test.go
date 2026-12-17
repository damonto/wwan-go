package uim_test

import (
	"bytes"
	"testing"

	"github.com/damonto/wwan-go/qcom/idl/uim"
	"github.com/damonto/wwan-go/qcom/tlv"
)

func TestAuthenticateChallenge(t *testing.T) {
	req := uim.AuthenticateRequest{
		AuthenticationData: uim.AuthenticationDataType{
			Context: uim.AuthContext3gSec,
			Data:    []byte{1, 0xaa, 1, 0xbb},
		},
	}
	values, err := req.MarshalTLVs()
	if err != nil {
		t.Fatal(err)
	}
	if b, ok := tlv.Value(values, 2); !ok || !bytes.Equal(b, []byte{3, 4, 0, 1, 0xaa, 1, 0xbb}) {
		t.Fatalf("challenge = %x", b)
	}
	var decoded uim.AuthenticateRequest
	if err := decoded.UnmarshalTLVs(values); err != nil {
		t.Fatal(err)
	}
	b, _ := tlv.Value(values, 2)
	b[4] = 0
	if !bytes.Equal(decoded.AuthenticationData.Data, req.AuthenticationData.Data) {
		t.Fatal("challenge aliases receive buffer")
	}
	if err := decoded.UnmarshalTLVs(tlv.TLVs{tlv.Bytes(1, []byte{0, 0}), tlv.Bytes(2, []byte{3, 4, 0, 1})}); err == nil {
		t.Fatal("accepted truncated challenge")
	}
}
