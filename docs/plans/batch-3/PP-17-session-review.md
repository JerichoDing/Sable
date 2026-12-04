# PP-17 会话证据回顾 Implementation Plan

为当前项目提供离线会话筛选、逐页证据浏览和带来源的 Markdown 回顾报告。

本计划已归档。实际交付、偏差及未验项目见[当轮交接](../../handoff/PP-17-session-review.md)。现行实现可从[相关源码或测试](../../../internal/review/report_test.go)追溯。

## 原定验收条件

- 日期范围筛选**会话文件最后更新时间**，含结束当天；不是按消息日期裁剪内容。
- 列表 50 条/页，正文最多 50 条证据/页；只保留当前页 UI 数据。
- 正文：user/assistant 文本、toolResult 文本、toolCall 名称、compaction 摘要；不提取 thinking、工具参数、图片 base64。
- 单条文本截断需标注；损坏行/孤立未知行/超限必须可见，不能默默宣称完整。
- 严格边界：目录及文件 symlink、路径穿越、header 项目错配拒绝；文件变更使游标失效并要求重载。
- 选择最多 20 个会话导出（包括所有正文页），报告中提供原始文件 URI、JSONL 行号、entry id 与 parent id。保留 append log/分支口径，不伪造当前有效分支。
- 结论分为可直接观察的计数/记录和待人工核验项；不做自动模型推断、不运行工具、不发送历史给外部服务。
- 切工作区/重载后丢弃旧页结果，异步回调采用 generation 校验。
