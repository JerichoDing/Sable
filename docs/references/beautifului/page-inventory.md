# P0 工作区基线、全页面盘点与业务覆盖矩阵

## 1. 启动基线快照

- **Git 分支**：`dev`
- **基线 Commit**：`0c32a311fd021e20598f228b3f0cffbe67ef92d3`
- **启动工作树状态**（`git status --short`）：干净（0 项未提交改动）
- **锁定框架版本**：`github.com/egoist/mygo v0.7.1-0.20261027023711-da3657e7f86a`（本迁移全过程严格不修改 `go.mod` / `go.sum`）
- **协议边界**：`internal/protocol/protocol.go` 与 `sidecar/src/protocol.ts`（Protocol v2）保持冻结，不因 UI 换装修改协议或在 Go 侧复刻 Pi Agent 逻辑。
- **基线构建验证**：`go build ./...` 通过；`go test ./internal/theme/... ./internal/notification/... ./internal/services/settings/...` 15 passed。

---

## 2. 规范冲突与更新计划（P1 首批处理）

| 文件 | 旧视觉决定 | 新视觉方向（本计划） | 保留项 |
|---|---|---|---|
| `AGENTS.md` | 全面采用 `mygo-music`（Apple Music / AppKit 风格） | 全面采用 **Beautiful UI** 原生组件体系，主色 `#e4464e`、次要色 `#c74579`，基础与业务组件分离于 `internal/components/` 与 `internal/business/components/` | Go/sidecar 边界、MyGo 原生 UI、单一 token 来源、锁定框架、无障碍约束、行为测试规范 |
| `docs/design-tokens.md` | `mygo-music` 色板与 AppKit 浮层描述 | 更新正文为 Beautiful UI 视觉语言、双品牌源色与 AA 对比语义、圆角/阴影/动效阶梯、组件目录规范；历史章节仅保留追溯说明 | 强制使用规则（只经 Palette、档上值、例外注释、Faint 不作正文、FocusRing 替代） |
| `docs/ds-bot-alignment.md` | 顶节描述当前 UI 为 `mygo-music` 体系 | 顶部增补 Beautiful UI 迁移记录与当前实施状态入口 | W1–W5 与 2026-11-24 业务能力历史记录保留原意 |

---

## 3. 必须保留的高风险业务行为清单

1. **权限门控与执行确认**（`chat_view.go` `permissionModal`）：遮罩点击/Escape/关闭必须保守解析为阻止（`resolvePermission(false)`）；预览保留所有未知字段与脱敏文本；不改变危险操作门控。
2. **AskUser 提问交互**（`chat_question_view.go`）：单选互斥、多选叠加、未选满禁止提交、关闭/Escape 按停止取消语义收尾。
3. **草稿与中文 IME 组合保护**（`chat_composer.go`, `ui_kit.go` `protectIMEEscape`, `ui_settings.go`, `ui_team_forms.go`, `ui_browser.go`）：`Composing()` 期间 Escape 归编辑器而不退出父弹层/表单，Enter 确认候选不误发送/导航；跨帧/主题切换/窗口缩放保留输入草稿。
4. **会话路由、侧栏宽窄与异步隔离**（`app.go`, `ui_sidebar.go`, `ui_frame.go`, `chat_search_palette.go`, `ui_team_async.go`）：导航前进/后退栈（`⌘[`/`⌘]`）、搜索异步 epoch 防旧结果覆盖、离开表单后迟到回调不抢焦点、窄窗自动切换图标轨与弹层。
5. **团队安全边界与密钥脱敏**（`ui_secrets.go`, `ui_settings_dsbot.go`, `sidecar/src/runtime/secrets.ts`）：私密 Bot 路径隔离与归档保护提示、Secrets Vault 凭据存储与脱敏提示、内联密钥请求卡交互。
6. **设置持久化与损坏恢复**（`internal/services/settings/settings.go`, `ui_settings_dialog.go`）：原子写入与 `.bak` 备份、损坏文件保留修复、缺失新字段（如 `ClickSounds`）安全回退默认关闭。

---

## 4. 全应用现有页面与组件映射清单

| 编号 | 页面 / 入口 | 源码文件 | 迁移目标（基础 + 业务组件） | P3 覆盖状态 |
|---|---|---|---|---|
| P-01 | 应用壳、主侧栏与窄窗图标轨 | `app.go`, `ui_sidebar.go`, `ui_frame.go`, `ui_kit.go`, `ui_skeleton.go`, `ui_team_sidebar_groups.go` | `surface`, `button`, `overlay`, `list`, `motion`, `audio`, `Sidebar Nav` (`sidebarnav.NavRow`) | **已迁移并验收** |
| P-02 | 会话主视图、消息流、思考/工具块 | `chat_view.go`, `chat_controls.go`, `chat_message_actions.go`, `chat_panel.go`, `chat_model_selector.go`, `chat_worktree.go` | `Loading State (Drive)`, `Thinking (ModeReasoning 接真实 thinking; 四模式齐备)`, `Streaming Text`, `Tool Chips`, `button`, `overlay`, `audio` | **已迁移并验收** |
| P-03 | 会话输入框（Composer） | `chat_composer.go`, `chat_composer_menu.go`, `chat_attachments.go`, `chat_view.go` (`inputRow`) | `Prompt Bar (Pill)` (`promptbar.Shell`) + `input.ProtectIMEEscape`, `overlay`, `typography`, `audio` | **已迁移并验收** |
| P-04 | 权限确认 & AskUser 弹窗 | `chat_view.go` (`permissionModal`), `chat_question_view.go` | `Approval Card` (`KindAuthorization` & `KindQuestion`) + `overlay`, `audio` | **已迁移并验收** |
| P-05 | 变更面板（Changes）与 Diff | `chat_changes.go` | `Code Block (Diff)` + `surface`, `list`, `typography` | **已迁移并验收** |
| P-06 | 全局/会话命令搜索 | `chat_search_palette.go`, `ui_navigation_search.go` | `Search` (`search.EmptyState` + IME 保护 + 异步代次隔离) + `overlay`, `list`, `input`, `audio` | **已迁移并验收** |
| P-07 | 侧边问答 & 会话用量面板 | `side_panel.go`, `usage_panel.go`, `chat_detail_about.go`, `chat_detail_subpage.go` | `Streaming Text`, `Loading State (Drive)`, `Insight Cards`（本页诚实汇总）, `surface`, `typography` | **已迁移并验收** |
| P-08 | 设置中心（全部 18 个标签页） | `ui_settings_dialog.go`, `ui_settings.go`, `ui_settings_controls.go`, `ui_settings_dsbot.go`, `ui_settings_usage.go`, `ui_appearance.go`, `ui_accent.go`, `ui_typography.go`, `ui_sounds.go`, `ui_memory_preferences.go`, `ui_attached.go`, `ui_provider_*.go`, `ui_subscriptions.go`, `ui_connectors.go`, `ui_skills.go`, `ui_capabilities.go`, `ui_secrets.go`, `ui_plugins.go`, `ui_automation.go`, `ui_autohistory.go` | `surface/Card`, `button`, `input` (`Slider`), `selection` (`Switch`/`Segmented`), `Insight Cards` (用量), `Task Rows (List)` (`ui_autohistory.go`), `Loading State (Drive)`, `audio` (点击音效开关+试听) | **已迁移并验收** |
| P-09 | 团队中心、Bot、群聊、Goal/Handoff/委派 | `ui_team.go`, `ui_team_*.go`, `ui_group_activity.go`, `ui_delegation.go`, `ui_bot_*.go`, `ui_working_folder.go`, `ui_session_character.go` | `surface/Card`, `typography/Badge`, `button`, `selection`, Beautiful UI 统一令牌与 `Danger` 语义 | **已迁移并验收** |
| P-10 | 文件浏览器与代码预览 | `ui_files.go` | `Code Block (Code)`, `Loading State (Drive)`, `list/Disclosure`, `surface` | **已迁移并验收** |
| P-11 | 记忆与知识库页 | `ui_memory.go` | `Context Cards`（记忆片段总览与一键打开）, `input`, `surface`, `button` | **已迁移并验收** |
| P-12 | 规划页（待办/日程/提醒） | `ui_planning.go`, `ui_planning_editor.go` | `selection.Segmented`, `surface/Card`, `input`, `button`, Beautiful UI 令牌 | **已迁移并验收** |
| P-13 | 会话回顾页（Review） | `ui_review.go` | `Loading State (Drive)`, `surface/Card`（保留纯只读可选中证据，不执行不可信 Markdown）, `button` | **已迁移并验收** |
| P-14 | 电脑操控（Computer Use）与 HUD | `ui_computer.go`, `computer_host.go` | `Agent Screen (Working / Loading)`（诚实权限态与真实画面槽）, `surface/Card`, `button` | **已迁移并验收** |
| P-15 | 内置托管浏览器 & 会话停靠栏 | `ui_browser.go`, `ui_conversation_browser.go`, `ui_detail_browser.go`, `ui_conversation_dock.go` | `Agent Screen (Working / Loading)`, `surface.Inset`, `input`, `button` | **已迁移并验收** |
| P-16 | 渠道模型、Agent 工作台、日志、终端 | `ui_channels.go`, `ui_agent.go`, `ui_session_logs.go`, `internal/term` | `Code Block (Code)`（格式化 JSON 日志）, `Loading State (Drive)`, `surface/Card`, `typography`, `button` | **已迁移并验收** |

---

## 5. 16 个必交组件生产接线与数据缺口清单

| 组件 | 生产接线状态规划 | 数据来源 / 缺口说明 |
|---|---|---|
| `Loading State (Drive)` | **生产接入** | 接入会话等待/流式首帧、异步加载态；外部经过时间由调用方会话时钟提供。 |
| `Thinking (Steps/Reasoning/Search/Coding)` | **生产接入（按真实事件映射）** | `Reasoning` 接 `m.thinking`；`Coding` 接代码读写/命令工具事件；`Search` 接搜索类工具事件；`Steps` 接多步运行/委派步骤。无对应事件时隐藏，绝不杜撰推理链；四种模式均在 gallery/测试提供受控切换。 |
| `Streaming Text` | **生产接入** | 接入 `chat_view.go` 助手回复（增量流、Markdown、操作栏）；引用与后续问题仅在真实提供时展示。 |
| `Approval Card` | **生产接入** | 接入 `permissionModal`（`KindAuthorization`）与 `questionModal`（`KindQuestion`）。 |
| `Tool Chips` | **生产接入** | 接入 `chat_view.go` 工具调用折叠块（含工具名、状态、摘要、脱敏详情、收起保留失败标）。 |
| `Task Rows (List)` | **生产接入** | 接入定时任务（`ui_automation.go`）、委派/团队任务（`ui_delegation.go`/`ui_team_automation.go`）及规划待办（`ui_planning.go`）。 |
| `Prompt Bar (Pill)` | **生产接入** | 接入 `chat_composer.go`（Pill 外形、多行延展、附件、`@`/`/`、模型选择器、发送/停止）；语音按钮因无语音后端保持隐藏。 |
| `Recommendation Card` | **仅组件 + Fixture + 契约交付** | 当前后端/Pi 协议无结构化建议与置信度输出；不在生产页面伪造推荐或置信度分数。 |
| `Context Cards` | **生产接入** | 接入 `ui_memory.go` 记忆/Vault 检索片段列表；缺失来源字段时诚实标注。 |
| `Search` | **生产接入** | 接入 `chat_search_palette.go` 全局/会话命令搜索；保留异步历史查询与中文 IME 保护。 |
| `Sidebar Nav` | **生产接入** | 接入 `ui_sidebar.go` 主侧栏与窄窗轨（含平滑 hover、可折叠分区、账号弹层）。 |
| `Insight Cards` | **生产接入（汇总 + 真实序列）** | 接入 `ui_settings_usage.go` 与 `usage_panel.go` 用量统计；仅有汇总数据时展示摘要卡片，不虚构平滑折线。 |
| `Fine-tune Card` | **仅组件 + Fixture + 契约交付** | 当前应用无可视化设计属性检查器后端；不在生产页面暴露无效调节器。 |
| `Selection Actions` | **仅组件 + Fixture + 契约交付** | 当前 MyGo 原生文本选区回调未暴露任意文档选区重写管线；交付受控组件、改写预览与 Apply/Cancel 契约，不伪造静默覆盖。 |
| `Code Block (Code / Diff)` | **生产接入** | `Code` 接入 `ui_files.go` 代码预览与 `ui_session_logs.go`；`Diff` 接入 `chat_changes.go` 与 `ui_review.go` 真实 git diff。 |
| `Agent Screen (Working / Loading)` | **生产接入（受限于授权）** | 接入 `ui_computer.go` 真实屏幕预览与 `ui_browser.go` 浏览器画面；未授权或无画面显示真实状态，不伪造录制/教学功能。 |
