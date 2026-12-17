// Package idl describes typed QMI messages defined by Qualcomm service tables.
// Use the generated subpackage for the target service. Optional TLVs are
// pointers, including pointers to slices so present empty arrays are distinct
// from absent fields. Numeric enums and masks retain their wire widths.
package idl

import "github.com/damonto/wwan-go/qcom/tlv"

// TLVCodec encodes and decodes a QMI message body.
type TLVCodec interface {
	MarshalTLVs() (tlv.TLVs, error)
	UnmarshalTLVs(tlv.TLVs) error
}
