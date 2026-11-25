# PP-17 会话证据回顾 Implementation Plan

> 执行方式：本会话依 writing-plans / executing-plans 按任务实施；独立审查后再提交。用户已要求继续开发，不再请求常规执行确认。

**Goal:** 为当前项目提供离线会话筛选、逐页证据浏览和带来源的 Markdown 回顾报告。

**Architecture:** Go 业务层 `internal/review` 只读 mygo-pilot 自己的 Pi JSONL，不调用模型，不改 SDK 文件。SDK 的 cwd 编码用兼容测试固定，且强制校验会话 header.cwd，避免编码碰撞导致跨项目泄漏。列表仅读文件头，读取正文采用带文件版本的字节游标；报告逐页生成，原子发布到用户选择的项目根目录。

**Tech Stack:** Go 标准库、MyGo UI、Pi SDK JSONL v3；不新增 RPC，不创建 Agent 会话，不消费 Chat 事件通道。

## 范围与验收

- 日期范围筛选**会话文件最后更新时间**，含结束当天；不是按消息日期裁剪内容。
- 列表 50 条/页，正文最多 50 条证据/页；只保留当前页 UI 数据。
- 正文：user/assistant 文本、toolResult 文本、toolCall 名称、compaction 摘要；不提取 thinking、工具参数、图片 base64。
- 单条文本截断需标注；损坏行/孤立未知行/超限必须可见，不能默默宣称完整。
- 严格边界：目录及文件 symlink、路径穿越、header 项目错配拒绝；文件变更使游标失效并要求重载。
- 选择最多 20 个会话导出（包括所有正文页），报告中提供原始文件 URI、JSONL 行号、entry id 与 parent id。保留 append log/分支口径，不伪造当前有效分支。
- 结论分为可直接观察的计数/记录和待人工核验项；不做自动模型推断、不运行工具、不发送历史给外部服务。
- 切工作区/重载后丢弃旧页结果，异步回调采用 generation 校验。

## Task 1 — 读取与安全测试

Files: `internal/review/review.go`, `internal/review/review_test.go`。

先写测试：头部列表过滤/分页、121 轮渐进读取、string/array content、工具结果/压缩、损坏行、截断、symlink/穿越/cwd 碰撞、文件变更游标。运行 `go test ./internal/review` 观察失败，再实现有界读取。列表不做消息统计，统计留导出阶段。

## Task 2 — 报告导出

Files: `internal/review/report.go`, `internal/review/report_test.go`。

先测：全页读取、不丢中间证据、Markdown fence 防注入、URI 编码、空选择/混合项目/并发文件变化失败、失败不留成品、同名不覆盖。临时文件 + 唯一文件名发布，写入用户指定项目根，不上传；报告明确局限与敏感信息提示。

## Task 3 — 回顾页

Files: `internal/app/ui_review.go`, `internal/app/ui_review_test.go`, `internal/app/app.go`, `internal/app/ui_sidebar.go`。

App 级独立状态（非包全局）：日期草稿、查询快照、列表分页、勾选、证据分页、错误/忙碌/导出路径。所有 IO 在 goroutine；点击列表和下一页不创建 session。切工作区时替换 state，使旧异步结果不能回写。复用 ui_kit 和 theme token；不新增尺寸魔法数。

## Task 4 — 验证与交接

- `go test ./internal/review -race`、新 UI 测试 `-count=5`、`go test ./internal/...`、`go vet ./internal/...`、`go build ./...`。
- 独立审查读取边界、完整性、异步隔离；修复后复测。
- sidecar `bun test`、typecheck/build 与 DMG/codesign。
- `docs/handoff/PP-17-session-review.md` 和批次总控/矩阵记录完成边界；全套测试不是线上模型效果证明。
- 显式 git add 本任务文件；提交使用 message 正文末尾 `Made With: Pilot`，不推送远端。
