package mbim

import (
	"context"
	"math"

	mbimproto "github.com/damonto/wwan-go/mbim"
)

func (b *Backend) Signal(ctx context.Context) (Signal, error) {
	state, err := b.client.SignalState(ctx)
	if err != nil {
		return Signal{}, err
	}
	return signalFromState(state), nil
}

func signalFromState(state mbimproto.SignalStateInfo) Signal {
	result := Signal{}
	if state.RSSI <= 31 {
		rssi := -113 + float64(state.RSSI)*2
		result.Quality = uint8(math.Round(float64(state.RSSI) * 100 / 31))
		result.Radios = append(result.Radios, RadioSignal{RSSI: knownSignal(rssi)})
	}
	for _, value := range state.RsrpSnr {
		radio := RadioSignal{Technology: technologyFromDataClass(value.SystemType)}
		if value.RSRP <= 126 {
			radio.RSRP = knownSignal(float64(value.RSRP) - 156)
		}
		if value.SNR <= 128 {
			radio.SNR = knownSignal(float64(value.SNR)/2 - 23)
		}
		result.Radios = append(result.Radios, radio)
	}
	return result
}

func (b *Backend) SetSignalThresholds(ctx context.Context, thresholds SignalThresholds) error {
	seconds := uint32(0)
	if thresholds.Interval > 0 {
		seconds = uint32(max(1, math.Ceil(thresholds.Interval.Seconds())))
	}
	errorRateThreshold := uint32(99)
	if thresholds.ErrorRateThreshold {
		errorRateThreshold = 1
	}
	_, err := b.client.SetSignalState(ctx, mbimproto.SignalStateSet{SignalStrengthInterval: seconds, RSSIThreshold: thresholds.RSSIChangeDB, ErrorRateThreshold: errorRateThreshold})
	if err != nil {
		return err
	}
	return nil
}

func knownSignal(db float64) SignalValue { return SignalValue{DB: db, Known: true} }
