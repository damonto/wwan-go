package qcom

import (
	"context"
	"log/slog"
)

type eventPointer[T any] interface {
	*T
	tlvUnmarshaler
	QMIIndication() (uint32, uint16)
}

// Subscribe locally first so a modem can report immediately during registration.
func watchEvent[T any, P eventPointer[T]](ctx context.Context, c *Client, reg registration) (<-chan T, error) {
	return watchMapped[T, T, P](ctx, c, reg, func(v T) T { return v })
}

// Decode and project on the same goroutine so endpoint invalidation also
// interrupts a blocked send to a slow consumer.
func watchMapped[T, U any, P eventPointer[T]](ctx context.Context, c *Client, reg registration, project func(T) U) (<-chan U, error) {
	service, id := P(new(T)).QMIIndication()
	ctx, streams, err := c.startWatch(ctx, ServiceType(service), reg, MessageID(id))
	if err != nil {
		return nil, err
	}
	input := streams.inputs[0]
	out := make(chan U, 8)
	go func() {
		defer close(out)
		defer streams.release()
		closing := c.lifetimeContext().Done()
		for {
			select {
			case <-ctx.Done():
				return
			case <-closing:
				return
			case event, ok := <-input:
				if !ok {
					return
				}
				var value T
				if err := P(&value).UnmarshalTLVs(event.TLVs); err != nil {
					slog.Warn("decode QMI indication", "service", service, "message", id, "error", err)
					continue
				}
				if !sendWatch(ctx, c, out, project(value)) {
					return
				}
			}
		}
	}()
	return out, nil
}

// Shared flags are independent. Change only the field owned by this event.
func watchFlag[T any, P eventPointer[T], R tlvUnmarshaler, M Command[R]](ctx context.Context, c *Client, request func(*uint8) M) (<-chan T, error) {
	_, id := P(new(T)).QMIIndication()
	return watchEvent[T, P](ctx, c, eventFlag(MessageID(id), request))
}

func eventFlag[R tlvUnmarshaler, M Command[R]](id MessageID, request func(*uint8) M) registration {
	return sharedEvent(id, func(ctx context.Context, ep *watchEndpoint, enable bool) error {
		return registerCommand(ctx, ep, request(new(boolByte(enable))))
	})
}

func sharedEvent(id MessageID, update registration) registration {
	return func(ctx context.Context, ep *watchEndpoint, enable bool) error {
		if enable {
			ep.refs[id]++
			if ep.refs[id] > 1 {
				return nil
			}
			if err := update(ctx, ep, true); err != nil {
				delete(ep.refs, id)
				return err
			}
			return nil
		}
		ep.refs[id]--
		if ep.refs[id] > 0 {
			return nil
		}
		delete(ep.refs, id)
		return update(ctx, ep, false)
	}
}

func eventMask(mask uint64, request func(context.Context, *watchEndpoint, uint64) error) registration {
	return func(ctx context.Context, ep *watchEndpoint, enable bool) error {
		if ep.masks == nil {
			ep.masks = make(map[uint64]int)
		}
		old := ep.mask()
		if enable {
			ep.masks[mask]++
		} else {
			ep.dropMask(mask)
		}
		next := ep.mask()
		if old == next {
			return nil
		}
		err := request(ctx, ep, next)
		if err != nil && enable {
			ep.dropMask(mask)
		}
		return err
	}
}

func (ep *watchEndpoint) mask() uint64 {
	result := ep.baseMask
	for mask := range ep.masks {
		result |= mask
	}
	return result
}

func (ep *watchEndpoint) dropMask(mask uint64) {
	ep.masks[mask]--
	if ep.masks[mask] == 0 {
		delete(ep.masks, mask)
	}
}
