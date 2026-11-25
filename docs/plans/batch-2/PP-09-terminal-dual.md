# PP-09 终端双轨实施计划

> **For Claude:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task.

**Goal:** 将现有用户可见 PTY 与 Agent 侧 Pi bash 明确拆成两条互不复用的执行路径，并让 Agent 命令输出在 Chat 与终端页可读、可截断、可回放，同时保持现有 Abort/Close 生命周期语义。

**Architecture:** 用户终端继续由 `internal/term` 的 Ghostty PTY 管理，Agent 终端不新增 PTY 或 RPC，而是把 Pi SDK `tool_execution_update/end` 中的 bash 工具结果投影为只读输出记录。Chat 事件消费路径负责把输出写入共享 `AgentOutputStore`，终端页只读该 store，避免多个 goroutine 竞争消费单向 `Client.Events()` 通道。协议保持 v1；Pi SDK 继续负责命令执行、上下文回注、截断和取消。

**Tech Stack:** Go、MyGo UI、Pi Agent SDK 0.85.1、Bun/TypeScript、Ghostty `terminal` 插件、现有 JSON-RPC v1 事件协议。

---

### Task 1: 建立 Agent 输出投影与双轨状态模型

**Files:**
- Create: `internal/term/agent.go`
- Modify: `internal/term/term.go`
- Test: `internal/term/agent_test.go`
- Test: `internal/term/term_test.go`

**Step 1: Write the failing tests**

- 验证 Agent 输出按 `sessionID + toolCallID` 隔离。
- 验证 `Update` 是完整快照覆盖而不是增量重复拼接。
- 验证关闭用户 Tab 不会删除 Agent 输出，关闭 Page 才清理用户 PTY；Agent store 可独立清空。
- 验证输出上限按 Unicode 安全截断，并保留 `Truncated` 标记。

**Step 2: Run tests to verify they fail**

Run: `go test ./internal/term -run 'TestAgent|TestDual' -count=1`
Expected: FAIL because Agent output store and dual-track mode do not exist.

**Step 3: Implement the minimal model**

- 新增线程安全 `AgentOutputStore`，记录 session、tool call、命令、输出、状态、错误、截断标记和更新时间。
- 新增轻量 `AgentOutputSink` 接口，供 Chat 写入、终端页读取。
- `Page` 增加 `user/agent` 视图模式和 Agent store；保留 `NewPage(dir)` 兼容调用，默认初始化共享 store。
- Page 提供 `AgentOutput()`、`SetAgentMode(bool)` 等测试/装配入口。
- 不修改 `terminal.Terminal` 的执行和关闭逻辑；用户 PTY 与 Agent store 生命周期分离。

**Step 4: Run tests to verify they pass**

Run: `go test ./internal/term -run 'TestAgent|TestDual' -count=5`
Expected: PASS.

**Step 5: Commit**

```bash
git add internal/term/agent.go internal/term/agent_test.go internal/term/term.go internal/term/term_test.go
git commit --trailer "Made With: Pilot" -m "feat(term): add isolated agent output store"
```

---

### Task 2: 将 Agent bash 结果解包并写入 Chat/Agent 输出

**Files:**
- Modify: `internal/chat/chat.go`
- Modify: `internal/chat/chat_view.go`
- Test: `internal/chat/chat_test.go`
- Create: `internal/chat/tool_output.go`
- Test: `internal/chat/tool_output_test.go`
- Modify: `internal/app/app.go`

**Step 1: Write the failing tests**

- 给定 Pi SDK 的 `content[].text` 结果，断言 bash 工具卡显示干净文本，不显示 `{"content":...}` 原始 JSON。
- 给定 `tool_execution_update` 的完整快照序列，断言 store 只保留最后快照。
- 给定 `details.truncation` 或非文本 content，断言显示截断提示/稳定 JSON 回退。
- 验证普通工具仍保留原有 JSON 结果显示语义。
- 验证 Agent bash 事件只写入输出 store，不调用用户 PTY。

**Step 2: Run tests to verify they fail**

Run: `go test ./internal/chat -run 'Test.*Tool|Test.*AgentOutput' -count=1`
Expected: FAIL because bash result extraction and sink wiring do not exist.

**Step 3: Implement the minimal projection**

- 在 `tool_output.go` 中解析 `content[].text`、`isError`、`details.truncation`，对非标准结果回退原 JSON。
- `toolCall` 增加展示用输出/截断字段；bash/powershell 仅显示纯文本，其他工具不改变既有行为。
- Chat 增加可选 `AgentOutputSink`，在 tool-start/update/end 处理 bash/powershell；session ID 使用当前会话 ID，tool call ID 使用事件 ID。
- App 创建 `term.Page` 后把其 `AgentOutput()` 注入每个 Chat，包括并排 Chat；不让终端页独立读取事件通道。
- 输出来自 SDK 的最终工具结果，说明 SDK 已自动将它送回模型上下文，不发送额外 prompt。

**Step 4: Run tests to verify they pass**

Run: `go test ./internal/chat ./internal/app -run 'Test.*Tool|Test.*AgentOutput|Test.*Chat' -count=1`
Expected: PASS.

**Step 5: Commit**

```bash
git add internal/chat internal/app/app.go
git commit --trailer "Made With: Pilot" -m "feat(chat): project agent shell output separately"
```

---

### Task 3: 在终端页提供用户终端/Agent 输出双轨视图

**Files:**
- Modify: `internal/term/term.go`
- Test: `internal/term/term_test.go`

**Step 1: Write the failing UI test**

- 使用 `ui.NewTester` 验证默认打开「用户终端」、点击后切到「Agent 输出」。
- Agent 输出视图显示命令、session/tool 标识、运行/完成/失败状态和截断提示；无输出时显示空态。
- 视图切换不创建或关闭用户 PTY。

**Step 2: Run the test to verify it fails**

Run: `go test ./internal/term -run TestTerminalTrackView -count=1`
Expected: FAIL because the terminal page has no track switch or Agent view.

**Step 3: Implement the minimal UI**

- 在现有 tab bar 上增加「用户终端 / Agent 输出」切换，沿用项目现有 Button/Palette/Spacing token；不在 term 包复制 UI 常量。
- 用户轨保持现有多 Tab、输入、IME、关闭行为。
- Agent 轨只读展示共享 store 的最近记录，按更新时间倒序/稳定顺序渲染，输出区域可滚动；不接受键盘输入、不复用 PTY。
- 为长输出显示截尾提示；对当前运行记录显示进行中状态。

**Step 4: Run tests to verify they pass**

Run: `go test ./internal/term -run 'TestTerminalTrackView|TestAgent' -count=5`
Expected: PASS.

**Step 5: Commit**

```bash
git add internal/term/term.go internal/term/term_test.go
git commit --trailer "Made With: Pilot" -m "feat(term): expose user and agent terminal tracks"
```

---

### Task 4: 补齐 Agent 工具结果历史回放与 sidecar 回归

**Files:**
- Modify: `sidecar/src/runtime/events.ts`
- Modify: `sidecar/src/runtime/replay.ts`
- Test: `sidecar/src/runtime/events.test.ts`
- Test: `sidecar/src/runtime/replay.test.ts`
- Create: `internal/protocol/protocol_terminal_test.go`（如协议字段回归需要）

**Step 1: Write the failing tests**

- 断言 `tool_execution_update/end` 的 `content[].text` 结构完整透传给现有 `toolResult`。
- 断言历史 assistant `toolCall` 与后续 `toolResult` 能按 toolCallId 配对，恢复后不再固定显示 `{}`。
- 断言没有对应历史结果时仍有空结果兜底，旧会话格式不报错。

**Step 2: Run tests to verify they fail**

Run: `cd sidecar && bun test src/runtime/events.test.ts src/runtime/replay.test.ts`
Expected: replay result test FAIL because tool result is currently discarded/固定为 `{}`。

**Step 3: Implement the minimal sidecar change**

- 保持协议字段和版本不变；事件映射只补测试与需要的稳定 JSON 透传，不新增 agent-terminal RPC/event。
- 回放遍历 session entries 时收集 toolCall，遇到对应 `toolResult` 发送完整 `tool-end`；无结果的历史工具在安全兜底点发送 `{}`。
- 兼容 SDK 的 `content` 文本、`isError`、`details`，不把 `bash_execution_update` 误当标准 Agent bash 工具输出。

**Step 4: Run tests to verify they pass**

Run: `cd sidecar && bun test src/runtime/events.test.ts src/runtime/replay.test.ts && bun run typecheck`
Expected: PASS.

**Step 5: Commit**

```bash
git add sidecar/src/runtime/events.ts sidecar/src/runtime/events.test.ts sidecar/src/runtime/replay.ts sidecar/src/runtime/replay.test.ts
git commit --trailer "Made With: Pilot" -m "fix(sidecar): replay agent terminal results"
```

---

### Task 5: 生命周期隔离回归、交接文档与批次状态

**Files:**
- Create: `docs/handoff/PP-09-terminal-dual.md`
- Modify: `docs/plans/batch-2/00-总控与交接.md`
- Modify: `docs/Proma对标规划.md`
- Modify: `docs/执行计划.md`
- Test: `internal/chat/chat_test.go`, `internal/term/agent_test.go`, sidecar tests as needed

**Step 1: Add regression coverage**

- Agent bash stop/close 只走现有 `Abort`/session dispose，用户 PTY 仍可用。
- 并行 session 的 Agent 输出按 session/tool 隔离。
- 全量测试不依赖真实模型渠道；真实模型 e2e 只更新为脚本就绪/待渠道恢复。

**Step 2: Run the project validation**

Run:

- `gofmt -w internal/term internal/chat internal/app internal/protocol`
- `go test ./internal/... -count=1`
- `go vet ./internal/...`
- `cd sidecar && bun test`
- `cd sidecar && bun run typecheck`
- `go build ./...`
- `go tool mygo build`

Expected: all required checks pass; build produces a valid local DMG when the platform toolchain is available.

**Step 3: Write the handoff**

Document: scope, no-protocol decision, SDK output/context semantics, user/Agent lifecycle boundaries, tests, known limits (Agent bash remains non-interactive; no independent Agent PTY; no online model e2e).

**Step 4: Update status**

将 batch-2 总控 PP-09 标为完成，补交接路径；将对标矩阵的终端域从「单轨」改为「双轨最小实现」，保留“完整 Agent 工具终端/交互 PTY”作为后续差距。

**Step 5: Commit**

```bash
git add docs/plans/batch-2/PP-09-terminal-dual.md docs/handoff/PP-09-terminal-dual.md docs/plans/batch-2/00-总控与交接.md docs/Proma对标规划.md docs/执行计划.md
git commit --trailer "Made With: Pilot" -m "docs: complete PP-09 terminal dual-track handoff"
```
