package contract

import (
	"errors"
	"fmt"
)

// ErrNotSupported reports an operation unavailable in the selected protocol.
var ErrNotSupported = errors.New("operation is not supported")

// ErrClosed reports an operation on a closed modem or backend.
var ErrClosed = errors.New("modem is closed")

// MessageDecodeError reports a malformed SMS without implying a transport
// failure. Ref identifies a stored message; unknown storage means an unstored
// message. PDU retains an owned copy of the modem payload for diagnosis; QMI
// transfer-route payloads are TPDUs without an SMSC prefix.
type MessageDecodeError struct {
	Ref MessageRef
	PDU []byte
	Err error
}

func (e *MessageDecodeError) Error() string {
	if e.Ref.Storage == MessageStorageUnknown {
		return fmt.Sprintf("decoding unstored message: %v", e.Err)
	}
	return fmt.Sprintf("decoding message %d in storage %d: %v", e.Ref.ID, e.Ref.Storage, e.Err)
}

// Unwrap returns the PDU decoding error.
func (e *MessageDecodeError) Unwrap() error { return e.Err }

// MessageListError reports malformed records omitted from a decoded batch.
// ListMessages returns this error alongside usable messages. Error summarizes
// the first failure. Errors contains every malformed record's decoding error.
// Transport errors never use this type.
type MessageListError struct {
	Errors []*MessageDecodeError
}

func (e *MessageListError) Error() string {
	switch len(e.Errors) {
	case 0:
		return "decoding message list"
	case 1:
		return fmt.Sprint(e.Errors[0])
	default:
		return fmt.Sprintf("%v (and %d more)", e.Errors[0], len(e.Errors)-1)
	}
}

// Unwrap returns the individual decoding errors.
func (e *MessageListError) Unwrap() []error {
	errs := make([]error, len(e.Errors))
	for i, err := range e.Errors {
		errs[i] = err
	}
	return errs
}
