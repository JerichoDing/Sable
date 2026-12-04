# R-M0.1 交接文档：sidecar WebSocket JSON-RPC 服务

> 交接对象：R-M0.2（createAgentSession 接入）负责人
> 完成时间：2026-11-06 · 验收状态：**通过**（Go 客户端可握手；`go test ./internal/pi/` 全绿）

## 验收结果

| 验收项 | 结果 |
|---|---|
| bun 编译单二进制 | ✅ `sidecar/dist/pi-sidecar`（约 64MB，含注入的 SDK 版本号） |
| Go 客户端可握手 | ✅ `TestConnectHandshake`：`sidecar=0.1.0 pi-sdk=0.85.1` |
| 事件推送管道 | ✅ `TestSessionEventStream`：prompt → message-delta×N → session-end |

## 踩坑记录（重要，0.2/0.3 会用到）

1. **`Bun.build()` API 在 `compile:true` 下忽略 `outfile` 的文件名**（产物名取 entrypoint 的 basename），且行为与版本相关。已改为在 `build.ts` 里 spawn `bun build` CLI 子进程，`--define` 注入 SDK 版本，实测可靠。
2. **macOS 上 bun 编译产物必须 ad-hoc 签名**，否则被 Gatekeeper 直接 SIGKILL（无任何输出）。`build.ts` 已内置 `codesign -f -s -`，手动构建时别跳过。
3. **Pi SDK 的 `VERSION` 常量是运行时读磁盘 package.json**（`config.ts` 的 `pkg.version || "0.0.0"`），编译成单二进制后读不到，回退 `"0.0.0"`。已在构建期用 `--define PI_SDK_VERSION="x.y.z"` 内联；TS 侧用 `typeof PI_SDK_VERSION === "string"` 守卫。
4. Go 侧 `exec.Cmd` 不要绑定调用方 ctx（`CommandContext`），否则调用方超时会误杀常驻 sidecar；启动超时在 `startSidecar` 内部兜底（15s）。

## 给 R-M0.2 的接入指引

目标：真实跑通多轮工具调用（读文件→改文件→汇报），会话持久化于 `~/.pilot` 兼容目录。

- **改动点收敛在 `sidecar/src/session.ts`**：实现 `piSessionFactory: SessionFactory`，替换 main.ts 中的 `echoSessionFactory` 引用。接口约定：
  - `prompt(text)` 立即返回（fire-and-forget 语义已在 main.ts 处理），应答经 `emit` 推送；
  - 事件映射建议（协议 `Event` 的三个 type）：
    - `message_update`（`assistantMessageEvent` 增量文本）→ `message-delta`
    - `tool_execution_start` → `tool-call`（`toolName` + `toolInput=JSON.stringify(args)`）
    - `agent_end`（`willRetry=false`）→ `session-end`
- SDK 入口（已确认存在，`@earendil-works/pi-coding-agent@0.85.1`）：
  - `createAgentSession({ cwd, agentDir, model? })` → `{ session }`；`session.subscribe(listener)`、`session.prompt(text)`；
  - 持久化：默认 `~/.pi/agent/sessions/<encoded-cwd>/`；**要落到 `~/.pilot` 兼容目录请传 `agentDir`**（`CreateAgentSessionOptions.agentDir`，全局配置根）——注意核实 `agentDir` 与 session 目录的派生关系（`SessionManager.create(cwd, sessionDir?)`）；
  - 事件面：`AgentEvent` = `agent_start/agent_end/turn_start/turn_end/message_start/message_update/message_end/tool_execution_{start,update,end}`（`pi-agent-core/dist/types.d.ts`）。
- 恢复会话：`SessionRequest.sessionId` 非空时应恢复（`continueSession` 或 `SessionManager` 路径），EchoSession 目前忽略它。
- 验证：跑 `go test ./internal/pi/ -run TestSessionEventStream`（echo 换真实后同样的事件断言应仍通过；需要真实模型凭据，见下方风险）。

## 遗留/风险

- **模型凭据**：真实 Agent 需要模型 API key（SDK 读 `~/.pi/agent/auth.json` 或 `agentDir` 下）。CI 无凭据时相关测试需 skip 标记。
- `Events()` 通道满时丢最旧事件（防背压阻塞）；R-M1 做会话历史后可改为无损。
- 协议 `Event` 目前只有 3 种 type，R-M1 协议冻结时需扩展完整事件面（先改 Go、再同步 TS）。
