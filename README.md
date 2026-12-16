# navlink

[![GitHub tag](https://img.shields.io/github/v/tag/kalifun/navlink)](https://github.com/kalifun/navlink/tags)
[![Go Report Card](https://goreportcard.com/badge/github.com/kalifun/navlink)](https://goreportcard.com/report/github.com/kalifun/navlink)
[![GoDoc](https://godoc.org/github.com/kalifun/navlink?status.svg)](https://pkg.go.dev/github.com/kalifun/navlink)
[![License](https://img.shields.io/github/license/kalifun/navlink)](https://github.com/kalifun/navlink/blob/main/LICENSE)
[![Last commit](https://img.shields.io/github/last-commit/kalifun/navlink)](https://github.com/kalifun/navlink/commits/main)

[English](README.md) | [中文](README.zh.md)

`navlink` is a Go library for speaking VDA5050 over MQTT. One `Client` owns topics, typed inbound callbacks, and typed outbound publishes.

Message structs come from [`vda5050-types-go`](https://github.com/kalifun/vda5050-types-go). This module does not keep a second schema.

It covers:

* **Topics**: one resolver builds and parses `{interface}/{version}/{manufacturer}/{serial}/{channel}`.
* **Inbound**: `OnState`, `OnConnection`, `OnVisualization`, `OnFactsheet`, and raw `OnTopic`.
* **Outbound**: `PublishOrder` and `PublishInstantActions`, plus helpers for the official instant actions.
* **Publish results**: `ClassifyPublish` tells you whether the caller-supplied IDs may be reused.

## Installation

Go 1.25 or later.

```bash
go get github.com/kalifun/navlink
```

## Usage Example

```go
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/kalifun/vda5050-types-go/state"

	"github.com/kalifun/navlink"
)

func main() {
	client, err := navlink.New(navlink.Config{
		Broker:    "tcp://localhost:1883",
		ClientID:  "navlink-demo",
		Interface: "uagv",
		Version:   "v2",
	})
	if err != nil {
		log.Fatal(err)
	}

	client.OnState(func(ctx context.Context, env navlink.Envelope, st *state.State) error {
		fmt.Println(env.AGV.SerialNumber, st.LastNodeId)
		return nil
	})

	if err := client.Start(context.Background()); err != nil {
		log.Fatal(err)
	}
	defer client.Stop(context.Background())
}
```

Runnable examples:

```bash
go run ./examples/subscribe-state
go run ./examples/platform-wiring
go run ./examples/dispatch-egress-sketch
```

## Publishing

The caller fills `headerId`, `orderUpdateId`, and `actionId`. The library fills version, timestamp, and topic.

```go
res, err := client.AGV(mfr, sn).PublishOrder(ctx, ord)
switch navlink.ClassifyPublish(err) {
case navlink.PublishOutcomeAccepted:
	// The broker accepted the publish. The vehicle has not accepted the order.
	_ = res.Topic
case navlink.PublishOutcomeNotStarted:
	// These protocol IDs may be reused.
case navlink.PublishOutcomeUncertain:
	// Sent, then timed out or canceled. Do not reuse these IDs.
}
```

Obvious mistakes (`headerId == 0`, empty `orderId`, and similar) are rejected before MQTT. Adjust that with `Config.OutboundValidation`.

Helpers for the official instant actions: `CancelOrder`, `StartPause`, `StopPause`, `InitPosition`, `StateRequest`, `FactsheetRequest`, and parameter-less `StartCharging` / `StopCharging`. Any other `actionType` still goes through `PublishInstantActions`.

`Config.InboundPolicy` (for example `NewHeaderSequencePolicy()`) marks an envelope `Accept`, `Stale`, or `Duplicate`. Messages are not dropped by default.

`Config.IdentityMapper` writes `(manufacturer, serial)` onto `Envelope.RobotID`. Vendor fields go through `Config.Extensions` into `Envelope.Meta`. See [extend/README.md](extend/README.md).

The same `Client` talks to a real broker or to the `FakeBroker` in `testkit`.

API details: [pkg.go.dev/github.com/kalifun/navlink](https://pkg.go.dev/github.com/kalifun/navlink).

## Inbound

`OnState`, `OnConnection`, `OnVisualization`, `OnFactsheet`, and `OnTopic` run on an inbound worker. State, visualization, and factsheet for one vehicle stay in arrival order. `connection` and custom `OnTopic` filters each have their own queue. A burst of `connection` messages for one vehicle keeps only the latest payload.

Handlers must return quickly. Do not do HTTP, `Subscribe`, `Track`, `Release`, long lock holds, or a synchronous `Publish` inside them. Slow work and subscription changes belong in the caller's own goroutine.

`OnInboundDrop(topic, reason)`:

* `InboundDropped`: the message was discarded (the visualization queue was full).
* `InboundBackpressured`: the queue is full and the sender waits. The message is kept.

Call `Client.Release(manufacturer, serial)` when you no longer want that vehicle's inbound worker. It stops the worker and drops queued state, visualization, factsheet, and a connection update that has not been dispatched. It does not unsubscribe. A later message starts a new worker. Transports that do not implement `InboundReleaser` ignore the call.

`FleetSession` is optional. It does not subscribe to state just because a vehicle reports ONLINE. Call `Client.Track` when you want that. `FleetOptions.AutoTrackFromConnection` runs Track on a separate worker, off the inbound callbacks.

`Envelope.ReceivedAt` is when the message was queued. `DispatchedAt` is when the worker started it. `QueueWait()` is the difference. `Config.SlowInbound` and `OnSlowInbound` report a long queue wait or a slow handler. Handlers still run synchronously.

## Out of scope

navlink connects and exchanges VDA5050 messages. It does not:

* allocate `headerId`, `orderUpdateId`, or `actionId`
* choose new IDs after `PublishOutcomeUncertain`
* pick a vehicle, plan a path, control traffic, or decide when to charge
* decide which vehicle to subscribe to (call `Track` yourself)
* ship Redis, a cross-process event bus, or a multi-tenant gateway
* tell you how to structure the rest of your program

VDA traffic uses `Client` and `AGV`. Other MQTT traffic uses `Client.Transport()`.

History: [CHANGELOG.md](CHANGELOG.md).

## Development

This repo uses direnv and Nix (`.envrc` selects `github:kalifun/devshells#go-1_25`):

```bash
direnv allow
make test
make check   # generr + fmt + vet + test
```

Error codes are generated by [glitch](https://github.com/kalifun/glitch) from `errors/*.yaml`:

```bash
make generr
```

Do not edit the generated files under `internal/gerrors/`.

## Contributing

Issues and pull requests are welcome.

## License

MIT. See [LICENSE](LICENSE).
