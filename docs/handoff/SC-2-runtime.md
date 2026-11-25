# SC-2 交接文档：sidecar Agent 核心调度拆分（session.ts → runtime/）

> 交接对象：父会话（收敛）· SC-1（prompt extension 接线）· SC-3（sessionDirFor 权威迁移）
> 完成时间：2026-11-07 · 验收状态：**自域通过**（runtime 测试 40/40 绿 + tsc 自有文件 0 错 + 真实进程 echo 冒烟 PASS）

## 验收结果

| 验收项 | 结果 |
|---|---|
| `bun test src/runtime/` | ✅ 40 pass / 0 fail（store 10、model 6、events 14、replay 6、toolchain 3，另有断言 67 条） |
| `bunx tsc --noEmit` | ✅ **全仓 0 错**（含自有文件；撰写时 SC-1/SC-3 中间态也恰好全绿） |
| 回声冒烟（真实进程） | ✅ spawn `bun src/main.ts`（echo 模式）→ ws hello/createSession/prompt → 事件面 `agent-start…session-end` 全序命中，exit 0 |
| session.ts 瘦身 | ✅ 459 行 → **145 行**（目标 ≤180），公共导出面不变 |
| 行为等价 | ✅ 逐职责对照见下表；唯一已知顺序差异（unknown model 抛错 vs bridge.ensure 先后）RPC 面无可观察差异 |
| 文件边界 | ✅ 只改 `sidecar/src/session.ts` + 新建 `sidecar/src/runtime/*` + 本文档；未 commit |

## 模块图（依赖方向）

```text
main.ts (SC-3)
  └─> session.ts（编排层：类型 + PiSession 薄封装 + 工厂）
        ├─> runtime/store.ts      ──> SDK SessionManager
        ├─> runtime/model.ts      ──> SDK ModelRuntime/resolveCliModel + channel.ts(ensurePilotModelsJson)
        ├─> runtime/toolchain.ts  ──> permissions.ts + mcp.ts(bridge) + SDK DefaultResourceLoader
        ├─> runtime/events.ts     ──> （纯逻辑，只依赖 protocol 类型）
        ├─> runtime/replay.ts     ──> （纯逻辑，只依赖 protocol 类型）
        └─> runtime/echo.ts       ──> （mock，只依赖 protocol/session 类型）
rpc/*（SC-3）不 import runtime/（并行边界），收敛时统一迁入 store.ts 权威实现
```

- runtime/ 模块之间**互不 import**，只被 session.ts 编排层调用；runtime 不 import main.ts。
- events/replay 是纯逻辑（无 SDK 运行时依赖，仅类型），测试零 mock 即可逐字段断言。
- 对 SDK 的依赖收敛在各模块内：store 知道 SessionManager，model 知道 ModelRuntime，toolchain 知道 loader/bridge/权限——互不扩散。

## 各模块职责与导出面

| 模块 | 导出 | 说明 |
|---|---|---|
| `runtime/store.ts` | `PILOT_AGENT_ROOT`、`encodeCwd(cwd)`、`sessionDirFor(cwd, root?)`、`openSessionManager(req, root?) → [SessionManager, boolean]` | 唯一知道 ~/.pilot 布局与 cwd 编码。root 参数仅供测试注入临时目录，生产缺省 `PILOT_AGENT_ROOT`，main.ts 调用只传 cwd |
| `runtime/model.ts` | `resolveSessionModel(req) → { options, modelRuntime, resolvedModel? }`、`invalidateModelRuntimeCache()`、`__modelTestHooks`（仅测试） | 唯一知道 models.json/ModelRuntime/resolveCliModel。options 是 `Pick<CreateAgentSessionOptions, "model" \| "thinkingLevel">`，只在命中时带键 |
| `runtime/toolchain.ts` | `assembleToolchain(req, emit, deps?) → { options, permissions }`、`BridgeLike` | 唯一知道 readOnly 白名单、MCP 桥接、权限扩展、DefaultResourceLoader。deps.bridge 仅供测试注入 fake |
| `runtime/events.ts` | `createEventMapper(sessionId, emit) → (ev) => void` | mapEvent 整体迁入（switch 逐分支等价）；msgSeq 兜底计数器闭包在 mapper 内，每会话一份 |
| `runtime/replay.ts` | `buildReplay(sid, manager, emit) → () => void` | 原样迁入；参数收窄为 `Pick<SessionManager, "getEntries">` 使 mock 测试合法 |
| `runtime/echo.ts` | `EchoSession`、`echoSessionFactory` | EchoSession 原样迁出（一行未改语义）；session.ts 以 `export { echoSessionFactory } from "./runtime/echo"` 保持原导出路径，main.ts 不需要改 import |

**session.ts 公共导出面（与拆分前逐字一致）**：`LocalSession`（仍不含 permissions，main.ts 的模块 augmentation 继续成立）、`SessionFactoryResult`、`SessionFactory`、`piSessionFactory`、`echoSessionFactory`。`PiSession.create` 缩为约 15 行编排：store → model → toolchain → 合并 options → createAgentSession → bind/订阅/replay。

## 行为等价性对照（旧 PiSession.create 六职责）

| 旧实现片段 | 新去处 | 等价性验证方式 |
|---|---|---|
| openSessionManager（按 id 恢复/以该 id 新建/全新建） | store.openSessionManager | store.test.ts 三分支用临时目录 + 真实 SessionManager 驱动（含「同 id 二次请求不误建双文件」回归） |
| ensurePilotModelsJson + ModelRuntime.create（每次新建） | model.resolveSessionModel（带进程级缓存） | model.test.ts：同键二次调用工厂只建一次、同实例复用；失效后重建。**改进点**，语义见下节 |
| req.readOnly 白名单 / bridge.ensure + asCustomTools | toolchain.assembleToolchain | toolchain.test.ts（fake bridge 注入）：白名单值、customTools 并入顺序、readOnly 与 MCP 叠加 |
| resolveCliModel 封装（unknown model 抛错消息格式） | model.resolveSessionModel | model.test.ts：`unknown model "<输入>": <SDK error>` 逐前缀断言（provider 前缀与裸名两种触发路径） |
| PermissionGate + DefaultResourceLoader + reload | toolchain.assembleToolchain | toolchain.test.ts：gate 类型/加载器实例；PermissionGate 行为本就归 permissions.ts 域（未动） |
| mapEvent（~100 行 switch） | events.createEventMapper | events.test.ts：每个分支逐字段 toEqual（含 mid 规则、text 拼接、toolInput/Result 序列化、willRetry、queue 计数、未知事件丢弃） |
| buildReplay | replay.buildReplay | replay.test.ts：thinking 一次到位→工具配对→message-end 的完整序列与字段、seq 递增、非 message entry 跳过 |
| EchoSession + echoSessionFactory | runtime/echo.ts（原样迁移） | 冒烟（真实进程 echo 模式全事件面）+ 全套 rpc 测试沿用 |

**唯一已知顺序差异**（有意接受，非回归）：旧实现先 `bridge.ensure()`（连 MCP）再解析 req.model；新编排先 model 后 toolchain，故 unknown model 抛错时不再先连 MCP。bridge 是进程级幂等单例、连接成功不产生任何协议事件，且 `listMCPServers` RPC 自带 ensure——RPC 面无可观察差异。已在 session.ts `create` 的 JSDoc 注明。

## ModelRuntime 缓存与失效策略

- **缓存键** = 本次实际采用的 `modelsPath`（`~/.pilot/agent/models.json` 存在时为其路径，否则 null）。键变化（渠道文件出现/消失/换路径）自动重建。
- **原地重写感知不到**（同路径内容变化）：导出 `invalidateModelRuntimeCache()`，渠道管理页写 models.json 后应调用（当前 setMCPConfig 不写 models.json，暂无接线方；SC-3 的 listModels 每次仍自建 runtime，收敛时可改为复用本模块缓存并在写后 invalidate——见下方收敛清单）。
- 测试 seam：`__modelTestHooks.setRuntimeFactory/reset`（注入计数 fake；生产代码不得调用）。

## [SC-1 seam] prompt extension 接线点

位置：`sidecar/src/runtime/toolchain.ts` 的 `new DefaultResourceLoader({ extensionFactories: [...] })` 处，有显式注释锚点 `// [SC-1 seam]`。父会话收敛时把 `buildPromptExtension()` 的 factory 并入 extensionFactories 数组即可，其余文件零改动（readOnly 参数已随 req 传入 toolchain，可直接透传给 prompt 收敛逻辑）。

## 给 SC-3 / 父会话的收敛清单

1. **sessionDirFor 权威迁移**：删除 `sidecar/src/rpc/paths.ts` 的私钥副本，改 `import { sessionDirFor } from "../runtime/store"`（sessions.ts/import.ts 及其测试同步换 import）。SC-3 的 paths.ts 注释已预告此事。
2. **listModels 可复用 model.ts 缓存**（可选优化）：rpc/models.ts 每次 `ModelRuntime.create`；可改为导出 `getModelRuntime` 类共享缓存，或在写 models.json 后调 `invalidateModelRuntimeCache()`。
3. **SC-3 测试现存失败的归因**（非本次拆分引起，均已核实）：
   - `sessions.test.ts > createSession`（replay 微任务时序）：测试假设「RPC 返回时 replay 未执行」，但直调 handler（无 ws 序列化边界）时微任务先落地——时序假设对测试环境敏感，与 session.ts 无关（该测试注入 fakeSession，不经过 PiSession）。
   - `sessions.test.ts > listSessions/deleteSession`：`seedSession` 只 append user 消息；**SDK 的 SessionManager 出现 assistant 消息前不落盘**（`_persist` 的 hasAssistant 门控），故 list 找不到文件。修法：夹具补一条 assistant 消息（我在 store.test.ts 已踩过同一坑并如此修复）。
   - `models.test.ts > 无 models.json`：本机 env 带 `ANTHROPIC_BASE_URL/ANTHROPIC_AUTH_TOKEN`（Pilot 注入），子进程夹具只隔离 HOME 时 `ensurePilotModelsJson()` 会在临时 HOME 生成 pilot-anthropic 渠道文件。修法：子进程 env 显式剔除 `ANTHROPIC_*` 与 `PI_MODEL`。
   - `resources.test.ts > MCP 面`两项：全量跑时的顺序依赖（单独跑过），属 SC-3 调试范围。
4. **SC-1 的 prompt.test.ts** 当前 14/14 绿，不受本次拆分影响。

## 测试资产

- `runtime/store.test.ts`：编码 4 例 + 路径形状 2 例 + openSessionManager 4 例（真实 SessionManager + 临时目录）。
- `runtime/model.test.ts`：缓存 3 例 + 解析 3 例（计数 fake 工厂注入）。
- `runtime/events.test.ts`：15 例覆盖全部 switch 分支与 msgSeq 语义。
- `runtime/replay.test.ts`：6 例覆盖回放序列/兜底/跳过规则。
- `runtime/toolchain.test.ts`：3 例（fake bridge + 临时 agentDir 经 `PI_CODING_AGENT_DIR` 隔离，不触碰真实 home/mcp.json）。

## 遗留/风险

- ModelRuntime 缓存对「models.json 原地重写」的失效依赖未来接线方调用 `invalidateModelRuntimeCache()`；当前无人写该文件，暂无实际风险。
- toolchain 的 `deps` 注入与 store/model 的 `root`/hooks 均为测试 seam，生产路径零分支差异；若后续嫌参数噪音可收敛到统一的 `__testHooks` 风格。
- `bun run build` 未跑（bundle 依赖 SC-3 的 main.ts，并行中）；收敛后由父会话统一跑。
