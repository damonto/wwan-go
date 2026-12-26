//go:build linux

package controlproxy

import (
	"bytes"
	"errors"
	"io"
	"maps"
	"slices"
	"time"

	"github.com/damonto/wwan-go/mbim"
)

// New libmbim clients receive standard indications before installing their
// own subscription. The device keeps this baseline while clients share it.
var mbimStandard = mbim.DeviceServiceSubscribeList{Entries: []mbim.DeviceServiceSubscribeEntry{
	{ServiceID: mbim.ServiceBasicConnect, CIDs: []uint32{mbim.CIDSubscriberReadyStatus, mbim.CIDRadioState, mbim.CIDPreferredProviders, mbim.CIDRegisterState, mbim.CIDPacketService, mbim.CIDSignalState, mbim.CIDConnect, mbim.CIDProvisionedContexts, mbim.CIDIPConfiguration, mbim.CIDEmergencyMode, mbim.CIDMulticarrierProviders}},
	{ServiceID: mbim.ServiceSMS, CIDs: []uint32{mbim.CIDSMSConfiguration, mbim.CIDSMSRead, mbim.CIDSMSMessageStoreStatus}},
	{ServiceID: mbim.ServiceUSSD, CIDs: []uint32{mbim.CIDUSSD}},
	{ServiceID: mbim.ServicePhonebook, CIDs: []uint32{mbim.CIDPhonebookConfiguration}},
	{ServiceID: mbim.ServiceSTK, CIDs: []uint32{mbim.CIDSTKPAC}},
}}

func mbimSubscribed(list mbim.DeviceServiceSubscribeList, f mbimFrame) bool {
	for _, entry := range list.Entries {
		if entry.ServiceID == f.service() && (len(entry.CIDs) == 0 || slices.Contains(entry.CIDs, f.cid())) {
			return true
		}
	}
	return false
}

func mbimMergeSubscriptions(lists []mbim.DeviceServiceSubscribeList) mbim.DeviceServiceSubscribeList {
	// A service with no CID array is a wildcard. Preserve it even when
	// another client subscribes to individual CIDs of the same service.
	all := make(map[[16]byte]map[uint32]bool)
	for _, list := range append(lists, mbimStandard) {
		for _, entry := range list.Entries {
			cids, ok := all[entry.ServiceID]
			if ok && cids == nil {
				continue
			}
			if len(entry.CIDs) == 0 {
				all[entry.ServiceID] = nil
				continue
			}
			if !ok {
				cids = make(map[uint32]bool)
				all[entry.ServiceID] = cids
			}
			for _, cid := range entry.CIDs {
				cids[cid] = true
			}
		}
	}
	var merged mbim.DeviceServiceSubscribeList
	for _, id := range slices.SortedFunc(maps.Keys(all), func(a, b [16]byte) int { return bytes.Compare(a[:], b[:]) }) {
		merged.Entries = append(merged.Entries, mbim.DeviceServiceSubscribeEntry{ServiceID: id, CIDs: slices.Sorted(maps.Keys(all[id]))})
	}
	return merged
}

func (d *mbimDevice) updateSubscriptions(p *mbimPeer, f mbimFrame, list mbim.DeviceServiceSubscribeList) error {
	d.subscriptionsMu.Lock()
	defer d.subscriptionsMu.Unlock()
	d.mu.Lock()
	lists := make([]mbim.DeviceServiceSubscribeList, 0, len(d.clients))
	for peer, subs := range d.clients {
		if peer != p {
			lists = append(lists, subs)
		}
	}
	if p != nil {
		lists = append(lists, list)
	}
	d.mu.Unlock()
	merged := mbimMergeSubscriptions(lists)
	encoded, err := merged.MarshalBinary()
	if err != nil {
		return err
	}
	if bytes.Equal(d.subscriptions, encoded) {
		d.mu.Lock()
		d.ackSubscriptionsLocked(p, f, list, mbim.StatusNone)
		d.mu.Unlock()
		return nil
	}
	req := mbim.DeviceServiceSubscribeListRequest{List: merged}
	wire, err := req.Request().MarshalBinary()
	if err != nil {
		return err
	}
	accepted := make(chan bool, 1)
	tid, err := d.send(wire, p, func(reply mbimFrame) {
		if reply.kind() == mbim.MessageTypeFunctionError {
			if p != nil {
				little.PutUint32(reply[8:], f.tid())
				p.send(reply)
			}
			accepted <- false
			return
		}
		status := mbim.Status(little.Uint32(reply[40:]))
		d.ackSubscriptionsLocked(p, f, list, status)
		accepted <- status == mbim.StatusNone
	})
	if err != nil {
		return err
	}
	select {
	case <-d.done:
		return io.ErrClosedPipe
	case <-time.After(30 * time.Second):
		d.mu.Lock()
		delete(d.pending, tid)
		d.mu.Unlock()
		// The modem may already have applied the update. Force the next SET
		// to reconcile the physical subscription with the live clients.
		d.subscriptions = nil
		return errors.New("timed out setting MBIM subscriptions")
	case ok := <-accepted:
		if ok {
			d.subscriptions = encoded
		}
		return nil
	}
}

// Queue the acknowledgement and change the filter under the same lock so the
// next device indication cannot overtake the acknowledgement.
func (d *mbimDevice) ackSubscriptionsLocked(p *mbimPeer, f mbimFrame, list mbim.DeviceServiceSubscribeList, status mbim.Status) {
	if p == nil {
		return // Reconciled after a client disconnected.
	}
	if status == mbim.StatusNone {
		d.clients[p] = list
	}
	p.send(f.reply(status, f.commandData()))
}
