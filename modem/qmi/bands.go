package qmi

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/damonto/wwan-go/qcom"
	"github.com/damonto/wwan-go/qcom/idl/dms"
	"github.com/damonto/wwan-go/qcom/idl/nas"
)

type legacyBand struct {
	mask uint64
	band Band
}

var errBandPreferenceUnavailable = errors.New("current band preference is unavailable")

var legacyBands = []legacyBand{
	{mask: dms.MaskBandPrefGSMDcs1800, band: Band{Technology: TechnologyGSM, Number: 1800}},
	{mask: dms.MaskBandPrefGSMEgsm900 | dms.MaskBandPrefGSMPgsm900, band: Band{Technology: TechnologyGSM, Number: 900}},
	{mask: dms.MaskBandPrefGSMPCS1900, band: Band{Technology: TechnologyGSM, Number: 1900}},
	{mask: dms.MaskBandPrefGSM850, band: Band{Technology: TechnologyGSM, Number: 850}},
	{mask: dms.MaskBandPrefGSM450, band: Band{Technology: TechnologyGSM, Number: 450}},
	{mask: dms.MaskBandPrefGSM480, band: Band{Technology: TechnologyGSM, Number: 480}},
	{mask: dms.MaskBandPrefGSM750, band: Band{Technology: TechnologyGSM, Number: 750}},
	{mask: dms.MaskBandPrefWCDMAImt2100, band: Band{Technology: TechnologyUMTS, Number: 1}},
	{mask: dms.MaskBandPrefWCDMAPCS1900, band: Band{Technology: TechnologyUMTS, Number: 2}},
	{mask: dms.MaskBandPrefWCDMA1800, band: Band{Technology: TechnologyUMTS, Number: 3}},
	{mask: dms.MaskBandPrefWCDMA1700Us, band: Band{Technology: TechnologyUMTS, Number: 4}},
	{mask: dms.MaskBandPrefWCDMA850, band: Band{Technology: TechnologyUMTS, Number: 5}},
	{mask: dms.MaskBandPrefWCDMA800, band: Band{Technology: TechnologyUMTS, Number: 6}},
	{mask: dms.MaskBandPrefWCDMA2600, band: Band{Technology: TechnologyUMTS, Number: 7}},
	{mask: dms.MaskBandPrefWCDMA900, band: Band{Technology: TechnologyUMTS, Number: 8}},
	{mask: dms.MaskBandPrefWCDMA1700Jpn, band: Band{Technology: TechnologyUMTS, Number: 9}},
	{mask: dms.MaskBandPrefWCDMAXi1500, band: Band{Technology: TechnologyUMTS, Number: 11}},
	{mask: dms.MaskBandPrefWCDMAXix850, band: Band{Technology: TechnologyUMTS, Number: 19}},
}

func (b *Backend) SupportedBands(ctx context.Context) ([]Band, error) {
	caps, err := qcom.Call(ctx, b.client, &dms.GetBandCapabilityRequest{})
	if err != nil {
		return nil, err
	}
	bands := bandsFromLegacyMask(caps.BandCapability)
	if caps.SupportedLTEBands != nil {
		for _, number := range *caps.SupportedLTEBands {
			bands = append(bands, Band{Technology: TechnologyLTE, Number: number})
		}
	} else if caps.LTEBandCapability != nil {
		bands = append(bands, bandsFromWords(TechnologyLTE, []uint64{*caps.LTEBandCapability})...)
	}
	if caps.SupportedNR5GBands != nil {
		for _, number := range *caps.SupportedNR5GBands {
			bands = append(bands, Band{Technology: TechnologyNR5GNSA | TechnologyNR5GSA, Number: number})
		}
	}
	return normalizeBands(bands), nil
}

func (b *Backend) Bands(ctx context.Context) ([]Band, error) {
	pref, err := qcom.Call(ctx, b.client, &nas.GetSystemSelectionPreferenceRequest{})
	if err != nil {
		return nil, err
	}
	var bands []Band
	if pref.BandPref != nil {
		bands = append(bands, bandsFromLegacyMask(uint64(*pref.BandPref))...)
	}
	if pref.LTEBandPrefExt != nil {
		bands = append(bands, bandsFromWords(TechnologyLTE, lteWords(*pref.LTEBandPrefExt))...)
	} else if pref.BandPrefExt != nil {
		bands = append(bands, bandsFromWords(TechnologyLTE, []uint64{uint64(*pref.BandPrefExt)})...)
	}
	// The split SA/NSA TLVs supersede the deprecated combined TLV. Union all
	// split values the modem reports so the UI reflects the complete preference.
	if pref.NR5GSABandPref != nil || pref.NR5GNSABandPref != nil {
		var nr nas.NR5GBandPrefMaskType
		words := nrWordsMutable(&nr)
		if pref.NR5GSABandPref != nil {
			for i, word := range nrWords(*pref.NR5GSABandPref) {
				*words[i] |= word
			}
		}
		if pref.NR5GNSABandPref != nil {
			for i, word := range nrWords(*pref.NR5GNSABandPref) {
				*words[i] |= word
			}
		}
		bands = append(bands, bandsFromWords(TechnologyNR5GNSA|TechnologyNR5GSA, nrWords(nr))...)
	} else if pref.NR5GBandPref != nil {
		bands = append(bands, bandsFromWords(TechnologyNR5GNSA|TechnologyNR5GSA, nrWords(*pref.NR5GBandPref))...)
	}
	bands = normalizeBands(bands)
	if len(bands) == 0 {
		return nil, errBandPreferenceUnavailable
	}
	return bands, nil
}

func (b *Backend) SetBands(ctx context.Context, bands []Band) error {
	if len(bands) == 0 {
		return errors.New("setting bands: bands are required")
	}
	legacy, lte, nr, err := bandMasks(bands)
	if err != nil {
		return err
	}
	preference, err := qcom.Call(ctx, b.client, &nas.GetSystemSelectionPreferenceRequest{})
	if err != nil {
		return fmt.Errorf("setting bands: %w", err)
	}
	config, err := bandSelectionConfig(*preference, legacy, lte, nr)
	if err != nil {
		return err
	}
	if _, err := qcom.Call(ctx, b.client, &config); err != nil {
		return fmt.Errorf("setting bands: %w", err)
	}
	return nil
}

func bandSelectionConfig(
	preference nas.GetSystemSelectionPreferenceResponse,
	legacy uint64,
	lte nas.LTEBandPrefMaskExtType,
	nr nas.NR5GBandPrefMaskType,
) (nas.SetSystemSelectionPreferenceRequest, error) {
	duration := nas.Permanent
	config := nas.SetSystemSelectionPreferenceRequest{
		BandPref:       &legacy,
		ChangeDuration: &duration,
	}

	if preference.LTEBandPrefExt != nil {
		config.LTEBandPrefExt = &lte
	} else if preference.BandPrefExt != nil {
		lteLegacy := uint64(lte.Bits1To64)
		config.LTEBandPref = &lteLegacy
	} else if bandsWordsSet(lteWords(lte)) {
		return nas.SetSystemSelectionPreferenceRequest{}, errors.New("setting bands: LTE band preference is unavailable")
	}

	// QMI marks the combined NR TLV deprecated. Only write split masks that the
	// modem advertises, because LTE-only devices may reject unknown NR fields.
	if preference.NR5GSABandPref != nil {
		config.NR5GSABandPref = &nr
	}
	if preference.NR5GNSABandPref != nil {
		config.NR5GNSABandPref = &nr
	}
	if bandsWordsSet(nrWords(nr)) && config.NR5GSABandPref == nil && config.NR5GNSABandPref == nil {
		return nas.SetSystemSelectionPreferenceRequest{}, errors.New("setting bands: split NR5G band preference is unavailable")
	}
	return config, nil
}

func bandMasks(bands []Band) (uint64, nas.LTEBandPrefMaskExtType, nas.NR5GBandPrefMaskType, error) {
	var legacy uint64
	var lte nas.LTEBandPrefMaskExtType
	var nr nas.NR5GBandPrefMaskType
	for _, band := range bands {
		switch band.Technology {
		case TechnologyGSM, TechnologyUMTS:
			entry, ok := findLegacyBand(band)
			if !ok {
				return 0, lte, nr, fmt.Errorf("setting bands: unsupported legacy band %+v", band)
			}
			legacy |= uint64(entry.mask)
		case TechnologyLTE:
			if !setWordBit(lteWordsMutable(&lte), band.Number) {
				return 0, lte, nr, fmt.Errorf("setting bands: LTE band %d is outside 1..256", band.Number)
			}
		case TechnologyNR5GNSA, TechnologyNR5GSA, TechnologyNR5GNSA | TechnologyNR5GSA:
			if !setWordBit(nrWordsMutable(&nr), band.Number) {
				return 0, lte, nr, fmt.Errorf("setting bands: NR band %d is outside 1..512", band.Number)
			}
		default:
			return 0, lte, nr, fmt.Errorf("setting bands: technology %#x is unsupported", band.Technology)
		}
	}
	return legacy, lte, nr, nil
}

func findLegacyBand(band Band) (legacyBand, bool) {
	for _, entry := range legacyBands {
		if entry.band == band {
			return entry, true
		}
	}
	return legacyBand{}, false
}

func bandsFromLegacyMask(mask uint64) []Band {
	var bands []Band
	for _, entry := range legacyBands {
		if mask&entry.mask != 0 {
			bands = append(bands, entry.band)
		}
	}
	return bands
}

func bandsFromWords(technology Technology, words []uint64) []Band {
	var bands []Band
	for wordIndex, word := range words {
		for bit := range 64 {
			if word&(uint64(1)<<bit) != 0 {
				bands = append(bands, Band{Technology: technology, Number: uint16(wordIndex*64 + bit + 1)})
			}
		}
	}
	return bands
}

func bandsWordsSet(words []uint64) bool {
	return slices.ContainsFunc(words, func(word uint64) bool { return word != 0 })
}

func normalizeBands(bands []Band) []Band {
	slices.SortFunc(bands, func(a, b Band) int {
		if a.Technology != b.Technology {
			return int(a.Technology) - int(b.Technology)
		}
		return int(a.Number) - int(b.Number)
	})
	return slices.Compact(bands)
}

func setWordBit(words []*uint64, number uint16) bool {
	if number == 0 || int(number) > len(words)*64 {
		return false
	}
	index := int(number - 1)
	*words[index/64] |= uint64(1) << (index % 64)
	return true
}

func lteWords(value nas.LTEBandPrefMaskExtType) []uint64 {
	return []uint64{value.Bits1To64, value.Bits65To128, value.Bits129To192, value.Bits193To256}
}

func lteWordsMutable(value *nas.LTEBandPrefMaskExtType) []*uint64 {
	return []*uint64{&value.Bits1To64, &value.Bits65To128, &value.Bits129To192, &value.Bits193To256}
}

func nrWords(value nas.NR5GBandPrefMaskType) []uint64 {
	return []uint64{value.Bits1To64, value.Bits65To128, value.Bits129To192, value.Bits193To256,
		value.Bits257To320, value.Bits321To384, value.Bits385To448, value.Bits449To512}
}

func nrWordsMutable(value *nas.NR5GBandPrefMaskType) []*uint64 {
	return []*uint64{&value.Bits1To64, &value.Bits65To128, &value.Bits129To192, &value.Bits193To256,
		&value.Bits257To320, &value.Bits321To384, &value.Bits385To448, &value.Bits449To512}
}
