package qmi

import (
	"github.com/damonto/wwan-go/qcom"
	"github.com/damonto/wwan-go/qcom/idl/ctl"
	"github.com/damonto/wwan-go/qcom/tlv"
)

type clientAddress struct {
	service qcom.ServiceType
	id      uint8
}

// Only addresses that have seen a CTL revocation need a reuse guard. An
// allocation on another lease must not revive the old lease's access.
type clientAccess struct {
	allocated bool
	owner     *transportLease
}

func clientIDAddress(v ctl.SvcClidType, err error) (clientAddress, bool) {
	if err != nil || v.QMISvcType == 0 || v.ClientID == 0 || v.ClientID == 0xff {
		return clientAddress{}, false
	}
	return clientAddress{qcom.ServiceType(v.QMISvcType), v.ClientID}, true
}

func releaseAddress(values tlv.TLVs) (clientAddress, bool) {
	var m ctl.ReleaseClientIDRequest
	err := m.UnmarshalTLVs(values)
	return clientIDAddress(m.SvcClientID, err)
}

func revokedAddress(ind qcom.Indication) (clientAddress, bool) {
	if ind.MessageID == ctl.MessageInvalidClientID {
		var m ctl.InvalidClientIDIndication
		err := m.UnmarshalTLVs(ind.TLVs)
		return clientIDAddress(m.SvcClientID, err)
	}
	var m ctl.RevokeClientIDIndication
	err := m.UnmarshalTLVs(ind.TLVs)
	return clientIDAddress(m.SvcClientID, err)
}

func assignedAddress(resp qcom.Response) (clientAddress, bool) {
	if resp.MessageID == ctl.MessageGetClientID {
		var m ctl.GetClientIDResponse
		err := m.UnmarshalTLVs(resp.TLVs)
		return clientIDAddress(m.SvcClientID, err)
	}
	var m ctl.ReleaseClientIDResponse
	err := m.UnmarshalTLVs(resp.TLVs)
	return clientIDAddress(m.SvcClientID, err)
}

// ClientIDRevoked reports whether the modem invalidated a service client
// and has not allocated that address to this lease again.
func (t *Transport) ClientIDRevoked(service qcom.ServiceType, id uint8) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.revokedLocked(clientAddress{service, id})
}

func (t *Transport) revokedLocked(addr clientAddress) bool {
	access, guarded := t.guards[addr]
	return guarded && (!access.allocated || access.owner != t.lease)
}

// The reader processes CTL messages in wire order. Applying the notification
// here avoids a delayed consumer invalidating a newly reallocated CID.
func (t *Transport) revokeLocked(ind qcom.Indication) []*subscription {
	if ind.Service != ctl.Service || (ind.MessageID != ctl.MessageRevokeClientID && ind.MessageID != ctl.MessageInvalidClientID) {
		return nil
	}
	addr, ok := revokedAddress(ind)
	if !ok {
		return nil
	}
	if t.guards == nil {
		t.guards = make(map[clientAddress]clientAccess)
	}
	t.guards[addr] = clientAccess{}
	for key, ch := range t.pending {
		if key.service == addr.service && key.client == addr.id {
			delete(t.pending, key)
			delete(t.pendingOwners, key)
			// Each pending transaction has its own buffered, single-result channel.
			ch <- responseResult{err: qcom.ErrClientIDRevoked}
		}
	}
	var stopped []*subscription
	for id, sub := range t.subs {
		if sub.service == addr.service && sub.client == addr.id {
			delete(t.subs, id)
			stopped = append(stopped, sub)
		}
	}
	return stopped
}

func (t *Transport) updateGuardLocked(resp qcom.Response, owner *transportLease) {
	if len(t.guards) == 0 || resp.Service != ctl.Service ||
		(resp.MessageID != ctl.MessageGetClientID && resp.MessageID != ctl.MessageReleaseClientID) || qcom.ResultError(resp.TLVs) != nil {
		return
	}
	addr, ok := assignedAddress(resp)
	if !ok {
		return
	}
	if _, guarded := t.guards[addr]; !guarded {
		return
	}
	if resp.MessageID == ctl.MessageGetClientID {
		t.guards[addr] = clientAccess{allocated: true, owner: owner}
	} else if access := t.guards[addr]; access.owner == owner {
		t.guards[addr] = clientAccess{}
	}
}
