# PP-02 AskUser 结构化问答实现计划

Agent 可向用户发起结构化选择题（单选/多选/带说明），UI 出交互横幅，选择结果回填 Agent 继续执行——对齐 Proma AskUserQuestion 体验。

本计划已归档。实际交付、偏差及未验项目见[当轮交接](../../handoff/PP-02-askuser.md)。现行实现可从[相关源码或测试](../../../sidecar/src/rpc/questions.test.ts)追溯。

## 原定验收条件

1. Agent 发起含 2 选项的单选题 → 横幅出现 → 用户选一项 → Agent 收到答案继续输出（真实链路 e2e）；
2. 多选题可勾多项提交；带 description 的选项正确渲染说明文字；
3. 会话中断/abort 时挂起的 question 正确取消，无泄漏 pending 项；
4. 横幅与权限横幅视觉一致，状态矩阵齐全（见 Task 4）。
