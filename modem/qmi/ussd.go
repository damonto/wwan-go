package qmi

import (
	"context"
	"fmt"
	"slices"
	"unicode/utf16"

	"github.com/damonto/wwan-go/modem/contract"
	"github.com/damonto/wwan-go/modem/sms"
	"github.com/damonto/wwan-go/qcom"
	"github.com/damonto/wwan-go/qcom/idl/voice"
)

func (b *Backend) InitiateUSSD(ctx context.Context, text string) (USSDMessage, error) {
	data, err := encodeUSSD(text)
	if err != nil {
		return USSDMessage{}, err
	}
	result, err := qcom.Call(ctx, b.client, &voice.OrigUSSDRequest{UssInfo: data})
	if err != nil {
		return USSDMessage{}, err
	}
	message, err := ussdMessageFromResult(result)
	if err != nil {
		return USSDMessage{}, err
	}
	message.State = USSDStateNetworkResponse
	return message, nil
}

func (b *Backend) RespondUSSD(ctx context.Context, text string) (USSDMessage, error) {
	data, err := encodeUSSD(text)
	if err != nil {
		return USSDMessage{}, err
	}
	if _, err := qcom.Call(ctx, b.client, &voice.AnswerUSSDRequest{UssInfo: data}); err != nil {
		return USSDMessage{}, err
	}
	message, err := ussdMessageFromData(data)
	if err != nil {
		return USSDMessage{}, err
	}
	message.State = USSDStateActive
	return message, nil
}

func (b *Backend) CancelUSSD(ctx context.Context) error {
	if _, err := qcom.Call(ctx, b.client, &voice.CancelUSSDRequest{}); err != nil {
		return err
	}
	return nil
}

func (b *Backend) WatchUSSD(ctx context.Context) (<-chan Result[USSDMessage], error) {
	updates, err := b.client.VoiceWatchUSSD(ctx)
	if err != nil {
		return nil, err
	}
	out := make(chan Result[USSDMessage], 8)
	go func() {
		defer close(out)
		for update := range updates {
			if update.Released {
				if !contract.SendStreamResult(ctx, out, Result[USSDMessage]{Value: USSDMessage{State: USSDStateTerminated}}) {
					return
				}
				continue
			}
			message, err := ussdMessageFromEvent(update)
			if err != nil {
				contract.SendStreamResult(ctx, out, Result[USSDMessage]{Err: err})
				return
			}
			if !contract.SendStreamResult(ctx, out, Result[USSDMessage]{Value: message}) {
				return
			}
		}
	}()
	return out, nil
}

func encodeUSSD(text string) (voice.UssInfoType, error) {
	ascii := true
	for _, r := range text {
		if r > 0x7f {
			ascii = false
			break
		}
	}
	if ascii {
		return voice.UssInfoType{UssDcs: voice.UssDcsASCII, UssData: []byte(text)}, nil
	}
	data, err := sms.UCS2(text).MarshalBinary()
	if err != nil {
		return voice.UssInfoType{}, fmt.Errorf("encoding USSD: %w", err)
	}
	if len(data) > 255 {
		return voice.UssInfoType{}, fmt.Errorf("encoding USSD: payload length %d exceeds 255", len(data))
	}
	return voice.UssInfoType{UssDcs: voice.UssDcsUcs2, UssData: data}, nil
}

func ussdMessageFromResult(result *voice.OrigUSSDResponse) (USSDMessage, error) {
	if len(valueOrZero(result.UssInfoUtf16)) != 0 {
		text := sms.UCS2(string(utf16.Decode(valueOrZero(result.UssInfoUtf16))))
		data, err := text.MarshalBinary()
		if err != nil {
			return USSDMessage{}, fmt.Errorf("decoding USSD result: %w", err)
		}
		return USSDMessage{Text: text.String(), DCS: uint32(voice.UssDcsUcs2), Data: data}, nil
	}
	if result.UssInfo != nil {
		return ussdMessageFromData(*result.UssInfo)
	}
	return USSDMessage{}, nil
}

func ussdMessageFromEvent(event qcom.VoiceUSSDEvent) (USSDMessage, error) {
	message := USSDMessage{State: USSDStateNetworkResponse}
	if event.NotificationType == voice.FurtherUserActionRequired {
		message.State = USSDStateUserResponse
	}
	if len(valueOrZero(event.UssInfoUtf16)) != 0 {
		text := sms.UCS2(string(utf16.Decode(valueOrZero(event.UssInfoUtf16))))
		data, err := text.MarshalBinary()
		if err != nil {
			return USSDMessage{}, fmt.Errorf("decoding USSD event: %w", err)
		}
		message.Text = text.String()
		message.Data = data
		message.DCS = uint32(voice.UssDcsUcs2)
		return message, nil
	}
	if event.UssInfo != nil {
		decoded, err := ussdMessageFromData(*event.UssInfo)
		if err != nil {
			return USSDMessage{}, err
		}
		decoded.State = message.State
		return decoded, nil
	}
	return message, nil
}

func ussdMessageFromData(data voice.UssInfoType) (USSDMessage, error) {
	message := USSDMessage{DCS: uint32(data.UssDcs), Data: slices.Clone(data.UssData)}
	switch data.UssDcs {
	case voice.UssDcsASCII, voice.UssDcs8bit:
		message.Text = string(data.UssData)
	case voice.UssDcsUcs2:
		var text sms.UCS2
		if err := text.UnmarshalBinary(data.UssData); err != nil {
			return USSDMessage{}, fmt.Errorf("decoding USSD: %w", err)
		}
		message.Text = text.String()
	default:
		return USSDMessage{}, fmt.Errorf("decoding USSD: encoding %d is not supported", data.UssDcs)
	}
	return message, nil
}
