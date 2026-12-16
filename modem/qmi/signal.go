package qmi

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/damonto/wwan-go/qcom"
)

func (b *Backend) Signal(ctx context.Context) (Signal, error) {
	info, err := b.client.SignalInfo(ctx)
	if isRadioUnavailable(err) {
		return Signal{}, nil
	}
	if err != nil {
		return Signal{}, err
	}
	return signalFromInfo(info), nil
}

func signalFromInfo(info qcom.NASSignalInfo) Signal {
	result := Signal{}
	if info.GSMKnown {
		result.Radios = append(result.Radios, RadioSignal{Technology: TechnologyGSM, RSSI: knownSignal(float64(info.GSM))})
	}
	if info.WCDMAKnown {
		radio := RadioSignal{Technology: TechnologyUMTS, RSSI: knownSignal(float64(info.WCDMA.RSSI)), ECIO: knownSignal(float64(info.WCDMA.ECIO) / 2)}
		if info.UMTSRSCPKnown {
			radio.RSCP = knownSignal(float64(info.UMTSRSCP))
		}
		result.Radios = append(result.Radios, radio)
	}
	if info.LTEKnown {
		result.Radios = append(result.Radios, RadioSignal{Technology: TechnologyLTE, RSSI: knownSignal(float64(info.LTE.RSSI)), RSRQ: knownSignal(float64(info.LTE.RSRQ)), RSRP: knownSignal(float64(info.LTE.RSRP)), SNR: knownSignal(float64(info.LTE.SNR) / 10)})
	}
	if info.NR5GKnown {
		radio := RadioSignal{Technology: TechnologyNR5GNSA | TechnologyNR5GSA, RSRP: knownSignal(float64(info.NR5G.RSRP)), SNR: knownSignal(float64(info.NR5G.SNR) / 10)}
		if info.NR5GRSRQKnown {
			radio.RSRQ = knownSignal(float64(info.NR5GRSRQ))
		}
		result.Radios = append(result.Radios, radio)
	}
	result.Quality = signalQuality(result.Radios)
	return result
}

func (b *Backend) SetSignalThresholds(ctx context.Context, thresholds SignalThresholds) error {
	if thresholds.ErrorRateThreshold {
		return ErrNotSupported
	}
	lteReport, nr5gReport, err := signalReportConfigs(thresholds.Interval)
	if err != nil {
		return fmt.Errorf("setting signal thresholds: %w", err)
	}
	deltaDB := thresholds.RSSIChangeDB
	if deltaDB == 0 {
		deltaDB = 5
	}
	if deltaDB > math.MaxUint16/10 {
		return fmt.Errorf("setting signal thresholds: RSSI delta %d dB is too large", deltaDB)
	}
	delta := uint16(deltaDB * 10)
	config := qcom.NASSignalThresholdConfig2{
		LTERSSI:    qcom.NASScaledSignalConfig{Delta: &delta},
		NR5GRSRP:   qcom.NASScaledSignalConfig{Delta: &delta},
		WCDMARSCP:  qcom.NASScaledSignalConfig{Delta: &delta},
		LTEReport:  lteReport,
		NR5GReport: nr5gReport,
	}
	if err := b.client.ConfigureSignalInfo2(ctx, config); err == nil {
		return nil
	} else if !isSignalV2Unsupported(err) {
		return err
	}

	legacy := make([]int8, 0, 16)
	for value := int32(-110); value <= -30 && len(legacy) < cap(legacy); value += int32(deltaDB) {
		legacy = append(legacy, int8(value))
	}
	if err := b.client.ConfigureSignalInfo(ctx, qcom.NASSignalThresholdConfig{RSSI: legacy, LTEReport: lteReport}); err != nil {
		return err
	}
	return nil
}

func signalReportConfigs(interval time.Duration) (*qcom.NASLTESignalReportConfig, *qcom.NASNR5GSignalReportConfig, error) {
	if interval == 0 {
		return nil, nil, nil
	}
	if interval < 0 {
		return nil, nil, errors.New("signal interval is negative")
	}
	if interval > 5*time.Second {
		return nil, nil, fmt.Errorf("signal interval %s exceeds the LTE limit of 5s", interval)
	}

	seconds := uint8((interval + time.Second - 1) / time.Second)
	lte := &qcom.NASLTESignalReportConfig{Rate: qcom.NASLTESignalReportRate(seconds)}
	nr5g := &qcom.NASNR5GSignalReportConfig{Rate: qcom.NASNR5GSignalReportRate(seconds)}
	return lte, nr5g, nil
}

func knownSignal(db float64) SignalValue { return SignalValue{DB: db, Known: true} }

func signalQuality(radios []RadioSignal) uint8 {
	best := -113.0
	known := false
	for _, radio := range radios {
		for _, value := range []SignalValue{radio.RSSI, radio.RSRP, radio.RSCP} {
			if value.Known && (!known || value.DB > best) {
				best = value.DB
				known = true
			}
		}
	}
	if !known {
		return 0
	}
	quality := int((best + 113) * 100 / 62)
	return uint8(min(max(quality, 0), 100))
}
