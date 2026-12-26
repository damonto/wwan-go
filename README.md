# wwan-go

`wwan-go` is a Go protocol library for controlling cellular modems over QMI,
QRTR, MBIM, AT, and card-facing UICC access paths.

The repository separates modem protocols from SIM card business logic:

- Top-level protocol packages implement concrete primitives such as AT `+CSIM`, PC/SC CCID APDU transport, MBIM UICC low-level access, QMI UIM, and QRTR QMI transport.
- `apdu` implements APDU request/response encoding.
- `sim` adapts readers into higher-level SIM, USIM, and ISIM operations such as loading ICCID/IMSI identities, AKA, EAP-AKA, SMS-PP download, and SIM Toolkit.

The protocol clients do not depend on `sim`. Use `sim` only when you want card-level business behavior on top of a reader.

## Status

This is an early protocol extraction layer. The current focus is correctness, explicit transport selection, and small idiomatic APIs.

Implemented reader families:

- AT APDU transport over serial ports with `AT+CSIM`
- CCID APDU transport over PC/SC
- MBIM direct and proxy transports with UICC low-level access
- QMI direct and proxy transports
- QRTR direct Linux socket transport
- QCOM UIM primitives over QMI or QRTR
- SIM Toolkit over APDU, QMI CAT raw indications, and MBIM STK PAC

The implementation is pure Go. It does not use cgo and does not link against `libqmi`, `libmbim`, or `libqrtr-glib`.

## Requirements

- Go 1.26 or newer
- Linux for direct `/dev/cdc-wdm*` QMI/MBIM and QRTR socket support
- Linux or Windows for AT serial support
- PC/SC runtime for `ccid`

Install:

```sh
go get github.com/damonto/wwan-go
```

## Package Layout

```text
apdu                         APDU request/response encoding
at                           AT +CSIM APDU reader
ccid                         PC/SC CCID APDU reader
cdcwdm                       Linux cdc-wdm connection primitive
mbim                         MBIM protocol, proxy/direct dialers, UICC access
modem                        Linux modem discovery and unified QMI/MBIM operations
qcom                         QCOM client, QMI service primitives, constants, and transport contracts
qcom/idl                     Generated QMI service messages, enums, and codecs
qcom/idl/wire                Shared codecs for generated QMI service messages
qcom/qmi                     QMI/QMUX transport, proxy/direct dialers
qcom/qrtr                    QRTR transport for QMI services
qcom/tlv                     QCOM QMI TLV types, codecs, constructors, and lookup helpers
qcom/transport               Ordered indication queues and write coordination for QMUX and QRTR
sim                          SIM/USIM/ISIM card loading and high-level operations
sim/card                     Card-facing interfaces consumed by sim
sim/command                  APDU command helpers used by sim
sim/simfile                  SIM file parsers
sim/stk                      SIM Toolkit commands, envelopes, terminal profile, and BIP protocol types
sim/tlv                      BER-TLV helpers
```

## Transport Model

`qmi`, `mbim`, and `qrtr` separate protocol logic from connection setup.

QMI and MBIM require an explicit dialer option:

```go
qmi.Open(ctx, qmi.WithProxy("/dev/cdc-wdm0"))
qmi.Open(ctx, qmi.WithDirect("/dev/cdc-wdm0"))

mbim.Open(ctx, mbim.WithProxy("/dev/cdc-wdm0"), mbim.WithSlot(1))
mbim.Open(ctx, mbim.WithDirect("/dev/cdc-wdm0"), mbim.WithSlot(1))
```

Proxy mode connects to the existing daemon socket protocol (`qmi-proxy` or `mbim-proxy`) and passes the device path through that proxy protocol.

Direct mode opens the device node and performs framing in Go.

On Linux, an application can host the standard proxy sockets with
`modem/controlproxy.Manager`. Keep one manager for the lifetime of the
application. Call `Prepare(ctx, port)` for each discovered QMI or MBIM
control port before opening clients in proxy mode. If the socket already has
an owner, clients use that proxy. Otherwise the manager listens and opens
registered devices on demand, accepting clients running as root or its own
effective user. Call `Refresh` during discovery reconciliation to take over
if an external proxy exits, `Remove` on unplug (or `RemoveAbsent` with a
complete snapshot), and `Close` at shutdown.

QRTR is a Linux QRTR socket transport:

```go
transport, err := qrtr.Open(ctx)
```

## Modem Discovery

The `modem` package models one physical modem as a collection of ports. QMI
and MBIM are properties of individual control ports; a physical device does
not have one implicit protocol or preferred control node.

Linux discovery trusts the WWAN port type or the bound `qmi_wwan`/`cdc_mbim`
driver. It does not infer protocols from device names and does not send both
protocols to an unknown control node. `modem.Open` opens and validates only the
protocol declared by the selected port. Ports returned by `modem.Discover`
include their sysfs path; before opening, `modem.Open` checks that the kernel
still reports the same protocol and driver, and returns `modem.ErrPortChanged`
when a device node has been replaced. Explicitly constructed ports with an empty
`SysPath` skip this discovery-snapshot check.

Each network port records its owning QMI or MBIM device node in `ControlPath`.
This keeps data-interface selection unambiguous when one physical modem exposes
multiple control protocols.

```go
package main

import (
	"context"
	"log"

	"github.com/damonto/wwan-go/modem"
)

func main() {
	ctx := context.Background()

	devices, err := modem.Discover(ctx)
	if err != nil {
		log.Fatal(err)
	}
	for _, device := range devices {
		for _, port := range device.Ports {
			if port.Protocol() == modem.ProtocolUnknown {
				continue
			}
			opened, err := modem.Open(ctx, port, modem.AccessAuto)
			if err != nil {
				log.Fatal(err)
			}
			log.Printf("opened %s modem on %s", opened.Protocol(), opened.Port().Path)
			if err := opened.Close(); err != nil {
				log.Fatal(err)
			}
			return
		}
	}
	log.Fatal("no QMI or MBIM control port found")
}
```

### Data session lifetime

`Modem.Connect` returns a bearer owned by the modem. Use
`Bearer.Disconnect(ctx)` to request disconnection. If it fails and the bearer
is still listed by `Modem.Bearer(id)`, you can retry. `Bearer.Close()` cancels
pending commands and watches and releases local ownership even if the modem
rejects the disconnect. Repeated calls return the same close result.

`Modem.Close()` cancels pending connections and watches and waits for late
activations to be rolled back before closing the backend. Clients returned by
`Modem.QMIClient` and `Modem.MBIMClient` remain independently owned.

For an opened MBIM modem, use `Modem.OpenMBIMIMSPDN` to create a caller-owned
IMS data session. Internet bearers and IMS sessions allocate IDs through the
same backend. An unspecified IMS ID selects an available nonzero ID for its
Linux VLAN. The first Internet connection can reclaim active Internet contexts
among the IDs it can use. The backend skips reserved IDs and former IMS IDs.
Closing the modem also closes its managed IMS sessions.

## APDU Readers

AT and CCID expose the same APDU-style shape:

```go
type Transmitter interface {
	Transmit(ctx context.Context, req []byte) ([]byte, error)
	Close() error
}
```

### AT

```go
package main

import (
	"context"
	"log"

	"github.com/damonto/wwan-go/at"
)

func main() {
	ctx := context.Background()

	reader, err := at.Open("/dev/ttyUSB2", 115200)
	if err != nil {
		log.Fatal(err)
	}
	defer reader.Close()

	resp, err := reader.Transmit(ctx, []byte{0x00, 0xA4, 0x00, 0x04, 0x02, 0x3F, 0x00})
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("% X", resp)
}
```

### CCID

```go
package main

import (
	"context"
	"log"

	"github.com/damonto/wwan-go/ccid"
)

func main() {
	ctx := context.Background()

	names, err := ccid.ListReaders(ctx)
	if err != nil {
		log.Fatal(err)
	}
	if len(names) == 0 {
		log.Fatal("no PC/SC readers")
	}

	reader, err := ccid.Open(ctx, names[0])
	if err != nil {
		log.Fatal(err)
	}
	defer reader.Close()

	resp, err := reader.Transmit(ctx, []byte{0x00, 0xA4, 0x00, 0x04, 0x02, 0x3F, 0x00})
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("% X", resp)
}
```

## QCOM Client over QMI

Use `qmi.Open` to create a QMI transport, then `qcom.NewClient` to expose UIM, CAT, WDS, NAS, DMS, WDA, and IMS services.
The client lazily allocates one client ID for each QMI service it uses and reuses that ID until `Close`.
Always close the client so its cached service client IDs are explicitly released through `qmi-proxy`.
Long-running PDN and IMS sessions own additional client IDs and must also be closed independently.

Use `PDNSession.CloseContext(ctx)` to let the caller cancel the WDS Stop
Network request. The session still closes locally and attempts to release
its client ID within the cleanup timeout. Cancellation can leave the remote
state uncertain. `PDNSession.Close()` uses the same cleanup timeout without
caller cancellation.

```go
package main

import (
	"context"
	"log"

	"github.com/damonto/wwan-go/qcom"
	"github.com/damonto/wwan-go/qcom/qmi"
)

func main() {
	ctx := context.Background()

	transport, err := qmi.Open(ctx, qmi.WithProxy("/dev/cdc-wdm0"))
	if err != nil {
		log.Fatal(err)
	}

	client, err := qcom.NewClient(transport, qcom.WithSlot(1))
	if err != nil {
		log.Fatal(err)
	}
	defer client.Close()

	status, err := client.CardStatus(ctx)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("ready=%v", status.Ready())
}
```

Direct mode:

```go
transport, err := qmi.Open(ctx, qmi.WithDirect("/dev/cdc-wdm0"))
```

### Qualcomm service messages

The [IDL service index](qcom/idl/SERVICES.md) lists the covered service
versions, commands and indications. See the [coverage notes](qcom/idl/COVERAGE.md)
for the original gaps and the operations managed by the client.
This is a breaking change for users of the former `qcom` service API.
Import the generated service package under `qcom/idl`. For example, use
`nas.Service`, `nas.MessageGetServingSystem` and `nas.GetServingSystemRequest`
in place of the old root-package constants and request type. The root
`qcom.Request`, `Response` and `Indication` still represent transport frames.
Use the service package for enums and masks as well. Host IDL enum fields
and their constants have named Go types matching their wire width. For
example, set `IPFamilyPreference: new(wds.IPFamilyPrefIPv4)` in a
`wds.StartNetworkInterfaceRequest`. A negotiated `wds.IPFamily` is a
different type. Unknown enum values survive decoding and re-encoding.

The Go bindings build without the reference tree, Python or a C compiler.
Use generated requests directly for single commands. The following examples
assume an open client and the corresponding service imports.

| Operation | Call |
| --- | --- |
| Serving system | `qcom.Call(ctx, client, &nas.GetServingSystemRequest{})` |
| Preferred networks | `qcom.Call(ctx, client, &nas.GetPreferredNetworksRequest{})` |
| SIM ATR | `qcom.Call(ctx, client, &uim.GetATRRequest{Slot: uim.Slot(client.Slot())})` |
| eUICC metadata | `qcom.CallOnce(ctx, client, &uim.GetProfileInfoRequest{Slot: client.LogicalSlot(), ProfileID: uim.ProfileID1})` |
| LTE attach parameters | `qcom.Call(ctx, client, &wds.GetLTEAttachParamsRequest{})` |
| LTE attach profiles | `qcom.Call(ctx, client, &wds.GetLTEAttachPDNListRequest{})` |
| RF exposure state | `qcom.Call(ctx, client, &sar.RFGetStateRequest{})` |

`Slot()` returns the configured physical slot. `LogicalSlot()` returns the
logical slot selected by `ActivateSlot` and defaults to 1. Check optional
fields for nil before reading them. For example, `GetATRResponse.ATRValue`
can be absent even if the command succeeded.

Use the client helpers for
operations that manage a data session, scan or multi-part APDU transfer.
For example, the [NAS scan messages](qcom/idl/nas/scan_gen.go) define the
fields for both scan modes. The [incremental scan client](qcom/nas_scan.go)
validates the search settings, subscribes before starting and attempts to
abort the scan if the caller cancels the context.

For a single command, import `github.com/damonto/wwan-go/qcom` and
`github.com/damonto/wwan-go/qcom/idl/nas`. Given an open `client` and `ctx`:

```go
bands, err := qcom.Call(ctx, client, &nas.GetNR5GBandPriorityListRequest{})
if err != nil {
    return err
}
if bands.ConfiguredBandPriorityList != nil {
    log.Printf("NR band priority: %v", *bands.ConfiguredBandPriorityList)
}
```

- `qcom.Call` retries once if the modem explicitly rejects an invalid
  client ID. `qcom.CallOnce` never retries. Neither replays a request
  interrupted by a CID revocation. Use `qcom.CallPDN` for commands on an open PDN session.
  `qcom.CallPDC` assigns the token and waits for the corresponding result.
  `qcom.CallLOC` serializes commands that have an untagged completion.
  Provide a deadline for operations that wait for an indication.
- A failed QMI result can
  return both a decoded response and a typed error. The raw equivalents
  are `Client.Exchange` and `Client.ServiceIndications`.
- For UIM and CAT2 commands with an `IndicationToken`, set a unique
  token and use `ack, completion, err := qcom.CallAsync(ctx, client, req)`.
  It subscribes before sending and waits for the matching result. Supply
  a deadline. Canceling the wait does not cancel modem-side work. Long
  UIM file data uses a separate indication stream.
- `qcom.Subscribe[nas.SigInfoIndication](ctx, client)` installs a local
  subscription. Call `Next(ctx)` to receive ordered updates and `Close()`
  to unsubscribe. Subscribe before issuing a command that can produce
  immediate indications. The caller owns modem registrations, completion
  tokens, session cleanup and any changes to modem state. Avoid mixing
  low-level registration changes with managed watchers on the same CID.
  Managed watches subscribe before registration. If the modem rejects
  the CID during setup, the client repeats setup once on a fresh CID.
  Existing watches close when their endpoint is invalidated. Start a new
  watch to resume reporting.
- For offline use, call `req.MarshalTLVs()` or `resp.UnmarshalTLVs(values)`
  on a generated message. A nil optional
  field omits its TLV. A pointer to an empty slice sends an empty array.
  Decoding replaces the destination only on success. Use `qcom.NewRequest`
  to prepare a request for a separately managed transport. CTL allocation
  and release are reserved for the client when calling through `qcom.Call`.
- Use `ServiceVersions` on QMUX and, on services defining the common queries,
  `ServiceSupportedMessages` and `ServiceSupportedFields` to check firmware
  support. An IDL version describes the binding. Availability, permitted
  values and operation sequencing depend on the target firmware.

A CTL client ID revocation interrupts pending requests with
`qcom.ErrClientIDRevoked` and closes affected subscriptions. A subsequent
call can obtain a fresh cached ID. Close invalidated dedicated sessions
before creating replacements. Interrupted commands are never replayed on
revocation. Broadcast indications retain client ID `0xff`.

### AUTH sessions

Use `RunAKA` with an `auth.RunAKAAlgoRequest` from `qcom/idl/auth` and
check `AKAAlgoResult.AKAStatus` on the matching indication. Synchronization
failure can include response data even when the QMI exchange succeeded.

`StartEAPSession` takes an `auth.StartEAPSessionRequest`. Defer the session's
`Close` before exchanging packets. `SendPacket` uses the extended command
(up to 4,096 bytes), and `SendLegacyPacket` selects the older 256-byte
command explicitly. `WaitResult` reports acceptance or rejection. Request
`Credentials` or `LegacySessionKeys` on that same session. Use one managed
session per client and close it before closing the client.

### SIM, network scans and attach actions

- `ExtendedCardStatus` requests up to five logical slots. `CardStatus` and
  `WatchCardStatus` select extended status for logical slots 3 through 5.
  Physical slot information can include an EID and extended card state.
- `SendAPDUWithOptions` checks modem support before splitting commands
  larger than 1,024 bytes. It accepts at most 65,535 bytes. Long responses
  for APDU, transparent files and `ReadBERTLV` require indication support.
- Use `UIMEID` and `UIMProfiles` for discovery. `UIMProfiles` returns
  the generated `*uim.GetSIMProfileResponse`. `UIMAddProfile` takes a
  `uim.AddProfileRequest` and reports `uim.AddProfileIndication` values
  to the optional callback until installation finishes.
  Supply a deadline. Explicit consent uses `UIMProfileUserConsent`.
  Canceling the wait can leave a download running on the modem. The
  modem can require host HTTP support. In that case start
  `WatchUIMHTTP(ctx, maxBody, handler)` first and check its terminal error
  channel. It reassembles ordered requests and splits replies into
  acknowledged 2,048-byte chunks. The handler controls all network access,
  must validate modem-provided URLs and headers, and must honor cancellation.
- `NetworkScan` accepts `nas.PerformNetworkScanRequest` and returns
  `*nas.PerformNetworkScanResponse`. Per-network name sources and SIB2
  flags use the order of `NAS3GPPNetworkInfo`. RAT and MNC digit lists
  identify networks by MCC and MNC.
- `IncrementalNetworkScan` accepts `nas.PerformIncrementalNetworkScanRequest`
  and streams `nas.PerformIncrementalNetworkScanIndication`. Cancel its
  context when leaving a scan. `NASWatchServingSystem` now streams
  `nas.ServingSystemIndication`. Use `modem` for protocol-neutral status.
- `wds.GetLTEAttachParamsResponse` can include IPv4 addresses and IPv6 prefixes.
  `WDSSetLTEAttachPDNList` returns on acknowledgment. Use
  `WDSSetLTEAttachPDNListAndWait` to wait for detach or disconnect.
  The modem supplies no action token. Avoid starting another action while
  a previous one may still be in progress on the same endpoint.

## QCOM Client over QRTR

QRTR uses the top-level `qcom/qrtr` package. The direct dialer defaults
to the first matching announcement. Use
`qrtr.WithServiceInstance(nas.Service, 1, 0)` to select version 1,
instance 0 for NAS. A matching server removal or node departure interrupts
pending requests with `qrtr.ErrServiceRemoved`. The next call on a dialing
transport discovers a new endpoint. Re-establish sessions and subscriptions
after a disconnect. QRTR uses service sockets and has no CTL service.

```go
package main

import (
	"context"
	"log"

	"github.com/damonto/wwan-go/qcom"
	"github.com/damonto/wwan-go/qcom/qrtr"
)

func main() {
	ctx := context.Background()

	transport, err := qrtr.Open(ctx)
	if err != nil {
		log.Fatal(err)
	}

	client, err := qcom.NewClient(transport, qcom.WithSlot(1))
	if err != nil {
		log.Fatal(err)
	}
	defer client.Close()

	status, err := client.CardStatus(ctx)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("ready=%v", status.Ready())
}
```

## MBIM services

`Client.DeviceServices` lists the service UUIDs and CIDs advertised by the modem.
`Client.DeviceCaps` uses the extended capabilities layout when the device advertises
Basic Connect Extensions CID 6, including on MBIMEx 1.0 devices.

For devices advertising `mbim.CIDMSNetworkDenylist`, `Client.NetworkDenylist`
reads the SIM and network provider lists and their current state.
`Client.SetNetworkDenylist` replaces both persistent lists. An empty slice clears
both. Use `Client.WatchNetworkDenylistResults` to decode state change indications.

## MBIM UICC Low-Level Access

MBIM exposes UICC primitives directly from `mbim`.

```go
package main

import (
	"context"
	"log"

	"github.com/damonto/wwan-go/mbim"
)

func main() {
	ctx := context.Background()

	client, err := mbim.Open(ctx, mbim.WithProxy("/dev/cdc-wdm0"), mbim.WithSlot(1))
	if err != nil {
		log.Fatal(err)
	}
	defer client.Close()

	apps, err := client.ListApplications(ctx)
	if err != nil {
		log.Fatal(err)
	}
	for _, app := range apps {
		log.Printf("% X %s", app.AID, app.Label)
	}
}
```

Direct mode:

```go
client, err := mbim.Open(ctx, mbim.WithDirect("/dev/cdc-wdm0"), mbim.WithSlot(1))
```

## SIM Adaptation

`sim` consumes small card-facing interfaces from `sim/card`. It can work over AT, CCID, QMI UIM, or MBIM after adaptation.

APDU transports such as AT and CCID can be wrapped directly:

```go
package main

import (
	"context"
	"log"
	"log/slog"

	"github.com/damonto/wwan-go/at"
	"github.com/damonto/wwan-go/sim"
)

func main() {
	ctx := context.Background()

	tx, err := at.Open("/dev/ttyUSB2", 115200)
	if err != nil {
		log.Fatal(err)
	}

	reader, err := sim.NewReader(tx)
	if err != nil {
		log.Fatal(err)
	}

	card, err := sim.New(ctx, reader, slog.Default())
	if err != nil {
		log.Fatal(err)
	}
	defer card.Close()

	log.Printf("ICCID=%s IMSI=%s MCC=%s MNC=%s", card.ICCID(), card.IMSI(), card.MCC(), card.MNC())
}
```

Pass a logger when the caller owns logging:

```go
card, err := sim.New(ctx, reader, logger)
```

QCOM can be adapted with `sim.NewQCOM`:

```go
transport, err := qmi.Open(ctx, qmi.WithProxy("/dev/cdc-wdm0"))
if err != nil {
	return err
}
qcomClient, err := qcom.NewClient(transport, qcom.WithSlot(1))
if err != nil {
	return err
}
reader, err := sim.NewQCOM(qcomClient)
```

MBIM can be adapted with `sim.NewMBIM`:

```go
mbimClient, err := mbim.Open(ctx, mbim.WithProxy("/dev/cdc-wdm0"), mbim.WithSlot(1))
if err != nil {
	return err
}
reader, err := sim.NewMBIM(mbimClient)
```

Once loaded, `*sim.Card` exposes identity and authentication helpers:

```go
result, err := card.AKA(ctx, rand, autn)
result, err := card.EAPAKA(ctx, rand, autn)
```

## SIM Toolkit

STK hangs off the loaded card. The transport can be APDU (`sim.Reader` over AT or CCID), QCOM UIM, or MBIM; application code uses the same `card.STK()` entry point.

STK command and response types live in `github.com/damonto/wwan-go/sim/stk`:

```go
transport, err := qmi.Open(ctx, qmi.WithProxy("/dev/cdc-wdm0"))
if err != nil {
	return err
}
qcomClient, err := qcom.NewClient(transport, qcom.WithSlot(1))
if err != nil {
	return err
}
reader, err := sim.NewQCOM(qcomClient)
if err != nil {
	return err
}
card, err := sim.New(ctx, reader, slog.Default())
if err != nil {
	return err
}
defer card.Close()

toolkit, err := card.STK()
if err != nil {
	return err
}

return toolkit.Run(ctx, sim.STKCallbacks{
	DisplayText: func(ctx context.Context, cmd stk.DisplayTextCommand) (stk.TerminalResponse, error) {
		log.Print(cmd.Text.Value)
		return stk.OK(), nil
	},
	SetupMenu: func(ctx context.Context, cmd stk.SetupMenuCommand) (stk.TerminalResponse, error) {
		for _, item := range cmd.Items {
			log.Printf("%d %s", item.Identifier, item.Text.Value)
		}
		return stk.OK(), nil
	},
})
```

The terminal profile is derived from the callbacks. Missing callbacks are reported to the card as unsupported terminal capabilities; ordinary callback errors are converted to a best-effort terminal response before the error is returned.

Menu selection and other envelopes are sent through the same STK instance:

```go
_, err = toolkit.SendEnvelope(ctx, stk.MenuSelection(itemID, false))
```

On Qualcomm CAT, Bearer Independent Protocol channels are modem-owned. The host parses the BIP commands and sends the requested alpha/icon event confirmations, but it does not open TCP or UDP sockets. APDU and MBIM transports still support the shared STK command API, but no Host-owned BIP runtime is provided.

Transport notes:

- APDU transports use `TERMINAL PROFILE`, `STATUS`, `FETCH`, `TERMINAL RESPONSE`, and `ENVELOPE`. Polling is used when the reader has no proactive indication path.
- QCOM uses CAT/CAT2 raw proactive-command indications and sends raw terminal responses. The high-level `sim.QCOM` adapter registers event reports for the active run and does not change persistent modem CAT configuration.
- If an operator explicitly calls QMI CAT `SetConfiguration` with a custom terminal profile, `GetConfiguration` can confirm the modem setting immediately, but the UICC may not see changed terminal-profile bits until the next UICC initialization. Some cards support additional terminal profile after activation; many real deployments still require an explicit SIM power cycle. The library does not power-cycle SIMs implicitly.
- MBIM uses STK PAC, terminal response, and envelope CIDs. The host PAC profile is cleared when `Run` exits.

### QCOM CAT2 Event Ownership

On Qualcomm modems, CAT/CAT2 event registration is owned by QMI CAT client IDs. `SET_EVENT_REPORT` cannot replace another client's raw event registration; the modem returns `InvalidOperation` with a raw error mask when another CAT2 client already owns one of the requested bits.

When the modem is shared with other host software, prefer `qmi-proxy` and use CAT service-state probing before taking over ownership. The safe takeover flow is:

1. Allocate your CAT2 client through the normal `qcom.Client`.
2. Try `SET_EVENT_REPORT` once.
3. If the response reports a raw event conflict, read CAT `GET_SERVICE_STATE`.
4. Probe candidate CAT2 CIDs with `GET_SERVICE_STATE` and check `raw_client_mask`.
5. Release only the CID whose `raw_client_mask` owns the requested raw bits.
6. Retry `SET_EVENT_REPORT` with your CAT2 client.

The helper below implements that flow:

```go
callbacks := sim.STKCallbacks{
	DisplayText: func(ctx context.Context, cmd stk.DisplayTextCommand) (stk.TerminalResponse, error) {
		log.Print(cmd.Text.Value)
		return stk.OK(), nil
	},
}
profile := sim.ProfileFromCallbacks(callbacks)

claim, err := qcom.NewCAT(qcomClient).ForceClaimEvents(ctx, qcom.CATEventClaimConfig{
	RawMask:          profile.QMIEventMask(),
	FullFunctionMask: profile.QMIFullFunctionMask(),
})
if err != nil {
	return err
}
if claim.ReleasedClientID != 0 {
	log.Printf("released CAT2 owner CID %d", claim.ReleasedClientID)
}

toolkit, err := card.STK()
if err != nil {
	return err
}
return toolkit.Run(ctx, callbacks)
```

Keep the `qcom.Client` open for as long as the STK run is active. Closing it releases the CAT2 client and drops the claimed event registration.

This is still a deliberate takeover of another CAT2 client. Releasing the owner can disrupt whatever process or daemon owns that CAT2 CID until it reallocates a client or the modem is reset.

## Testing

Run all tests:

```sh
GOCACHE=/tmp/wwan-go-build go test ./...
```

Race-test the protocol packages:

```sh
GOCACHE=/tmp/wwan-go-build go test -race ./at ./mbim ./qcom ./qcom/qmi ./qcom/qrtr
```

Cross-compile the AT package:

```sh
GOOS=windows GOCACHE=/tmp/wwan-go-build go test -c -o /tmp/wwan-go-at-windows.test.exe ./at
GOOS=darwin GOCACHE=/tmp/wwan-go-build go test -c -o /tmp/wwan-go-at-darwin.test ./at
```

Check module tidiness:

```sh
GOCACHE=/tmp/wwan-go-build go mod tidy -diff
```

## Design Notes

- Protocol clients expose transport and protocol primitives. They should not depend on `sim`.
- `sim` provides card-level adaptation and business behavior on top of readers.
- QMI and MBIM require explicit proxy or direct mode selection.
- QRTR is a top-level QCOM transport package.
- Types implement Go standard interfaces such as `encoding.BinaryMarshaler`, `encoding.BinaryUnmarshaler`, `io.ReaderFrom`, and `io.WriterTo` where those interfaces naturally fit the wire format.

## License

This repository, is released under the [MIT License](LICENSE).
