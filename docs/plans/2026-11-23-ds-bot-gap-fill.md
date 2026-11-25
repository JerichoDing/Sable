# DS-Bot 缺口补齐实施计划

**目标**：对照本机 DS-Bot `a66cc737cfb6c3d8a2597e748cded6cab1206dd3`，优先完成真实数据闭环与原生 UI 一致性，不用占位开关冒充功能。
**架构**：沿用 Go/MyGo UI、team Store/Host 与 Pi sidecar 的既有边界，不引入 DSH，不修改模型/工具协议或框架版本。当前配色仍遵守固定 design-tokens 参考，不因参考仓库变化整体换肤。
**技术栈**：Go、MyGo、SQLite、Pi SDK/Bun。

## 本批并行工作

1. 设置用量：`internal/team/usage_overview*.go`、`internal/app/ui_settings_usage*.go`，设置 usage 分支与 App 专属状态。完整授权范围聚合已记录 Run/侧边问答，未知记录独立计数；Bot/模型分类和统一卡片/刷新/错误/空/忙态。没有可靠日期证据不伪造时间趋势。
2. 群聊侧栏：`internal/app/ui_team.go` 侧栏及新组件/测试。使用现有群成员、路由和活动投影；名称/成员/选中/忙态/草稿/焦点与Bot行一致。
3. 团队当前上下文消息搜索：`internal/chat` 与最小 App 接线。经 Host scope 授权、原位打开当前上下文历史，避免普通Manager错误接管团队session；不冒充全团队全文索引。
4. 主会话统一设置导航分组与详情菜单分组：沿用settingsNav与composerAddMenu，保持无障碍与Escape，新增分隔项不抢焦点；明暗/最小窗行为测试。

## 验证

先写行为失败用例，再实现。新增UI运行 `-count=5`，相关模块race，最终 `go test -p 1 ./internal/... -count=1`、build/vet/diff。以当前构建和临时HOME执行macOS原生验收，真实窗口截图不能以Tester替代。需要模型/外部服务的路径用授权scope假服务验证并明确边界。

## 保留的后续范围

Private需要文件/工具/分享/删除后保护的完整安全策略；群归档与置顶/隐藏需要持久化与进行中任务约束；IM、本地CLI Agent、Office运行环境、scoped OAuth等按独立领域实施，不能只补UI。设置内Bot/群嵌套管理和用量时间趋势待对应边界完善后推进。

不改DS-Bot、不暂存或提交、不覆盖上一轮修复、不访问真实用户凭据。输出当前差异表及实现/验证证据。

## 实施结果与验收（2026-11-23）

本批四项已接线实现，未提交或暂存；保留此前回归修复。用量页采用响应式双卡、Bot/模型分段切换与可展开统计口径，避免长篇说明挤占核心数字。群入口复用共享角色形象、成员数、选中/忙态及既有路由。当前上下文历史搜索与只读预览经 Host 授权，不替换当前会话或草稿；设置导航在数据/关于前分组，插件移至数据之后，详情菜单分隔工作区操作和诊断操作。

### 验证证据

- 最终 `go test -p 1 ./internal/... -count=1`、`go build ./...`、`go vet ./internal/...`、`git diff --check` 通过。日志：本会话工作台 `ds-alignment-final-go.log`。
- 用量、群侧栏、设置交互定向 `-count=5` 通过；ScopedHistory/详情定向 `-count=5` 通过；SettingsUsage/UsageOverview/TeamSidebarGroup/ScopedHistory 定向 race 通过。
- 原生隔离 App 使用本轮源码、独立 HOME 与 fixture 数据，不调用真实模型或修改用户数据。用量实际显示 3600 tokens、4 条主 Run、2 项未知，Bot 分别 1300/2300，模型分类与刷新已操作核验。1180×780 浅色和 880×580 深色截图已目视检查；320px 为 Tester 验证，不冒充真实窗口。
- 两个常驻群可打开并切换，成员数正确；输入未发送草稿后切群再返回，草稿保留。上下文搜索原生展示正确授权范围及成功空态；完整命中/分页/只读预览由隔离客户端测试覆盖，原生 fixture 未写入 Pi 历史，不能声称完成真实消息命中验收。
- 原生验收发现异步状态/弹窗动画有时停留在旧画面，前台原生 Tab 输入后才刷新；临时诊断确认搜索 RPC 已成功且 UI 回调已执行，不是永久读取中。诊断代码已移除。此刷新唤醒问题尚未修复，不能以测试通过宣称原生全链路无缺陷；框架保持锁定，后续须最小复现并判断应用/渲染调度边界。
- fixture 模型名称不属于真实模型目录，打开 Bot 时运行恢复提示 unknown model 是隔离数据限制，未尝试付费模型调用。正式发行密钥/更新地址问题沿用回归报告，不在本批解决。

### 截图（会话工作台）

`ds-usage-polished-light.png`、`ds-usage-dark-narrow.png` 为最终用量布局；`ds-group-final.png` 为群草稿切换验收。旧 `ds-usage.png` 是未完成绘制的诊断截图，不作为成功证据。

### 后续优先级

1. 修复原生异步刷新唤醒问题，再补真实历史命中与预览交互。
2. Private 安全边界、群归档/置顶/隐藏的持久化策略。
3. IM/CLI Agent 等真实服务接线，以及可靠时间证据支持后的用量趋势。
