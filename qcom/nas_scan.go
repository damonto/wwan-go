package qcom

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/damonto/wwan-go/qcom/idl/nas"
	"github.com/damonto/wwan-go/qcom/tlv"
)

// DefaultNASNetworkScanTimeout allows time to search every enabled RAT and band.
const DefaultNASNetworkScanTimeout = 3 * time.Minute

// NetworkScan uses the longer scan timeout and checks per-network array lengths.
// Use a context deadline to limit the search.
func (c *Client) NetworkScan(ctx context.Context, req nas.PerformNetworkScanRequest) (*nas.PerformNetworkScanResponse, error) {
	if err := validateNASScanType(req.ScanType); err != nil {
		return nil, err
	}
	if req.ScanScope != nil && *req.ScanScope > nas.ScanScopeAcqDb {
		return nil, fmt.Errorf("NAS scan scope %d is out of range", *req.ScanScope)
	}
	r, err := call(ctx, c, &req, true, DefaultNASNetworkScanTimeout)
	if err != nil {
		return nil, fmt.Errorf("scanning QMI NAS networks: %w", err)
	}
	if err := validateScanMetadata(len(optionalItems(r.NAS3GPPNetworkInfo)), r.NwNameSource, r.SIB2UprLayerIndValue); err != nil {
		return nil, err
	}
	return r, nil
}

func validateNASScanType(kind *nas.NwScanType) error {
	if kind != nil && *kind > nas.ScanTypeCellSearch {
		return fmt.Errorf("encoding QMI NAS network scan: scan type %d is out of range", *kind)
	}
	return nil
}

// NAS 0x112 indexes metadata by the original 3GPP list, excluding any
// additional networks reported only in the RAT or MNC digit arrays.
func validateScanMetadata(count int, sources *[]nas.NwNameSourceEnumType, sib2 *[]byte) error {
	if sources != nil && len(*sources) != count {
		return fmt.Errorf("NAS scan: %d name sources for %d networks", len(*sources), count)
	}
	if sib2 != nil && len(*sib2) != count {
		return fmt.Errorf("NAS scan: %d SIB2 values for %d networks", len(*sib2), count)
	}
	return nil
}

// IncrementalNetworkScan starts a scan and streams partial results until a
// terminal status arrives or ctx is canceled.
func (c *Client) IncrementalNetworkScan(
	ctx context.Context,
	config nas.PerformIncrementalNetworkScanRequest,
) (<-chan nas.PerformIncrementalNetworkScanIndication, error) {
	tlvs, err := incrementalScanFields(&config)
	if err != nil {
		return nil, err
	}
	transport, err := c.indicationTransportContext(ctx)
	if err != nil {
		return nil, fmt.Errorf("scanning QMI NAS networks incrementally: %w", err)
	}
	clientID, releaseClientID, err := c.sessionServiceClientID(ctx, nas.Service)
	if err != nil {
		return nil, fmt.Errorf("scanning QMI NAS networks incrementally: %w", err)
	}
	release := func() {
		if !releaseClientID {
			return
		}
		releaseCtx, cancel := context.WithTimeout(context.Background(), monitorCleanupTimeout)
		defer cancel()
		// Client-ID release is best effort after the scan has ended.
		_ = c.releaseServiceClientID(releaseCtx, nas.Service, clientID)
	}

	watchCtx, cancel := context.WithCancel(ctx)
	indications, err := transport.Indications(watchCtx, nas.Service, clientID, nas.MessagePerformIncrementalNetworkScan)
	if err != nil {
		cancel()
		release()
		return nil, fmt.Errorf("scanning QMI NAS networks incrementally: %w", err)
	}
	targetTransactionID, resp, err := c.startNASIncrementalNetworkScan(ctx, clientID, tlvs)
	if err != nil {
		cancel()
		release()
		return nil, fmt.Errorf("scanning QMI NAS networks incrementally: %w", err)
	}
	if err := resultOK(resp); err != nil {
		cancel()
		release()
		return nil, fmt.Errorf("scanning QMI NAS networks incrementally: %w", err)
	}

	out := make(chan nas.PerformIncrementalNetworkScanIndication, 8)
	go func() {
		defer close(out)
		defer cancel()
		defer release()
		terminal := false
		defer func() {
			if !terminal {
				c.abortNASIncrementalNetworkScan(clientID, targetTransactionID)
			}
		}()
		for indication := range indications {
			var update nas.PerformIncrementalNetworkScanIndication
			if err := update.UnmarshalTLVs(indication.TLVs); err != nil {
				return
			}
			if err := validateIncrementalScan(&update); err != nil {
				return
			}
			if !sendWatch(watchCtx, c, out, update) {
				return
			}
			if update.ScanStatus != nas.ScanStatusPartial && update.ScanStatus != nas.ScanStatusPartialPeriodic {
				terminal = true
				return
			}
		}
	}()
	return out, nil
}

func (c *Client) startNASIncrementalNetworkScan(
	ctx context.Context,
	clientID uint8,
	tlvs tlv.TLVs,
) (uint16, Response, error) {
	if err := c.mu.LockContext(ctx); err != nil {
		return 0, Response{}, err
	}
	defer c.mu.Unlock()
	if !c.isOpenLocked() {
		return 0, Response{}, errClientClosed
	}
	transactionID := c.nextTransactionID(nas.Service)
	resp, err := c.doRequest(ctx, Request{
		Service:       nas.Service,
		ClientID:      clientID,
		TransactionID: transactionID,
		MessageID:     nas.MessagePerformIncrementalNetworkScan,
		Timeout:       DefaultRequestTimeout,
		TLVs:          tlvs,
	})
	// A shared QMUX core assigns its own transaction IDs across leases.
	if resp.TransactionID != 0 {
		transactionID = resp.TransactionID
	}
	return transactionID, resp, err
}

func (c *Client) abortNASIncrementalNetworkScan(clientID uint8, targetTransactionID uint16) {
	ctx, cancel := context.WithTimeout(context.Background(), monitorCleanupTimeout)
	defer cancel()
	fields, err := (&nas.AbortRequest{TxID: targetTransactionID}).MarshalTLVs()
	if err != nil {
		return
	}
	resp, err := c.requestServiceWithTimeout(ctx, nas.Service, clientID, nas.MessageAbort, fields, monitorCleanupTimeout)
	if err == nil {
		// Abort is best effort; the scan is already being torn down locally.
		_ = resultOK(resp)
	}
}

func incrementalScanFields(req *nas.PerformIncrementalNetworkScanRequest) (tlv.TLVs, error) {
	if err := validateNASScanType(req.ScanType); err != nil {
		return nil, err
	}
	periodic := req.SearchPeriodicity != nil && *req.SearchPeriodicity != 0
	if req.SearchPeriodicityExt != nil {
		periodic = *req.SearchPeriodicityExt != 0
	}
	if max := req.MaxSearchTime; max != nil && (!periodic && *max >= 255 || periodic && *max == 0) {
		return nil, fmt.Errorf("NAS incremental scan: invalid maximum search time %d", *max)
	}
	for _, p := range optionalItems(req.PreferredPLMNList) {
		if p.MCC > 999 || p.MNC > 999 || p.MNCIncludesPCSDigit > 1 || p.MNCIncludesPCSDigit == 0 && p.MNC > 99 {
			return nil, fmt.Errorf("NAS incremental scan: invalid preferred PLMN %d/%d", p.MCC, p.MNC)
		}
	}
	return req.MarshalTLVs()
}

func validateIncrementalScan(r *nas.PerformIncrementalNetworkScanIndication) error {
	n := len(optionalItems(r.NASNetworkScanInfo))
	if r.SignalQuality != nil && len(*r.SignalQuality) != n || r.SignalStrength != nil && len(*r.SignalStrength) != n {
		return errors.New("NAS incremental scan: signal count differs from network count")
	}
	return validateScanMetadata(n, r.NwNameSource, r.SIB2UprLayerIndValue)
}
