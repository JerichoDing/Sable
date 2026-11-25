# PP-02 AskUser 结构化问答实现计划

> **For Executor:** 配合 executing-plans 流程执行；先读 `00-总控与交接.md` §3/§4。

**Goal:** Agent 可向用户发起结构化选择题（单选/多选/带说明），UI 出交互横幅，选择结果回填 Agent 继续执行——对齐 Proma AskUserQuestion 体验。

**Architecture:** 信封与权限确认同构：sidecar 注册 `ask_user` 工具，调用即挂起并推 `question-request` 事件；Go 侧渲染横幅，用户提交后经 `resolveQuestion` RPC 唤醒挂起的工具调用。复用 `sidecar/src/permissions.ts` 的 pending map 模式。

**Tech Stack:** 协议 additive 扩展（新事件 + 新方法）；Go ui_kit 新横幅组件；e2e 用 echo/testing 会话模式做确定性验证。

**前置交接：** `docs/handoff/PP-01-memory.md`（需要其协议扩展测试基建与 e2e 手法）。

**验收标准：**
1. Agent 发起含 2 选项的单选题 → 横幅出现 → 用户选一项 → Agent 收到答案继续输出（真实链路 e2e）；
2. 多选题可勾多项提交；带 description 的选项正确渲染说明文字；
3. 会话中断/abort 时挂起的 question 正确取消，无泄漏 pending 项；
4. 横幅与权限横幅视觉一致，状态矩阵齐全（见 Task 4）。

---

## Task 1: 协议双侧类型——question 事件与 RPC ✅

**Files:**
- Modify: `internal/protocol/protocol.go`（事件常量 + 请求类型 + 方法表注释）
- Modify: `sidecar/src/protocol.ts`
- Test: `internal/protocol/protocol_question_test.go`

**Step 1:** 失败测试：question-request 事件序列化含 Questions 数组；resolveQuestion 往返。

**Step 2:** Go 侧追加：

```go
// AskUser 组（PP-02，additive 扩展）。

// QuestionOption 是一个选项。
type QuestionOption struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// Question 是一道题（首版 single/multi 两种）。
type Question struct {
	Question   string           `json:"question"`
	Header     string           `json:"header,omitempty"`
	MultiSelect bool            `json:"multiSelect,omitempty"`
	Options    []QuestionOption `json:"options"`
}

// ResolveQuestionRequest 提交用户选择（questionId 配对事件）。
type ResolveQuestionRequest struct {
	SessionID  string            `json:"sessionId"`
	QuestionID string            `json:"questionId"`
	// Answers：单选 {"<question>": "<label>"}；多选值为逗号连接的 label。
	Answers map[string]string `json:"answers"`
}
```

事件常量：`EventQuestionRequest = "question-request"`；Event 增可选字段 `QuestionID string`、`Questions []Question`（`json:"questions,omitempty"`）。方法表注释追加 `resolveQuestion`。

**Step 3:** TS 同步；双侧测试绿。Commit：`feat(protocol): ask-user question envelope (additive)`

## Task 2: sidecar ask_user 工具与挂起机制 ✅

**Files:**
- Create: `sidecar/src/runtime/questions.ts`
- Modify: `sidecar/src/runtime/toolchain.ts`（注册）、`sidecar/src/rpc/index.ts`（resolveQuestion 路由）
- Test: `sidecar/src/runtime/questions.test.ts`

**Step 1:** 失败测试：
- `ask_user` 调用后 pending 表有记录、返回 Pending（不立即出结果）；
- resolveQuestion 到达后工具以用户答案 resolve；
- abort/会话关闭时 pending 清空（防泄漏）；
- 非法 questionId 返回错误。

**Step 2:** 实现：pending map `<questionId, {resolve, sessionId}>`，复用 permissions.ts 的超时与清理策略；事件推送带 `Questions` 数组。

**Step 3:** Commit：`feat(sidecar): ask_user tool with pending resolution`

## Task 3: Go 侧事件接线与 client 方法 ✅

**Files:**
- Modify: `internal/pi/client.go`（ResolveQuestion 方法）
- Modify: `internal/chat/chat.go`（question-request 事件入会话状态）
- Test: `internal/chat/chat_test.go`（扩展）

**Step 1:** 测试：事件到达后 chat 状态机持有 pendingQuestion；ResolveQuestion 调用参数正确；agent-end/abort 后 pendingQuestion 清空并渲染「已取消」气泡。

**Step 2:** Commit：`feat(go): question event wiring`

## Task 4: questionBanner 横幅组件（ui_kit） ✅

**Files:**
- Modify: `internal/app/ui_kit.go`
- Create: `internal/app/ui_question.go`（chat 内嵌渲染）
- Test: `internal/app/ui_question_test.go`

组件契约：
- 结构：Header 小标题 + 每题一行问题 + 选项行（pill 复用 pillButton 规范）；多选带 checkbox 语义；底部「提交」按钮（未选时 disabled）。
- 无障碍标签：`question-banner`、`question-opt-<label>`、`question-submit`。
- 状态矩阵（组件头注释枚举）：default/hover/press/focus/selected/disabled(未选或提交中)/cancelled(会话中断态)。
- 视觉与权限横幅同族（同容器 token、同圆角档），经 theme.PaletteFor 取色。

**Step 1:** 先写 UI 测试：单选提交、多选提交、未选 disabled、取消态渲染。
**Step 2:** 实现 + `go test ./internal/app/ -run Question -count=5`。
**Step 3:** Commit：`feat(ui): ask-user question banner`

## Task 5: e2e——问→答→继续 ⚠️ 阻塞（渠道）

**Files:**
- Test: `sidecar/src/runtime/questions.e2e.test.ts`（或 Go 侧 e2e 归属，随 PP-01 手法）

**Step 1:** 真实链路：prompt 触发 agent 调 ask_user（用测试 prompt 引导）→ 断言收到 question-request → 模拟提交选项 A → 断言工具结果含 A 且 agent 后续输出继续。
**Step 2:** abort 场景：发起后立即 abort → 断言无泄漏、UI 取消态。
**Step 3:** Commit：`test(e2e): ask-user roundtrip`

## Task 6: 回归与交接 ✅

**Step 1:** 全量回归（口径同总控 §4）；手工冒烟深浅色各一遍。
**Step 2:** 写 `docs/handoff/PP-02-askuser.md`（特别记录：信封字段若为后续 PP-06 阻塞问题代答复用，注明复用点）；更新总控与执行计划。
**Step 3:** Commit：`docs: PP-02 handoff`

---

## 执行注记

（执行会话追加，不改上文）

### 执行注记（2026-11-10，执行会话）

- 横幅实现在 internal/chat/chat_question_view.go（非计划的 app 层）：提问状态归 Chat 域；Modal 形态沿用 permissionModal 先例。
- ask_user 计划模式可用（无副作用）；多选答案 = 逗号连接 label。
- bun --compile 的 Type 别名纪律在本计划生效（questions.ts 用 `Type as TypeBox`）。
- e2e 等待 question-request 时轮询事件数组而非等回合结束（ask_user 挂起期间回合不会结束）。
- 新 RPC 方法记得同步 routes.test.ts 方法表快照（18→19）。
