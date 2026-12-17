package qmi

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/damonto/wwan-go/qcom"
	"github.com/damonto/wwan-go/qcom/idl/nas"
)

func (b *Backend) Signal(ctx context.Context) (Signal, error) {
	info, err := qcom.Call(ctx, b.client, &nas.GetSigInfoRequest{})
	if isRadioUnavailable(err) {
		return Signal{}, nil
	}
	if err != nil {
		return Signal{}, err
	}
	return signalFromInfo(nas.SigInfoIndication{
		GSMSigInfo: info.GSMSigInfo, WCDMASigInfo: info.WCDMASigInfo, UMTSRscp: info.UMTSRscp,
		LTESigInfo: info.LTESigInfo, NR5GSigInfo: info.NR5GSigInfo, NR5GRSRQ: info.NR5GRSRQ,
	}), nil
}

func signalFromInfo(info nas.SigInfoIndication) Signal {
	result := Signal{}
	if info.GSMSigInfo != nil {
		result.Radios = append(result.Radios, RadioSignal{Technology: TechnologyGSM, RSSI: knownSignal(float64(*info.GSMSigInfo))})
	}
	if info.WCDMASigInfo != nil {
		radio := RadioSignal{
			Technology: TechnologyUMTS,
			RSSI:       knownSignal(float64(info.WCDMASigInfo.RSSI)),
			ECIO:       knownSignal(float64(info.WCDMASigInfo.Ecio) / 2),
		}
		if info.UMTSRscp != nil {
			radio.RSCP = knownSignal(float64(*info.UMTSRscp))
		}
		result.Radios = append(result.Radios, radio)
	}
	if info.LTESigInfo != nil {
		result.Radios = append(result.Radios, RadioSignal{
			Technology: TechnologyLTE,
			RSSI:       knownSignal(float64(info.LTESigInfo.RSSI)),
			RSRQ:       knownSignal(float64(info.LTESigInfo.RSRQ)),
			RSRP:       knownSignal(float64(info.LTESigInfo.RSRP)),
			SNR:        knownSignal(float64(info.LTESigInfo.Snr) / 10),
		})
	}
	if info.NR5GSigInfo != nil {
		radio := RadioSignal{
			Technology: TechnologyNR5GNSA | TechnologyNR5GSA,
			RSRP:       knownSignal(float64(info.NR5GSigInfo.RSRP)),
			SNR:        knownSignal(float64(info.NR5GSigInfo.Snr) / 10),
		}
		if info.NR5GRSRQ != nil {
			radio.RSRQ = knownSignal(float64(*info.NR5GRSRQ))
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
	config := nas.ConfigSigInfo2Request{
		LTERSSIDelta: &delta, NR5GRSRPDelta: &delta, WCDMARscpDelta: &delta,
		LTESigRptConfig: lteReport, NR5GSigRptConfig: nr5gReport,
	}
	if _, err := qcom.Call(ctx, b.client, &config); err == nil {
		return nil
	} else if !isSignalV2Unsupported(err) {
		return err
	}

	legacy := make([]int8, 0, 16)
	for value := int32(-110); value <= -30 && len(legacy) < cap(legacy); value += int32(deltaDB) {
		legacy = append(legacy, int8(value))
	}
	if _, err := qcom.Call(ctx, b.client, &nas.ConfigSigInfoRequest{RSSIThresholdList: &legacy, LTESigRptConfig: lteReport}); err != nil {
		return err
	}
	return nil
}

func signalReportConfigs(interval time.Duration) (*nas.LTESigRptConfigType, *nas.NR5GSigRptConfigType, error) {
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
	lte := &nas.LTESigRptConfigType{RptRate: nas.LTESigRptRateEnumType(seconds)}
	nr5g := &nas.NR5GSigRptConfigType{RptRate: nas.NR5GCommonRSSIReportingRateEnumType(seconds)}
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
