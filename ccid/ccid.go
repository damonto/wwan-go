package ccid

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/telesma-app/pcsc"
)

var (
	ErrReaderNotFound = errors.New("reader not found")
	// ErrServiceUnavailable indicates that the platform PC/SC service cannot be used.
	ErrServiceUnavailable = errors.New("PC/SC service unavailable")
)

// Reader is an open PC/SC connection to a smart card.
type Reader struct {
	card      *pcsc.Card
	exclusive bool
}

// ListReaders reports the names currently registered with PC/SC.
func ListReaders(ctx context.Context) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("listing readers: %w", err)
	}
	var readers []string
	for reader, err := range pcsc.Enumerate() {
		if err != nil {
			return nil, fmt.Errorf("listing readers: %w", backendError(err))
		}
		readers = append(readers, reader.Name)
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("listing readers: %w", err)
	}
	return readers, nil
}

// Open connects to a reader in shared mode using T=0.
func Open(ctx context.Context, readerName string) (*Reader, error) {
	return open(ctx, readerName, pcsc.ShareModeShared)
}

// OpenExclusive connects to a reader in exclusive mode using T=0.
func OpenExclusive(ctx context.Context, readerName string) (*Reader, error) {
	return open(ctx, readerName, pcsc.ShareModeExclusive)
}

func open(ctx context.Context, readerName string, mode pcsc.ShareMode) (*Reader, error) {
	readerName = strings.TrimSpace(readerName)
	if readerName == "" {
		return nil, errors.New("opening reader: reader name is empty")
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("opening reader: %w", err)
	}
	card, err := pcsc.Open(readerName, pcsc.WithShareMode(mode), pcsc.WithPreferredProtocols(pcsc.ProtocolT0))
	if err != nil {
		return nil, fmt.Errorf("opening reader %q: %w", readerName, backendError(err))
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("opening reader %q: %w", readerName, errors.Join(err, backendError(card.Close())))
	}
	return &Reader{card: card, exclusive: mode == pcsc.ShareModeExclusive}, nil
}

// Close releases the card and its PC/SC context.
func (r *Reader) Close() error {
	return backendError(r.card.Close())
}

// Transmit sends one APDU and returns the response including its status words.
func (r *Reader) Transmit(ctx context.Context, request []byte) ([]byte, error) {
	response, err := r.card.Transmit(ctx, request)
	if err != nil {
		return nil, fmt.Errorf("transmitting APDU: %w", backendError(err))
	}
	return response, nil
}

// ResetExclusive resets the card through the existing exclusive connection.
func (r *Reader) ResetExclusive(ctx context.Context) error {
	if !r.exclusive {
		return errors.New("card reset requires exclusive PC/SC ownership")
	}
	_, err := r.card.Reconnect(ctx, pcsc.ShareModeExclusive, pcsc.ProtocolT0, pcsc.DispositionResetCard)
	if err != nil {
		return fmt.Errorf("resetting card: %w", backendError(err))
	}
	return nil
}

func backendError(err error) error {
	switch {
	case errors.Is(err, pcsc.ErrUnknownReader):
		return errors.Join(ErrReaderNotFound, err)
	case errors.Is(err, pcsc.ErrUnavailable), errors.Is(err, pcsc.ErrNoService), errors.Is(err, pcsc.ErrServiceStopped):
		return errors.Join(ErrServiceUnavailable, err)
	default:
		return err
	}
}
