# PP-06 协作子 Agent 实现计划

> **For Executor:** 配合 executing-plans 流程执行；先读 [../batch-1/00-总控与交接.md](../batch-1/00-总控与交接.md) §3/§4 与 [./00-总控与交接.md](./00-总控与交接.md)。

**Goal:** Agent 可并行派发真实可见的子会话（批量/单发）、等待屏障收敛、按 ID 精读结果、停止与追加指令——对齐 Proma collaboration 核心面。

**Architecture:** 子会话 = 普通 sidecar 会话 + 委派元数据（DelegationRegistry，进程级 + `~/.pilot/delegations.json` 持久化）；Agent 经 delegation_* 工具操作（在父会话工具面）；Go UI 经 listDelegations/getDelegationResults/stopDelegation 三 RPC 看板。事件 `delegation-update`（additive）驱动 UI。

**Tech Stack:** sidecar：registry（planning store 同款写穿模式）+ 执行引擎（sessionFactory 复用）+ 工具组；Go：client 三方法 + Agent 页委派区；e2e 双子会话并行。

**前置交接：** 无（批次二首个）；复用 PP-02 的挂起/gate 模式与 PP-01 的 store 形态。

## §0 架构决策点（开工首日确认）

**D-PP6a 数据与生命周期**：DelegationRegistry 独立文件 `~/.pilot/delegations.json`（会话文件由 SDK 管理，不可注入自定义字段；registry 只存 id/parent/标题/角色/状态/结果摘要指针）。子会话销毁不级联删 registry（历史可查），启动时对账：registry 里 running 但进程内无会话 → 标 interrupted。
**D-PP6b 并发上限**：进程级默认 3（环境变量 PILOT_DELEGATION_MAX 可调）；超限 delegate 入队 pending，完成一个放行一个（wait 屏障自然收敛；不报错）。
**D-PP6c 子会话工具面**：继承 parent 的 projectRoot 与 readOnly；**不挂 ask_user 与 delegation_*（子会话不得再委派，防递归）**；memory/planning 工具照挂。子会话 AskUser 交互缺失为已知首版边界（Proma 的 answer_delegation_question 后置）。

**验收标准：**
1. 父会话一条 prompt 派 2+ 子会话并行跑真实任务；wait_for_delegations 阻塞至全部完成（或超时）后父会话继续并引用子会话结论（真实链路 e2e，渠道阻塞则脚本就绪）；
2. 状态机全迁移可见：pending → running → completed/failed/stopped/interrupted；UI 看板实时（delegation-update）；
3. get_delegation_results 按 ID 精读（preview 限额 / full 全文）；stop 即时生效；
4. 超限排队：第 4 个委派 pending 直到前面完成；
5. 父会话 abort：子会话不级联（明确决策——子会话独立生命周期，UI 可单独停）。

---

## Task 1: 协议双侧类型——delegation 事件与 RPC

**Files:**
- Modify: `internal/protocol/protocol.go`（事件常量 + 类型 + 方法表注释）、`sidecar/src/protocol.ts`
- Test: `internal/protocol/protocol_delegation_test.go`

类型面（Go 侧命名，TS 同步）：

```go
// DelegationInfo 状态：pending（排队）| running | completed | failed | stopped | interrupted
type DelegationInfo struct {
    ID         string `json:"id"`          // "dlg-<rand>"
    ParentID   string `json:"parentId"`    // 父会话 id
    SessionID  string `json:"sessionId,omitempty"` // 子会话 id（创建后）
    Title      string `json:"title,omitempty"`
    Role       string `json:"role,omitempty"` // explore|research|implement|review|custom
    Status     string `json:"status"`
    Task       string `json:"task"`
    ExpectedOutput string `json:"expectedOutput,omitempty"`
    StartedAt  int64  `json:"startedAt,omitempty"`
    EndedAt    int64  `json:"endedAt,omitempty"`
    Error      string `json:"error,omitempty"`
    ResultPreview string `json:"resultPreview,omitempty"` // 前 500 字
}
```

- 事件：`EventDelegationUpdate = "delegation-update"`；Event 增可选 `Delegation *DelegationInfo`（指针 omitempty——零值结构体与合法状态区分）。
- 方法表追加：`listDelegations | getDelegationResults | stopDelegation`（UI 面）；Agent 工具不走方法表。
- `GetDelegationResultsRequest{ID string; Full bool}` / `Response{Delegation DelegationInfo; FullText string}`。

**Step:** 失败测试（roundtrip + omitempty + 指针判空）→ Go 实现 → TS 同步 → 双侧绿。Commit: `feat(protocol): delegation types (additive)`

## Task 2: sidecar DelegationRegistry

**Files:**
- Create: `sidecar/src/delegation/registry.ts`
- Test: `sidecar/src/delegation/registry.test.ts`

要点：planning store 同款（惰性加载、写穿、损坏备份 .bak、PILOT_DELEGATION_ROOT 可覆盖）；create（ID 生成/入队判定 pending/running）、transition（合法迁移表校验：pending→running→终态；非法迁移抛错）、list（按 parentID 过滤）、get、结果写回（preview 截 500）、启动对账 markInterrupted(running 无会话)。表驱动测试：迁移合法性 ×6、排队（max=3 时第 4 个 pending）、对账、持久化往返。

Commit: `feat(sidecar): delegation registry`

## Task 3: 委派执行引擎

**Files:**
- Create: `sidecar/src/delegation/engine.ts`
- Test: `sidecar/src/delegation/engine.test.ts`

要点：
- `start(req)`：registry.create → 池满则 pending 留队；空位时 spawn：`sessionFactory({...parentReq, readOnly 继承})` → registry.bind(sessionId) → running → `session.prompt(task)` fire-and-forget。
- 子会话事件订阅：engine 自己订阅 transport 事件流？——**不改 transport**；子会话的事件走 SDK subscribe（session.ts 的 PiSession.emit 是连接级 emit）。engine 依赖注入 `spawnChild(req, onEvent)`，生产实现用 sessionFactory + session.subscribe 不可得（PiSession 内部持有）。**方案**：sessionFactory 返回 LocalSession；给它加可选 `onAssistantEnd`？——不。改为：engine 轮询 registry？不好。**最终方案**：session.ts 的 PiSession 构造已有 subscribe 管道；给 LocalSession 接口加可选方法 `completion() Promise<{error?: string, lastText(): string}>`？改动大。
  **简化正确解**：engine 拿到子 LocalSession 后，用 `session.prompt(task)` 的 promise resolve 判完成（session.ts 现有 prompt 是「回合完成后 resolve」——见 R-M1.4 fire-and-forget 注释：main.ts fire-and-forget 调用但 prompt 内部 await 回合）。**确认点（执行时读 session.ts 核实）**：若 prompt resolve 即回合终态，engine 直接 `await child.prompt(task)` → completed（error 场景 session-end 事件另行监听）。结果文本：给 LocalSession 加只读方法 `lastAssistantText()`（PiSession 维护，echo 也实现）。
- stop：child.abort() → stopped；父 abort 不级联。
- 队列放行：终态回调里检查 pending 队头。

测试：fake LocalSession（prompt 即 resolve / 慢 resolve / reject）、排队、stop、对账。Commit: `feat(sidecar): delegation engine`

## Task 4: delegation_* 工具组（父会话工具面）

**Files:**
- Create: `sidecar/src/runtime/delegation-tools.ts`
- Test: `sidecar/src/runtime/delegation-tools.test.ts`

工具 7 个（TypeBox 别名纪律）：
- `delegate_agent({task, title?, role?, expectedOutput?})` → 发起即返回（不等待；返回 id/status）
- `delegate_agents({items:[...], sharedContext?})` → 批量
- `wait_for_delegations({ids?, mode?: all|any, minCompleted?, timeoutSeconds?})` → 阻塞至收敛（默认 all、3600s 上限 7200）；返回各 id+status+preview
- `get_delegation_results({ids, full?})` → full 单 ID
- `list_delegations({scope: current})`
- `stop_delegation({id})` / `stop_delegations({ids})`
- `continue_delegation({id, message})` → completed 会话追加指令（session 复活 running）

工具描述里写清纪律（派发即忘/屏障收敛/精读按需），toolchain 注册（父会话专用；子会话不挂——engine spawn 时注入标记）。Commit: `feat(sidecar): delegation tools`

## Task 5: UI 面 RPC 三方法 + Go client + 事件接线

**Files:**
- Create: `sidecar/src/rpc/delegation.ts`，Modify: `sidecar/src/rpc/index.ts`
- Modify: `internal/pi/client.go`（三方法）、`internal/app/app.go`（piClientRef/chat.PI 扩展）、`internal/chat/chat.go`（delegation-update 事件 → 缓存刷新回调）
- Test: `sidecar/src/rpc/delegation.test.ts`、`internal/pi/client_test.go` 扩展

Commit: `feat: delegation rpc surface (both sides)`

## Task 6: Agent 页委派区（看板）

**Files:**
- Create: `internal/app/ui_delegation.go`，Modify: `internal/app/ui_agent.go`（automationSection 后加 delegationSection）
- Test: `internal/app/ui_delegation_test.go`

UI 契约：列表行（标题/角色/状态色点：running 蓝-Spinner/completed 绿/failed 红Accent/pending Muted）+ 结果展开（preview；「查看全文」=getDelegationResults full）+ 行内停止。a11y：`delegation-list`、`delegation-item-<id>`、`delegation-stop-<id>`、`delegation-result-<id>`。状态矩阵记组件头注释。

Commit: `feat(ui): delegation board in agent page`

## Task 7: e2e——并行委派收敛

**Files:**
- Create: `sidecar/scripts/e2e-delegation.ts`

场景：父会话 prompt「用 delegate_agents 并行派 2 个子任务（各写一个标记文件并汇报内容标记），wait 收敛后汇总两个标记」→ 断言：2 子会话 completed、各自文件落盘、父回复含两标记、delegation-update 事件流、stop 场景（第 3 个委派发起后立即 stop → stopped）。渠道阻塞则脚本就绪入清单。

Commit: `test(e2e): parallel delegation convergence`

## Task 8: 回归与交接

全量回归 + DMG；handoff `docs/handoff/PP-06-delegation.md`（记录 D-PP6 决策、工具面纪律、registry 路径——PP-16 多工作区会引用）；更新 batch-2 总控与 `docs/执行计划.md`。

---

## 执行注记

（执行会话追加，不改上文）
