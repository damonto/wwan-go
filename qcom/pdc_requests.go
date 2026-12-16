package qcom

import (
	"fmt"
	"time"

	"github.com/damonto/wwan-go/qcom/tlv"
)

// PDCConfigurationType identifies a persistent modem configuration store.
type PDCConfigurationType uint32

const (
	PDCConfigurationPlatform PDCConfigurationType = 0x00
	PDCConfigurationSoftware PDCConfigurationType = 0x01
	PDCConfigurationDatabase PDCConfigurationType = 0x10
)

// PDCActivationType selects a normal activation or a refresh-only operation.
type PDCActivationType uint32

const (
	PDCActivationRegular PDCActivationType = iota
	PDCActivationRefreshOnly
)

// PDCStorage identifies where a configuration is stored.
type PDCStorage uint32

const (
	PDCStorageLocal PDCStorage = iota
	PDCStorageRemote
)

// PDCRefreshEventType identifies one modem configuration refresh stage.
type PDCRefreshEventType uint32

const (
	PDCRefreshStart PDCRefreshEventType = iota
	PDCRefreshComplete
	PDCRefreshClient
)

// PDCConfig identifies one persistent modem configuration.
type PDCConfig struct {
	Type PDCConfigurationType
	ID   []byte
}

// PDCIndicationConfig updates PDC indication registration. ConfigChange is
// always sent because QMI PDC requires that setting in every register request.
type PDCIndicationConfig struct {
	ConfigChange  bool
	ClientRefresh *bool
}

// PDCRegisterRequest encodes QMI PDC Indication Register.
type PDCRegisterRequest struct {
	ClientID      uint8
	TransactionID uint16
	Timeout       time.Duration
	Config        PDCIndicationConfig
}

// Request converts the indication settings into a QMI request.
func (r PDCRegisterRequest) Request() Request {
	tlvs := tlv.TLVs{tlv.Uint(0x10, boolByte(r.Config.ConfigChange))}
	if r.Config.ClientRefresh != nil {
		tlvs = append(tlvs, tlv.Uint(0x11, boolByte(*r.Config.ClientRefresh)))
	}
	return Request{
		Service:       ServicePDC,
		ClientID:      r.ClientID,
		TransactionID: r.TransactionID,
		MessageID:     MessagePDCRegister,
		Timeout:       r.Timeout,
		TLVs:          tlvs,
	}
}

// PDCGetSelectedConfigRequest encodes QMI PDC Get Selected Config.
type PDCGetSelectedConfigRequest struct {
	ClientID      uint8
	TransactionID uint16
	Timeout       time.Duration
	Type          PDCConfigurationType
	Token         *uint32
	Subscription  *uint32
	Slot          *uint32
}

// Request validates and converts the selected-configuration query.
func (r PDCGetSelectedConfigRequest) Request() (Request, error) {
	if err := validatePDCConfigurationType(r.Type); err != nil {
		return Request{}, fmt.Errorf("encoding QMI PDC selected configuration query: %w", err)
	}
	tlvs := tlv.TLVs{tlv.Uint(0x01, uint32(r.Type))}
	if r.Token != nil {
		tlvs = append(tlvs, tlv.Uint(0x10, *r.Token))
	}
	if r.Subscription != nil {
		tlvs = append(tlvs, tlv.Uint(0x11, *r.Subscription))
	}
	if r.Slot != nil {
		tlvs = append(tlvs, tlv.Uint(0x12, *r.Slot))
	}
	return Request{
		Service:       ServicePDC,
		ClientID:      r.ClientID,
		TransactionID: r.TransactionID,
		MessageID:     MessagePDCGetSelectedConfig,
		Timeout:       r.Timeout,
		TLVs:          tlvs,
	}, nil
}

// PDCSetSelectedConfigRequest encodes QMI PDC Set Selected Config.
type PDCSetSelectedConfigRequest struct {
	ClientID      uint8
	TransactionID uint16
	Timeout       time.Duration
	Config        PDCConfig
	Token         *uint32
	Subscription  *uint32
	Slot          *uint32
}

// Request validates and converts the new selected configuration.
func (r PDCSetSelectedConfigRequest) Request() (Request, error) {
	config, err := r.Config.MarshalBinary()
	if err != nil {
		return Request{}, fmt.Errorf("encoding QMI PDC selected configuration: %w", err)
	}
	tlvs := tlv.TLVs{tlv.Bytes(0x01, config)}
	if r.Token != nil {
		tlvs = append(tlvs, tlv.Uint(0x10, *r.Token))
	}
	if r.Subscription != nil {
		tlvs = append(tlvs, tlv.Uint(0x11, *r.Subscription))
	}
	if r.Slot != nil {
		tlvs = append(tlvs, tlv.Uint(0x12, *r.Slot))
	}
	return Request{
		Service:       ServicePDC,
		ClientID:      r.ClientID,
		TransactionID: r.TransactionID,
		MessageID:     MessagePDCSetSelectedConfig,
		Timeout:       r.Timeout,
		TLVs:          tlvs,
	}, nil
}

// PDCListConfigsRequest encodes QMI PDC List Configs.
type PDCListConfigsRequest struct {
	ClientID      uint8
	TransactionID uint16
	Timeout       time.Duration
	Token         *uint32
	Type          PDCConfigurationType
	MultiSupport  *bool
}

// Request validates and converts the configuration-list query.
func (r PDCListConfigsRequest) Request() (Request, error) {
	if err := validatePDCConfigurationType(r.Type); err != nil {
		return Request{}, fmt.Errorf("encoding QMI PDC configuration list: %w", err)
	}
	var tlvs tlv.TLVs
	if r.Token != nil {
		tlvs = append(tlvs, tlv.Uint(0x10, *r.Token))
	}
	tlvs = append(tlvs, tlv.Uint(0x11, uint32(r.Type)))
	if r.MultiSupport != nil {
		tlvs = append(tlvs, tlv.Uint(0x12, boolByte(*r.MultiSupport)))
	}
	return Request{
		Service:       ServicePDC,
		ClientID:      r.ClientID,
		TransactionID: r.TransactionID,
		MessageID:     MessagePDCListConfigs,
		Timeout:       r.Timeout,
		TLVs:          tlvs,
	}, nil
}

// PDCActivateConfigRequest encodes QMI PDC Activate Config.
type PDCActivateConfigRequest struct {
	ClientID      uint8
	TransactionID uint16
	Timeout       time.Duration
	Type          PDCConfigurationType
	Token         *uint32
	Activation    *PDCActivationType
	Subscription  *uint32
	Slot          *uint32
}

// Request validates and converts the activation request.
func (r PDCActivateConfigRequest) Request() (Request, error) {
	if err := validatePDCConfigurationType(r.Type); err != nil {
		return Request{}, fmt.Errorf("encoding QMI PDC configuration activation: %w", err)
	}
	tlvs := tlv.TLVs{tlv.Uint(0x01, uint32(r.Type))}
	if r.Token != nil {
		tlvs = append(tlvs, tlv.Uint(0x10, *r.Token))
	}
	if r.Activation != nil {
		if *r.Activation > PDCActivationRefreshOnly {
			return Request{}, fmt.Errorf("encoding QMI PDC configuration activation: activation type %d is out of range", *r.Activation)
		}
		tlvs = append(tlvs, tlv.Uint(0x11, uint32(*r.Activation)))
	}
	if r.Subscription != nil {
		tlvs = append(tlvs, tlv.Uint(0x12, *r.Subscription))
	}
	if r.Slot != nil {
		tlvs = append(tlvs, tlv.Uint(0x13, *r.Slot))
	}
	return Request{
		Service:       ServicePDC,
		ClientID:      r.ClientID,
		TransactionID: r.TransactionID,
		MessageID:     MessagePDCActivateConfig,
		Timeout:       r.Timeout,
		TLVs:          tlvs,
	}, nil
}

// PDCGetConfigInfoRequest encodes QMI PDC Get Config Info.
type PDCGetConfigInfoRequest struct {
	ClientID      uint8
	TransactionID uint16
	Timeout       time.Duration
	Config        PDCConfig
	Token         *uint32
}

// Request validates and converts the configuration-information query.
func (r PDCGetConfigInfoRequest) Request() (Request, error) {
	config, err := r.Config.MarshalBinary()
	if err != nil {
		return Request{}, fmt.Errorf("encoding QMI PDC configuration info query: %w", err)
	}
	tlvs := tlv.TLVs{tlv.Bytes(0x01, config)}
	if r.Token != nil {
		tlvs = append(tlvs, tlv.Uint(0x10, *r.Token))
	}
	return Request{
		Service:       ServicePDC,
		ClientID:      r.ClientID,
		TransactionID: r.TransactionID,
		MessageID:     MessagePDCGetConfigInfo,
		Timeout:       r.Timeout,
		TLVs:          tlvs,
	}, nil
}
