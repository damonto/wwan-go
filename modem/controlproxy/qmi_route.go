//go:build linux

package controlproxy

import (
	"log/slog"
	"time"

	"github.com/damonto/wwan-go/qcom"
	"github.com/damonto/wwan-go/qcom/idl/ctl"
	"github.com/damonto/wwan-go/qcom/idl/uim"
	"github.com/damonto/wwan-go/qcom/idl/uimremote"
)

type qmiTransaction struct {
	address qmiAddress
	id      uint16
}

type qmiPending struct {
	client   *qmiPeer
	original uint16
	message  uint16
	expires  time.Time
}

// qmiRoutes belongs to one physical port. The device serializes access.
type qmiRoutes struct {
	next       byte
	pending    map[qmiTransaction]qmiPending
	owners     map[qmiAddress]*qmiPeer
	nextExpiry time.Time
}

func newQMIRoutes() qmiRoutes {
	return qmiRoutes{
		pending: make(map[qmiTransaction]qmiPending),
		owners:  make(map[qmiAddress]*qmiPeer),
	}
}

func (r *qmiRoutes) forget(client *qmiPeer) {
	client.remapped = nil
	for addr, owner := range r.owners {
		if client == owner {
			delete(r.owners, addr)
		}
	}
	// Keep outstanding transaction IDs reserved. A late reply from an
	// abandoned request must not reach a different client after reconnect.
	for key, request := range r.pending {
		if request.client == client {
			request.client = nil
			r.pending[key] = request
		}
	}
}

func (r *qmiRoutes) expire(now time.Time) {
	if now.Before(r.nextExpiry) {
		return
	}
	r.nextExpiry = now.Add(time.Second)
	for key, req := range r.pending {
		if !now.Before(req.expires) {
			r.remove(key, req)
		}
	}
}

func (r *qmiRoutes) remove(key qmiTransaction, req qmiPending) {
	delete(r.pending, key)
	if key.address.service != ctl.Service && key.id != req.original && req.client != nil {
		delete(req.client.remapped, qmiTransaction{key.address, req.original})
	}
}

// UIM and UIM Remote use payload tokens for deferred operations. Neither
// service refers to a previous header transaction ID in its requests.
func (r *qmiRoutes) uimWireID(addr qmiAddress) (uint16, bool) {
	for id := uint16(0xffff); id > 0; id-- {
		if _, busy := r.pending[qmiTransaction{addr, id}]; !busy {
			return id, true
		}
	}
	return 0, false
}

// request assigns a device-side CTL transaction number. Service transactions
// normally retain their IDs: vendor abort commands may refer to them.
func (r *qmiRoutes) request(client *qmiPeer, f qmiFrame) qcom.QMIError {
	now := time.Now()
	r.expire(now)
	addr := f.address()
	original := f.transaction()
	key := qmiTransaction{addr, original}
	if !f.control() {
		if addr.cid == 0xff {
			return qcom.QMIErrorInvalidClientID
		}
		// qmicli supports reopening a CID acquired by a previous process.
		if owner := r.owners[addr]; owner != nil && owner != client {
			return qcom.QMIErrorInvalidClientID
		}
		if client.remapped[key] {
			return qcom.QMIErrorInvalidTransactionID
		}
		if pending, busy := r.pending[key]; busy {
			if (addr.service != uim.Service && addr.service != uimremote.Service) ||
				(pending.client == client && pending.original == original) {
				return qcom.QMIErrorInvalidTransactionID
			}
			wireID, ok := r.uimWireID(addr)
			if !ok {
				return qcom.QMIErrorInvalidTransactionID
			}
			slog.Debug("QMI proxy remapped outstanding UIM transaction ID", "service", addr.service,
				"cid", addr.cid, "transaction", original, "wire_transaction", wireID)
			if client.remapped == nil {
				client.remapped = make(map[qmiTransaction]bool)
			}
			client.remapped[key] = true
			key.id = wireID
			f.setTransaction(wireID)
		}
		r.owners[addr] = client
	} else {
		if addr.cid != 0 {
			return qcom.QMIErrorInvalidClientID
		}
		id, ok := r.nextControlID()
		if !ok {
			return qcom.QMIErrorInvalidTransactionID
		}
		if f.message() == ctl.MessageReleaseClientID {
			target, ok := f.cidTLV(false)
			if !ok {
				return qcom.QMIErrorMalformedMessage
			}
			if owner := r.owners[target]; owner != nil && owner != client {
				return qcom.QMIErrorInvalidClientID
			}
			// libqmi untracks on release. A delayed acknowledgement may arrive
			// after the modem has reassigned this CID to another client.
			delete(r.owners, target)
		}
		key.id = id
		f.setTransaction(key.id)
	}
	r.pending[key] = qmiPending{client, original, f.message(), now.Add(5 * time.Minute)}
	return qcom.QMIErrorNone
}

func (r *qmiRoutes) nextControlID() (uint16, bool) {
	for range 255 {
		r.next++
		if r.next == 0 {
			r.next = 1
		}
		id := uint16(r.next)
		if _, busy := r.pending[qmiTransaction{id: id}]; !busy {
			return id, true
		}
	}
	return 0, false
}

func (r *qmiRoutes) response(f qmiFrame) *qmiPeer {
	key := qmiTransaction{f.address(), f.transaction()}
	req, ok := r.pending[key]
	if !ok || req.message != f.message() {
		return nil
	}
	r.remove(key, req)
	f.setTransaction(req.original)
	if f.control() && req.message == ctl.MessageGetClientID && req.client != nil {
		if addr, ok := f.cidTLV(true); ok {
			r.owners[addr] = req.client
		}
	}
	return req.client
}

func (r *qmiRoutes) indications(f qmiFrame) map[*qmiPeer]bool {
	recipients := make(map[*qmiPeer]bool)
	addr := f.address()
	if f.control() && (f.message() == ctl.MessageRevokeClientID || f.message() == ctl.MessageInvalidClientID) {
		if target, ok := f.cidTLV(false); ok {
			if owner := r.owners[target]; owner != nil {
				recipients[owner] = true
			}
			delete(r.owners, target)
		}
		return recipients
	}
	for registered, owner := range r.owners {
		if addr.service == registered.service && (addr.cid == 0xff || addr.cid == registered.cid) {
			recipients[owner] = true
		}
	}
	return recipients
}
