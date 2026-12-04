# PP-06 协作子 Agent 实现计划

Agent 可并行派发真实可见的子会话（批量/单发）、等待屏障收敛、按 ID 精读结果、停止与追加指令——对齐 Proma collaboration 核心面。

本计划已归档。实际交付、偏差及未验项目见[当轮交接](../../handoff/PP-06-delegation.md)。现行实现可从[相关源码或测试](../../../sidecar/src/runtime/delegation-tools.test.ts)追溯。

## 原定验收条件

1. 父会话一条 prompt 派 2+ 子会话并行跑真实任务；wait_for_delegations 阻塞至全部完成（或超时）后父会话继续并引用子会话结论（真实链路 e2e，渠道阻塞则脚本就绪）；
2. 状态机全迁移可见：pending → running → completed/failed/stopped/interrupted；UI 看板实时（delegation-update）；
3. get_delegation_results 按 ID 精读（preview 限额 / full 全文）；stop 即时生效；
4. 超限排队：第 4 个委派 pending 直到前面完成；
5. 父会话 abort：子会话不级联（明确决策——子会话独立生命周期，UI 可单独停）。
