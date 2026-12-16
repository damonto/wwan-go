package qcom

import (
	"errors"
	"fmt"

	"github.com/damonto/wwan-go/qcom/tlv"
)

// PDCIndicationResult is the common asynchronous PDC completion status.
type PDCIndicationResult struct {
	Error      QMIError
	Token      uint32
	TokenKnown bool
}

// Err returns the modem-reported operation error.
func (r PDCIndicationResult) Err() error {
	if r.Error == QMIErrorNone {
		return nil
	}
	return r.Error
}

// PDCOperationIndication is the common Set Selected and Activate indication.
type PDCOperationIndication struct {
	Result PDCIndicationResult
}

// PDCSetSelectedConfigIndication is a Set Selected Config completion.
type PDCSetSelectedConfigIndication = PDCOperationIndication

// PDCActivateConfigIndication is an Activate Config completion.
type PDCActivateConfigIndication = PDCOperationIndication

// UnmarshalTLVs parses the common PDC operation result and token.
func (i *PDCOperationIndication) UnmarshalTLVs(tlvs tlv.TLVs) error {
	*i = PDCOperationIndication{}
	return i.Result.UnmarshalTLVs(tlvs)
}

// PDCSelectedConfig contains active and pending configuration IDs.
type PDCSelectedConfig struct {
	Active       []byte
	ActiveKnown  bool
	Pending      []byte
	PendingKnown bool
}

// PDCGetSelectedConfigIndication is the asynchronous selected-config result.
type PDCGetSelectedConfigIndication struct {
	Result   PDCIndicationResult
	Selected PDCSelectedConfig
}

// UnmarshalTLVs parses selected configuration IDs and completion metadata.
func (i *PDCGetSelectedConfigIndication) UnmarshalTLVs(tlvs tlv.TLVs) error {
	*i = PDCGetSelectedConfigIndication{}
	if err := i.Result.UnmarshalTLVs(tlvs); err != nil {
		return err
	}
	if value, ok := tlv.Value(tlvs, 0x11); ok {
		var id qmiLength8Bytes
		if err := id.UnmarshalBinary(value); err != nil {
			return err
		}
		if len(id) > pdcConfigIDMax {
			return fmt.Errorf("ID length %d exceeds %d", len(id), pdcConfigIDMax)
		}
		i.Selected.Active = id
		i.Selected.ActiveKnown = true
	}
	if value, ok := tlv.Value(tlvs, 0x12); ok {
		var id qmiLength8Bytes
		if err := id.UnmarshalBinary(value); err != nil {
			return err
		}
		if len(id) > pdcConfigIDMax {
			return fmt.Errorf("ID length %d exceeds %d", len(id), pdcConfigIDMax)
		}
		i.Selected.Pending = id
		i.Selected.PendingKnown = true
	}
	return nil
}

// PDCListConfigsIndication is one configuration-list result frame.
type PDCListConfigsIndication struct {
	Result             PDCIndicationResult
	Configs            []PDCConfig
	ConfigsKnown       bool
	MoreAvailable      bool
	MoreAvailableKnown bool
}

// UnmarshalTLVs parses a PDC configuration-list indication.
func (i *PDCListConfigsIndication) UnmarshalTLVs(tlvs tlv.TLVs) error {
	*i = PDCListConfigsIndication{}
	if err := i.Result.UnmarshalTLVs(tlvs); err != nil {
		return err
	}
	if value, ok := tlv.Value(tlvs, 0x11); ok {
		configs, err := decodePDCConfigList(value)
		if err != nil {
			return err
		}
		i.Configs = configs
		i.ConfigsKnown = true
	}
	if value, ok := tlv.Value(tlvs, 0x12); ok {
		if len(value) != 1 {
			return fmt.Errorf("parsing QMI PDC configuration list: more-available TLV length %d, want 1", len(value))
		}
		i.MoreAvailable = value[0] != 0
		i.MoreAvailableKnown = true
	}
	return nil
}

// PDCConfigInfo contains metadata returned for one persistent configuration.
type PDCConfigInfo struct {
	Size             uint32
	SizeKnown        bool
	Description      string
	DescriptionKnown bool
	Version          uint32
	VersionKnown     bool
	Storage          PDCStorage
	StorageKnown     bool
	Path             string
	PathKnown        bool
	BaseVersion      uint32
	BaseVersionKnown bool
	Header           []byte
	HeaderKnown      bool
}

// PDCGetConfigInfoIndication is the asynchronous configuration-info result.
type PDCGetConfigInfoIndication struct {
	Result PDCIndicationResult
	Info   PDCConfigInfo
}

// UnmarshalTLVs parses configuration metadata and completion information.
func (i *PDCGetConfigInfoIndication) UnmarshalTLVs(tlvs tlv.TLVs) error {
	*i = PDCGetConfigInfoIndication{}
	if err := i.Result.UnmarshalTLVs(tlvs); err != nil {
		return err
	}
	if value, ok := tlv.Value(tlvs, 0x11); ok {
		parsed, err := decodePDCUint32(value)
		if err != nil {
			return err
		}
		i.Info.Size, i.Info.SizeKnown = parsed, true
	}
	if value, ok := tlv.Value(tlvs, 0x12); ok {
		var parsed qmiLength8Bytes
		if err := parsed.UnmarshalBinary(value); err != nil {
			return err
		}
		if len(parsed) > pdcConfigDescriptionMax {
			return fmt.Errorf("value length %d exceeds %d", len(parsed), pdcConfigDescriptionMax)
		}
		i.Info.Description, i.Info.DescriptionKnown = string(parsed), true
	}
	if value, ok := tlv.Value(tlvs, 0x13); ok {
		parsed, err := decodePDCUint32(value)
		if err != nil {
			return err
		}
		i.Info.Version, i.Info.VersionKnown = parsed, true
	}
	if value, ok := tlv.Value(tlvs, 0x14); ok {
		parsed, err := decodePDCUint32(value)
		if err != nil {
			return err
		}
		i.Info.Storage, i.Info.StorageKnown = PDCStorage(parsed), true
	}
	if value, ok := tlv.Value(tlvs, 0x15); ok {
		var path pdcUTF16
		if err := path.UnmarshalBinary(value); err != nil {
			return fmt.Errorf("parsing QMI PDC configuration path: %w", err)
		}
		i.Info.Path, i.Info.PathKnown = path.String(), true
	}
	if value, ok := tlv.Value(tlvs, 0x16); ok {
		parsed, err := decodePDCUint32(value)
		if err != nil {
			return err
		}
		i.Info.BaseVersion, i.Info.BaseVersionKnown = parsed, true
	}
	if value, ok := tlv.Value(tlvs, 0x17); ok {
		var parsed qmiLength8Bytes
		if err := parsed.UnmarshalBinary(value); err != nil {
			return err
		}
		if len(parsed) > pdcConfigHeaderMax {
			return fmt.Errorf("value length %d exceeds %d", len(parsed), pdcConfigHeaderMax)
		}
		i.Info.Header, i.Info.HeaderKnown = parsed, true
	}
	return nil
}

// PDCRefreshEvent describes one PDC refresh indication.
type PDCRefreshEvent struct {
	Type              PDCRefreshEventType
	Subscription      uint32
	SubscriptionKnown bool
	Slot              uint32
	SlotKnown         bool
}

// PDCRefreshIndication is a parsed PDC Refresh indication.
type PDCRefreshIndication struct {
	Event PDCRefreshEvent
}

// UnmarshalTLVs parses a PDC refresh event.
func (i *PDCRefreshIndication) UnmarshalTLVs(tlvs tlv.TLVs) error {
	*i = PDCRefreshIndication{}
	value, ok := tlv.Value(tlvs, 0x01)
	if !ok {
		return errors.New("parsing QMI PDC refresh: event TLV missing")
	}
	event, err := decodePDCUint32(value)
	if err != nil {
		return err
	}
	i.Event.Type = PDCRefreshEventType(event)
	if value, ok := tlv.Value(tlvs, 0x10); ok {
		parsed, err := decodePDCUint32(value)
		if err != nil {
			return err
		}
		i.Event.Subscription, i.Event.SubscriptionKnown = parsed, true
	}
	if value, ok := tlv.Value(tlvs, 0x11); ok {
		parsed, err := decodePDCUint32(value)
		if err != nil {
			return err
		}
		i.Event.Slot, i.Event.SlotKnown = parsed, true
	}
	return nil
}

// PDCConfigChangeIndication reports a newly selected configuration.
type PDCConfigChangeIndication struct {
	Config PDCConfig
}

// UnmarshalTLVs parses a PDC Config Change indication.
func (i *PDCConfigChangeIndication) UnmarshalTLVs(tlvs tlv.TLVs) error {
	*i = PDCConfigChangeIndication{}
	value, ok := tlv.Value(tlvs, 0x01)
	if !ok {
		return errors.New("parsing QMI PDC configuration change: configuration TLV missing")
	}
	var config PDCConfig
	if err := config.UnmarshalBinary(value); err != nil {
		return fmt.Errorf("parsing QMI PDC configuration change: %w", err)
	}
	i.Config = config
	return nil
}
