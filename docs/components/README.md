# Sable Beautiful UI 组件文档索引

会话页面组合：[多目录项目创建](business/project-creation.md) · [回复失败与重试](business/reply-failure.md) · [对话阅读区与会话内查找](business/conversation-transcript.md) · [输入区](business/promptbar.md) · [会话模型选择器](business/model-selector.md) · [消息队列](business/messagequeue.md) · [侧栏](business/sidebarnav.md)。

> 版本：`v1.0`（2026-11-24）  
> 视觉规范单一来源：[`docs/design-tokens.md`](../design-tokens.md) · Token 代码单一来源：[`internal/theme`](../../internal/theme)  
> 参考采集矩阵：[`docs/references/beautifului/reference-matrix.md`](../references/beautifului/reference-matrix.md) · 页面盘点与接线表：[`docs/references/beautifului/page-inventory.md`](../references/beautifului/page-inventory.md)  
> 视觉与交互参考：[Beautiful UI](https://www.beautifului.dev/)（[MIT License](https://www.beautifului.dev/license)，`Copyright (c) 2026 Shane Levine`）；全部组件均为 MyGo 原生代码重新实现，无外部远程资源依赖。

## 依赖方向与护栏

- **页面的三个入口**：[基础组件、业务展示组件与纯业务规则门面](facades.md)。`internal/app` / `internal/chat` 使用 `internal/components`、`internal/business/components` 与 `internal/business`；前两者负责呈现，最后一个不依赖渲染器。
- 基础与业务组件**严禁反向依赖** `internal/app`、`internal/chat`、SQLite Store、Pi sidecar 或全局业务单例，且不得硬编码颜色（`ui.Hex` / `ui.RGBA` 仅存在于 `internal/theme`）。
- 未具备真实后端数据源的业务组件（`Recommendation Card`、`Fine-tune Card`、`Selection Actions`）仅以真实可复用组件 + 离线 Fixture/Gallery + 接线契约交付，**不在生产页面伪造数据或假按钮**。

---

## 基础组件（`internal/components/`）

| 组件包 | 源码路径 | 职责 | 状态 / 实现 | 生产使用点 | 来源 / 许可 | 文档 |
|---|---|---|---|---|---|---|
| `button` | `internal/components/button/button.go` | 主/次/中性/柔和(Soft)/幽灵/危险/图标按钮、`--shadow-btn` 立体质感、防重复提交、忙态与音效 | 已实现并验证 | 全应用按钮、业务组件操作栏 | MyGo 原生实现（参考 Beautiful UI MIT） | [button.md](foundation/button.md) |
| `input` | `internal/components/input/input.go` | 单行/多行输入（`2.5px AccentTint` 聚焦光晕）、数值步进、滑杆、下拉、IME Esc 保护 | 已实现并验证 | 设置/声音滑杆、聊天与搜索 IME 保护、表单 | MyGo 原生实现（参考 Beautiful UI MIT） | [input.md](foundation/input.md) |
| `surface` | `internal/components/surface/surface.go` | 语义表面、Stage 舞台、CardHeader/CardFooter、层级阴影、实线与虚线分隔线（`DashedDivider`）、毛玻璃滚动边缘 | 已实现并验证 | 浏览器/回顾/委派/设置/页头/业务组件卡片容器 | MyGo 原生实现（参考 Beautiful UI MIT） | [surface.md](foundation/surface.md) |
| `typography` | `internal/components/typography/typography.go` | AA 字阶文本、语义图标、Badge、呼吸点 StatusTag、Kbd、AvatarStack、SectionHeader、EntityChip、ValuePill、可移除 Chip | 已实现并验证 | 聊天欢迎台、侧栏与设置搜索快捷键、推荐卡、委派/审批/工具/上下文标签 | MyGo 原生实现（参考 Beautiful UI MIT） | [typography.md](foundation/typography.md) |
| `selection` | `internal/components/selection/selection.go` | `Field` 凹槽轨道 + `--shadow-btn` 浮起滑块 Tabs / Segmented、Switch、Checkbox、RadioGroup（Card/Row 双模式）、RadioTiles | 已实现并验证 | `ui_kit.go` 分段切换、设置分段器、声音与点击音效开关、多形态单选 | MyGo 原生实现（参考 Beautiful UI MIT） | [selection.md](foundation/selection.md) |
| `form` | `internal/components/form/form.go` | 结构化表单卡片（`Card`）、垂直字段（`Field`）、水平行（`Row`）、双列属性网格（`Grid2`）、内凹组合输入栏（`InputWithAction`） | 已实现并验证 | Fine-tune Card 业务组件、设置与属性检视器表单 | MyGo 原生实现（参考 Beautiful UI MIT） | [form.md](foundation/form.md) |
| `list` | `internal/components/list/list.go` | 稳定 Key 列表行、可折叠 Disclosure、带空态滚动区 | 已实现并验证 | 业务组件列表与折叠详情基础 | MyGo 原生实现（参考 Beautiful UI MIT） | [list.md](foundation/list.md) · [同行操作](foundation/action-row.md) |
| `overlay` | `internal/components/overlay/overlay.go` | StylePopoverPanel、Popover、DropdownButton、MenuSection/MenuDivider/MenuItem/MenuChoiceItem、Dialog、结构化 Modal、ConfirmDialog、TooltipBox | 已实现并验证 | Insight 图表提示浮层、过滤菜单、结构化检视弹窗与二次确认弹窗 | MyGo 原生实现（参考 Beautiful UI MIT） | [overlay.md](foundation/overlay.md) |
| `feedback` | `internal/components/feedback/feedback.go` | 3×3 像素网格加载（Drive/Dots/Orbit）、Spinner、StatusPulseDot、EqualizerBars、StreamCaret、SignalMeter、Progress、Skeleton/ListRowsSkeleton | 已实现并验证 | Loading State、Thinking、Tool Chips、Recommendation Card 置信度条、侧栏律动条 | MyGo 原生实现（参考 Beautiful UI MIT） | [feedback.md](foundation/feedback.md) |
| `motion` | `internal/components/motion/motion.go` | `ColorFade`、`Rotation`、`EdgeShown`、浮层与图标入场、`CopyFeedback`、滑动悬浮轨 `GlideTrack` | 已实现并验证 | 全部基础与业务组件微动效（尊重 `ReduceMotion`） | MyGo 原生实现（参考 Beautiful UI MIT） | [motion.md](foundation/motion.md) |
| `code` | `internal/components/code/code.go` | 只读行号代码视图与双行号+`+`/`-` 统一 Diff 视图 | 已实现并验证 | Code Block 业务组件（文件/变更/日志） | MyGo 原生实现（参考 Beautiful UI MIT） | [code.md](foundation/code.md) |
| `audio` | `internal/components/audio/audio.go` | 本地 PCM 合成 UI 点击音效服务、去重限流、可注入 Player | 已实现并验证 | `app.go`、`ui_sounds.go`、全应用点击控件 | 自制 Go PCM 合成（近似 Beautiful UI，MIT） | [audio.md](foundation/audio.md) |

---

## 业务组件（`internal/business/components/`，含 Turn Rail 共 17 项）

| # | 业务组件（规定模式） | 源码路径 | 实现与接线状态 | 生产使用点 / 缺口说明 | 文档 |
|---|---|---|---|---|---|
| 01 | **Loading State** (`Drive`) | `internal/business/components/loading/loading.go` | **生产已接线** | `chat_view.go`, `side_panel.go`, `usage_panel.go`, `ui_files.go`, `ui_settings_usage.go`, `ui_session_logs.go`, `ui_autohistory.go`, `ui_review.go` | [loading.md](business/loading.md) |
| 02 | **Thinking** (`Steps` / `Reasoning` / `Search` / `Coding`) | `internal/business/components/thinking/thinking.go` | **生产已接线（Reasoning）**；四模式全部实现并可在 Gallery/测试切换 | `chat_view.go`（`ModeReasoning` 接 `m.thinking`）；无独立 Search/Coding/Steps 结构化事件时不编造 | [thinking.md](business/thinking.md) |
| 03 | **Streaming Text** | `internal/business/components/streaming/streaming.go` | **生产已接线** | `chat_view.go`（主助手回复流）、`side_panel.go`（侧边问答流） | [streaming.md](business/streaming.md) |
| 04 | **Approval Card** (`KindAuthorization` / `KindQuestion`) | `internal/business/components/approval/approval.go` | **生产已接线** | `chat_view.go`（权限确认 `KindAuthorization`）、`chat_question_view.go`（AskUser `KindQuestion`） | [approval.md](business/approval.md) |
| 05 | **Tool Chips** | `internal/business/components/toolchips/toolchips.go` | **生产已接线** | `chat_view.go`（工具调用汇总与展开详情） | [toolchips.md](business/toolchips.md) |
| 06 | **Task Rows** (`List`) | `internal/business/components/taskrows/taskrows.go` | **生产已接线** | `ui_autohistory.go`（定时任务运行历史）；多步骤层次行在 Gallery/测试验证 | [taskrows.md](business/taskrows.md) |
| 07 | **Prompt Bar** (`Pill`) | `internal/business/components/promptbar/promptbar.go` | **生产已接线** | `chat_view.go`（通过 `promptbar.Shell` 复用 Pill 形态、阴影与焦点边）；无语音后端故隐藏语音键 | [promptbar.md](business/promptbar.md) |
| 08 | **Recommendation Card** | `internal/business/components/recommendation/recommendation.go` | **组件 + Fixture + 契约交付** | 当前 Pi/后端协议无结构化建议与置信度输出；生产不伪造 | [recommendation.md](business/recommendation.md) |
| 09 | **Context Cards** | `internal/business/components/contextcards/contextcards.go` | **生产已接线** | `ui_memory.go`（三层长期记忆文件片段总览与直达打开） | [contextcards.md](business/contextcards.md) |
| 10 | **Search** | `internal/business/components/search/search.go` | **生产已接线** | `chat_search_palette.go`（共享空态与搜索契约）；完整键盘导航 + `QueryGuard` 在 Gallery/测试验证 | [search.md](business/search.md) |
| 11 | **Sidebar Nav** | `internal/business/components/sidebarnav/sidebarnav.go` | **生产已接线** | `ui_sidebar.go`（通过 `sidebarnav.NavRow` 复用导航行交互与强调指示）；完整折叠轨在 Gallery/测试验证 | [sidebarnav.md](business/sidebarnav.md) |
| 12 | **Insight Cards** | `internal/business/components/insight/insight.go` | **生产已接线（汇总模式）** | `ui_settings_usage.go`、`usage_panel.go`（仅展示真实持久化/分页统计，不虚构折线）；趋势图在真实序列接入时自动启用 | [insight.md](business/insight.md) |
| 13 | **Fine-tune Card** | `internal/business/components/finetune/finetune.go` | **组件 + Fixture + 契约交付** | 当前产品无可视化设计属性检查器后端；生产不暴露假调节器 | [finetune.md](business/finetune.md) |
| 14 | **Selection Actions** | `internal/business/components/selection/selection.go` | **组件 + Fixture + 契约交付** | MyGo 原生文本选区回调尚未暴露文档任意区间重写管线；交付受控预览/Apply/Cancel 契约 | [selection.md](business/selection.md) |
| 15 | **Code Block** (`Code` / `Diff`) | `internal/business/components/codeblock/codeblock.go` | **生产已接线（双模式）** | `ui_files.go`（`ModeCode`）、`ui_session_logs.go`（`ModeCode`）、`chat_changes.go`（`ModeDiff`） | [codeblock.md](business/codeblock.md) |
| 16 | **Agent Screen** (`Working` / `Loading`) | `internal/business/components/agentscreen/agentscreen.go` | **生产已接线（受限于授权）** | `ui_computer.go`（真实桌面捕获与权限态）、`ui_browser.go`（托管浏览器画面）；未授权/无画面诚实提示 | [agentscreen.md](business/agentscreen.md) |
| 17 | **Turn Rail**（轮次导航轨） | `internal/business/components/turnrail/turnrail.go` | **生产已接线**（汲取自 Proma `.turn-rail`） | `chat_view.go`（左侧悬浮轮次刻度轨、悬停/聚焦预览卡、点击与键盘 `↑/↓/Home/End` 跳转） | [turnrail.md](business/turnrail.md) |

---

## 预览 Gallery 与统一验收命令

```bash
# 基础组件 Gallery 行为测试 + 明暗/常规/窄窗截图生成
go test ./internal/components/... -count=5

# 业务组件 Gallery（16 组件全模式交互测试 + 明暗/常规/窄窗截图生成）
go test ./internal/business/... -count=5

# 主题对比度（WCAG AA）与全量编译
go test ./internal/theme/... -count=5 && go build ./...
```

- 基础组件 Gallery 源码：[`internal/components/gallery/gallery.go`](../../internal/components/gallery/gallery.go)（截图位于 `docs/references/beautifului/verification/foundation-{light,dark}-{normal,narrow}.png`）
- 业务组件 Gallery 源码：[`internal/business/components/gallery/gallery.go`](../../internal/business/components/gallery/gallery.go)（截图位于 `docs/references/beautifului/verification/business-{light,dark}-{normal,narrow}.png`）
