package mbim

import (
	"context"
	"fmt"
	"slices"
	"time"

	mbimproto "github.com/damonto/wwan-go/mbim"
	"github.com/damonto/wwan-go/modem/contract"
	"github.com/damonto/wwan-go/modem/internal/watch"
)

const watchSIMRetryLimit = 30

func sendWatchError[T any](ctx context.Context, out chan<- Result[T], result Result[T]) {
	// The watcher terminates immediately after this best-effort error report.
	_ = contract.SendStreamResult(ctx, out, result)
}

func watchErrorResult[T any](value T, action string, err error) Result[T] {
	return Result[T]{Value: value, Err: fmt.Errorf("%s: %w", action, err)}
}

func (b *Backend) ensureWatchNotifications(ctx context.Context, requested ...mbimproto.DeviceServiceSubscribeEntry) error {
	b.notificationMu.Lock()
	defer b.notificationMu.Unlock()

	entries, changed := mergeWatchNotifications(b.notificationEntries, requested)
	if !changed {
		return nil
	}

	list, err := b.client.SetDeviceServiceSubscribeList(ctx, mbimproto.DeviceServiceSubscribeList{Entries: entries})
	if err != nil {
		return fmt.Errorf("enabling watch notifications: %w", err)
	}
	b.notificationEntries = list.Entries
	return nil
}

func mergeWatchNotifications(
	current []mbimproto.DeviceServiceSubscribeEntry,
	requested []mbimproto.DeviceServiceSubscribeEntry,
) ([]mbimproto.DeviceServiceSubscribeEntry, bool) {
	entries := make([]mbimproto.DeviceServiceSubscribeEntry, len(current))
	for i, entry := range current {
		entries[i] = mbimproto.DeviceServiceSubscribeEntry{ServiceID: entry.ServiceID, CIDs: slices.Clone(entry.CIDs)}
	}

	changed := false
	for _, request := range requested {
		index := slices.IndexFunc(entries, func(entry mbimproto.DeviceServiceSubscribeEntry) bool {
			return entry.ServiceID == request.ServiceID
		})
		if index < 0 {
			var cids []uint32
			for _, cid := range request.CIDs {
				if !slices.Contains(cids, cid) {
					cids = append(cids, cid)
				}
			}
			entries = append(entries, mbimproto.DeviceServiceSubscribeEntry{
				ServiceID: request.ServiceID,
				CIDs:      cids,
			})
			changed = true
			continue
		}
		// An empty CID list subscribes to every notification for the service.
		if len(entries[index].CIDs) == 0 {
			continue
		}
		if len(request.CIDs) == 0 {
			entries[index].CIDs = nil
			changed = true
			continue
		}
		for _, cid := range request.CIDs {
			if slices.Contains(entries[index].CIDs, cid) {
				continue
			}
			entries[index].CIDs = append(entries[index].CIDs, cid)
			changed = true
		}
	}
	return entries, changed
}

func (b *Backend) WatchStatus(ctx context.Context) (<-chan Result[Status], error) {
	watchCtx, cancel := context.WithCancel(ctx)
	radioEvents, err := b.client.WatchIndicationResults(watchCtx, mbimproto.ServiceBasicConnect, mbimproto.CIDRadioState)
	if err != nil {
		cancel()
		return watch.Poll(ctx, b.Status), nil
	}
	subscriberEvents, err := b.client.WatchIndicationResults(watchCtx, mbimproto.ServiceBasicConnect, mbimproto.CIDSubscriberReadyStatus)
	if err != nil {
		cancel()
		return watch.Poll(ctx, b.Status), nil
	}
	registrationEvents, err := b.client.WatchIndicationResults(watchCtx, mbimproto.ServiceBasicConnect, mbimproto.CIDRegisterState)
	if err != nil {
		cancel()
		return watch.Poll(ctx, b.Status), nil
	}
	packetEvents, err := b.client.WatchIndicationResults(watchCtx, mbimproto.ServiceBasicConnect, mbimproto.CIDPacketService)
	if err != nil {
		cancel()
		return watch.Poll(ctx, b.Status), nil
	}
	signalEvents, err := b.client.WatchIndicationResults(watchCtx, mbimproto.ServiceBasicConnect, mbimproto.CIDSignalState)
	if err != nil {
		cancel()
		return watch.Poll(ctx, b.Status), nil
	}
	if err := b.ensureWatchNotifications(ctx, mbimproto.DeviceServiceSubscribeEntry{
		ServiceID: mbimproto.ServiceBasicConnect,
		CIDs: []uint32{
			mbimproto.CIDRadioState,
			mbimproto.CIDSignalState,
			mbimproto.CIDRegisterState,
			mbimproto.CIDSubscriberReadyStatus,
			mbimproto.CIDPacketService,
		},
	}); err != nil {
		cancel()
		return watch.Poll(ctx, b.Status), nil
	}

	version := b.client.Version().MBIMExVersion
	out := make(chan Result[Status], 1)
	go func() {
		defer close(out)
		defer cancel()

		current, ok := watch.QueryAndSend(watchCtx, out, b.Status)
		if !ok {
			return
		}

		resync := time.NewTimer(watch.ResyncInterval)
		defer resync.Stop()
		simRetry := time.NewTicker(watch.PollInterval)
		defer simRetry.Stop()
		simRetryAttempts := 0
		for {
			var simRetryC <-chan time.Time
			if shouldRetrySIMState(current.SIM, simRetryAttempts) {
				simRetryC = simRetry.C
			}
			select {
			case <-watchCtx.Done():
				return
			case result, ok := <-radioEvents:
				if !ok {
					radioEvents = nil
					break
				}
				if result.Err != nil {
					sendWatchError(watchCtx, out, watchErrorResult(current, "watching radio state", result.Err))
					return
				}
				var radio mbimproto.RadioStateInfo
				if err := radio.UnmarshalBinary(result.Value.InformationBuffer); err != nil {
					sendWatchError(watchCtx, out, watchErrorResult(current, "decoding radio state indication", err))
					return
				}
				current.Power = powerState(radio)
				if !contract.SendStreamResult(watchCtx, out, Result[Status]{Value: current}) {
					return
				}
			case result, ok := <-subscriberEvents:
				if !ok {
					subscriberEvents = nil
					break
				}
				if result.Err != nil {
					sendWatchError(watchCtx, out, watchErrorResult(current, "watching subscriber status", result.Err))
					return
				}
				ready := mbimproto.SubscriberReadyStatusResponse{MBIMExVersion: version}
				if err := ready.UnmarshalBinary(result.Value.InformationBuffer); err != nil {
					sendWatchError(watchCtx, out, watchErrorResult(current, "decoding subscriber status indication", err))
					return
				}
				previousSIM := current.SIM
				current.SIM, _, _ = resolveSubscriberSIMState(watchCtx, ready.ReadyState, b.client)
				if previousSIM != current.SIM || current.SIM != SIMStateUnknown {
					simRetryAttempts = 0
				}
				if !contract.SendStreamResult(watchCtx, out, Result[Status]{Value: current}) {
					return
				}
			case result, ok := <-registrationEvents:
				if !ok {
					registrationEvents = nil
					break
				}
				if result.Err != nil {
					sendWatchError(watchCtx, out, watchErrorResult(current, "watching registration state", result.Err))
					return
				}
				registration := mbimproto.RegistrationStateInfo{MBIMExVersion: version}
				if err := registration.UnmarshalBinary(result.Value.InformationBuffer); err != nil {
					sendWatchError(watchCtx, out, watchErrorResult(current, "decoding registration state indication", err))
					return
				}
				applyRegistrationToStatus(&current, registration)
				if !contract.SendStreamResult(watchCtx, out, Result[Status]{Value: current}) {
					return
				}
			case result, ok := <-packetEvents:
				if !ok {
					packetEvents = nil
					break
				}
				if result.Err != nil {
					sendWatchError(watchCtx, out, watchErrorResult(current, "watching packet service", result.Err))
					return
				}
				packet := mbimproto.PacketServiceInfo{MBIMExVersion: version}
				if err := packet.UnmarshalBinary(result.Value.InformationBuffer); err != nil {
					sendWatchError(watchCtx, out, watchErrorResult(current, "decoding packet service indication", err))
					return
				}
				applyPacketToStatus(&current, packet)
				if !contract.SendStreamResult(watchCtx, out, Result[Status]{Value: current}) {
					return
				}
			case result, ok := <-signalEvents:
				if !ok {
					signalEvents = nil
					break
				}
				signal := decodeSignalIndication(result, version)
				if signal.Err != nil {
					sendWatchError(watchCtx, out, Result[Status]{Value: current, Err: signal.Err})
					return
				}
				current.SignalQuality = signal.Value.Quality
				if !contract.SendStreamResult(watchCtx, out, Result[Status]{Value: current}) {
					return
				}
			case <-simRetryC:
				simRetryAttempts++
				state, readErr := b.querySIMState(watchCtx)
				if watchCtx.Err() != nil {
					return
				}
				if readErr != nil || state == current.SIM {
					continue
				}
				current.SIM = state
				if state != SIMStateUnknown {
					simRetryAttempts = 0
				}
				if !contract.SendStreamResult(watchCtx, out, Result[Status]{Value: current}) {
					return
				}
			case <-resync.C:
				value, sent := watch.QueryAndSend(watchCtx, out, b.Status)
				if !sent {
					return
				}
				current = value
				simRetryAttempts = 0
				resync.Reset(watch.ResyncInterval)
			}

			if radioEvents == nil && subscriberEvents == nil && registrationEvents == nil && packetEvents == nil && signalEvents == nil {
				cancel()
				watch.ForwardPoll(ctx, out, b.Status)
				return
			}
		}
	}()
	return out, nil
}

func (b *Backend) watchBasicConnect(ctx context.Context, cid uint32) (<-chan mbimproto.WatchResult[mbimproto.Indication], error) {
	events, err := b.client.WatchIndicationResults(ctx, mbimproto.ServiceBasicConnect, cid)
	if err != nil {
		return nil, err
	}
	if err := b.ensureWatchNotifications(ctx, mbimproto.DeviceServiceSubscribeEntry{
		ServiceID: mbimproto.ServiceBasicConnect,
		CIDs:      []uint32{cid},
	}); err != nil {
		return nil, err
	}
	return events, nil
}

func (b *Backend) WatchSIM(ctx context.Context) (<-chan Result[SIMInfo], error) {
	watchCtx, cancel := context.WithCancel(ctx)
	events, err := b.watchBasicConnect(watchCtx, mbimproto.CIDSubscriberReadyStatus)
	if err != nil {
		cancel()
		return watch.Poll(ctx, b.SIMInfo), nil
	}

	version := b.client.Version().MBIMExVersion
	out := make(chan Result[SIMInfo], 1)
	go func() {
		defer close(out)
		defer cancel()
		current, ok := watch.QueryAndSend(watchCtx, out, b.SIMInfo)
		if !ok {
			return
		}

		resync := time.NewTimer(watch.ResyncInterval)
		defer resync.Stop()
		simRetry := time.NewTicker(watch.PollInterval)
		defer simRetry.Stop()
		simRetryAttempts := 0
		for {
			var simRetryC <-chan time.Time
			if shouldRetrySIMState(current.State, simRetryAttempts) {
				simRetryC = simRetry.C
			}
			select {
			case <-watchCtx.Done():
				return
			case result, ok := <-events:
				if !ok {
					cancel()
					watch.ForwardPoll(ctx, out, b.SIMInfo)
					return
				}
				if result.Err != nil {
					sendWatchError(watchCtx, out, watchErrorResult(SIMInfo{}, "watching subscriber status", result.Err))
					return
				}
				ready := mbimproto.SubscriberReadyStatusResponse{MBIMExVersion: version}
				if err := ready.UnmarshalBinary(result.Value.InformationBuffer); err != nil {
					sendWatchError(watchCtx, out, watchErrorResult(SIMInfo{}, "decoding subscriber status indication", err))
					return
				}
				previousSIM := current.State
				value, sent := watch.QueryAndSend(watchCtx, out, b.SIMInfo)
				if !sent {
					return
				}
				current = value
				if previousSIM != current.State || current.State != SIMStateUnknown {
					simRetryAttempts = 0
				}
			case <-simRetryC:
				simRetryAttempts++
				state, readErr := b.querySIMState(watchCtx)
				if watchCtx.Err() != nil {
					return
				}
				if readErr != nil || state == SIMStateUnknown {
					continue
				}
				value, sent := watch.QueryAndSend(watchCtx, out, b.SIMInfo)
				if !sent {
					return
				}
				current = value
				if current.State != SIMStateUnknown {
					simRetryAttempts = 0
				}
			case <-resync.C:
				value, sent := watch.QueryAndSend(watchCtx, out, b.SIMInfo)
				if !sent {
					return
				}
				current = value
				simRetryAttempts = 0
				resync.Reset(watch.ResyncInterval)
			}
		}
	}()
	return out, nil
}

func (b *Backend) WatchNetwork(ctx context.Context) (<-chan Result[NetworkStatus], error) {
	watchCtx, cancel := context.WithCancel(ctx)
	registrationEvents, err := b.client.WatchIndicationResults(watchCtx, mbimproto.ServiceBasicConnect, mbimproto.CIDRegisterState)
	if err != nil {
		cancel()
		return watch.Poll(ctx, b.NetworkStatus), nil
	}
	packetEvents, err := b.client.WatchIndicationResults(watchCtx, mbimproto.ServiceBasicConnect, mbimproto.CIDPacketService)
	if err != nil {
		cancel()
		return watch.Poll(ctx, b.NetworkStatus), nil
	}
	if err := b.ensureWatchNotifications(ctx, mbimproto.DeviceServiceSubscribeEntry{
		ServiceID: mbimproto.ServiceBasicConnect,
		CIDs:      []uint32{mbimproto.CIDRegisterState, mbimproto.CIDPacketService},
	}); err != nil {
		cancel()
		return watch.Poll(ctx, b.NetworkStatus), nil
	}

	version := b.client.Version().MBIMExVersion
	out := make(chan Result[NetworkStatus], 1)
	go func() {
		defer close(out)
		defer cancel()

		current, ok := watch.QueryAndSend(watchCtx, out, b.NetworkStatus)
		if !ok {
			return
		}

		resync := time.NewTimer(watch.ResyncInterval)
		defer resync.Stop()
		for {
			select {
			case <-watchCtx.Done():
				return
			case result, ok := <-registrationEvents:
				if !ok {
					registrationEvents = nil
					break
				}
				if result.Err != nil {
					sendWatchError(watchCtx, out, watchErrorResult(current, "watching registration state", result.Err))
					return
				}
				registration := mbimproto.RegistrationStateInfo{MBIMExVersion: version}
				if err := registration.UnmarshalBinary(result.Value.InformationBuffer); err != nil {
					sendWatchError(watchCtx, out, watchErrorResult(current, "decoding registration state indication", err))
					return
				}
				applyRegistration(&current, registration)
				if !contract.SendStreamResult(watchCtx, out, Result[NetworkStatus]{Value: current}) {
					return
				}
			case result, ok := <-packetEvents:
				if !ok {
					packetEvents = nil
					break
				}
				if result.Err != nil {
					sendWatchError(watchCtx, out, watchErrorResult(current, "watching packet service", result.Err))
					return
				}
				packet := mbimproto.PacketServiceInfo{MBIMExVersion: version}
				if err := packet.UnmarshalBinary(result.Value.InformationBuffer); err != nil {
					sendWatchError(watchCtx, out, watchErrorResult(current, "decoding packet service indication", err))
					return
				}
				applyPacketService(&current, packet)
				if !contract.SendStreamResult(watchCtx, out, Result[NetworkStatus]{Value: current}) {
					return
				}
			case <-resync.C:
				value, sent := watch.QueryAndSend(watchCtx, out, b.NetworkStatus)
				if !sent {
					return
				}
				current = value
				resync.Reset(watch.ResyncInterval)
			}

			if registrationEvents == nil && packetEvents == nil {
				cancel()
				watch.ForwardPoll(ctx, out, b.NetworkStatus)
				return
			}
		}
	}()
	return out, nil
}

func (b *Backend) WatchSignal(ctx context.Context) (<-chan Result[Signal], error) {
	subscribe := func(ctx context.Context) (<-chan mbimproto.WatchResult[mbimproto.Indication], error) {
		return b.watchBasicConnect(ctx, mbimproto.CIDSignalState)
	}
	version := b.client.Version().MBIMExVersion
	decode := func(result mbimproto.WatchResult[mbimproto.Indication]) Result[Signal] {
		return decodeSignalIndication(result, version)
	}
	return watch.Snapshots(ctx, subscribe, b.Signal, decode), nil
}

func decodeSignalIndication(result mbimproto.WatchResult[mbimproto.Indication], version uint16) Result[Signal] {
	if result.Err != nil {
		return watchErrorResult(Signal{}, "watching signal state", result.Err)
	}
	signal := mbimproto.SignalStateInfo{MBIMExVersion: version}
	if err := signal.UnmarshalBinary(result.Value.InformationBuffer); err != nil {
		return watchErrorResult(Signal{}, "decoding signal state indication", err)
	}
	return Result[Signal]{Value: signalFromState(signal)}
}

func applyRegistrationToStatus(status *Status, registration mbimproto.RegistrationStateInfo) {
	status.Registration = registrationState(registration.RegisterState)
	status.OperatorID = registration.ProviderID
	status.OperatorName = registration.ProviderName
}

func applyPacketToStatus(status *Status, packet mbimproto.PacketServiceInfo) {
	status.PacketService = PacketServiceState(packet.PacketServiceState)
	status.Technology = technologyFromDataClass(packet.CurrentDataClass)
}

func shouldRetrySIMState(state SIMState, attempts int) bool {
	return state == SIMStateUnknown && attempts < watchSIMRetryLimit
}
