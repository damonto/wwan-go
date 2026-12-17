package qcom

import (
	"context"
	"fmt"

	"github.com/damonto/wwan-go/qcom/idl/voice"
)

// VoiceUSSDEvent combines USSD notifications and network releases.
type VoiceUSSDEvent struct {
	voice.USSDIndication
	Released bool
}

// VoiceWatchUSSD subscribes to USSD notifications and release indications.
func (c *Client) VoiceWatchUSSD(ctx context.Context) (<-chan VoiceUSSDEvent, error) {
	reg := eventFlag(voice.MessageUSSD, func(flag *uint8) *voice.IndicationRegisterRequest {
		return &voice.IndicationRegisterRequest{USSDNotificationEvents: flag}
	})
	watchCtx, streams, err := c.startWatch(ctx, voice.Service, reg, voice.MessageUSSD, voice.MessageUSSDRelease)
	if err != nil {
		return nil, fmt.Errorf("watching QMI Voice USSD: %w", err)
	}
	updates, releases := streams.inputs[0], streams.inputs[1]
	out := make(chan VoiceUSSDEvent, 8)
	go func() {
		defer close(out)
		defer streams.release()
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
			if !sendWatch(watchCtx, c, out, event) {
				return
			}
		}
	}()
	return out, nil
}

// VoiceWatchCalls enables reporting until cancellation or client close.
func (c *Client) VoiceWatchCalls(ctx context.Context) (<-chan voice.AllCallStatusIndication, error) {
	return watchFlag[voice.AllCallStatusIndication](ctx, c, func(flag *uint8) *voice.IndicationRegisterRequest {
		return &voice.IndicationRegisterRequest{CallEvents: flag}
	})
}

// VoiceWatchDTMF enables reporting until cancellation or client close.
func (c *Client) VoiceWatchDTMF(ctx context.Context) (<-chan voice.DTMFIndication, error) {
	return watchFlag[voice.DTMFIndication](ctx, c, func(flag *uint8) *voice.IndicationRegisterRequest {
		return &voice.IndicationRegisterRequest{RegDTMFEvents: flag}
	})
}

// VoiceWatchSupplementaryNotifications enables reporting until cancellation or client close.
func (c *Client) VoiceWatchSupplementaryNotifications(ctx context.Context) (<-chan voice.SupsNotificationIndication, error) {
	return watchFlag[voice.SupsNotificationIndication](ctx, c, func(flag *uint8) *voice.IndicationRegisterRequest {
		return &voice.IndicationRegisterRequest{SuppsNotificationEvents: flag}
	})
}

// VoiceWatchSupplementaryResults enables reporting until cancellation or client close.
func (c *Client) VoiceWatchSupplementaryResults(ctx context.Context) (<-chan voice.SupsIndication, error) {
	return watchFlag[voice.SupsIndication](ctx, c, func(flag *uint8) *voice.IndicationRegisterRequest {
		return &voice.IndicationRegisterRequest{SupsEvents: flag}
	})
}

// VoiceWatchHandover enables reporting until cancellation or client close.
func (c *Client) VoiceWatchHandover(ctx context.Context) (<-chan voice.HandoverIndication, error) {
	return watchFlag[voice.HandoverIndication](ctx, c, func(flag *uint8) *voice.IndicationRegisterRequest {
		return &voice.IndicationRegisterRequest{HandoverEvents: flag}
	})
}

// VoiceWatchSpeechCodec enables reporting until cancellation or client close.
func (c *Client) VoiceWatchSpeechCodec(ctx context.Context) (<-chan voice.SpeechCodecInfoIndication, error) {
	return watchFlag[voice.SpeechCodecInfoIndication](ctx, c, func(flag *uint8) *voice.IndicationRegisterRequest {
		return &voice.IndicationRegisterRequest{SpeechEvents: flag}
	})
}

// VoiceWatchPrivacy enables reporting until cancellation or client close.
func (c *Client) VoiceWatchPrivacy(ctx context.Context) (<-chan voice.PrivacyIndication, error) {
	return watchFlag[voice.PrivacyIndication](ctx, c, func(flag *uint8) *voice.IndicationRegisterRequest {
		return &voice.IndicationRegisterRequest{RegVoicePrivacyEvents: flag}
	})
}

// VoiceWatchTTY enables reporting until cancellation or client close.
func (c *Client) VoiceWatchTTY(ctx context.Context) (<-chan voice.TtyIndication, error) {
	return watchFlag[voice.TtyIndication](ctx, c, func(flag *uint8) *voice.IndicationRegisterRequest {
		return &voice.IndicationRegisterRequest{TtyInfoEvents: flag}
	})
}

// VoiceWatchModifications reports changes to ongoing calls.
func (c *Client) VoiceWatchModifications(ctx context.Context) (<-chan voice.ModifiedIndication, error) {
	return watchFlag[voice.ModifiedIndication](ctx, c, func(flag *uint8) *voice.IndicationRegisterRequest {
		return &voice.IndicationRegisterRequest{ModificationEvents: flag}
	})
}
