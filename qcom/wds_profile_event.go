package qcom

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/damonto/wwan-go/qcom/idl/wds"
)

// WDSWatchProfileChanges enables profile notifications. The modem reports
// changes for the union of all active filters on the shared WDS endpoint.
func (c *Client) WDSWatchProfileChanges(ctx context.Context, profiles []wds.ProfileEventRegisterType) (<-chan wds.ProfileEventRegisterIndication, error) {
	if len(profiles) == 0 {
		return nil, errors.New("missing WDS profile filter")
	}
	filter := make(map[wds.ProfileEventRegisterType]bool)
	for _, p := range profiles {
		if p.ProfileType < wds.ProfileType3GPP || p.ProfileType > wds.ProfileTypeEpc {
			return nil, fmt.Errorf("invalid WDS profile type %d", p.ProfileType)
		}
		filter[p] = true
	}
	return watchEvent[wds.ProfileEventRegisterIndication](ctx, c, func(ctx context.Context, ep *watchEndpoint, enable bool) error {
		return ep.updateProfileEvents(ctx, filter, enable)
	})
}

func (ep *watchEndpoint) updateProfileEvents(ctx context.Context, filter map[wds.ProfileEventRegisterType]bool, enable bool) error {
	previous := ep.profiles
	next := make(map[wds.ProfileEventRegisterType]int)
	maps.Copy(next, previous)
	for p := range filter {
		if enable {
			next[p]++
		} else if next[p] > 1 {
			next[p]--
		} else {
			delete(next, p)
		}
	}
	if !enable || len(previous) == len(next) {
		ep.profiles = next
	}
	if len(previous) == len(next) {
		return nil
	}
	list := slices.SortedFunc(maps.Keys(next), func(a, b wds.ProfileEventRegisterType) int {
		if n := cmp.Compare(a.ProfileType, b.ProfileType); n != 0 {
			return n
		}
		return cmp.Compare(a.ProfileIndex, b.ProfileIndex)
	})
	configure := func(values []wds.ProfileEventRegisterType) error {
		return registerCommand(ctx, ep, &wds.ConfigureProfileEventListRequest{ProfileEventRegister: &values})
	}
	err := configure(list)
	if enable && err != nil {
		return err
	}
	if len(previous) == 0 || len(next) == 0 {
		e := registerCommand(ctx, ep, &wds.IndicationRegisterRequest{ReportProfileChangedEvents: new(boolByte(enable))})
		if e != nil && enable {
			// Restore the empty filter if the first activation fails.
			return errors.Join(e, configure(nil))
		}
		err = errors.Join(err, e)
	}
	ep.profiles = next
	return err
}
