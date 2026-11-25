# PP-11 会话压缩与交接实施计划

> **For Claude:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task.

**Goal:** 暴露 Pi SDK 0.85.1 已有的手动/自动 compaction 能力，把压缩摘要以可读 checkpoint 写入当前会话工作台，并让 Chat 在不改变 SDK 恢复真相源的前提下提供可控入口与状态反馈。

**Architecture:** sidecar 仅代理 `AgentSession.compact()` 与 `compaction_start/end` 事件；SDK 继续负责 token 预算、摘要、JSONL `compaction` entry 和后续上下文恢复。Go Chat 通过唯一事件消费路径显示状态，并经 App/Workbench 将成功摘要幂等写入 `generated/checkpoints/`；checkpoint 只面向人类交接，不参与下一轮 prompt 拼接。

**Tech Stack:** Go、MyGo UI、Pi Agent SDK 0.85.1、Bun/TypeScript、JSON-RPC v1 additive protocol、现有 `internal/workspace`。

---

### Task 1: 冻结协议与 sidecar compaction 桥

**Files:**
- Modify: `internal/protocol/protocol.go`
- Create: `internal/protocol/protocol_compaction_test.go`
- Modify: `sidecar/src/protocol.ts`
- Modify: `sidecar/src/session.ts`
- Modify: `sidecar/src/runtime/echo.ts`
- Modify: `sidecar/src/runtime/events.ts`
- Test: `sidecar/src/runtime/events.test.ts`
- Modify: `sidecar/src/rpc/sessions.ts`
- Test: `sidecar/src/rpc/sessions.test.ts`
- Modify: `sidecar/src/rpc/index.ts`
- Test: `sidecar/src/rpc/routes.test.ts`

**Step 1: Write the failing Go/TS tests**

- 固定 `CompactSessionRequest` 的 `sessionId/customInstructions` JSON 字段。
- 固定 `CompactionResult` 的 `summary/firstKeptEntryId/tokensBefore/estimatedTokensAfter/details` 及可选字段。
- 断言 `compaction_start` 映射为 `compaction-start`，`compaction_end` 映射为 `compaction-end`，reason/aborted/willRetry/error/摘要字段不丢。
- 断言 `compactSession` 路由存在、参数校验、unknown session 和结果透传。
- 更新 route count 快照（36→37）。

**Step 2: Run tests to verify they fail**

Run:

- `go test ./internal/protocol -run Compaction -count=1`
- `cd sidecar && bun test src/runtime/events.test.ts src/rpc/sessions.test.ts src/rpc/routes.test.ts`

Expected: FAIL because protocol types、事件映射和 route 尚不存在。

**Step 3: Implement the minimal bridge**

- 先改 Go 协议，再同步 TS；不升级 protocol version。
- `LocalSession` 增加 `compact(customInstructions?: string): Promise<CompactionResult>`；PiSession 委托 SDK，Echo 返回明确的 unsupported 结果或测试摘要。
- `compactSession` handler 调用 `session.compact()` 并返回 SDK 结果；不自行拼 prompt。
- `createEventMapper` 转发 compaction start/end；把开放 `details` 作为可选 JSON 透传，不绑定完整 schema。
- 失败事件保留 error；成功事件才有 summary/firstKeptEntryId/tokensBefore。

**Step 4: Run tests to verify they pass**

Run:

- `go test ./internal/protocol -run Compaction -count=5`
- `cd sidecar && bun test src/runtime/events.test.ts src/rpc/sessions.test.ts src/rpc/routes.test.ts && bun run typecheck`

Expected: PASS。

**Step 5: Commit**

```bash
git add internal/protocol sidecar/src/protocol.ts sidecar/src/session.ts sidecar/src/runtime/echo.ts sidecar/src/runtime/events.ts sidecar/src/runtime/events.test.ts sidecar/src/rpc/sessions.ts sidecar/src/rpc/sessions.test.ts sidecar/src/rpc/index.ts sidecar/src/rpc/routes.test.ts
git commit --trailer "Made With: Pilot" -m "feat: bridge pi compaction events"
```

---

### Task 2: Go Client 与 Chat compaction 状态机

**Files:**
- Modify: `internal/pi/client.go`
- Modify: `internal/chat/chat.go`
- Modify: `internal/chat/chat_view.go`
- Modify: `internal/chat/chat_test.go`
- Create: `internal/chat/chat_compaction_test.go`
- Modify: `internal/app/app.go`

**Step 1: Write the failing tests**

- fake Client 收到 `CompactSession` 请求，参数包含当前 session 和自定义指令。
- `compaction-start` 设置 compacting 状态，`compaction-end` 清除状态。
- `willRetry=true` 不把压缩事件当作 Agent 回合终态。
- 压缩事件不会创建 assistant 消息；session 不匹配的事件不污染当前 Chat。
- 失败事件显示错误但不触发 checkpoint 回调。
- 成功事件只触发一次 checkpoint 回调，即使 RPC 响应和事件都包含同一摘要。

**Step 2: Run tests to verify they fail**

Run: `go test ./internal/chat ./internal/pi -run 'Compaction|Compact' -count=1`
Expected: FAIL because Client interface、RPC wrapper 和 Chat 状态字段不存在。

**Step 3: Implement the minimal client/state path**

- `internal/pi.Client` 增加 `CompactSession` 方法；调用 `compactSession`。
- `internal/chat.Client` 同步增加方法；所有现有 fake 补空实现。
- Chat 增加 `compacting`、`compactionNotice`、`OnCompaction` 回调和最近 compaction key。
- eventLoop 增加 compaction start/end 分支；保持唯一 `Events()` 消费者。
- 提供 `Compact(customInstructions string)`，仅当当前会话空闲且有 session/client 时异步调用 RPC；RPC 结果作为事件缺失时的 fallback，使用摘要 digest 去重。
- 成功压缩只显示轻量状态/摘要入口，不伪装成 assistant 消息、不重新发送 prompt。
- App 在 `newChat()` 处注入 checkpoint 回调，主 Chat 与 split Chat 都走同一实现。

**Step 4: Add the Chat header entry**

- 在 header 现有 Changes/工作台操作区域增加 `compact-session` 按钮。
- 空闲时显示「压缩上下文」，运行中显示禁用/状态文案；不在流式回合中强行中止。
- 保留现有 design token、a11y label 与 hover/focus 规范。

**Step 5: Run tests to verify they pass**

Run: `go test ./internal/chat ./internal/pi ./internal/app -run 'Compaction|Compact|Chat' -count=1`
Expected: PASS。

**Step 6: Commit**

```bash
git add internal/pi/client.go internal/chat internal/app/app.go
git commit --trailer "Made With: Pilot" -m "feat(chat): add manual compaction state flow"
```

---

### Task 3: 工作台 checkpoint 持久化

**Files:**
- Modify: `internal/workspace/workspace.go`
- Modify: `internal/workspace/workspace_test.go`
- Modify: `internal/app/app.go`
- Test: `internal/app/*compaction*_test.go`（如 App 回调需要）

**Step 1: Write the failing tests**

- `Ensure` 创建 `generated/checkpoints/`，不覆盖已有 `handoff.md`。
- `WriteCheckpoint` 写入稳定 Markdown 元数据与原始 summary。
- 相同 session/summary/metadata digest 重复调用幂等，不生成重复文件。
- summary 含 Markdown/中文/换行时原样保留。
- 写入使用临时文件 + rename，不留下半成品。
- checkpoint 落盘失败只返回错误，不影响 Chat 已完成状态。

**Step 2: Run tests to verify they fail**

Run: `go test ./internal/workspace -run Checkpoint -count=1`
Expected: FAIL because checkpoint directory and writer do not exist。

**Step 3: Implement the writer**

- 增加 `Checkpoint` 数据结构：session、reason、createdAt、firstKeptEntryId、tokensBefore、estimatedTokensAfter、summary、details。
- `Workbench.WriteCheckpoint(workbenchDir, checkpoint)` 内部校验/创建工作台目录与 `generated/checkpoints`。
- 文件名由时间戳 + 元数据/summary SHA-256 短 digest 组成，避免重复事件产生重复文件。
- 先写同目录临时文件并 `Rename`；不修改 `handoff.md`。
- `details` 采用稳定 JSON/Markdown 表示，未知字段可读但不阻断。

**Step 4: Wire App callback**

- App 只在 compaction 成功事件上调用 `WriteCheckpoint`。
- 目录不存在时按现有 `OnSessionStarted`/`Workbench.Ensure` 规则补建。
- 写入错误进入 Chat 的轻量错误提示/日志，不回滚 SDK compaction。

**Step 5: Run tests to verify they pass**

Run: `go test ./internal/workspace ./internal/app -run 'Checkpoint|Compaction' -count=5`
Expected: PASS。

**Step 6: Commit**

```bash
git add internal/workspace internal/app/app.go
git commit --trailer "Made With: Pilot" -m "feat(workspace): persist compaction checkpoints"
```

---

### Task 4: 恢复语义与 sidecar 回放边界回归

**Files:**
- Modify: `sidecar/src/runtime/replay.ts`
- Test: `sidecar/src/runtime/replay.test.ts`
- Create: `sidecar/src/runtime/compaction-context.test.ts`（若 SDK SessionManager 测试可稳定注入）
- Modify: `internal/chat/chat_compaction_test.go`

**Step 1: Add regression tests**

- 断言 SDK `compaction` entry 仍由 `buildSessionContext()` 作为 LLM 恢复真相源；不从 checkpoint 拼 prompt。
- 断言现有 UI replay 口径明确：第一版仍按 `getEntries()` 浏览完整历史，compaction 不额外生成 assistant 消息。
- 断言压缩事件不会破坏 message/tool/delegation/permission 状态机。
- 断言手动/自动压缩 checkpoint 数据相同，只是 reason 不同。

**Step 2: Run tests to verify the baseline**

Run: `cd sidecar && bun test src/runtime/replay.test.ts src/runtime/compaction-context.test.ts`
Expected: 新测试在实现前失败或缺少测试 fixture；不得依赖真实线上模型。

**Step 3: Implement only needed recovery guardrails**

- 不改 SDK session JSONL 和 `buildSessionContext()`。
- 仅在 replay/事件注释中明确 UI 完整历史与 LLM 压缩上下文的差异。
- 若 SDK fixture 能稳定构造，则用 `SessionManager.appendCompaction` + `buildContextEntries` 断言旧消息被压缩掉。
- 不把 checkpoint 读回 prompt，不扩大到完整压缩历史 UI 改造。

**Step 4: Run tests to verify they pass**

Run: `cd sidecar && bun test src/runtime/replay.test.ts src/runtime/compaction-context.test.ts && bun run typecheck`
Expected: PASS。

**Step 5: Commit**

```bash
git add sidecar/src/runtime/replay.ts sidecar/src/runtime/replay.test.ts sidecar/src/runtime/compaction-context.test.ts internal/chat/chat_compaction_test.go
git commit --trailer "Made With: Pilot" -m "test: preserve compaction recovery semantics"
```

---

### Task 5: 全量回归、交接文档与批次状态

**Files:**
- Create: `docs/handoff/PP-11-compaction-handoff.md`
- Modify: `docs/plans/batch-2/00-总控与交接.md`
- Modify: `docs/Proma对标规划.md`
- Modify: `docs/执行计划.md`

**Step 1: Run validation**

Run:

- `gofmt -w internal/...`
- `go test ./internal/... -count=1`
- `go test ./internal/chat ./internal/app ./internal/workspace -count=5`
- `go vet ./internal/...`
- `go build ./...`
- `cd sidecar && bun test`
- `cd sidecar && bun run typecheck`
- `cd sidecar && bun run build`
- `go tool mygo build`
- `git diff --check`

Expected: all required checks pass；DMG 可构建且本机签名验证通过。

**Step 2: Write handoff**

记录：SDK compaction 证据、手动/自动 reason、RPC/event 字段、checkpoint 文件格式、恢复真相源是 SDK `buildSessionContext()`、UI replay 的完整历史边界、失败/中断语义、测试与已知限制。

**Step 3: Update status**

- batch-2 总控 PP-11 标为完成，下一项为 PP-12 Skills 安装流。
- 对标矩阵上下文域补上“压缩/交接 checkpoint”，保留 UI 完整历史与 LLM 压缩上下文差异说明。
- 执行计划补完成记录与交接链接。

**Step 4: Commit**

```bash
git add docs/handoff/PP-11-compaction-handoff.md docs/plans/batch-2/00-总控与交接.md docs/Proma对标规划.md docs/执行计划.md
git commit --trailer "Made With: Pilot" -m "docs: complete PP-11 compaction handoff"
```
