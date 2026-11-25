# PP-09 终端双轨交接（2026-11-10）

## 状态与验收

- ✅ 用户终端保持 `internal/term` 的独立 Ghostty PTY，多 Tab、输入法、Shell 输入和关闭行为不变。
- ✅ Agent 终端定义为 sidecar Pi SDK `bash`/`powershell` 的只读输出投影，不创建第二套 Go PTY，不调用用户终端 `Send`，不消费独立的 `Client.Events()` 通道。
- ✅ `AgentOutputStore` 以 `sessionID + toolCallID` 隔离并发会话，工具 update 按完整快照覆盖，输出按 50 KiB 字节上限做 UTF-8 安全截断。
- ✅ Chat 从 Pi 0.85.1 的 `content[].text` 结果中解包 shell 输出；非 shell 工具保持原有 JSON 详情；截断状态在 Chat 与终端页提示。
- ✅ 终端页增加「用户终端 / Agent 输出」双轨切换。Agent 输出轨只读，不创建/关闭用户 PTY。
- ✅ 历史回放按 `toolCallId` 配对独立的 `toolResult` entry，恢复会话后工具卡不再固定显示 `{}`。
- ✅ Abort/close 继续复用现有 sidecar → `AgentSession.abort/dispose` 路径；未新增终端 RPC 或协议版本。

## 关键决策

### 两条物理执行路径

| 类型 | 执行位置 | 交互 | 输出来源 | 生命周期 |
|---|---|---|---|---|
| 用户终端 | Go `internal/term` | 真实 PTY，可输入、IME、交互程序 | Ghostty VT 屏幕 | `Page`/Tab |
| Agent 终端 | sidecar Pi SDK `bash` | 非交互命令，只读投影 | `tool_execution_update/end` | session/tool call |

Pi SDK 0.85.1 已经把 Agent 命令结果回注下一轮模型上下文，并负责 stdout/stderr 合并、清洗、截断与取消。因此 Go 侧不再发送额外 prompt，也不重复实现 `exec.Command`。

### 协议保持 v1

现有 `tool-start` / `tool-update` / `tool-end`、`toolInput` / `toolResult` / `toolIsError` 已足够表达 Agent 命令生命周期。没有新增 `agent-terminal-*` 事件、RPC 或协议版本。

`bash_execution_update` 仍不转发：它主要对应 SDK 的交互式用户 `!`/`!!` Bash 路径，不是标准 LLM `bash` 工具结果的必要来源。

### 单一事件消费者

`Client.Events()` 是单向通道。Chat 仍是唯一消费者，并将 shell 输出写入 `AgentOutputStore`；终端页只读 store，避免另一个 goroutine 抢走事件并造成 Chat 状态丢失。

## 变更范围

- `internal/term/agent.go`：线程安全 Agent 输出投影、隔离键、状态和截断。
- `internal/term/term.go`：双轨切换与 Agent 只读列表。
- `internal/chat/tool_output.go`：Pi 工具结果文本解包。
- `internal/chat/chat.go` / `chat_view.go`：shell 工具输出投影、Chat 展示与 sink 回调。
- `internal/app/app.go`：主 Chat 与并排 Chat 注入同一个 Agent 输出 store；同时修复启动时先创建后覆盖 Chat 导致装配回调丢失的问题。
- `sidecar/src/runtime/replay.ts`：历史 toolCall/toolResult 按 ID 配对。
- 对应 Go/Bun 测试与计划文档。

## 验证

- `go test ./internal/... -count=1`：通过。
- `go test ./internal/term ./internal/chat -count=5`：通过。
- `go vet ./internal/...`：通过。
- `go build ./...`：通过。
- `cd sidecar && bun test`：194 pass / 0 fail。
- `cd sidecar && bun run typecheck`：通过。
- `cd sidecar && bun run build`：通过（Pi SDK 0.85.1）。
- `git diff --check`：通过。

## 已知边界

- Agent bash 仍是非交互命令执行器，不提供密码输入、全屏 TUI 或共享 shell 会话；这类任务应使用用户终端。
- Agent 输出页是当前会话进程内的只读投影；没有单独的 Agent PTY、跨重启输出索引或完整输出文件下载入口。
- Pi SDK 已对 Agent 结果做大小限制；`fullOutputPath` 不直接暴露为跨进程用户文件入口。
- 真实模型渠道级 e2e 仍按批次总控记录，待渠道恢复后补跑；本次验证使用现有无渠道单元/服务测试和 UI 测试。
- 后续 PP-11 会话压缩与交接可复用 `AgentOutputStore` 的会话边界，但不应将 Agent 输出投影当作新的持久化协议。
