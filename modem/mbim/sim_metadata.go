package mbim

import (
	"context"

	wwansim "github.com/damonto/wwan-go/sim"
	simcard "github.com/damonto/wwan-go/sim/card"
)

type simFileMetadata struct {
	OperatorID   string
	OperatorName string
	GID1         string
	SPN          string
}

type nonClosingSIMReader struct{ simcard.Reader }

func (nonClosingSIMReader) Close() error { return nil }

func (b *Backend) simMetadata(ctx context.Context, iccid string) simFileMetadata {
	b.metadataMu.Lock()
	defer b.metadataMu.Unlock()
	if iccid != "" && b.metadataKey == iccid {
		return b.metadata
	}
	metadata := simFileMetadata{}
	reader, err := wwansim.NewMBIM(b.client)
	if err != nil {
		return metadata
	}
	card, err := wwansim.New(ctx, nonClosingSIMReader{Reader: reader}, nil)
	if err != nil {
		return metadata
	}
	metadata.OperatorID = card.MCC() + card.MNC()
	metadata.OperatorName = card.SPN()
	metadata.GID1 = card.GID1()
	metadata.SPN = card.SPN()
	_ = card.Close() // Metadata has been read; cleanup cannot change the result.
	b.metadataKey = iccid
	b.metadata = metadata
	return metadata
}
