//go:build linux

package modem

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

const (
	ueventBufferSize  = 64 * 1024
	ueventSettleDelay = 50 * time.Millisecond
)

type ueventAction string

const ueventRemove ueventAction = "remove"

func (action ueventAction) MarshalText() ([]byte, error) {
	return marshalKernelName(string(action))
}

func (action *ueventAction) UnmarshalText(text []byte) error {
	return unmarshalKernelName(text, action)
}

type kernelUevent struct {
	action    ueventAction
	subsystem kernelSubsystem
	devName   string
	devPath   string
}

var errNotModemUevent = errors.New("not a modem uevent")

func (e kernelUevent) removesControlNode() bool {
	return e.action == ueventRemove && (e.subsystem == subsystemWWAN || e.subsystem == subsystemUSBMisc || e.subsystem == subsystemRPMsg)
}

func (e kernelUevent) controlNodeName() string {
	if name := strings.TrimSpace(e.devName); name != "" {
		return filepath.Base(name)
	}
	return filepath.Base(strings.TrimSpace(e.devPath))
}

type deviceUeventBatch struct {
	removals []kernelUevent
	rescan   bool
	stopped  bool
	err      error
}

type deviceUeventQueue struct {
	mu           sync.Mutex
	notify       chan struct{}
	removals     []kernelUevent
	removalNames map[string]struct{}
	rescan       bool
	stopped      bool
	err          error
}

func newDeviceUeventQueue() *deviceUeventQueue {
	return &deviceUeventQueue{
		notify:       make(chan struct{}, 1),
		removalNames: make(map[string]struct{}),
	}
}

func (q *deviceUeventQueue) push(event kernelUevent) {
	q.mu.Lock()
	if q.stopped {
		q.mu.Unlock()
		return
	}
	if event.removesControlNode() {
		name := event.controlNodeName()
		if name != "" && name != "." {
			if _, exists := q.removalNames[name]; !exists {
				q.removalNames[name] = struct{}{}
				q.removals = append(q.removals, event)
			}
		}
	}
	q.rescan = true
	q.mu.Unlock()
	q.signal()
}

func (q *deviceUeventQueue) stop(err error) {
	q.mu.Lock()
	if !q.stopped {
		q.stopped = true
		q.err = err
	}
	q.mu.Unlock()
	q.signal()
}

func (q *deviceUeventQueue) signal() {
	select {
	case q.notify <- struct{}{}:
	default:
	}
}

func (q *deviceUeventQueue) wait(ctx context.Context) bool {
	for {
		q.mu.Lock()
		ready := q.rescan || len(q.removals) > 0 || q.stopped
		q.mu.Unlock()
		if ready {
			return true
		}

		select {
		case <-q.notify:
		case <-ctx.Done():
			return false
		}
	}
}

func (q *deviceUeventQueue) take() deviceUeventBatch {
	q.mu.Lock()
	defer q.mu.Unlock()
	batch := deviceUeventBatch{
		removals: q.removals,
		rescan:   q.rescan,
		stopped:  q.stopped,
		err:      q.err,
	}
	q.removals = nil
	clear(q.removalNames)
	q.rescan = false
	return batch
}

// Discover returns physical modems with kernel-confirmed QMI and MBIM control
// ports plus their associated network and serial-port metadata.
func Discover(ctx context.Context) ([]Device, error) {
	return discover(ctx, discoveryConfig{sysRoot: defaultSysRoot, devRoot: defaultDevRoot, requireNode: true})
}

// WatchDevices reports an initial Present snapshot and later kernel-driven
// changes until ctx is canceled.
func WatchDevices(ctx context.Context) (<-chan Result[DeviceEvent], error) {
	fd, err := openUeventSocket()
	if err != nil {
		return nil, err
	}
	initial, err := Discover(ctx)
	if err != nil {
		_ = unix.Close(fd) // Cleanup cannot change the discovery error.
		return nil, err
	}

	out := make(chan Result[DeviceEvent], 32)
	go watchDevices(ctx, fd, initial, out)
	return out, nil
}

func openUeventSocket() (int, error) {
	fd, err := unix.Socket(unix.AF_NETLINK, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC|unix.SOCK_NONBLOCK, unix.NETLINK_KOBJECT_UEVENT)
	if err != nil {
		return -1, fmt.Errorf("opening modem uevent socket: %w", err)
	}
	if err := unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_RCVBUF, ueventBufferSize); err != nil {
		_ = unix.Close(fd) // Cleanup cannot change the socket-option error.
		return -1, fmt.Errorf("setting modem uevent receive buffer: %w", err)
	}
	if err := unix.Bind(fd, &unix.SockaddrNetlink{Family: unix.AF_NETLINK, Groups: 1}); err != nil {
		_ = unix.Close(fd) // Cleanup cannot change the bind error.
		return -1, fmt.Errorf("binding modem uevent socket: %w", err)
	}
	return fd, nil
}

func watchDevices(ctx context.Context, fd int, initial []Device, out chan<- Result[DeviceEvent]) {
	defer close(out)

	current := devicesByKey(initial)
	readerCtx, cancelReader := context.WithCancel(ctx)
	queue := newDeviceUeventQueue()
	readerDone := make(chan struct{})
	go func() {
		defer close(readerDone)
		readModemUevents(readerCtx, fd, queue)
	}()
	defer func() {
		cancelReader()
		<-readerDone
	}()

	for _, device := range initial {
		if !sendDeviceResult(ctx, out, Result[DeviceEvent]{Value: DeviceEvent{Type: DevicePresent, Device: device}}) {
			return
		}
	}

	for {
		if !queue.wait(ctx) || !waitUeventSettle(ctx) {
			return
		}
		batch := queue.take()
		if batch.rescan {
			next, err := Discover(ctx)
			if err != nil {
				sendDeviceResult(ctx, out, Result[DeviceEvent]{Err: err})
				return
			}
			var events []DeviceEvent
			current, events = reconcileDeviceEvents(current, batch.removals, next)
			for _, event := range events {
				if !sendDeviceResult(ctx, out, Result[DeviceEvent]{Value: event}) {
					return
				}
			}
		}
		if batch.err != nil {
			sendDeviceResult(ctx, out, Result[DeviceEvent]{Err: batch.err})
			return
		}
		if batch.stopped {
			return
		}
	}
}

func readModemUevents(ctx context.Context, fd int, queue *deviceUeventQueue) {
	defer func() {
		// The reader owns the socket, and no useful recovery is possible here.
		_ = unix.Close(fd)
	}()
	buf := make([]byte, ueventBufferSize)
	for {
		if err := ctx.Err(); err != nil {
			queue.stop(nil)
			return
		}
		pollFDs := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
		n, err := unix.Poll(pollFDs, 500)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			queue.stop(fmt.Errorf("waiting for modem uevent: %w", err))
			return
		}
		if n == 0 {
			continue
		}
		if pollFDs[0].Revents&(unix.POLLERR|unix.POLLHUP|unix.POLLNVAL) != 0 {
			queue.stop(fmt.Errorf("modem uevent socket stopped: revents=0x%X", uint16(pollFDs[0].Revents)))
			return
		}
		length, _, err := unix.Recvfrom(fd, buf, 0)
		if errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			queue.stop(fmt.Errorf("reading modem uevent: %w", err))
			return
		}
		var event kernelUevent
		if err := event.UnmarshalBinary(buf[:length]); err != nil {
			continue
		}
		queue.push(event)
	}
}

func (e *kernelUevent) UnmarshalBinary(data []byte) error {
	header, fields, _ := bytes.Cut(data, []byte{0})
	action, path, _ := bytes.Cut(header, []byte("@"))
	var subsystem, name []byte
	for field := range bytes.SplitSeq(fields, []byte{0}) {
		key, value, ok := bytes.Cut(field, []byte("="))
		if !ok {
			continue
		}
		switch string(key) {
		case "ACTION":
			action = value
		case "SUBSYSTEM":
			subsystem = value
		case "DEVNAME":
			name = value
		case "DEVPATH":
			path = value
		}
	}
	var decoded kernelUevent
	if err := decoded.subsystem.UnmarshalText(subsystem); err != nil {
		return errNotModemUevent
	}
	decoded.action = ueventAction(action)
	decoded.devName = string(name)
	decoded.devPath = string(path)
	*e = decoded
	return nil
}

func waitUeventSettle(ctx context.Context) bool {
	timer := time.NewTimer(ueventSettleDelay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}

func reconcileDeviceEvents(current map[string]Device, removals []kernelUevent, next []Device) (map[string]Device, []DeviceEvent) {
	nextByKey := devicesByKey(next)
	reconnected := make(map[string]struct{})
	// Re-created control nodes invalidate existing file descriptors even when
	// the settled discovery snapshot is otherwise identical.
	for _, removal := range removals {
		name := removal.controlNodeName()
		if name == "" || name == "." {
			continue
		}
		for key, before := range current {
			after, exists := nextByKey[key]
			if !exists {
				continue
			}
			if !deviceHasControlNode(before, name) || !deviceHasControlNode(after, name) {
				continue
			}
			reconnected[key] = struct{}{}
		}
	}
	return nextByKey, diffDevices(current, nextByKey, reconnected)
}

func deviceHasControlNode(device Device, name string) bool {
	for _, port := range device.Ports {
		if port.Protocol() == ProtocolUnknown {
			continue
		}
		if strings.TrimSpace(port.Name) == name || filepath.Base(strings.TrimSpace(port.Path)) == name || filepath.Base(strings.TrimSpace(port.SysPath)) == name {
			return true
		}
	}
	return false
}

func diffDevices(current, next map[string]Device, reconnected map[string]struct{}) []DeviceEvent {
	seen := make(map[string]struct{}, len(current)+len(next))
	for key := range current {
		seen[key] = struct{}{}
	}
	for key := range next {
		seen[key] = struct{}{}
	}

	events := make([]DeviceEvent, 0, len(seen)+len(reconnected))
	for _, key := range slices.Sorted(maps.Keys(seen)) {
		before, existed := current[key]
		after, exists := next[key]
		_, reconnect := reconnected[key]
		switch {
		case !existed && exists:
			events = append(events, DeviceEvent{Type: DeviceAdded, Device: cloneDevice(after)})
		case existed && !exists:
			events = append(events, DeviceEvent{Type: DeviceRemoved, Device: cloneDevice(before)})
		case existed && exists && reconnect:
			events = append(events,
				DeviceEvent{Type: DeviceRemoved, Device: cloneDevice(before)},
				DeviceEvent{Type: DeviceAdded, Device: cloneDevice(after)},
			)
		case existed && exists && !sameDevice(before, after):
			events = append(events, DeviceEvent{Type: DeviceChanged, Device: cloneDevice(after)})
		}
	}
	return slices.Clip(events)
}

func sendDeviceResult(ctx context.Context, out chan<- Result[DeviceEvent], result Result[DeviceEvent]) bool {
	if ctx.Err() != nil {
		return false
	}
	select {
	case out <- result:
		return true
	case <-ctx.Done():
		return false
	}
}
