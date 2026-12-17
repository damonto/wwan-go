package qcom

import (
	"context"
	"fmt"

	"github.com/damonto/wwan-go/qcom/idl/loc"
)

// LOCIndicationStatus reports a failure after an accepted LOC request.
type LOCIndicationStatus uint32

func (s LOCIndicationStatus) Error() string {
	text := map[LOCIndicationStatus]string{
		loc.IndicationStatusGeneralFailure:   "general failure",
		loc.IndicationStatusUnsupported:      "unsupported",
		loc.IndicationStatusInvalidParameter: "invalid parameter",
		loc.IndicationStatusEngineBusy:       "engine busy",
		loc.IndicationStatusPhoneOffline:     "phone offline",
		loc.IndicationStatusTimeout:          "timeout",
	}
	if description, ok := text[s]; ok {
		return "QMI LOC indication: " + description
	}
	return fmt.Sprintf("QMI LOC indication status %d", s)
}

// CallLOC subscribes before sending and waits for the matching operation
// result. LOC uses the command ID for correlation, so calls are serialized.
func CallLOC[R tlvUnmarshaler, I interface {
	tlvUnmarshaler
	LOCStatus() uint32
}](ctx context.Context, c *Client, cmd interface {
	Command[R]
	LOCCompletion() I
}) (I, error) {
	var zero I
	req, err := NewRequest(cmd)
	if err != nil {
		return zero, err
	}
	if err := c.locMu.LockContext(ctx); err != nil {
		return zero, err
	}
	defer c.locMu.Unlock()
	fields, err := c.operationResult(ctx, req)
	if err != nil {
		return zero, err
	}
	result := cmd.LOCCompletion()
	if err := result.UnmarshalTLVs(fields); err != nil {
		return zero, err
	}
	if status := result.LOCStatus(); status != loc.IndicationStatusSuccess {
		return result, LOCIndicationStatus(status)
	}
	return result, nil
}

// LOCRegisterEvents updates the base mask without dropping active watches.
func (c *Client) LOCRegisterEvents(ctx context.Context, config loc.RegisterEventsRequest) error {
	ep, err := c.watchEndpoint(ctx, loc.Service)
	if err != nil {
		return err
	}
	if err := ep.mu.LockContext(ctx); err != nil {
		return err
	}
	defer ep.mu.Unlock()
	previous := ep.baseMask
	ep.baseMask = config.EventRegistrationMask
	config.EventRegistrationMask = ep.mask()
	if err := registerCommand(ctx, ep, &config); err != nil {
		ep.baseMask = previous
		return err
	}
	return nil
}

// LOCWatchPositionReports enables the event until the context is canceled.
func (c *Client) LOCWatchPositionReports(ctx context.Context) (<-chan loc.PositionReportIndication, error) {
	return watchLOC[loc.PositionReportIndication](ctx, c, loc.EventRegistrationFlagPositionReport)
}

// LOCWatchGNSSSatelliteInfo enables the event until the context is canceled.
func (c *Client) LOCWatchGNSSSatelliteInfo(ctx context.Context) (<-chan loc.GNSSSvInfoIndication, error) {
	return watchLOC[loc.GNSSSvInfoIndication](ctx, c, loc.EventRegistrationFlagGNSSSatelliteInfo)
}

// LOCWatchInjectTimeRequests enables the event until the context is canceled.
func (c *Client) LOCWatchInjectTimeRequests(ctx context.Context) (<-chan loc.InjectTimeRequestIndication, error) {
	return watchLOC[loc.InjectTimeRequestIndication](ctx, c, loc.EventRegistrationFlagInjectTimeRequest)
}

// LOCWatchInjectPredictedOrbitsRequests enables the event until the context is canceled.
func (c *Client) LOCWatchInjectPredictedOrbitsRequests(ctx context.Context) (<-chan loc.InjectPredictedOrbitsRequestIndication, error) {
	return watchLOC[loc.InjectPredictedOrbitsRequestIndication](ctx, c, loc.EventRegistrationFlagInjectPredictedOrbitsRequest)
}

// LOCWatchInjectPositionRequests enables the event until the context is canceled.
func (c *Client) LOCWatchInjectPositionRequests(ctx context.Context) (<-chan loc.InjectPositionRequestIndication, error) {
	return watchLOC[loc.InjectPositionRequestIndication](ctx, c, loc.EventRegistrationFlagInjectPositionRequest)
}

// LOCWatchEngineState enables the event until the context is canceled.
func (c *Client) LOCWatchEngineState(ctx context.Context) (<-chan loc.EngineStateIndication, error) {
	return watchLOC[loc.EngineStateIndication](ctx, c, loc.EventRegistrationFlagEngineState)
}

// LOCWatchFixRecurrence enables the event until the context is canceled.
func (c *Client) LOCWatchFixRecurrence(ctx context.Context) (<-chan loc.FixRecurrenceTypeIndication, error) {
	return watchLOC[loc.FixRecurrenceTypeIndication](ctx, c, loc.EventRegistrationFlagFixSessionState)
}

// LOCWatchNMEA forwards sentences from the location engine.
func (c *Client) LOCWatchNMEA(ctx context.Context) (<-chan string, error) {
	return watchMapped(ctx, c, locEventMask(loc.EventRegistrationFlagNMEA), func(v loc.NMEAIndication) string {
		return v.NMEAString
	})
}

func watchLOC[T any, P eventPointer[T]](ctx context.Context, c *Client, mask uint64) (<-chan T, error) {
	return watchEvent[T, P](ctx, c, locEventMask(mask))
}

func locEventMask(mask uint64) registration {
	return eventMask(mask, func(ctx context.Context, ep *watchEndpoint, mask uint64) error {
		return registerCommand(ctx, ep, &loc.RegisterEventsRequest{EventRegistrationMask: mask})
	})
}
