# SC-3 交接文档：sidecar RPC dispatch 拆分

> 交接对象：父会话（三子任务收敛）· 完成时间：2026-11-07
> 验收状态：**通过**（rpc 测试 38 pass / 0 fail；`bun test` 全量 92 pass；`bunx tsc --noEmit` 全量零报错）

## 改动总览

原 main.ts（426 行，dispatch ~300 行巨型 switch）拆为进程壳 + 路由表 + 按域 handlers：

| 文件 | 职责 | 行数 |
|---|---|---|
| `src/main.ts`（重写） | 进程壳：ws 启动/READY/shutdown/消息循环 | 120 |
| `src/rpc/index.ts` | `RpcContext`/`RpcHandler` 类型、模块 augmentation、`buildRouteTable()` 路由表 | 54 |
| `src/rpc/sessions.ts` | 会话域：hello/createSession/listSessions/deleteSession/closeSession/prompt/abort | 126 |
| `src/rpc/models.ts` | 模型域：listModels | 51 |
| `src/rpc/resources.ts` | 资源域：listSkills（含 parseFrontmatter）/listMCPServers/setMCPConfig/reloadMCP | 89 |
| `src/rpc/import.ts` | 迁移域：importSession | 35 |
| `src/rpc/permissions.ts` | 权限域：resolvePermission | 23 |
| `src/rpc/version.ts` | SIDECAR_VERSION + sdkVersion（hello 与 READY 行共用） | 10 |
| `src/rpc/paths.ts` | sessionDirFor 私有副本（见「待统一」） | 14 |
| `src/rpc/testing.ts` | 测试构造器（fake ctx/fake session，不进 bundle） | — |
| `src/rpc/child-runner.ts` | 隔离 HOME 子进程 runner（测试专用，不进 bundle） | — |
| `src/rpc/*.test.ts` ×6 | 38 个用例（routes/models/permissions/import/resources/sessions） | — |

**注**：任务描述中的「15 个 RPC 方法」为笔误——`protocol.ts` 的 `Request.method` 联合类型与原 dispatch 的 case 均为 **14 个**，以协议定义为准。

## 路由表全貌（方法 → 域 → 文件）

```
hello             → sessions    → rpc/sessions.ts
createSession     → sessions    → rpc/sessions.ts
listSessions      → sessions    → rpc/sessions.ts
deleteSession     → sessions    → rpc/sessions.ts
closeSession      → sessions    → rpc/sessions.ts
prompt            → sessions    → rpc/sessions.ts
abort             → sessions    → rpc/sessions.ts
listModels        → models      → rpc/models.ts
listSkills        → resources   → rpc/resources.ts
listMCPServers    → resources   → rpc/resources.ts
setMCPConfig      → resources   → rpc/resources.ts
reloadMCP         → resources   → rpc/resources.ts
importSession     → import      → rpc/import.ts
resolvePermission → permissions → rpc/permissions.ts
```

注册点唯一：`buildRouteTable()`（rpc/index.ts）。**加一个 RPC 方法 = 域文件加 handler + 路由对象加一行**，不再碰 main.ts。依赖规则：rpc/ 不 import main.ts；域文件间不互相 import（共享类型走 rpc/index.ts，共享小工具走 version.ts/paths.ts）；对 session.ts 只依赖公共导出面（LocalSession/SessionFactory）。

## 行为等价性对照（逐方法）

所有 handler 从原 dispatch case 逐行迁移，参数校验消息、返回结构、副作用顺序不变；`req.params` 变为 handler 首参（`(params ?? {}) as X` 的空对象兜底语义原样保留）：

| 方法 | 校验（消息逐字等价） | 返回 | 副作用顺序 |
|---|---|---|---|
| hello | — | `{sidecarVersion, piSdkVersion, protocolVersion}` | — |
| createSession | 缺 projectRoot → `projectRoot is required` | `{sessionId, resolvedModel?, modelFallback?}`（undefined 键 wire 上省略） | factory(emit) → sessions.set → `queueMicrotask(replay)` 时机不变 |
| listSessions | 缺 projectRoot → `projectRoot is required` | `{sessions:[{id,path,name?,cwd?,modifiedMs,messageCount,firstMessage?(截200)}]}` | — |
| deleteSession | — | `{}` | 内存命中：flush → close → 出表；磁盘：`SessionManager.list`（catch 兜底 []）→ 命中则 `rm force` |
| closeSession | — | `{}` | **出表 → flush → close**（与 deleteSession 顺序相反，保持原实现） |
| prompt | 未知 session → ``unknown session: ${id}`` | `{}`（fire-and-forget） | `void prompt().then(→session-end).catch(→session-end+error)` |
| abort | 未知 session → ``unknown session: ${id}`` | `{}` | flush → abort |
| listModels | — | `{models:[…]}`（channel 项在前，builtin 去重合并） | 解析失败/运行时不可用降级日志，不抛错 |
| listSkills | — | `{skills:[…]}`（global+project 双目录，无 SKILL.md 跳过） | — |
| listMCPServers | — | `{servers: bridge.list()}` | `bridge.ensure()` 幂等 |
| setMCPConfig | — | `{servers: bridge.list()}` | mkdir → 组装 cfg（空 args/env 省略、disabled 序列化、文件尾 `\n`）→ writeFile → `bridge.reload()` |
| reloadMCP | — | `{servers: bridge.list()}` | `bridge.reload()` |
| importSession | 缺 projectRoot 或 messages 非数组 → `projectRoot and messages are required` | `{sessionId}` | SessionManager 权威落盘；时间戳 `max(last+1, ts)` 单调递增；thinking 块在前 |
| resolvePermission | 未知 session → ``unknown session: ${id}``；未知 requestId → ``unknown permission request: ${id}`` | `{}` | — |

READY 行字段逐个不变：`event/port/pid/sidecarVersion/piSdkVersion/protocolVersion`（版本常量迁 rpc/version.ts，同一份数据）。`emit` 打戳（`{ts: Date.now(), ...e}`）与 `send`（仅 OPEN 时）闭包原样保留。

### 与拆分前的两处有意差异（均已核实）

1. **未知方法错误码 -32601 生效**：原 dispatch default 分支构造了 `{code: -32601}` 错误对象，但外层 catch 写死 `-32603`，导致 -32601 从未真正发出。新 main.ts 的 catch 改为 `err.code ?? -32603`，按原意图发出 -32601（消息 ``method not found: ${method}`` 逐字保留）。已 grep 全仓：Go 侧无对 32601/32603/错误消息的断言，`internal/pi/client_test.go` 只依赖方法正常路径，无回归风险。
2. **shutdown 增加 permissions.flush**：按子任务设计要求（「close 全部会话含 permissions.flush」），SIGINT/SIGTERM 时先 `s.permissions?.flush()` 再 close——挂起权限放行、回合自然收尾。原实现只 close。

## 模块 augmentation 新位置

`declare module "../session" { interface LocalSession { permissions?: PermissionGate } }` 自 main.ts 迁至 **rpc/index.ts**（rpc 层是唯一访问 `session.permissions` 的地方；main.ts 的 shutdown 经 `import "./rpc"` 加载链同样获得该类型）。SC-2 已确认 LocalSession 保持原形状，augmentation 合并无冲突。

## sessionDirFor 待统一（收敛项）

`rpc/paths.ts` 持有一份 `sessionDirFor` 私有副本（原 main.ts 的重复实现原样迁来；rpc/ 不 import SC-2 新建的 runtime/，避免跨任务耦合）。**父会话收敛时**：若 SC-2 的 `runtime/store.ts` 已提供权威实现，将 rpc/sessions.ts、rpc/import.ts 的引用统一替换过去并删除 rpc/paths.ts（session.ts 里原有的一份同理收敛，最终全局一份）。

## 测试说明（重要踩坑，后续维护必读）

- **Bun 的 `os.homedir()` 在进程启动时快照 `$HOME`，运行中修改无效**（与 Node 不同）。因此测试进程内改 HOME 无法隔离 `~/.pilot` 路径；`scripts/e2e-*.ts` 的惯例（spawn 子进程注入 HOME）才是正确姿势。
- 涉及真实 `~/.pilot` 路径的 handler 测试分两类：
  - **models/resources(MCP) 域**：经 `rpc/child-runner.ts` 子进程执行（spawn 时注入 HOME + 夹具），不动真实数据。runner 打完结果显式 `process.exit(0)`——MCP 连接的 15s 超时 setTimeout 不会被清除，事件循环会空等 timer 到期（实测子进程拖满 15s）。
  - **sessions/import 磁盘分支**：进程内直跑，用 mkdtemp 的唯一 projectRoot 保证 `sessionDirFor` 编码目录唯一，afterAll `rm -rf` 清理。
- `PI_CODING_AGENT_DIR` 是 SDK `getAgentDir()` 支持的运行时覆盖变量（动态读取），listSkills 的全局目录重定向用它，无需子进程。
- **SDK `SessionManager._persist` 在会话出现首条 assistant 消息前不落盘**：磁盘夹具必须 user+assistant 成对 append，否则 `SessionManager.list` 为空。
- 开发中曾因不知 homedir 快照行为，测试覆盖了真实 `~/.pilot/agent/mcp.json`（已取证该文件原不存在——birth time 即写入时刻、同目录其余文件均为前一天——删除后恢复原状）；残留的 9 个 `--*sc3-*` 测试会话目录已一并清理。后续维护 rpc/resources 测试时务必保持 child-runner 路径。

## 验证结果

| 项 | 结果 |
|---|---|
| `bun test src/rpc` | ✅ 38 pass / 0 fail（6 文件） |
| `bun test`（sidecar 全量） | ✅ 92 pass / 0 fail（含 SC-1 prompt、SC-2 runtime 现有测试，收敛时点均绿） |
| `bunx tsc --noEmit` | ✅ 全量零报错（本任务文件与他人文件均无错误） |
| `bun run build` / Go e2e | 未跑（按子任务边界：收敛阶段父会话执行） |
| 真实 `~/.pilot` 数据 | ✅ 无残留（mcp.json 恢复原状、测试会话目录已清理） |

## 给父会话的收敛清单

1. **sessionDirFor 统一**：确认 SC-2 `runtime/store.ts` 的权威实现后，替换 rpc/sessions.ts、rpc/import.ts 的 `./paths` 引用，删除 rpc/paths.ts（见上节）。
2. **augmentation 归属确认**：SC-2 若改动 LocalSession 形状（已承诺不改），需与 rpc/index.ts 的 augmentation 合并验证（`bunx tsc --noEmit` 即可发现冲突）。
3. **-32601 行为差异知会**：若 Go 侧未来补「未知方法」的 e2e 断言，注意新行为是 -32601（原为 -32603 的 bug 形态）。
4. **build 验证**：`bun run build` 确认 rpc/ 打包正常（build.ts 入口 main.ts，rpc 均被引用；testing.ts/child-runner.ts/*.test.ts 不在依赖图，不会进 bundle）。
5. **Go e2e**：跑 `internal/pi/client_test.go`（依赖完整 bundle），重点看 TestPromptEventSequence / TestAbortStopsStream（prompt 终态补发）与 CreateSession 时序（replay 微任务）。
6. **SIDECAR_VERSION**：仍为 "0.2.0"（原值迁移，未变更；若本批次需要版本号变更由父会话统一决定）。
