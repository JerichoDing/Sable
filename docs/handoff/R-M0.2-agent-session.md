# R-M0.2 交接文档：createAgentSession 真实接入

> 交接对象：R-M0.3（流式事件转发吞吐度量）负责人
> 完成时间：2026-11-06 · 验收状态：**通过**（真实多轮工具调用 + 持久化 + 恢复全链路 PASS）

## 验收结果

验收命令：`cd sidecar && bun run scripts/e2e-poc.ts`（真实模型、真实文件副作用）

| 验收项 | 结果 |
|---|---|
| 多轮工具调用（读→改→汇报） | ✅ read `notes.txt` → write `notes2.txt` → bash `diff`，4 次工具调用 + 235 个流式 delta |
| 会话持久化 `~/.pilot` 兼容目录 | ✅ `~/.pilot/agent/sessions/--<encoded-cwd>--/<ts>_<id>.jsonl`（header/session/model_change/message 结构） |
| 会话恢复 | ✅ 同 `sessionId` 重建会话后模型记得上文（"紫色河马 42" 暗号测试 PASS） |
| Go 侧回归 | ✅ `go test ./internal/...` 全绿 |

## 实现内容（均在 sidecar/，Go 侧零改动）

- `sidecar/src/session.ts`：`piSessionFactory`（默认）——`createAgentSession({cwd, sessionManager, modelRuntime, model?})` 封装：
  - **会话目录**：`SessionManager.create(cwd, sessionDir)`，sessionDir = `~/.pilot/agent/sessions/--<encoded-cwd>--`（编码规则与 SDK 一致：去头斜杠、`/ \ :` → `-`）；
  - **恢复**：`sessionId` 非空 → `SessionManager.list(cwd, dir)` 按 id 匹配 → `SessionManager.open(path)`；找不到则按该 id 新建（同 pi CLI 行为）；
  - **模型**：`ModelRuntime.create({modelsPath?})` + `resolveCliModel({cliModel})`，支持 `"glm-5.3"`、`"provider/model"` 模糊匹配；不传用 settings.json 默认；
  - **事件映射**：`message_update(text_delta)` → `message-delta`；`tool_execution_start` → `tool-call`；`agent_end(!willRetry)` → `session-end`。
- `sidecar/src/channel.ts`：**渠道桥接**（R-M1.3 渠道管理页的雏形）。Pilot 注入的 `ANTHROPIC_BASE_URL` + `ANTHROPIC_AUTH_TOKEN/API_KEY` → 幂等生成 `~/.pilot/agent/models.json` 自定义 provider `pilot-anthropic`（api=`anthropic-messages`，`apiKey: "${ANTHROPIC_AUTH_TOKEN}"` 运行时 env 解析，**凭据不落盘**）。
- `sidecar/src/main.ts`：会话工厂选择——默认 `piSessionFactory`；`PI_SIDECAR_SESSION_MODE=echo` 用 mock（Go 测试与 R-M0.3 基准复用）。
- `sidecar/scripts/e2e-poc.ts`：端到端验收脚本（启动→RPC→真实任务→文件副作用断言）。

## 关键踩坑与决策（0.3/后续必读）

1. **默认模型可能是坏的**：本机 settings.json 的 `defaultModel: deepseek-v4-flash` 不在运行时模型目录里，API 调用返回**空 assistant 消息且无错误事件**（usage 全 0、content=[]，agent 正常 end）。诊断方式：看 `~/.pilot/agent/sessions/*.jsonl` 里 message entry 的 provider/model/usage。**建议 Go 侧永远显式传 model**（R-M1.3 渠道页职责）。
2. **anthropic 内置 provider 不能经 env 重定向 baseUrl**（`providers/anthropic.js` 的 baseUrl 固定）。走 Anthropic 兼容网关必须用 models.json 自定义 provider——`ProviderConfig.apiKey` 支持 `"${ENV_VAR}"` 模板（`resolve-config-value.js`），`authHeader: true` 时转 `Authorization: Bearer`。
3. **`ModelRuntime.create()` 默认读 `~/.pi/agent/`**（auth.json 凭据、models-store 目录）。会话目录与凭据目录是两回事：本方案凭据仍走 `~/.pi`（继承用户 pi CLI 登录），仅会话落 `~/.pilot`。
4. pi CLI（`node_modules/.bin/pi`）是诊断利器：`pi --model <id> -p "..."` 直接暴露 API 错误（如 deepseek key 401）。
5. **协议事件流有实测数据**：一次多轮任务约 4 tool-calls + 200+ deltas（GLM-5.3）。0.3 的 p99<30ms 度量应区分「单事件转发延迟」（管道开销）与「模型生成间隔」（数百 ms，与管道无关）。

## 给 R-M0.3 的接入指引

目标：端到端流式事件转发吞吐度量，p99 < 30ms（本机 WebSocket）。

- **度量口径**：sidecar 发出事件的时刻 → Go 收到事件的时刻。建议协议加一对测试方法（或复用 echo 会话）：
  - echo 模式（`PI_SIDECAR_SESSION_MODE=echo`）已提供恒定节奏流（8ms/块），但**没有时间戳**——建议在 `Event` 里加可选 `ts`（sidecar `performance.now()` 或 Date.now()），Go 侧对比本地时钟算单程延迟（同机时钟一致，无需 NTP 校正）。**协议改动记得 Go 先改、再同步 TS。**
  - 或加 RPC `bench.echo`：sidecar 立即回 N 个事件，测 RTT/2。
- 度量脚本建议放 `sidecar/scripts/` 或 `internal/pi/bench_test.go`（Go benchmark 或普通 test 输出 p50/p95/p99）。
- 注意 Go 侧 `transport.events` 通道容量 256：基准流量大时观察是否触发丢弃（`readLoop` 丢最旧逻辑），必要时临时调大。
- 可复用资产：`internal/pi/client_test.go` 的启动/连接样板；`sidecar/scripts/e2e-poc.ts` 的 WebSocket 客户端样板。

## 遗留/风险

- 模型凭据依赖 env 注入（Pilot 桌面环境）；裸机跑 e2e-poc.ts 需自带 `ANTHROPIC_BASE_URL`/`ANTHROPIC_AUTH_TOKEN`，否则走 `~/.pi/agent/auth.json` 的默认渠道（当前 deepseek key 已失效 401）。
- `tool_execution_update/end` 未映射（协议暂无对应事件类型）；R-M1 协议冻结时一并扩。
- thinking_delta 未转发（推理文本流）。R-M1 决定是否在 UI 显示 thinking。
- echo 会话忽略 `sessionId`/`projectRoot` 语义（mock 而已）。
