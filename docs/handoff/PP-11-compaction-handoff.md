# PP-11 会话压缩与交接（2026-11-10）

## 状态与验收

- ✅ sidecar 新增 `compactSession` additive RPC，协议方法表 37→38，协议版本仍为 v1。
- ✅ Go/TS 双侧新增压缩请求、结果和事件字段；协议 roundtrip 测试通过。
- ✅ Pi SDK `AgentSession.compact(customInstructions?)` 已接入；SDK 继续负责摘要、token 预算、`appendCompaction`、JSONL 持久化和上下文重建。
- ✅ `compaction_start/end` 映射为 `compaction-start/end`，保留 manual/threshold/overflow、aborted、willRetry、error、summary、entry id、token 统计和开放 details。
- ✅ Chat 头部增加「压缩」入口；仅在当前会话空闲时触发；压缩状态、错误和成功摘要有轻量反馈；压缩事件不会伪装成 assistant 消息。
- ✅ 成功压缩摘要以 checkpoint 写入当前会话工作台 `generated/checkpoints/`；文件使用元数据摘要 SHA-256 短 digest 命名、临时文件 + rename，并对重复事件幂等。
- ✅ checkpoint 不覆盖用户编辑的 `handoff.md`，也不参与下一轮 prompt；恢复真相源仍是 SDK `SessionManager.buildContextEntries/buildSessionContext`。
- ✅ split Chat 复用同一 sidecar 连接和 App checkpoint 回调；失败写盘不会回滚已完成的 SDK compaction。

## 关键决策

### SDK 是恢复真相源

Pi SDK 0.85.1 的手动压缩流程会：

1. 中止当前 Agent 回合；
2. 发出 `compaction_start`；
3. 生成摘要；
4. `SessionManager.appendCompaction` 写入 session JSONL；
5. `buildSessionContext` 生成压缩后的上下文；
6. 发出 `compaction_end`。

自动压缩复用同一流程，reason 为 `threshold` 或 `overflow`；溢出恢复时 `willRetry` 可为 true。PP-11 没有在 Go 侧重写 token 计算、摘要算法或 prompt 拼接。

### checkpoint 是人类可读投影

工作台目录：

```text
~/.mygo-pilot/workspaces/<projectSlug>/<sessionShortID>/
├── plans/
├── generated/
│   └── checkpoints/
└── handoff.md
```

checkpoint 格式为 Markdown：

```markdown
# Context checkpoint

- Session: <sessionId>
- Reason: manual | threshold | overflow
- Created: <RFC3339>
- First kept entry: <entryId>
- Tokens before: <n>
- Estimated tokens after: <n>

## Summary

<SDK 原始摘要>

## Details

```json
<开放 details JSON>
```
```

重复相同 session/reason/firstKeptEntryId/summary 时复用同一文件路径，不产生重复 checkpoint。`handoff.md` 仍由用户维护，不被自动覆盖。

### UI 回放边界

SDK 给 LLM 的恢复上下文已被压缩；当前 Go UI 的历史回放仍沿用 `runtime/replay.ts` 的 `getEntries()` 浏览口径，因此用户可能继续看到压缩前的完整历史。PP-11 第一版不同时改造历史浏览 UI，只在测试和交接中明确这一差异。

## 变更范围

- `internal/protocol/protocol.go` / `sidecar/src/protocol.ts`：compact 请求、结果、事件字段。
- `internal/pi/client.go`：`CompactSession` RPC 客户端。
- `sidecar/src/session.ts` / `runtime/echo.ts`：LocalSession compaction 面。
- `sidecar/src/runtime/events.ts`：compaction 生命周期事件映射。
- `sidecar/src/rpc/sessions.ts`：`compactSession` 路由；响应只返回协议字段，不泄露 SDK usage。
- `internal/chat/chat.go` / `chat_view.go`：Chat 状态机、去重、按钮与 checkpoint 回调。
- `internal/app/app.go`：App/Workbench checkpoint 装配。
- `internal/workspace/workspace.go`：checkpoint 目录、稳定格式、原子写入、幂等。
- 对应 Go/Bun 测试及 SDK `SessionManager` 压缩恢复 fixture。

## 验证

- `go test ./internal/... -count=1`：通过。
- `go test ./internal/chat ./internal/app ./internal/workspace -count=5`：通过（新 UI/压缩测试）。
- `go vet ./internal/...`：通过。
- `go build ./...`：通过。
- `cd sidecar && bun test`：200 pass / 0 fail。
- `cd sidecar && bun run typecheck`：通过。
- `cd sidecar && bun run build`：通过（Pi SDK 0.85.1）。
- SDK context fixture：compaction summary + recent entry 保留，旧 entry 从 `buildContextEntries` 移除。

## 已知边界

- 手动压缩会按 SDK 语义先中止当前 Agent 回合，且不会自动续跑被中止回合；UI 只在当前 Chat 空闲时提供按钮。
- Agent 真实摘要生成依赖当前模型/凭据；本次单元和服务测试不依赖线上模型渠道，100+ 轮真实模型 e2e 仍待渠道恢复后补跑。
- checkpoint 不是 session 恢复输入；删除 checkpoint 不影响 Agent JSONL 会话恢复，删除 session 也不会由 checkpoint 自动恢复。
- 当前 UI 历史回放和 LLM 压缩上下文显示口径不同；如后续要只显示压缩后历史，需要单独设计 `buildContextEntries` 回放与 compaction 摘要卡片。
- 暂未提供取消 compaction 的独立 RPC；沿用 SDK 与现有 session close/abort 生命周期。
