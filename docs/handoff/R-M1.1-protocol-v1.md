# R-M1.1 交接文档：sidecar 协议冻结 v1

> 交接对象：R-M1.5（会话持久化）负责人——不过建议先做 R-M1.4（Chat 完整页），本批任务序按 1.4 → 1.5 推进时本文同样适用
> 完成时间：2026-11-07 · 验收状态：**通过**（双侧类型一致 + 版本号协商 + 完整事件面实测）

## 验收结果

| 验收项 | 结果 |
|---|---|
| 双侧类型一致 | ✅ `internal/protocol/protocol.go` ↔ `sidecar/src/protocol.ts` 逐字段对齐（字段名 json tag 一一对应） |
| 破坏性变更走版本号 | ✅ `ProtocolVersion=1` 经 `hello.protocolVersion` 协商；Go 侧 `Connect` 握手即校验，不匹配报错 |
| 完整事件面 | ✅ echo 会话序列断言 + 真实 GLM 多轮工具调用回归（287 事件）双通过 |
| abort/listSessions/closeSession | ✅ `TestAbortStopsStream`（3 delta 后中断）/ `TestListSessions` |

## v1 协议面（速查）

**事件**（扁平 + Type 判别，未识别必须忽略——向前兼容）：

| 组 | 事件 | 配对键 | 载荷 |
|---|---|---|---|
| 消息 | `message-start` / `message-delta` / `message-end` | `messageId` | `role`（user/assistant）、`text`（delta 增量；end 带全文兜底） |
| 思考 | `thinking-delta` | — | `text` 推理增量（UI 可折叠显示） |
| 工具 | `tool-start` / `tool-update` / `tool-end` | `toolCallId` | `toolName`、`toolInput`（args JSON）、`toolResult`（update=partial / end=完整）、`toolIsError` |
| 回合 | `agent-start` / `agent-end` | — | `willRetry`（true=自动重试中，非终态） |
| 队列 | `queue-update` | — | `steering`/`followUp` 计数（AskUser 场景） |
| 终态 | `session-end` | — | `error`；此后该会话无事件 |

**RPC**：`hello` · `createSession`（回 `resolvedModel`/`modelFallback`）· `listSessions`（回 `SessionInfo[]`：id/path/name/modifiedMs/messageCount/firstMessage）· `closeSession` · `prompt` · `abort`。权限组（`permission-request` 事件 + `resolvePermission`）**预留未实现**（R-M2）。

**v1 相对 R-M0 的破坏性变更**（已随版本号落地）：事件 `tool-call` → `tool-start`（生命周期三件套之一）。

**终态语义**：`session-end` 由 main.ts 统一收尾（prompt resolve/error 后），会话层事件映射不再自发——避免双发。

## 实现要点

- sidecar `session.ts`：SDK `AgentSessionEvent` → v1 事件全映射（含 `thinking_delta`、`tool_execution_update/end`、`queue_update`、`willRetry`）；`PiSession.abort()` 调 `session.abort()`；`SessionFactory` 返回 `{session, resolvedModel, modelFallback}`。
- sidecar `main.ts`：dispatch 六方法；`listSessions` 直接走 SDK `SessionManager.list(cwd, sessionDir)`（**这就是 R-M1.5 的数据源**）；READY 行带 `protocolVersion`。
- Go `pi.Client` 接口扩 `Abort/ListSessions/CloseSession`；`Connect` 校验协议版本。
- chat.go 已适配（`tool-start` 事件名、「停止」按钮接真实 abort RPC）。

## 给 R-M1.4/1.5 的接入指引

1. **R-M1.4 Chat 完整页**：
   - 工具卡片状态机直接用 `tool-start/update/end` 三事件（`toolCallId` 配对，loading→partial→done/error 四态）；
   - 「重发」= 取上一条 user 消息文本再 `Prompt`（协议无需扩展）；
   - `thinking-delta` 的折叠显示：建议消息气泡上方细字折叠区，`message-end` 时收起；
   - `agent-end(willRetry=true)` 期间 UI 显示重试中，不要解锁输入。
2. **R-M1.5 会话持久化**：
   - 新会话列表：`ListSessions(projectRoot)`；打开= `CreateSession{sessionId}`（恢复）+ **历史消息回放**——注意协议 v1 没有历史回放 RPC！两个选择：a) sidecar 在 createSession 恢复时从 SessionManager 读历史 entry，按 v1 事件序列补发（`message-end` 全文即可，无需 delta）；b) 新增 `getHistory` RPC（v1.x 向后兼容扩展，不递增版本）。**建议 a**（复用事件面，UI 无需第二条通路）；实现时注意在 createSession 响应**之后**再推事件。
   - Pilot 旧格式（`~/.pilot/agent-sessions`）读兼容在 Go 侧做（`internal/sessions`），不经 sidecar。
3. **e2e 基线**：`sidecar/scripts/e2e-poc.ts` 已升 v1 事件名，回归全绿（287 事件，3 工具调用）。

## 遗留

- `message-start` 的 `messageId` 由 sidecar 合成（role+时间戳）——SDK 消息无稳定 id；若 UI 需要跨刷新稳定 id，R-M1.5 落盘后从 entry id 取。
- `queue-update`/`thinking-delta` 未经真实场景验证（GLM 无 thinking 输出、无 steering 用例）；首个真实 Agent 工作台（R-M2）联调时复核。
- 权限组仅 TS 类型预留，Go 侧常量未加（避免误导）；R-M2 双侧一起加。
