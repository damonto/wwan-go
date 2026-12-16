package qmi

import (
	"context"

	wwansim "github.com/damonto/wwan-go/sim"
	simcard "github.com/damonto/wwan-go/sim/card"
)

type nonClosingSIMReader struct{ simcard.Reader }

func (nonClosingSIMReader) Close() error { return nil }

func (b *Backend) simMetadata(ctx context.Context, iccid string) SIMInfo {
	if metadata, ok := b.cachedSIMMetadata(iccid); ok {
		return metadata
	}
	if err := b.lockMetadata(ctx); err != nil {
		return SIMInfo{}
	}
	defer b.unlockMetadata()
	if metadata, ok := b.cachedSIMMetadata(iccid); ok {
		return metadata
	}

	metadata := SIMInfo{}
	reader, err := wwansim.NewQCOM(b.client)
	if err == nil {
		card, cardErr := wwansim.New(ctx, nonClosingSIMReader{Reader: reader}, nil)
		if cardErr == nil {
			metadata.ICCID = card.ICCID()
			metadata.IMSI = card.IMSI()
			metadata.OperatorID = card.MCC() + card.MNC()
			metadata.OperatorName = card.SPN()
			metadata.GID1 = card.GID1()
			metadata.SPN = card.SPN()
			_ = card.Close() // Metadata has been read; cleanup cannot change the result.
		}
	}
	if metadata.ICCID == "" || metadata.ICCID != iccid {
		return SIMInfo{}
	}
	b.metadataMu.Lock()
	b.metadataKey = iccid
	b.metadata = metadata
	b.metadataMu.Unlock()
	return metadata
}

func (b *Backend) lockMetadata(ctx context.Context) error {
	b.metadataLoadOnce.Do(func() {
		b.metadataLoad = make(chan struct{}, 1)
		b.metadataLoad <- struct{}{}
	})
	select {
	case <-b.metadataLoad:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (b *Backend) unlockMetadata() {
	b.metadataLoad <- struct{}{}
}

func (b *Backend) cachedSIMMetadata(iccid string) (SIMInfo, bool) {
	if iccid == "" {
		return SIMInfo{}, false
	}
	b.metadataMu.RLock()
	defer b.metadataMu.RUnlock()
	if b.metadataKey != iccid {
		return SIMInfo{}, false
	}
	return b.metadata, true
}

func applySIMMetadata(result *SIMInfo, metadata SIMInfo) {
	mergeSIMIdentity(result, metadata)
	result.OperatorID = metadata.OperatorID
	result.OperatorName = metadata.OperatorName
	result.GID1 = metadata.GID1
	result.SPN = metadata.SPN
}

func mergeSIMIdentity(result *SIMInfo, metadata SIMInfo) {
	if result.ICCID == "" {
		result.ICCID = metadata.ICCID
	}
	if result.IMSI == "" {
		result.IMSI = metadata.IMSI
	}
}
