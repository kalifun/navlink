# navlink

[![GitHub tag](https://img.shields.io/github/v/tag/kalifun/navlink)](https://github.com/kalifun/navlink/tags)
[![Go Report Card](https://goreportcard.com/badge/github.com/kalifun/navlink)](https://goreportcard.com/report/github.com/kalifun/navlink)
[![GoDoc](https://godoc.org/github.com/kalifun/navlink?status.svg)](https://pkg.go.dev/github.com/kalifun/navlink)
[![License](https://img.shields.io/github/license/kalifun/navlink)](https://github.com/kalifun/navlink/blob/main/LICENSE)
[![Last commit](https://img.shields.io/github/last-commit/kalifun/navlink)](https://github.com/kalifun/navlink/commits/main)

[English](README.md) | [中文](README.zh.md)

`navlink` 是一个 Go 语言库，用 MQTT 收发 VDA5050。一个 `Client` 负责主题、强类型入站回调和强类型出站发布。

报文结构来自 [`vda5050-types-go`](https://github.com/kalifun/vda5050-types-go)。本库不另维护一份 schema。

它提供：

* **主题**：同一套解析器生成并解析 `{interface}/{version}/{manufacturer}/{serial}/{channel}`。
* **入站**：`OnState`、`OnConnection`、`OnVisualization`、`OnFactsheet`，以及原始的 `OnTopic`。
* **出站**：`PublishOrder`、`PublishInstantActions`，以及官方瞬时动作的 helper。
* **发布结果**：`ClassifyPublish` 说明调用方填的协议 ID 能不能再用。

## 安装

需要 Go 1.25 或更高版本。

```bash
go get github.com/kalifun/navlink
```

## 使用示例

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

可运行示例：

```bash
go run ./examples/subscribe-state
go run ./examples/platform-wiring
go run ./examples/dispatch-egress-sketch
```

## 发布

`headerId`、`orderUpdateId`、`actionId` 由调用方填写。库只补 version、timestamp 和 topic。

```go
res, err := client.AGV(mfr, sn).PublishOrder(ctx, ord)
switch navlink.ClassifyPublish(err) {
case navlink.PublishOutcomeAccepted:
	// broker 已收下。这不是「车已接受 order」
	_ = res.Topic
case navlink.PublishOutcomeNotStarted:
	// 这组协议 ID 可以再用
case navlink.PublishOutcomeUncertain:
	// 发出后超时或取消：不要复用这组 ID
}
```

明显错误（`headerId == 0`、空 `orderId` 等）会在进 MQTT 之前被拒绝。可用 `Config.OutboundValidation` 调整。

官方瞬时动作有 helper：`CancelOrder`、`StartPause`、`StopPause`、`InitPosition`、`StateRequest`、`FactsheetRequest`，以及无参的 `StartCharging` / `StopCharging`。其它 `actionType` 仍走 `PublishInstantActions`。

`Config.InboundPolicy`（例如 `NewHeaderSequencePolicy()`）在 envelope 上标注 `Accept`、`Stale` 或 `Duplicate`。默认不丢包。

`Config.IdentityMapper` 把 `(manufacturer, serial)` 写到 `Envelope.RobotID`。厂商字段走 `Config.Extensions`，结果在 `Envelope.Meta`。见 [extend/README.md](extend/README.md)。

同一套 `Client` 可对接真实 MQTT，或 `testkit` 里的 FakeBroker。

接口细节见 [pkg.go.dev/github.com/kalifun/navlink](https://pkg.go.dev/github.com/kalifun/navlink)。

## 入站

`OnState`、`OnConnection`、`OnVisualization`、`OnFactsheet`、`OnTopic` 跑在入站 worker 上。同一辆车的 state、visualization、factsheet 按到达顺序处理。`connection` 和自定义 `OnTopic` 各有自己的队列。同一辆车的 connection 在投递前只保留最新一条。

这些回调必须很快返回。不要在里面做 HTTP、`Subscribe`、`Track`、`Release`、长时间持锁，或同步 `Publish`。慢工作和订阅变更放到调用方自己的 goroutine。

`OnInboundDrop(topic, reason)`：

* `InboundDropped`：消息已丢弃（visualization 队列满）
* `InboundBackpressured`：队列满，发送方会等待，这条消息还在

不再需要某辆车的入站 worker 时，调用 `Client.Release(manufacturer, serial)`。它停掉这个 worker，并丢掉还排着的 state、visualization、factsheet，以及尚未投递的 connection。不退订。之后如果还有报文进来，会再开一个 worker。没有实现 `InboundReleaser` 的 Transport 会忽略这次调用。

`FleetSession` 是可选助手。它不会因为 ONLINE 就自动订阅 state。需要时调用 `Client.Track`。`FleetOptions.AutoTrackFromConnection` 把 Track 放到单独的 worker，不占用上面的入站回调。

`Envelope.ReceivedAt` 是报文入队的时刻，`DispatchedAt` 是 worker 开始处理的时刻，`QueueWait()` 是两者之差。`Config.SlowInbound` 和 `OnSlowInbound` 在队列等待或回调过久时通知你。回调仍然是同步的。

## 不做的事

navlink 只接入和收发 VDA5050，不做这些事：

* 分配 `headerId`、`orderUpdateId`、`actionId`
* `PublishOutcomeUncertain` 之后换一组 ID 再发
* 选车、路径规划、交通管制、何时充电
* 决定订阅哪辆车（需要时自己调用 `Track`）
* 内置 Redis、跨进程 EventBus 或多租户网关
* 规定调用方如何组织自己的程序

VDA 收发走 `Client` 和 `AGV`。其它 MQTT 消息走 `Client.Transport()`。

变更记录见 [CHANGELOG.md](CHANGELOG.md)。

## 开发

本仓库用 direnv 和 Nix（`.envrc` 选择 `github:kalifun/devshells#go-1_25`）：

```bash
direnv allow
make test
make check   # generr + fmt + vet + test
```

错误码由 [glitch](https://github.com/kalifun/glitch) 从 `errors/*.yaml` 生成：

```bash
make generr
```

不要手改 `internal/gerrors/` 里的生成文件。

## 贡献

欢迎提 issue 和 pull request。

## 许可证

MIT。见 [LICENSE](LICENSE)。
