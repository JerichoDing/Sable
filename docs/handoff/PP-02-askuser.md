# PP-02 AskUser 结构化问答 交接（2026-11-10）

## 状态与验收

- ✅ 协议 additive 扩展：`question-request` 事件（Event 增 questionId/questions 可选字段）+ `resolveQuestion` RPC（方法表 19 个；双侧类型测试）
- ✅ sidecar 挂起机制：`runtime/questions.ts`（QuestionsGate：ask 挂起/resolve 裁决/flush 取消；ask_user 工具含题目形状校验，TypeBox 别名规避 compile 改名 bug）；abort/deleteSession/closeSession 三处 flush 清理；路由 `rpc/questions.ts`（Echo 会话/未知 id/参数缺失错误路径，9 项测试）
- ✅ Go 侧：pi.Client.ResolveQuestion；chat 状态机 question-request 入态、resolveQuestion 提交、agent-end（非 willRetry）与 session-end 收尾为「已取消」气泡（测试覆盖 willRetry 不收尾）
- ✅ 横幅 UI：`internal/chat/chat_question_view.go`（Modal 与 permissionModal 同族视觉；单选互斥/多选叠加/未选满提交禁用 Faint；a11y：question-submit、question-opt-<label>；UI 测试 -count=5）
- ⚠️ **真实链路 e2e 未跑（渠道阻塞，同 PP-01）**：脚本 `sidecar/scripts/e2e-askuser.ts` 就绪（场景 1 问→答→继续；场景 2 abort 后 pending 清理验证）；渠道恢复后直接跑

## 与计划的偏差

- 计划落点 `internal/app/ui_question.go` 改为 `internal/chat/chat_question_view.go`：提问状态在 Chat（事件与 RPC 都在 chat 域），App 层无状态可渲染；Modal 形态沿用 permissionModal 先例（计划原文「横幅」，项目实际权限确认即 Modal，视觉同族达成）。
- ask_user 在计划模式（readOnly）同样可用：提问无副作用（决策，区别于 memory_write 的禁用）。
- 答案编码：多选答案为逗号连接的 label（`Answers[question] = "记忆,规划"`），协议注释已固定。

## 遗留与风险

- e2e 待补跑（见上）；补跑前「验收 1/3 的真实链路」以单测+集成测试为准。
- 多题同时挂起（>1 个 question-request 并存）不支持：UI 同时至多一条（SDK 顺序执行工具，实际不会并发）；协议已留 Questions 数组多题形态。
- 横幅 backdrop 点击不取消提问（保持挂起；取消走停止按钮）——与权限弹窗「backdrop=阻止」不同，已在代码注释说明。

## 下一计划前置确认

- PP-04（上下文管理）可开工；本计划协议 additive 手法（事件可选字段+新方法）可直接复用。
- PP-06（协作子 Agent，批次二）的「阻塞问题代答」复用本信封：resolveQuestion 的 Answers 结构即可转投，见计划 §依赖。
- 基线：go test 全绿（含 chat 新增 2 测试）、sidecar 123 tests、DMG 构建正常。

## 关键提交（pp-02-askuser 分支，基于 pp-01-memory 栈式切出）

- 826eb14 feat(protocol): ask-user question envelope (additive)
- cc85b95 feat(sidecar): ask_user tool with pending resolution
- 8063214 feat(go): question event wiring and resolve client
- 73a082e feat(ui): ask-user question banner
- 79ffc6f test(e2e): ask-user roundtrip script (run blocked on dead channel)
