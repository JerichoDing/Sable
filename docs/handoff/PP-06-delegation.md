# PP-06 协作子 Agent 交接（2026-11-10）

## 状态与验收

- ✅ 协议（additive，v1 不变，方法表 33→36）：DelegationInfo 六态 + `delegation-update` 事件（指针载荷）+ UI 面三 RPC（listDelegations/getDelegationResults/stopDelegation）
- ✅ Registry（`sidecar/src/delegation/registry.ts`）：迁移表裁判（pending→running→终态；completed→running 允许复活；pending→failed 允许 spawn 失败）；写穿 `~/.pilot/delegations.json`（`PILOT_DELEGATION_ROOT` 可覆盖；损坏 .bak）；启动对账 reconcileStale
- ✅ Engine（`engine.ts`）：并发池默认 3（`PILOT_DELEGATION_MAX`）；完成判定 = prompt promise resolve；结果文本 = message-end 事件闭包捕获（echo/pi 双实现一致）；stop 幂等占位（abort 后晚到结果不迁移）；continue 复活
- ✅ 工具面（`runtime/delegation-tools.ts`）：8 工具（delegate_agent(s)/wait_for_delegations/get_delegation_results/list_delegations/stop_delegation(s)/continue_delegation）；挂载点在 session.ts create（父会话面；`SessionRequest.noDelegation` 内部字段防递归，D-PP6c）；**不在 toolchain.ts**——需要 sessionId bind，toolchain 层无会话上下文
- ✅ Go 侧：client 三方法 + chat.PI 面扩展 + delegation-update 事件流维护看板缓存（onDelegations 回调刷新 UI）
- ✅ UI（`ui_delegation.go`）：Agent 页「协作子 Agent」区——状态色点（running Accent/completed Success/失败系 Accent 区分靠文案/pending Muted）、停止按钮（running+pending）、全文展开（异步缓存）
- ⚠️ e2e：`sidecar/scripts/e2e-delegation.ts` 就绪（并行委派收敛 + stop 场景）；**渠道阻塞待跑**（第 5 条入清单）。RPC 面已用编译产物冒烟过（probe：listDelegations 空态/not-found 错误/方法表）

## 与计划的偏差

- 工具挂载从 toolchain.ts 移到 session.ts（计划 Task 4 原定 toolchain 注册）：bind(sid) 需要会话 id，toolchain 的 req 只有 projectRoot/readOnly。
- stop RPC 对「不在本进程的 running 委派」报错（重启后的 interrupted 已由对账标记，正常路径不会遇到）；终态委派 stop 幂等返回。
- continue_delegation 首版要求子会话句柄仍在内存（sidecar 存续期内）；重启后 continue 会 failed（"child session unavailable"）——UI 不暴露 continue（工具面专属）。

## 关键决策（供 PP-16 多工作区引用）

- **registry 路径**：`~/.pilot/delegations.json`（多工作区改造时按 workspace 分目录或加 workspaceId 字段）。
- **父请求模板**：engine 构造时拿 createSession 的 req（projectRoot/readOnly/attachedDirs 继承）；`setDefaultProjectReq` 在 sessions.ts 每次 createSession 刷新（RPC 面 engineFor 兜底用）。
- **子会话事件**：全量经父连接 emit（UI 可见子会话流）——多连接时仅父连接可见，已注记。
- **父 abort 不级联子会话**（D-PP6 决策）：子会话独立生命周期。

## 遗留

- wait_for_delegations 轮询 500ms（无推送）；超时返回各状态不报错。
- answer_delegation_question（子会话提问代答）未做——Proma 对齐面首版边界，子会话无 ask_user 工具（D-PP6c 工具面未挂）。
- e2e 渠道清单：e2e-memory / e2e-askuser / e2e-attached / e2e-planning / **e2e-delegation**（5 条）。

## 关键提交（pp-06-delegation）

- a9db641 feat(protocol): delegation types and event (additive)
- 9e1e670 feat(sidecar): delegation registry
- 455c9c3 feat(sidecar): delegation engine
- bd2aa84 feat(sidecar): delegation tools (agent-facing)
- caf70e9 feat: delegation rpc surface and chat event wiring
- 6f8c0c7 feat(ui): delegation board in agent page
- d967d84 feat(sidecar): delegation tools mounted on parent sessions
