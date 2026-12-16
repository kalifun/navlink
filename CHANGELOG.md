# Changelog

## 0.9.5 — 2026-12-16

Callers release a per-AGV inbound worker themselves. Each inbound payload is decoded once.

### Added

- `Client.Release(manufacturer, serial)` stops that vehicle's inbound worker and
  drops queued state, visualization, factsheet, and a connection update that has
  not been dispatched. It does not unsubscribe. The library does not call it.
- `InboundReleaser` for transports that keep per-AGV workers. Others ignore `Release`.

### Fixed

- Inbound state, connection, visualization, and factsheet are unmarshaled once.
  Header checks use the embedded `ProtocolHeader`.

### Changed

- Public README is English, with `README.zh.md`. Install, badges, and pkg.go.dev
  match the other VDA libraries.

## 0.9.4 — 2026-09-09

Connection storms coalesce to latest state per AGV; tighter viz droppable check.

### Added

- MQTT connection lane: pending messages for the same `(manufacturer, serial)`
  collapse to the newest payload (latest wins) before dispatch.

### Changed

- Visualization droppable only when the topic looks like a VDA channel
  (`…/mfr/sn/visualization`), not any suffix match.

## 0.9.3 — 2026-09-09

Inbound delivery B: per-AGV shards, isolated connection/OnTopic lanes, drop reasons.

### Added

- MQTT inbound: `(manufacturer, serial)` shard workers for state/viz/factsheet;
  dedicated queues for `connection` and non-VDA `OnTopic` filters.
- `OnInboundDrop(topic, InboundDropReason)` with `InboundDropped` vs
  `InboundBackpressured`.

### Changed

- `Config.OnInboundDrop` signature gains a reason argument (breaking for callers
  that already hooked it).
- `InboundQueueSize` is the per-lane / per-shard buffer length.

## 0.9.2 — 2026-09-09

Inbound boundary P0: typed worker never Subscribe; AutoTrack opt-in and async.

### Changed

- `DefaultFleetOptions().AutoTrackFromConnection` is **false**. Prefer explicit
  `Client.Track` from a platform queue.
- `invokeConnection` no longer calls `FleetSession.HandleConnection` on the
  inbound path. Opt-in AutoTrack runs on a dedicated worker so Subscribe cannot
  stall typed handlers.
- README / handler godoc: ban Subscribe/Track/HTTP on the inbound path.

### Migration

1. Stop relying on ONLINE → automatic state subscribe.
2. After ONLINE (in your own goroutine), call `Track`, or set
   `FleetOptions.AutoTrackFromConnection = true` if you still want the helper.
3. Keep `On*` handlers memory-only.

## 0.9.1 — 2026-09-09

Inbound observability: enqueue vs worker start, and handler-must-be-fast docs.

### Added

- `Envelope.ReceivedAt` is the MQTT enqueue time (paho callback). `DispatchedAt`
  is when the inbound worker started. `QueueWait()` is the difference.
- Optional `Config.SlowInbound` + `OnSlowInbound` when queue wait or handler
  runtime meets the threshold (still synchronous; not auto-async).

### Changed

- README / handler godoc: `On*` / `OnTopic` must return quickly (no HTTP or
  long locks on the inbound worker).

## 0.9.0 — 2026-08-24

Public API surface: this library is consumed as `Client`, not as a bag of
transport packages. Replay / metrics / sim helpers move to **v0.10**.

### Added

- MIT license.

### Changed

- README is written as a standalone VDA5050 SDK (install + usage), without
  in-house product names.
- MQTT transport, outbound builder, in-process bus, fleet session, and generated
  error codes live under `internal/`. Import `navlink`, `extend`, `topic`,
  `facts`, or `testkit`.
- Fleet config is `Config.Fleet *FleetOptions` (`DefaultFleetOptions()`),
  not `session.Options`.

## 0.8.0 — 2026-08-21

Standard InstantAction helpers (protocol convenience, not scheduling).

### Added

- `AGVHandle` helpers for official VDA5050 instant actions: `StartPause`,
  `StopPause`, `InitPosition`, `StateRequest`, `FactsheetRequest`, and
  parameter-less `StartCharging` / `StopCharging`. Callers still supply
  `headerId` / `actionId`; results go through `PublishInstantActions` and
  `ClassifyPublish`.
- `InitPositionParams` matches the spec keys only: `x`, `y`, `theta`,
  `mapId`, `lastNodeId`.

### Changed

- `CancelOrder` uses `vda5050.ActionCancelOrder` from types-go v0.6.0
  (same on-wire string).

### Intentionally out of scope

OEM `actionType` (use `PublishInstantActions`), ID allocation, when to
pause/charge, async EventBus, `logReport`, 2.1 map actions, JSONL replay,
AGV-side sim APIs.

## 0.7.0 — 2026-08-20

Production MQTT and execution visibility.

### Added

- MQTT connection surface: optional `tls.Config`, `ConnectTimeout`, last will,
  `Client.Connected()`, `OnTransportUp` / `OnTransportDown`,
  `OnSubscriptionsRestored` (reconnect subscribe success/failure).
- `Config.QoS` is `*byte` (`QoSOf`). nil defaults order/instantActions publish
  to QoS 1 and visualization subscribe to 0; a pointer to 0 is real QoS 0.
- Inbound MQTT messages are dispatched off the paho callback (bounded queue;
  visualization may drop when full). `OnHandlerError` / `OnInboundDrop`.
- `ClassifyPublish` → `Accepted` / `NotStarted` / `Uncertain`.
  `MarkPublishAttempted` for transports. FakeBroker `FailNextPublish` /
  `HangNextPublish`.
- `examples/dispatch-egress-sketch` uses three-way outcomes (timeout is uncertain).
- `examples/platform-wiring` keeps VDA `On*` off the platform event bus.

### Changed

- MQTT `Publish` no longer treats QoS 0 as “use default”, and does not hold the
  transport lock while waiting for a token.
- Unset `Config.QoS` now publishes order/instantActions at QoS 1 (was QoS 0).
- Token wait uses `WaitTimeout` so a timed-out wait does not leak a `Wait()`
  goroutine.

### Intentionally out of scope

See README「非目标」。InstantAction helpers, async EventBus, JSONL replay, and
AGV-side sim APIs are not in this release.

## 0.6.0 — 2026-07-21

Execution-endpoint baseline for dispatcher / sim wiring.

### Changed

- **Execution-end outbound**: removed IdAllocator (`HeaderIDs` / `OrderUpdateIDs` /
  `ActionIDs`), `NextActionID`, and `SyncOrderUpdateFromVehicle`. Callers must set
  `headerId` / `orderUpdateId` / `actionId` before publish. Builder only fills
  version, timestamp, and blank manufacturer/serial.
- `CancelOrder(ctx, headerID, actionID)` now requires IDs from the orchestration layer.
- `PublishOrder` / `PublishInstantActions` / `CancelOrder` return `(PublishResult, error)`.

### Added

- **Outbound light validation**: reject obviously bad packets before MQTT
  (`OutboundValidationFailed` / `IsPublishValidationFailed`); configurable via
  `Config.OutboundValidation`.
- **Inbound header policy hook**: optional `InboundPolicy` +
  `NewHeaderSequencePolicy` annotate `Accept|Stale|Duplicate` (no drop by default).
- **Example** `examples/dispatch-egress-sketch`: GetNext → Publish → Record only on
  `PublishAccepted`.
- **Execution visibility**: `PublishResult` (topic/payload/header summary) plus
  `PublishAccepted` / `IsPublishNotStarted` / `IsPublishTimeout` /
  `IsPublishCanceled` / `IsPublishQoSRejected` / `IsPublishBrokerRejected`.
  MQTT token wait honors `ctx`. Nil order / instantActions returns InvalidConfig.
- Client / TopicResolver / typed On* / Envelope / AGV outbound (v0.1)
- FleetSession, ExtensionRegistry hook, Transport() layering (v0.3)
- Memory EventBus, L1 events, `examples/platform-wiring` (v0.4)
- testkit FakeBroker / Recording, facts.Apply (v0.5)
- Auto restore subscriptions after MQTT reconnect
- `AGVHandle.CancelOrder` convenience instantAction

### Intentionally out of scope

See README「非目标」。

