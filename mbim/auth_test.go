package mbim

import (
	"bytes"
	"errors"
	"testing"
)

func TestAKASyncFailureUsesOnlyAUTS(t *testing.T) {
	// The success-only fields may contain unspecified values on sync failure.
	data := bytes.Repeat([]byte{0xff}, 66)
	for _, tc := range []struct {
		name    string
		cid     uint32
		request *Request
	}{
		{"AKA", CIDAuthAKA, (&AuthAKARequest{}).Request()},
		{"AKA prime", CIDAuthAKAP, (&AuthAKAPRequest{}).Request()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			frame := mbimCommandDoneStatus(1, ServiceAuth, tc.cid, StatusAuthSyncFailure, data)
			if err := tc.request.unmarshalResponse(frame); !errors.Is(err, StatusAuthSyncFailure) {
				t.Fatal(err)
			}
			var auts []byte
			switch r := tc.request.Response.(type) {
			case *AuthAKAResponse:
				auts = r.AUTS
			case *AuthAKAPResponse:
				auts = r.AUTS
			}
			if !bytes.Equal(auts, data[52:]) {
				t.Fatalf("AUTS = %x", auts)
			}
			if err := tc.request.Response.UnmarshalBinary(data); err == nil {
				t.Fatal("accepted an invalid RES length in a success response")
			}
		})
	}
}
