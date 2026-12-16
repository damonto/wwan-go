package qcom

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"

	"github.com/damonto/wwan-go/qcom/tlv"
)

const (
	voiceNumberMax         = 81
	voiceSIPURIOverflowMax = 47
	voiceDTMFDigitsMax     = 32
	voiceUSSDDataMax       = 182
	voiceCallInfoMax       = 7
	voiceSIPURIMax         = 128
)

type voiceIndicationRegistration uint8

const (
	voiceIndicationCalls voiceIndicationRegistration = iota
	voiceIndicationDTMF
	voiceIndicationUSSD
	voiceIndicationSupplementaryNotification
	voiceIndicationSupplementaryResult
	voiceIndicationModification
	voiceIndicationHandover
	voiceIndicationSpeech
	voiceIndicationPrivacy
	voiceIndicationTTY
)

// VoiceDial originates a voice call and returns the modem-assigned call ID.
func (c *Client) VoiceDial(ctx context.Context, number string, options VoiceDialOptions) (uint8, error) {
	number = strings.TrimSpace(number)
	if number == "" {
		return 0, errors.New("dialing QMI Voice call: number is empty")
	}
	if len(number) > voiceNumberMax+voiceSIPURIOverflowMax {
		return 0, fmt.Errorf("dialing QMI Voice call: number length %d exceeds %d", len(number), voiceNumberMax+voiceSIPURIOverflowMax)
	}

	first := min(len(number), voiceNumberMax)
	tlvs := tlv.TLVs{tlv.Bytes(0x01, []byte(number[:first]))}
	if options.CallType != nil {
		tlvs = append(tlvs, tlv.Uint(0x10, uint8(*options.CallType)))
	}
	if options.CLIR != nil {
		tlvs = append(tlvs, tlv.Uint(0x11, uint8(*options.CLIR)))
	}
	if options.EmergencyCategory != nil {
		tlvs = append(tlvs, tlv.Uint(0x14, *options.EmergencyCategory))
	}
	if options.Service != nil {
		tlvs = append(tlvs, tlv.Uint(0x16, uint32(*options.Service)))
	}
	if len(number) > first {
		tlvs = append(tlvs, tlv.Bytes(0x17, []byte(number[first:])))
	}
	if options.AudioAttributes != nil {
		tlvs = append(tlvs, voiceUint64TLV(0x18, uint64(*options.AudioAttributes)))
	}
	if options.VideoAttributes != nil {
		tlvs = append(tlvs, voiceUint64TLV(0x19, uint64(*options.VideoAttributes)))
	}
	if options.Presentation != nil {
		tlvs = append(tlvs, tlv.Uint(0x1A, uint32(*options.Presentation)))
	}
	if options.CallPull != nil {
		tlvs = append(tlvs, tlv.Uint(0x20, boolByte(*options.CallPull)))
	}
	if options.CodecProfile != nil {
		tlvs = append(tlvs, tlv.Uint(0x21, *options.CodecProfile))
	}
	if options.Secure != nil {
		tlvs = append(tlvs, tlv.Uint(0x22, boolByte(*options.Secure)))
	}
	if options.RTTMode != nil {
		tlvs = append(tlvs, tlv.Uint(0x23, uint32(*options.RTTMode)))
	}
	if options.OriginationNumber != "" {
		originationNumber := strings.TrimSpace(options.OriginationNumber)
		if originationNumber == "" {
			return 0, errors.New("dialing QMI Voice call: origination number is empty")
		}
		if len(originationNumber) > voiceNumberMax {
			return 0, fmt.Errorf("dialing QMI Voice call: origination number length %d exceeds %d", len(originationNumber), voiceNumberMax)
		}
		tlvs = append(tlvs, tlv.Bytes(0x24, []byte(originationNumber)))
	}
	if options.Secondary != nil {
		tlvs = append(tlvs, tlv.Uint(0x25, boolByte(*options.Secondary)))
	}

	var callID uint8
	err := c.withServiceClient(ctx, ServiceVoice, func(clientID uint8) error {
		resp, err := c.requestService(ctx, ServiceVoice, clientID, MessageVoiceDialCall, tlvs)
		if err != nil {
			return err
		}
		if err := resultOK(resp); err != nil {
			return err
		}
		value, ok := tlv.Value(resp.TLVs, 0x10)
		if !ok {
			return errors.New("parsing QMI Voice dial response: call ID TLV missing")
		}
		if len(value) != 1 {
			return fmt.Errorf("parsing QMI Voice dial response: call ID TLV length %d, want 1", len(value))
		}
		callID = value[0]
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("dialing QMI Voice call: %w", err)
	}
	return callID, nil
}

// VoiceEnd ends one active call.
func (c *Client) VoiceEnd(ctx context.Context, callID uint8, endCauses ...*uint32) error {
	tlvs := tlv.TLVs{tlv.Uint(0x01, callID)}
	if len(endCauses) > 0 && endCauses[0] != nil {
		tlvs = append(tlvs, tlv.Uint(0x10, *endCauses[0]))
	}
	if err := c.voiceResultRequest(ctx, MessageVoiceEndCall, tlvs); err != nil {
		return fmt.Errorf("ending QMI Voice call %d: %w", callID, err)
	}
	return nil
}

// VoiceAnswer answers or rejects one incoming call.
func (c *Client) VoiceAnswer(ctx context.Context, callID uint8, optionValues ...VoiceAnswerOptions) error {
	var options VoiceAnswerOptions
	if len(optionValues) > 0 {
		options = optionValues[0]
	}
	tlvs := tlv.TLVs{tlv.Uint(0x01, callID)}
	if options.CallType != nil {
		tlvs = append(tlvs, tlv.Uint(0x10, uint8(*options.CallType)))
	}
	if options.AudioAttributes != nil {
		tlvs = append(tlvs, voiceUint64TLV(0x11, uint64(*options.AudioAttributes)))
	}
	if options.VideoAttributes != nil {
		tlvs = append(tlvs, voiceUint64TLV(0x12, uint64(*options.VideoAttributes)))
	}
	if options.Presentation != nil {
		tlvs = append(tlvs, tlv.Uint(0x13, uint32(*options.Presentation)))
	}
	if options.Reject {
		tlvs = append(tlvs, tlv.Uint(0x15, uint8(1)))
	}
	if options.RejectCause != nil {
		tlvs = append(tlvs, tlv.Uint(0x16, *options.RejectCause))
	}
	if options.SIPRejectCause != nil {
		tlvs = append(tlvs, tlv.Uint(0x17, *options.SIPRejectCause))
	}
	if options.CodecProfile != nil {
		tlvs = append(tlvs, tlv.Uint(0x18, *options.CodecProfile))
	}
	if options.RTTMode != nil {
		tlvs = append(tlvs, tlv.Uint(0x19, uint32(*options.RTTMode)))
	}
	if err := c.voiceResultRequest(ctx, MessageVoiceAnswerCall, tlvs); err != nil {
		return fmt.Errorf("answering QMI Voice call %d: %w", callID, err)
	}
	return nil
}

// VoiceGetAllCalls returns the modem's current call table.
func (c *Client) VoiceGetAllCalls(ctx context.Context) (VoiceCalls, error) {
	var parsed voiceGetAllCallsResponse
	err := c.withServiceClient(ctx, ServiceVoice, func(clientID uint8) error {
		resp, err := c.requestService(ctx, ServiceVoice, clientID, MessageVoiceGetAllCallInfo, nil)
		if err != nil {
			return err
		}
		if err := resultOK(resp); err != nil {
			return err
		}
		return parsed.UnmarshalTLVs(resp.TLVs)
	})
	if err != nil {
		return nil, fmt.Errorf("reading QMI Voice calls: %w", err)
	}
	return parsed.Calls, nil
}

type voiceGetAllCallsResponse struct {
	Calls VoiceCalls
}

func (r *voiceGetAllCallsResponse) UnmarshalTLVs(tlvs tlv.TLVs) error {
	var calls VoiceCalls
	if err := calls.UnmarshalTLVs(tlvs); err != nil {
		return err
	}
	*r = voiceGetAllCallsResponse{Calls: calls}
	return nil
}

type voiceAllCallStatusIndication struct {
	Calls VoiceCalls
}

func (i *voiceAllCallStatusIndication) UnmarshalTLVs(tlvs tlv.TLVs) error {
	var calls VoiceCalls
	if err := calls.unmarshalTLVs(tlvs, 0x01, 0x10); err != nil {
		return err
	}
	*i = voiceAllCallStatusIndication{Calls: calls}
	return nil
}

// VoiceSetIndicationReport updates Voice indication registrations.
func (c *Client) VoiceSetIndicationReport(ctx context.Context, config VoiceIndicationConfig) error {
	var tlvs tlv.TLVs
	if config.DTMFEvents != nil {
		tlvs = append(tlvs, tlv.Uint(0x10, boolByte(*config.DTMFEvents)))
	}
	if config.PrivacyEvents != nil {
		tlvs = append(tlvs, tlv.Uint(0x11, boolByte(*config.PrivacyEvents)))
	}
	if config.SupplementaryNotificationEvents != nil {
		tlvs = append(tlvs, tlv.Uint(0x12, boolByte(*config.SupplementaryNotificationEvents)))
	}
	if config.CallEvents != nil {
		tlvs = append(tlvs, tlv.Uint(0x13, boolByte(*config.CallEvents)))
	}
	if config.HandoverEvents != nil {
		tlvs = append(tlvs, tlv.Uint(0x14, boolByte(*config.HandoverEvents)))
	}
	if config.SpeechEvents != nil {
		tlvs = append(tlvs, tlv.Uint(0x15, boolByte(*config.SpeechEvents)))
	}
	if config.USSDEvents != nil {
		tlvs = append(tlvs, tlv.Uint(0x16, boolByte(*config.USSDEvents)))
	}
	if config.SupplementaryResultEvents != nil {
		tlvs = append(tlvs, tlv.Uint(0x17, boolByte(*config.SupplementaryResultEvents)))
	}
	if config.ModificationEvents != nil {
		tlvs = append(tlvs, tlv.Uint(0x18, boolByte(*config.ModificationEvents)))
	}
	if config.TTYEvents != nil {
		tlvs = append(tlvs, tlv.Uint(0x20, boolByte(*config.TTYEvents)))
	}
	if err := c.voiceResultRequest(ctx, MessageVoiceIndicationRegister, tlvs); err != nil {
		return fmt.Errorf("configuring QMI Voice indications: %w", err)
	}
	return nil
}

// VoiceWatchCalls subscribes to complete call-table updates.
func (c *Client) VoiceWatchCalls(ctx context.Context) (<-chan []VoiceCall, error) {
	transport, err := c.indicationTransport()
	if err != nil {
		return nil, err
	}
	clientID, err := c.serviceClientID(ctx, ServiceVoice)
	if err != nil {
		return nil, fmt.Errorf("watching QMI Voice calls: %w", err)
	}
	watchCtx, cancel := context.WithCancel(ctx)
	indications, err := transport.Indications(watchCtx, ServiceVoice, clientID, MessageVoiceAllCallStatus)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("watching QMI Voice calls: %w", err)
	}
	if err := c.acquireVoiceIndication(ctx, voiceIndicationCalls); err != nil {
		cancel()
		return nil, err
	}

	out := make(chan []VoiceCall, 8)
	go func() {
		defer close(out)
		defer cancel()
		defer c.releaseVoiceIndication(voiceIndicationCalls)
		for indication := range indications {
			var parsed voiceAllCallStatusIndication
			if err := parsed.UnmarshalTLVs(indication.TLVs); err != nil {
				return
			}
			select {
			case out <- parsed.Calls:
			case <-watchCtx.Done():
				return
			}
		}
	}()
	return out, nil
}

// VoiceManage performs one 3GPP in-call supplementary operation.
func (c *Client) VoiceManage(ctx context.Context, req VoiceManageRequest) error {
	tlvs := tlv.TLVs{tlv.Uint(0x01, uint8(req.Operation))}
	if req.CallID != nil {
		tlvs = append(tlvs, tlv.Uint(0x10, *req.CallID))
	}
	if req.RejectCause != nil {
		tlvs = append(tlvs, tlv.Uint(0x11, *req.RejectCause))
	}
	if err := c.voiceResultRequest(ctx, MessageVoiceManageCalls, tlvs); err != nil {
		return fmt.Errorf("managing QMI Voice calls: %w", err)
	}
	return nil
}

// VoiceBurstDTMF sends a CDMA burst-DTMF sequence.
func (c *Client) VoiceBurstDTMF(ctx context.Context, callID uint8, digits string, lengths *VoiceDTMFLengths) error {
	if err := validateVoiceDTMFDigits(digits, voiceDTMFDigitsMax); err != nil {
		return fmt.Errorf("sending QMI Voice burst DTMF: %w", err)
	}
	value := []byte{callID, byte(len(digits))}
	value = append(value, digits...)
	tlvs := tlv.TLVs{tlv.Bytes(0x01, value)}
	if lengths != nil {
		tlvs = append(tlvs, tlv.Bytes(0x10, []byte{byte(lengths.On), byte(lengths.Off)}))
	}
	if err := c.voiceResultRequest(ctx, MessageVoiceBurstDTMF, tlvs); err != nil {
		return fmt.Errorf("sending QMI Voice burst DTMF: %w", err)
	}
	return nil
}

// VoiceStartDTMF starts one continuous DTMF tone.
func (c *Client) VoiceStartDTMF(ctx context.Context, callID uint8, digit byte) error {
	if !validVoiceDTMFDigit(digit) {
		return fmt.Errorf("starting QMI Voice DTMF: invalid digit %q", digit)
	}
	if err := c.voiceResultRequest(ctx, MessageVoiceStartContinuousDTMF, tlv.TLVs{tlv.Bytes(0x01, []byte{callID, digit})}); err != nil {
		return fmt.Errorf("starting QMI Voice DTMF: %w", err)
	}
	return nil
}

// VoiceStopDTMF stops a continuous DTMF tone.
func (c *Client) VoiceStopDTMF(ctx context.Context, callID uint8) error {
	if err := c.voiceResultRequest(ctx, MessageVoiceStopContinuousDTMF, tlv.TLVs{tlv.Uint(0x01, callID)}); err != nil {
		return fmt.Errorf("stopping QMI Voice DTMF: %w", err)
	}
	return nil
}

// VoiceOriginateUSSD starts a 3GPP USSD session.
func (c *Client) VoiceOriginateUSSD(ctx context.Context, data VoiceUSSDData) (VoiceUSSDResult, error) {
	value, err := data.MarshalBinary()
	if err != nil {
		return VoiceUSSDResult{}, fmt.Errorf("originating QMI Voice USSD: %w", err)
	}
	var result VoiceUSSDResult
	err = c.withServiceClient(ctx, ServiceVoice, func(clientID uint8) error {
		resp, err := c.requestService(ctx, ServiceVoice, clientID, MessageVoiceOriginateUSSD, tlv.TLVs{tlv.Bytes(0x01, value)})
		if err != nil {
			return err
		}
		if err := result.UnmarshalTLVs(resp.TLVs); err != nil {
			return err
		}
		return resultOK(resp)
	})
	if err != nil {
		return result, fmt.Errorf("originating QMI Voice USSD: %w", err)
	}
	return result, nil
}

// VoiceAnswerUSSD replies to a network-initiated USSD request.
func (c *Client) VoiceAnswerUSSD(ctx context.Context, data VoiceUSSDData) error {
	value, err := data.MarshalBinary()
	if err != nil {
		return fmt.Errorf("answering QMI Voice USSD: %w", err)
	}
	if err := c.voiceResultRequest(ctx, MessageVoiceAnswerUSSD, tlv.TLVs{tlv.Bytes(0x01, value)}); err != nil {
		return fmt.Errorf("answering QMI Voice USSD: %w", err)
	}
	return nil
}

// VoiceCancelUSSD aborts the current USSD operation.
func (c *Client) VoiceCancelUSSD(ctx context.Context) error {
	if err := c.voiceResultRequest(ctx, MessageVoiceCancelUSSD, nil); err != nil {
		return fmt.Errorf("canceling QMI Voice USSD: %w", err)
	}
	return nil
}

// VoiceBindSubscription binds a Voice client to one modem subscription.
func (c *Client) VoiceBindSubscription(ctx context.Context, subscription VoiceSubscription) error {
	if subscription > VoiceSubscriptionTertiary {
		return fmt.Errorf("binding QMI Voice subscription: value %d is out of range", subscription)
	}
	if err := c.voiceResultRequest(ctx, MessageVoiceBindSubscription, tlv.TLVs{tlv.Uint(0x01, uint8(subscription))}); err != nil {
		return fmt.Errorf("binding QMI Voice subscription: %w", err)
	}
	return nil
}

// VoiceWatchDTMF subscribes to received and transmitted DTMF events.
func (c *Client) VoiceWatchDTMF(ctx context.Context) (<-chan VoiceDTMFEvent, error) {
	transport, err := c.indicationTransport()
	if err != nil {
		return nil, err
	}
	clientID, err := c.serviceClientID(ctx, ServiceVoice)
	if err != nil {
		return nil, fmt.Errorf("watching QMI Voice DTMF: %w", err)
	}
	watchCtx, cancel := context.WithCancel(ctx)
	indications, err := transport.Indications(watchCtx, ServiceVoice, clientID, MessageVoiceDTMF)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("watching QMI Voice DTMF: %w", err)
	}
	if err := c.acquireVoiceIndication(ctx, voiceIndicationDTMF); err != nil {
		cancel()
		return nil, err
	}
	out := make(chan VoiceDTMFEvent, 8)
	go func() {
		defer close(out)
		defer cancel()
		defer c.releaseVoiceIndication(voiceIndicationDTMF)
		for indication := range indications {
			var event VoiceDTMFEvent
			if err := event.UnmarshalTLVs(indication.TLVs); err != nil {
				return
			}
			select {
			case out <- event:
			case <-watchCtx.Done():
				return
			}
		}
	}()
	return out, nil
}

// VoiceWatchUSSD subscribes to USSD notifications and release indications.
func (c *Client) VoiceWatchUSSD(ctx context.Context) (<-chan VoiceUSSDEvent, error) {
	transport, err := c.indicationTransport()
	if err != nil {
		return nil, err
	}
	clientID, err := c.serviceClientID(ctx, ServiceVoice)
	if err != nil {
		return nil, fmt.Errorf("watching QMI Voice USSD: %w", err)
	}
	watchCtx, cancel := context.WithCancel(ctx)
	updates, err := transport.Indications(watchCtx, ServiceVoice, clientID, MessageVoiceUSSD)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("watching QMI Voice USSD: %w", err)
	}
	releases, err := transport.Indications(watchCtx, ServiceVoice, clientID, MessageVoiceUSSDRelease)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("watching QMI Voice USSD releases: %w", err)
	}
	if err := c.acquireVoiceIndication(ctx, voiceIndicationUSSD); err != nil {
		cancel()
		return nil, err
	}

	out := make(chan VoiceUSSDEvent, 8)
	go func() {
		defer close(out)
		defer cancel()
		defer c.releaseVoiceIndication(voiceIndicationUSSD)
		for updates != nil || releases != nil {
			var event VoiceUSSDEvent
			select {
			case indication, ok := <-updates:
				if !ok {
					updates = nil
					continue
				}
				if err := event.UnmarshalTLVs(indication.TLVs); err != nil {
					return
				}
			case _, ok := <-releases:
				if !ok {
					releases = nil
					continue
				}
				event.Released = true
			case <-watchCtx.Done():
				return
			}
			select {
			case out <- event:
			case <-watchCtx.Done():
				return
			}
		}
	}()
	return out, nil
}

func (c *Client) voiceResultRequest(ctx context.Context, id MessageID, tlvs tlv.TLVs) error {
	return c.withServiceClient(ctx, ServiceVoice, func(clientID uint8) error {
		resp, err := c.requestService(ctx, ServiceVoice, clientID, id, tlvs)
		if err != nil {
			return err
		}
		return resultOK(resp)
	})
}

func (c *Client) acquireVoiceIndication(ctx context.Context, registration voiceIndicationRegistration) error {
	c.watchMu.Lock()
	defer c.watchMu.Unlock()
	if c.voiceIndicationRefs == nil {
		c.voiceIndicationRefs = make(map[voiceIndicationRegistration]int)
	}
	if c.voiceIndicationRefs[registration] > 0 {
		c.voiceIndicationRefs[registration]++
		return nil
	}
	c.voiceIndicationRefs[registration] = 1
	if err := c.VoiceSetIndicationReport(ctx, voiceIndicationConfig(registration, true)); err != nil {
		delete(c.voiceIndicationRefs, registration)
		return err
	}
	return nil
}

func (c *Client) releaseVoiceIndication(registration voiceIndicationRegistration) {
	ctx, cancel := context.WithTimeout(context.Background(), monitorCleanupTimeout)
	defer cancel()

	c.watchMu.Lock()
	defer c.watchMu.Unlock()
	count := c.voiceIndicationRefs[registration]
	if count == 0 {
		return
	}
	if count > 1 {
		c.voiceIndicationRefs[registration]--
		return
	}
	delete(c.voiceIndicationRefs, registration)
	// Deregistration is best effort during watcher cleanup.
	_ = c.VoiceSetIndicationReport(ctx, voiceIndicationConfig(registration, false))
}

func voiceIndicationConfig(registration voiceIndicationRegistration, enabled bool) VoiceIndicationConfig {
	switch registration {
	case voiceIndicationCalls:
		return VoiceIndicationConfig{CallEvents: &enabled}
	case voiceIndicationDTMF:
		return VoiceIndicationConfig{DTMFEvents: &enabled}
	case voiceIndicationUSSD:
		return VoiceIndicationConfig{USSDEvents: &enabled}
	case voiceIndicationSupplementaryNotification:
		return VoiceIndicationConfig{SupplementaryNotificationEvents: &enabled}
	case voiceIndicationSupplementaryResult:
		return VoiceIndicationConfig{SupplementaryResultEvents: &enabled}
	case voiceIndicationModification:
		return VoiceIndicationConfig{ModificationEvents: &enabled}
	case voiceIndicationHandover:
		return VoiceIndicationConfig{HandoverEvents: &enabled}
	case voiceIndicationSpeech:
		return VoiceIndicationConfig{SpeechEvents: &enabled}
	case voiceIndicationPrivacy:
		return VoiceIndicationConfig{PrivacyEvents: &enabled}
	case voiceIndicationTTY:
		return VoiceIndicationConfig{TTYEvents: &enabled}
	default:
		return VoiceIndicationConfig{}
	}
}

// UnmarshalTLVs parses QMI Voice DTMF indication TLVs.
func (e *VoiceDTMFEvent) UnmarshalTLVs(tlvs tlv.TLVs) error {
	value, ok := tlv.Value(tlvs, 0x01)
	if !ok || len(value) < 3 {
		return errors.New("parsing QMI Voice DTMF: event TLV missing or truncated")
	}
	length := int(value[2])
	if length > 64 || len(value) != 3+length {
		return fmt.Errorf("parsing QMI Voice DTMF: digit length %d is invalid for TLV length %d", length, len(value))
	}
	event := VoiceDTMFEvent{CallID: value[0], Type: VoiceDTMFEventType(value[1]), Digits: string(value[3:])}
	var on uint8
	if err := parseVoiceOptionalUint8(tlvs, 0x10, &on, &event.OnLengthKnown); err != nil {
		return err
	}
	event.OnLength = VoiceDTMFOnLength(on)
	var off uint8
	if err := parseVoiceOptionalUint8(tlvs, 0x11, &off, &event.OffLengthKnown); err != nil {
		return err
	}
	event.OffLength = VoiceDTMFOffLength(off)
	if err := parseVoiceOptionalUint16(tlvs, 0x12, &event.Volume, &event.VolumeKnown); err != nil {
		return err
	}
	*e = event
	return nil
}

func validateVoiceDTMFDigits(digits string, maxLength int) error {
	if digits == "" {
		return errors.New("digits are empty")
	}
	if len(digits) > maxLength {
		return fmt.Errorf("digit length %d exceeds %d", len(digits), maxLength)
	}
	for i := range len(digits) {
		if !validVoiceDTMFDigit(digits[i]) {
			return fmt.Errorf("invalid digit %q", digits[i])
		}
	}
	return nil
}

func validVoiceDTMFDigit(digit byte) bool {
	return digit >= '0' && digit <= '9' || digit == '*' || digit == '#' || digit >= 'A' && digit <= 'D' || digit >= 'a' && digit <= 'd'
}

func voiceUint64TLV(kind byte, value uint64) tlv.TLV {
	return tlv.Bytes(kind, binary.LittleEndian.AppendUint64(nil, value))
}

func parseVoiceOptionalUint32(tlvs tlv.TLVs, kind byte, dst *uint32, known *bool) error {
	value, ok := tlv.Value(tlvs, kind)
	if !ok {
		return nil
	}
	if len(value) != 4 {
		return fmt.Errorf("parsing QMI Voice TLV 0x%02X: length %d, want 4", kind, len(value))
	}
	*dst = binary.LittleEndian.Uint32(value)
	*known = true
	return nil
}
