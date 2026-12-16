package modem

import "context"

func (m *Modem) FirmwareUpdateInfo(ctx context.Context) (FirmwareUpdateInfo, error) {
	b, err := m.currentBackend()
	if err != nil {
		return FirmwareUpdateInfo{}, err
	}
	return b.FirmwareUpdateInfo(ctx)
}
