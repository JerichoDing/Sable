# R-M0.3 交接文档：流式事件转发吞吐度量

> 交接对象：R-M0.4（Go 侧 Chat 视图）负责人
> 完成时间：2026-11-06 · 验收状态：**通过**（p99 = 2ms，目标 < 30ms）

## 验收结果

度量命令：`go test ./internal/pi/ -run TestBenchEventLatency -v -count=1`

| 指标 | 结果 | 目标 |
|---|---|---|
| 端到端单事件延迟 p99 | **2.0 ms** | < 30 ms ✅（15 倍余量） |
| p50 / p95 / max | 2.0 / 2.0 / 2.0 ms | — |
| 吞吐 | 610,454 events/s（1000×64B 事件，1.6ms 内） | 参考值 |
| 事件完整性 | 1000/1000 收到，0 丢弃 | 计量有效性断言 |

## 度量口径

- **单程转发延迟** = Go 收到事件的 `time.Now().UnixMilli()` − 事件内 `ts`（sidecar 发出时刻，`Date.now()`）。同机同源时钟，毫秒精度足够。
- 负载：echo 会话 bench 模式（`prompt "bench:1000:64"` → sidecar 立即回发 1000 个 64B 事件，无间隔），两轮取第二轮（第一轮暖机）。
- 该口径度量**管道开销**（sidecar JSON 序列化 → WebSocket → Go 解析 → channel 投递），不含模型生成时间（真实流 GLM-5.3 每秒约数十事件，远低于管道容量）。

## 实现内容

- 协议 `Event` 增加可选 `ts`（Unix 毫秒）：**Go 侧 `internal/protocol/protocol.go` 与 TS 侧 `sidecar/src/protocol.ts` 已同步**。sidecar 在 `main.ts` 的 `emit` 统一打戳（所有事件类型都带）。
- `sidecar/src/session.ts` EchoSession 支持 bench 协议：text 匹配 `bench:<n>:<size>` 时立即回发 n 个事件。
- `internal/pi/bench_test.go`：验收测试（暖机 + 分位数 + 吞吐 + 完整性/丢弃断言 + 30ms 阈值）。
- `internal/pi/transport.go`：事件通道容量 **256 → 4096**，并新增 `dropped` 计数（背压丢弃时累加）。`client.DroppedEvents()` 暴露给诊断/基准。

## 关键发现（0.4 必读）

1. **事件通道容量 256 不够 bench 突发**：首轮实测 1000 事件只收到 255（读循环丢最旧策略触发，且被丢的恰是"最旧"事件——延迟样本有偏）。已修为 4096 + 丢弃计数断言。**0.4 的 UI 消费循环若每事件做重活（如全量 markdown 重渲染），会再次触发背压丢弃**——务必增量渲染 + 定频 Invalidate（见下方指引）。
2. 毫秒级时间戳下 p50=p95=p99=2ms：本机 loopback + 小事件的转发开销稳定在 1–2ms。**30ms 预算实际上都留给 Go UI 侧**（解析、渲染节流）。
3. bench 的丢弃计数（`DroppedEvents()`）是生产诊断入口：Chat 卡顿排查先看它。

## 给 R-M0.4 的接入指引

目标：Go 侧 Chat 视图，`ui/markdown.Stream` 渲染 sidecar 流式输出（代码块/表格），`ui/editor` 中文 IME 输入。验收：60fps 滚动；50KB 长回答不卡顿。

- **数据源**：`pi.Client.Events()` 的 `message-delta` 增量拼接（`Text` 字段，UTF-8 安全切片已由 sidecar 保证——按字符切块）。
- **渲染策略（60fps 的关键）**：
  - 事件到达只做 `buffer += delta` + 标脏，**不要每事件重排 markdown**；
  - 按帧节流（≤60Hz）调 `markdown.Stream` 增量 API（Stream/Reveal 设计本身面向流式，见 mygo ui/markdown 文档与 cloudmusic 用例）；
  - 滚动跟随用 UI 框架的滚动锚点能力，避免每事件 `ScrollToBottom`。
- **50KB 压测入口**：echo bench 模式 `bench:800:64` ≈ 50KB；或在 bench 事件 size 上调到 51200 单块。建议加 `internal/chat` 的渲染压测（用 `ui.NewTester` 驱动，或纯逻辑层测 buffer/节流状态机——按 AGENTS.md 测试规范：只测会坏的行为）。
- **中文 IME**：`ui/editor` 自带（框架卖点之一）；测试聚焦「IME 组合中不发送半截拼音」「回车发送」。
- 协议无需改动（`message-delta` 已够 R-M0 渲染）；`tool-call` 事件的 UI 呈现 R-M1 做。
- 可复用：`internal/pi/client_test.go` 的 echo 会话管道（Chat 集成测试可以直接连真实 sidecar 进程跑）。

## 遗留/风险

- `ts` 为毫秒精度，粒度粗（p50=p95=p99 同为 2ms 即此故）；若未来需要亚毫秒分析，协议需加 `performance.now()` 双时钟口径（跨进程不可直接比，需成对测量）。
- bench 模式目前固定 64B/事件；50KB 单块场景未压（0.4 做渲染压测时顺带）。
- macOS Gatekeeper/签名问题同 R-M0.1（build.ts 已处理）。
