# wwan-go

wwan-go is a pure Go library for controlling cellular modems and working with
SIM cards. Use the [modem](modem/) package to discover devices on Linux and
manage data connections, signal reporting, and SMS over QMI or MBIM.

## Installation

Requires Go 1.26.3 or newer.

```sh
go get github.com/damonto/wwan-go
```

## Discover modem ports

A modem can expose several control ports. This example lists the device path
and protocol for each QMI or MBIM port on Linux.

```go
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/damonto/wwan-go/modem"
)

func main() {
	devices, err := modem.Discover(context.Background())
	if err != nil {
		log.Fatal(err)
	}
	for _, device := range devices {
		for _, port := range device.Ports {
			if protocol := port.Protocol(); protocol != modem.ProtocolUnknown {
				fmt.Println(port.Path, protocol)
			}
		}
	}
}
```

Pass the selected port to `modem.Open(ctx, port, modem.AccessAuto)` and close
the returned modem when done. Auto mode tries the proxy first and falls back
to direct access only if the proxy connection fails. Use `modem.AccessProxy`
or `modem.AccessDirect` to select the transport explicitly.

Use `errors.Is` and `errors.As` to inspect the cause of an operation's error.
For example, `errors.Is(err, modem.ErrPortChanged)` detects when a discovered
port's protocol or driver has changed by the time you call `modem.Open`.

If `ListMessages` encounters malformed records, it returns the readable
messages alongside a `*modem.MessageListError`. The error text shows the first
failure and how many others occurred. Its `Errors` field holds every failure.

## Protocol and SIM packages

| Package | Use |
| --- | --- |
| [qcom](qcom/) | Access Qualcomm services over [QMI/QMUX](qcom/qmi/) or [Linux QRTR sockets](qcom/qrtr/). |
| [mbim](mbim/) | Send MBIM and MBIMEx commands over a proxy or a Linux control device. |
| [sim](sim/) | Read SIM identities, authenticate, and handle [SIM Toolkit](sim/stk/) commands over AT, CCID, QMI UIM, or MBIM. |
| [at](at/), [ccid](ccid/), [apdu](apdu/) | Encode APDUs and exchange them over AT serial (Linux or Windows) or a smart card reader (requires a PC/SC runtime). |

### PC/SC readers

Use `ccid.ListReaders(ctx)` to discover readers and `ccid.Open(ctx, name)` for
a shared T=0 connection. Workflows that manage card-wide state can request
`ccid.OpenExclusive(ctx, name)` and reset the card with `ResetExclusive(ctx)`.
Both modes use the same CGO-free PC/SC backend and require the platform PC/SC
runtime.

### Qualcomm service messages

Use `qcom.Call(ctx, client, &nas.GetServingSystemRequest{})` to query the
serving network on an open QMI client. The [service index](qcom/idl/SERVICES.md)
lists the supported messages for each service.

## License

[MIT](LICENSE)
