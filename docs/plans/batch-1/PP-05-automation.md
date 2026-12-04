# PP-05 Automation 补全实现计划

把现有 Automation（interval/daily/once）补到 Proma 对标面：weekly/monthly、每日活跃窗口、周内运行日、maxRuns、运行历史、立即运行、暂停恢复。

本计划已归档。实际交付、偏差及未验项目见[当轮交接](../../handoff/PP-05-automation.md)。现行实现可从[相关源码或测试](../../../internal/orchestration/automation/automation_test.go)追溯。

## 原定验收条件

1. 七种调度（interval/daily/weekly/monthly/once + interval 的活跃窗口与周内运行日）各有一条真实运行记录可查；
2. maxRuns 到达后任务自动停用且有明确状态；
3. 运行历史页：按任务过滤、展示状态/起止/错误/输出摘要，保留策略生效（每任务最近 200 条）；
4. 暂停/恢复/立即运行三个操作即时生效；
5. 旧任务文件（interval/daily/once 格式）无迁移损坏，读侧向后兼容。
