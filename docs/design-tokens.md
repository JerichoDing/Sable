# 设计 token 规范（本项目内置设计系统）

2026-11-24 起，MyGo Pilot 视觉与控件体系全面迁移至 **[Beautiful UI](https://www.beautifului.dev/) 原生组件体系**，主品牌源色为 **`#e4464e`**，次要品牌源色为 **`#c74579`**；业务形态继续对齐 **DS-Bot** 并基于 Pi Agent sidecar 补齐全部能力。本文是设计系统的**规范正文**；唯一代码出处在 `internal/theme`：[`tokens.go`](../internal/theme/tokens.go) 定义语义/尺寸/圆角/阴影/动效，[`dsbot.go`](../internal/theme/dsbot.go)（`beautifulPalette`）实现明暗默认调色板，[`accent.go`](../internal/theme/accent.go) 实现品牌双色、预设强调色与 `UseAccent`。

组件按两层独立目录组织：通用基础组件位于 `internal/components/`，业务组件位于 `internal/business/components/`，对应独立文档位于 [`docs/components/README.md`](components/README.md)。依赖严格单向：页面 → 业务/基础组件 → `internal/theme` / MyGo，禁止基础或业务组件反向依赖 `internal/app`、`internal/chat`、Store 或 sidecar。参考采集与明暗截图位于 [`docs/references/beautifului/reference-matrix.md`](references/beautifului/reference-matrix.md)。下文早期历史章节（如 `mygo-music`/cloudmusic 演化记录）仅作历史追溯，当前视觉与控件以本节、[`internal/theme`](../internal/theme/) 与迁移计划为准。

## 强制使用规则（所有 UI 开发必须遵守）

1. **取色只经 Palette**：视图与组件代码不从 `ui.Hex`/`ui.RGBA` 取色，一律 `theme.PaletteFor(c.Theme())` 拿语义色；语义缺失时先扩 Palette，不在视图里写色值。
2. **尺寸只取档上值**：字号、字重、间距、圆角、动效时长只用 `theme` 常量，不写魔法数。需要新值时先查下方阶梯：档上有就近值就用档上值；确实没有才新增 token（先进 `tokens.go` 并同步本文档，再在视图中使用）。
3. **例外要有理由**：偏离阶梯的一次性值（如组件内部字距、特殊 inset）必须在代码注释里写明内容或功能理由，且不得重复出现——出现第二次就升级为 token。
4. **组件分层复用**：业务无关基础控件放 `internal/components/`，组合式业务控件放 `internal/business/components/`，`internal/app/ui_kit.go` 仅保留面向 `App` 的薄适配层；新组件须枚举状态矩阵并在 `docs/components/` 交付独立文档。
5. **双品牌与可访问性约束**：保留源色 `BrandPrimaryHex=#e4464e`、`BrandSecondaryHex=#c74579`，不将次要色当作错误色，不单靠红绿表达 diff（必须配合 `+`/`-` 符号与色条）。普通文本及 `OnAccent`/`OnSecondary`/`AccentInk`/`SecondaryInk` 对比度 ≥ 4.5:1，非文字控件及焦点 ≥ 3:1；Faint 不作正文；`FocusRing(false)` 必须有同等清晰的替代焦点指示。

## 色彩（Beautiful UI 明暗 Palette）

明暗两套，深色非简单反相；`PaletteFor(t)` 按 `t.Dark` 切换。所有前景/语义色在 `Bg`、`Sidebar`、`Canvas`、`Card`、`Surface` 及其 `Hover`/`Press` 叠层上均通过 WCAG AA（≥4.5:1）单测校验。

| Token | 语义 | 明 (`#fafafa`) | 暗 (`#16171a`) |
|---|---|---|---|
| `Bg` | 主工作区背景（`WindowBackground`） | `#fafafa` | `#16171a` |
| `Sidebar` | 侧栏底色（无系统材质平台回退） | `#f5f6f8` | `#1b1c20` |
| `Canvas` | 画布/分组底色 | `#f2f3f5` | `#1d1e22` |
| `Inset` | 内凹面板/代码块底 | `#f7f8fa` | `#1f2025` |
| `Card` | 卡片/弹层/面板实底表面 | `#ffffff` | `#23242a` |
| `Field` | 输入框/活跃 Tab 填充 | `#f2f3f5` | `#2b2d34` |
| `Surface` / `AssistantBubble` | 中性表面与助手气泡 | `#f4f5f7` | `#24252b` |
| `UserBubble` / `OnUserBubble` | 用户气泡底与前景 | `#181a1f` / `#ffffff` | `#f3f4f7` / `#16171a` |
| `Text` / `Muted` / `Faint` | 正文 / 可读次要文 / 装饰禁用（禁正文） | `#181a1f` / `#525660` / `RGBA(60,64,74,0.36)` | `#f3f4f7` / `#b3b6c2` / `RGBA(235,238,248,0.32)` |
| `Hairline` / `LineSoft` / `LineStrong` | 标准/柔和/强描边 | 黑 9% / 黑 5.5% / 黑 16% | 白 10% / 白 6% / 白 18% |
| `Hover` / `Press` / `HoverStrong` | 悬停 / 按下及选中叠层 | 黑 4% / 黑 8% / 黑 11% | 白 3.5% / 白 10% / 白 14% |
| `PrimarySource` | 主品牌源值（固定不改写） | `#e4464e` | `#e4464e` |
| `Accent` / `OnAccent` / `AccentInk` / `AccentTint` / `AccentBorder` | 主强调操作底、可读前景、文本色、浅底与语义边框 | `#cf313a` / `#ffffff` / `#b5222b` / `Primary 11%` / `Accent 32%` | `#cf313a` / `#ffffff` / `#ff848b` / `Primary 16%` / `Accent 35%` |
| `SecondarySource` | 次要品牌源值（固定不改写，非错误色） | `#c74579` | `#c74579` |
| `Secondary` / `OnSecondary` / `SecondaryInk` / `SecondaryTint` / `SecondaryBorder` | 次要品牌底、可读前景、文本色、浅底与语义边框 | `#b83569` / `#ffffff` / `#9f2658` / `Secondary 11%` / `Secondary 32%` | `#c74579` / `#ffffff` / `#f082ad` / `Secondary 16%` / `Secondary 35%` |
| `FocusRing` | 键盘焦点指示描边（≥3:1） | `#cf313a` | `#ff848b` |
| `Danger` / `DangerTint` / `DangerBorder` | 错误与破坏性动作（独立于主/次品牌色） | `#9f2618` / `#dc3528 11%` / `#dc3528 32%` | `#ff8a80` / `#ff6b60 15%` / `#ff6b60 35%` |
| `Warning` / `WarningTint` / `WarningBorder` | 警告/等待 | `#7c4a03` / `#e08b1b 13%` / `#e08b1b 32%` | `#f0bd65` / `#f0bd65 15%` / `#f0bd65 35%` |
| `Success` / `SuccessTint` / `SuccessBorder` | 成功/完成 | `#186a3b` / `#1f9d55 11%` / `#1f9d55 32%` | `#6ee097` / `#52d182 15%` / `#52d182 35%` |
| `CodeBg` / `CodeKeyword` / `CodeString` / `CodeNumber` / `CodeFunc` / `CodeComment` | 代码视图底与语法前景 | `#f7f8fa` / `#9f2658` / `#186a3b` / `#7c4a03` / `#2354a8` / `#525660` | `#1b1c20` / `#f082ad` / `#6ee097` / `#f0bd65` / `#82b4ff` / `#a3a8b8` |
| `DiffAddBg` / `DiffAddBar` / `DiffAddText` | Diff 新增底、竖条与前景（配 `+`） | `#1f9d55 10%` / `#1f9d55` / `#145a32` | `#52d182 14%` / `#52d182` / `#8ef0b0` |
| `DiffDelBg` / `DiffDelBar` / `DiffDelText` | Diff 删除底、竖条与前景（配 `-`） | `#dc3528 10%` / `#c92a2a` / `#991b1b` | `#ff6b60 14%` / `#ff6b60` / `#ffa59e` |
| `ChartLine` / `ChartSecondary` / `ChartFill` / `ChartGrid` | 洞察折线主/次色、填充与网格线 | `Accent` / `Secondary` / `AccentTint` / `LineSoft` | `AccentInk` / `SecondaryInk` / `AccentTint` / `LineSoft` |
| `TooltipBg` / `TooltipText` / `TooltipMuted` / `TooltipBorder` | 工具提示浮层 | `#22242a` / `#f7f8fa` / `#b2b6c2` / `#383b44` | `#121316` / `#f3f4f7` / `#b3b6c2` / `#2f3138` |

窗口背景表达式：`"light-dark(#fafafa, #16171a)"`（`theme.WindowBackground`，与 `Bg` 严格一致）。圆角阶梯补充 `RadiusChip=6`、`RadiusControl=8`、`RadiusCard=10`、`RadiusPopover=12`、`RadiusWindow=14`、`RadiusPromptPill=22`、`RadiusPill=999`；动效补充 `MotionFast=100ms`、`MotionMedium=150ms`、`MotionSmooth=200ms`、`MotionPixelDrive=650ms`、`MotionPixelOrbit=950ms`、`TurnRailBusyPeriod=1000ms`。

氛围配色预设（`internal/theme/presets.go`，明暗全组合经 WCAG AA ≥4.5:1 校验）：默认（Beautiful UI）、Mono、Paper、Moonlight，以及 2026-11-24 汲取自 Proma 与 EverMe 审计增补的 **森境 (`forest`)**、**深海 (`ocean`)** 与 **暖纸 (`warmpaper`)**。

Turn Rail 与记忆健康条令牌（`internal/theme/tokens.go`）：`TurnRailWidth=28`、`TurnRailRowHeight=16`、`TurnRailMarkIdleWidth=12`、`TurnRailMarkHoverWidth=18`、`TurnRailMarkWidth=20`、`TurnRailMarkHeight=2`、`TurnRailPreviewWidth=264`、`TurnRailMinChatWidth=560`、`ScrollToBottomHeight=30`、`MemoryBudgetBarHeight=6`。

图标按钮悬停软圆：`theme.HoverRing()`（灰 14%，明暗通用）。

**色彩使用律**：交互状态一律用中性黑/白低透明度叠加（Hover/Press），不用强调色做状态色；主色 `#e4464e` 用于主操作、选中与焦点，次要色 `#c74579` 用于二级重点、代码关键字与双序列图次线，绝不与 `Danger` 混用。

## 排版

字号阶梯（整数档；半像素字号是 cloudmusic 的一次性取值，不迁移）：

| Token | 值 | 用途 |
|---|---|---|
| `FontCaption` | 12 | 说明、时间戳、计数 |
| `FontSecondary` | 13 | 次要标签、菜单、胶囊按钮、分段控件 |
| `FontBody` | 14 | 正文、按钮、列表项 |
| `FontTitle` | 17 | 区块标题、侧栏应用名 |
| `FontSection` | 19 | 页内分区标题（设置页 section） |
| `FontDisplay` | 22 | 品牌名等超大文字（如聊天标题，每屏一处） |
| `FontHeading` | 30 | 页面大标题（pageHeading 主题行） |

（11 为阶梯预留下限，徽标/极小计数需要时再启用。）

字重：正文 400（`WeightRegular`）；传统 kit 按钮/标签使用 600–700（`WeightLabel` 及组件内注明）。紧凑设置表单、菜单和列表采用 13/400，分组标题 13/600，渠道页及确认框标题 17/500（`WeightMedium`），避免每行操作与分组标题争抢层级。

## 圆角与间距

- 圆角阶梯：`RadiusSmall 6`（分段轨道、chip）/ `RadiusInput 8` / `RadiusCard 12`（卡片浮层）/ `RadiusComposer 16`（工具按钮/中型卡片）/ `RadiusBubble 18`（消息气泡、多行输入卡）/ `RadiusComposerCompact 22`（单行输入胶囊）/ `RadiusPill 999`（胶囊与圆形按钮）。22DIP 来自固定参考的 composer 样式，现用于原生单行输入框。
- 间距：4 的倍数刻度 `Space1..Space6 = 4/8/12/16/20/24`，另有半档 `SpaceHalf = 2`（标题+副题一类的紧凑行对，原为散落的 `Gap(2)` 一次性值，按「出现第二次即升级」收敛）；页面水平边距 `pagePad = 40`（cloudmusic 同款，页面级布局值，不进全局刻度）。

## 控件规格

| Token | 值 | 说明 |
|---|---|---|
| `ControlHeightPill` | 36 | 胶囊按钮高度（左右内边距 `PillPaddingX`，与图标间距 `Space2`） |
| `ControlHeightSegmented` | 24 | 分段控件轨道高（内边距 `SpaceHalf`，圆角 `RadiusSmall`，`ShadowNear`/`ShadowFar` 双层阴影；选中胶囊直接定位，避免 Draw 捕获动画值后单帧冻结） |
| `ControlHeightRow` | 28 | 紧凑列表行（文件树行、@ 候选条、终端 tab；导航行 navItem 为 34 的一次性组件规范值，介于其间不另设档） |
| `IconButtonPad` | 16 | 图标按钮热区在图标四周外扩 |
| `PaneListWidth` | 240 | 文件/记忆页列表的最大设计宽度；窄窗时由百分比上限让位主编辑区 |
| `PillPaddingX` | 18 | 胶囊按钮水平内边距（原已归档规格，现收敛到代码常量） |
| `IconSmall` / `IconBody` / `IconNav` | 14 / 16 / 17 | 胶囊内图标 / 工具图标 / 导航行图标 |
| `AvatarSize` | 30 | Chat assistant 头像容器 |
| `PulseDotSize` | 6 | 流式消息末尾状态点 |
| `BotAvatarSize` | 36 | T03 原创静态 Bot 头像，方形、RadiusCard；不是旧 Chat 头像替换 |
| `BotIdentityRowHeight` | 64 | 双行身份列表行，Space2 内边距、Space3 头像间距 |
| `IdentityBadgeHeight` | 20 | 带图符与文字的角色/状态标记，SpaceHalf 图文间距 |

### 原生会话布局

| Token | 值（DIP） | 说明 |
|---|---|---|
| `SidebarWidth` | 224 | 展开侧栏默认宽度（旧版保存的宽度经 `sidebarLayout` 版本号一次性重置） |
| `SidebarBotsMaxPercent` | 40% | 置顶与 Bot 列表占可滚动导航总高度的上限，余量用于最近对话、群聊与工作台 |
| `SidebarMinWidth` / `SidebarMaxWidth` | 200 / 288 | 拖拽和方向键的共同限制 |
| `SidebarRailWidth` | 56 | 收起后的单列图标轨：与展开侧栏一一对应（工作区工具 → 搜索/新会话 → 六个主路由 → Bot → 会话头像 → 状态/任务/归档/设置），全部为 36 方格 + `RadiusControl`，选中态与 NavRow 同为 AccentTint + AccentInk |
| `SidebarResizeWidth` | 4 | 可聚焦的拖拽热区 |
| `ChatMinWidth` | 420 | 侧栏/面板预算保留的聊天宽度 |
| `DetailPanelWidth` / `DetailPanelMaxWidth` | 320 / 520 | 详情默认/最大宽度；Changes 仍使用 320 |
| `DetailResizeWidth` / `DetailResizeOffset` | 8 / −5 | 详情左边缘绝对定位拖拽热区，不额外挤占内容宽度 |
| `DetailToolbarHeight` / `DetailToolbarRight` | 54 / 17 | 详情顶部四个圆形操作；上 12、按钮 36、下 6 |
| `DetailModelHeight` | 48 | 详情模型触发器与工作文件夹卡片的最小高度 |
| `ChatTitleHeight` | 40 | 可打开会话详情的标题胶囊 |
| `ChatHeaderHeight` | 56 | 40DIP 标题胶囊，上下各 Space2 |
| `ChatHeaderActionWidth` | 76 | 左右对称操作槽，保证短/长标题都相对聊天区居中 |
| `ComposerMinHeight` / `ComposerActionSize` | 44 / 28 | 默认单行输入框与发送/停止圆钮 |
| `ComposerMaxWidth` | 992 | 宽屏输入卡上限 |
| `SessionRowHeight` / `SessionAvatarSize` | 54 / 36 | 真实会话列表行与图标容器 |
| `DetailAvatarSize` | 64 | 详情面板中的原创静态会话图标 |
| `AssistantMaxWidth` / `UserMessageMaxWidth` | 720 / 560 | 保留现有长内容上限，未实现参考的百分比宽度设置 |

侧栏与 Chat 共用真实会话数据，不再并列显示两套固定宽导航。打开右面板时先将侧栏变成图标轨，仍不足则使用弹层；关闭后恢复用户宽度/收起偏好。用户主动展开侧栏时保留面板并改用弹层。窗口尺寸仅在 App 根读取，Chat 接收扣除侧栏/分隔线后的布局决策。

Flat 是默认模式，助手正文无底色、圆角与内边距；Bubble 使用 AssistantBubble、RadiusBubble 和 Space2/Space3 内边距。两种模式的用户气泡均使用 UserBubble/OnUserBubble。切换持久化到应用设置，保留当前消息、流式状态和草稿。

- 侧栏拖拽条：default 透明，与主区单像素 Hairline 相邻；hover/press 显示 Accent 细线，热区仍为 4DIP；focus 原生焦点环；Left/Right 每次移动 Space2；不适用 selected/disabled。
- 工作区菜单/图标轨：复用原生按钮和 iconButton/navItem，保留键盘焦点、悬停/按压反馈及当前页 Checked 语义。
- 标题胶囊：default Card + Hairline；hover Hover；press 缩放 + Press；selected Press + Checked + 向上箭头；focus 原生环；不禁用空会话。胶囊按名称自然宽度显示，受中间槽上限约束，左右操作槽等宽保持居中。
- 详情与 Changes 用单一枚举互斥；目录弹层打开时收起右面板，Escape 关闭弹层。

## 交互反馈律（全站统一，新控件必须沿用）

团队成员卡片网格的最小列宽为 `TeamCardMinWidth=260` DIP；窗口较窄时减少列数，卡片及其操作保持可达。

1. **悬停**：颜色层过渡 `ColorFade`（120ms）——行/图标垫 `Hover`/`HoverRing`，kit 主按钮采用 `AccentHover`（品牌底混白 12%，保持深色前景可读）。
2. **按下**：缩放代替变色——图标按钮收到 `PressScaleIcon` 0.88，胶囊按钮 `PressScalePill` 0.96，姿态动画走 spring（`ui.Snappy`）。
3. **选中**：垫 `Press` 层或低透明度强调色；选中态须有非颜色提示（缩放、图层、图标形态变化之一）。持久选择必须当帧反馈，不依赖 hover 动画推进；导航/文件/记忆行补勾号及 checked 语义。共享分段控件由轨道持有动画状态，移动时当帧描出目标、持续请求绘制帧，到位后停止；减少动态效果时立即定位。
4. **图符切换**（播放/暂停一类）：两图符交叉缩放（0.4→1）+ 淡入淡出，`SpringIconSwap`（340ms · bounce 0.3）。
5. **弹层进入**：原生 Dialog 和自绘 Popover 通过基础组件门面复用 `internal/components/motion`，以 `MenuEnterScale` 和 `Space1`/`Space3` 位移配合 `ui.Snappy` 淡入；首帧建立姿态，之后由绘制帧推进并停止。搜索弹层向上轻入，输入区上浮菜单从锚点方向进入。默认/焦点/键盘/Escape/外部点击沿用原生控件；选中、禁用由内容决定。系统减少动态效果时直接显示。关闭即时生效，尚无通用退出动画。

## 组件状态矩阵

### 团队深层页面（2026-11-19）

- Bot 能力分配与定时任务共用 `teamSubpage`：顶部操作和身份不随正文滚动；操作行可换行，身份独占一行，长名称省略并可查看完整提示。正文滚动区域覆盖页面两侧留白，底部保留 `Space5`。
- 颜色仍用 Palette；顶部偏移沿用 `topBar + Space5`，水平边距沿用页面 `pagePad`，行距 `Space2`，内容间距 `Space3`；不新增尺寸或配色。
- 顶部按钮 default/hover/press/focus/disabled 沿用设置 kit；忙态禁用变更及返回。群页导航 selected 使用 Press + Checked，位置和名称固定；返回到消息后焦点恢复到刚离开的导航。
- Escape 先交给内层弹层，其次关闭取消确认（理由保留），再次返回父页。任务编辑返回列表保留未保存草稿，并聚焦“继续编辑任务”；失败保留内容，成功空列表与首次读取失败分别显示。
- 记录 → 运行会话使用明确的“返回群消息 / 返回群目标 / 返回协作交接 / 返回任务记录”入口，default/hover/press/focus 沿用 Chat compactAction；仅对本次查看的会话显示，普通会话选择与团队首页导航清除来源。返回保留父级链、群草稿、定时任务展开记录及原分屏；各页独立保存滚动位置，恢复原记录按钮焦点，视口变化时只滚动到按钮可见。定时列表与编辑表单分别保存滚动位置。
- 历史/终态运行使用同一固定顶部容器，按真实 Run 读取只读回复，每页 20 条；返回按钮标明父页，“打开当前会话”单独呈现。标题操作换行、分页固定顶部，正文可选择复制；ID 为 Muted 并可换行，正文为 Text。未确认的人工结束运行说明结果不可确认，空文本回复与无保存回复分别说明。
- 目标历史每页 20 项、按创建顺序翻页；详情复用目标证据组件，隐藏暂停/取消/创建操作。loading 禁重复读取/分页，返回与 Escape 可用；error 清除陈旧正文并保留已提交分页游标，允许重读；详情返回列表恢复原页和控件焦点。以上均沿用 Space2/Space3、RadiusCard、BorderHairline 和现有 kit，不增加 token。

新 kit 组件交付时必须枚举状态，至少考虑：default / hover / press / focus / selected / disabled；有异步内容的（封面、列表尾）另加 loading / empty / error。cloudmusic 的参照实现（详见审计存档）：roundButton、pillButton、playPause、segmented、cover（占位图符 + 图片淡入）、pageFoot（加载中/出错文案）。状态缺失要在注释里写"未实现"而不是留空。

### 聊天工具与紧凑输入

- `chat.iconAction` 是聊天页统一图标操作组件：36DIP、RadiusComposer；default Card/Hairline，hover Hover，press Press + pill 缩放，selected Press + Checked，focus 原生环，disabled 使用真实 Disabled。图标使用本地静态 SVG，保留无障碍标签与 tooltip。
- 会话列表以 54DIP 双行条目显示真实会话名称/首条消息预览；选中使用勾号和 Checked。删除移入原生右键菜单（支持 Shift+F10），不占用列表宽度。运行中/压缩中禁止切换，与既有业务守卫一致。
- 输入框默认一行，最多 12 行；Enter 发送、Shift+Enter 换行、中文输入、拖放与附件滚动行为保留。单行圆角 22、多行/有附件圆角 18。模型选择、连接状态和字数在卡片下方保持可达，发送/停止在卡内右侧。
- 输入表面使用不透明 Card、细边与浅阴影，作为参考 glass 表面的原生替代，不声称跨平台毛玻璃一致。
- 计划/效率模式、并排/分叉、思考级别、压缩及工作台入口统一放入“会话工具”弹层。弹层高度按窗口预算限制，内部可滚动，Escape 关闭。

### T03 身份组件

- `BotIdentity` 仅为展示投影：调用者提供稳定唯一 `Key`、完整 `Name`、独立 `Main`/`Admin` 标记和真实状态；不持久化、不推断权限、不创建 Bot。
- `botAvatar`：原创 24pt 机器人线稿 + 36DIP 中性卡片底；不嵌入用户字符串，不加载网络图片或用户 SVG。复用时必须同时显示名字。
- `botIdentityRow`：default 透明；hover 为 Hover；press 为 Press + kit 缩放；focus 保留原生环；selected 当帧 Press + 勾号 + Checked 语义；disabled 不响应鼠标/键盘且无 hover，保留全部身份/状态文案，并采用框架固有的 50% 禁用透明度（不宣称禁用态满足正文 AA）。Offline 只是状态，不自动等于 disabled；调用方自行决定是否可操作。长名单行省略，完整名字/角色/状态保留在无障碍名称和 tooltip。
- Main 用分支菱形、Admin 用勾选盾形；running 用播放圆形、waiting 用沙漏、failed 用感叹号菱形、offline 用斜线断开圆形；各自同时有文本，即使灰度显示也可区别。Main/Admin 可同时显示，不把主助手等同于群管理员。
- 空名字显示“未命名 Bot”；未知状态显示“状态未知”，不伪报在线/成功。
- `identityBadge` 在 `ui_kit.go` 共享图文排列；`botStatusLine` 是只读的工具/等待摘要，不带伪动作。两者不适用 hover/press/focus/selected/disabled 交互态。
- 菜单可复用身份行内容，完整菜单/抽屉容器与导航由 T04 接线；这里不建立第二套路由或生产 fixture。

### T03 可复现验证与截图

```bash
# 在隔离工作树根执行。目标测试必须存在；新 UI 重复 5 次。
go test ./internal/theme ./internal/app -run 'TestDSBotTheme|TestBotIdentity' -count=5
# 全部截图来自本地 Tester fixture，不需要窗口、模型或凭据；目录必须在源码之外。
DSBOT_SNAPSHOT_DIR="$(mktemp -d /tmp/dsbot-identity.XXXXXX)" \
  go test ./internal/app -run '^TestBotIdentityGallery$' -count=1 -v
```

Gallery 输出 `dsbot-identity-false.png`（明）/`dsbot-identity-true.png`（暗），涵盖 Main、Admin、四状态、选中、禁用及工具等待摘要。行为测试实际发送 Tab/Enter/Space/鼠标输入，检查不可激活禁用项；像素测试检查默认/hover/press/选中/焦点边界，几何测试检查明暗下 240/320/480DIP 列表宽度、头像不变形、长名不挤出徽标。SVG 安全检查限定静态几何元素/属性，并以同色渲染比较形状；这些都不等同于操作系统读屏或真实窗口材质验收。

## 可访问性约束

- `Faint`（约 30% 透明度）作正文对比度大概率低于 WCAG AA 4.5:1：**只用于占位符、禁用、装饰性文字**；可读的辅助文字一律 `Muted` 及以上。
- 本项目多处 `FocusRing(false)`（侧栏行、聊天气泡、返回按钮）：关掉默认焦点环的控件**必须提供替代的可见焦点指示**（自定义描边、底色变化或图层），否则不得关。键盘可达性整体属于未验证项，做键盘导航时优先补齐。
- 按压缩放（0.88/0.96）是状态的非颜色提示，保留。

## 动效

| Token | 值 | 用途 |
|---|---|---|
| `ColorFade` | 120ms | fast 档：悬停/按下等颜色层过渡 |
| `MotionBase` | 240ms | base 档：可持续驱动重绘的小位移；共享分段胶囊使用此档并在首帧标出目标 |
| `MotionSlow` | 600ms | slow 档：大位移/入场（预留） |
| `DetailStaggerStep` | 30ms | Bot 配置卡片依次入场的间隔，最多累积四步；参考 DS-Bot 设置面板 |
| `CopyFeedbackHold` | 1600ms | 复制成功状态的停留时间；重复复制重新计时 |
| `SpringIconSwap` | spring 340ms · bounce 0.3 | 图符切换（如播放/暂停形态） |
| `PressScaleIcon` / `PressScalePill` | 0.88 / 0.96 | 按压缩放 |
| `ui.Snappy` | 框架内置 | 一般姿态动画默认值 |

420–800ms 的零散时长是 cloudmusic 的一次性取值，不迁移；新动效先归档（fast/base/slow + spring），归不进才新增 token。

Bot 模型选择器的厂商标题复用列表行状态：默认透明、hover 为 Hover、press 为 Press，焦点保留原生指示；expanded 由向下箭头及无障碍展开状态表达，收起时箭头转向右侧，变化使用 `ColorFade`。目录加载或保存时 disabled；搜索期间标题为静态分组标签，结果全部展开。

Bot 详情名称入口使用透明默认底、Hover/Press 反馈和原生焦点；编辑时使用 Surface 输入底、FontTitle 与 RadiusInput，保存中 disabled，错误以 Danger 显示并保留草稿。名称与编辑字段没有 selected 状态。

Bot 详情说明使用 FontSecondary/Text；长说明默认五行，展开/收起控制使用透明底、Hover/Press、`PressScalePill`、原生焦点和旋转箭头，expanded 通过原生状态表达。内容尺寸及后续分区位置使用 `ui.Snappy`，系统减少动态效果时停止过渡；说明为空时使用现有详情链接状态。

Bot 会话紧凑操作使用 `ControlHeightRow`、`Space3` 横向内边距、`RadiusInput`、Card/Hairline 默认态、Hover/Press、`ColorFade` 与 `PressScalePill`；保留原生焦点，disabled 不能触发，无 selected 状态。操作容器按可用宽度换行。

角色动效偏好复用 `SettingsSegmentWidth` 三段控件及其状态矩阵；静态、运行、安静、活泼及系统减少动态效果的具体表现见 [角色组件](whale-component.md)。

## 窗口规格

主窗口 `1180×780`，最小 `880×580`，`StateKey "main"` 记忆状态；隐藏系统标题栏（红绿灯嵌侧栏 20,20），侧栏 `VibrancySidebar` 材质。

## 图标规范

操作图标的唯一图形来源为 `internal/icons`；App、Chat、Terminal 引用同一 SVG，不再各自拼路径或用 emoji/字体字符画按钮。

- 默认采用 DS-Bot 固定 SHA `8e0013e077eaeccc137327956e18425e73a5bb8c` 的 `icons.js`：20×20 viewBox、圆头圆角、线性轮廓；普通图标 stroke 1.5，搜索/关闭/方向等控件图标 1.6，发送箭头 1.8。上述值是 SVG 内在坐标，不是界面尺寸 token。
- 实际显示尺寸仍取 `IconSmall / IconBody / IconNav = 14 / 16 / 17`。保留内留白，不将图形拉伸填满按钮；16DIP 图标的热区仍由原组件提供，替换图形不会缩小可点击区域。
- `icons.go` 保存 DS 对应图形；`supplemental.go` 为参考中没有的 Agent、分支、图片、粘贴、停止等补充同风格的 20 格图形。角色/状态的既有原创 24 格轮廓集中到 `identity.go`，保留其非颜色区分与原语义。
- SVG 统一 `currentColor`，显示色由调用处 Palette 提供；模型、厂商、应用品牌和鲸鱼角色继续由各自资产组件负责。
- 文件树展开箭头、导航/设置/模型/终端选中标记、附件回形针和关闭、发送/停止均使用 SVG。选中仍有 Checked/原标签，图形不能代替可访问名称。
- 图标本身无交互状态；default/hover/press/focus/selected/disabled 全部继承原按钮/行组件。发送与停止切换的业务条件、原生焦点环、禁用与键盘行为保留。

预览工具：`go run ./scripts/icon-preview /tmp/pilot-icons`，直接用 MyGo Tester 按实际 14/16/17DIP 渲染明暗图标，不依赖浏览器或网络。来源与修改说明见 `third_party/ds-bot/NOTICE`。

## 维护与扩展

- **加 token**：先查阶梯与决策规则 → 改 `tokens.go`（带语义注释），颜色值在 `dsbot.go` 实现 → 同步本文档对应表 → 同 PR 使用。
- **改值**：token 改值是视觉变更，须过 `go test ./internal/...` 并在 PR 描述写明影响的组件。
- **重审计**：若 UI 风格需要系统性调整（换品牌、加端），按 `docs/design-audit-cloudmusic.md` 的审计方法重新提取——先收集已声明 token，再核对实际使用频次，区分事实/归纳/建议，不把旧审计当新事实。
- **跨端**（如未来加官网）：核心 Palette/阶梯保持单一来源，营销表达层（纸张底色、衬线标题）允许在其上叠加，另建表达层变量，不回写覆盖核心 token。

## 来源

- 当前主表面、文本、用户/助手气泡、卡片和品牌色：DS-Bot `themes.js`，固定 SHA `8e0013e077eaeccc137327956e18425e73a5bb8c`。
- 可读辅助色、反馈色、强调前景和 hover：本项目可访问性选择，见 `dsbot_test.go` 对比度验证；不冒称参考的原值。
- 现有字号/间距阶梯、分段控件和交互惯例：保留 [cloudmusic 审计](design-audit-cloudmusic.md) 的历史归纳，尚未在 T03 全面换布局。
- 原创身份 SVG 与实际组件尺寸：`icons.go`、`ui_bot_identity.go`；由 Tester 输入/像素/几何测试验证。未在这里宣称真实窗口或跨平台读屏已验收。

### DS 设置中心

- 设置占据主工作区，左侧导航与右侧内容独立滚动；居中多字段表单使用 `FormModalWidth=560`、`FormModalHeight=560` 并受视口约束；快速记录浮层使用 `QuickCaptureWidth=320`。
- 导航 `SettingsNavWidth=200`、行高 `SettingsNavHeight=28`；导航和内容独立滚动。页面标题固定在上方；内容使用顶部对齐 Column。
- 分组复用 `settingsSection`：`RadiusCard=12`、`BorderHairline=1`、Surface/Hairline，内边距 Space3；块间 Space5。
- 导航 default/hover/press/selected 沿用 listRowFeedback，selected 同时有勾号；键盘使用原生 focus ring。页面 Escape/关闭按钮关闭，保留上次页。
- 厂商 Select 和 URL/Password 输入使用原生 default/hover/focus/disabled；保存中禁用，错误保留草稿并显示 Danger；成功清空密钥，切换厂商也清空密钥。目录与已配置模型列表分离，未保存的预设不出现在会话选择器。

### 模型设置控件

模型设置、独立渠道页、厂商管理、默认模型、拉取结果和移除确认共用 `ui_settings_controls.go`。

| Token | 值（DIP） | 用途 |
|---|---|---|
| `SettingsControlHeight` | 32 | URL、密钥、搜索及厂商选择触发器 |
| `SettingsActionHeight` | 28 | 保存、编辑、移除、测试、拉取、刷新和展开操作 |
| `SettingsLogoSize` | 20 | 厂商管理及模型列表左侧品牌图 |

- 字段标签与输入间距 Space1；自定义表单等宽双列、列间 Space3，URL 独占整行；说明/计数为 12/400、行高 MenuLineHeight=18。列表名称 13/400，ID 12/400；长值省略并保留 tooltip，操作与开关不收缩。空名称回退为 ID。
- 操作 default 为 Card/Hairline，quiet 为透明/Muted，primary 为 Accent/OnAccent，danger 为中性底/Danger；hover 在 ColorFade=120ms 内双向过渡，primary 使用 AccentHover；press 为 Press 叠层与 Snappy/PressScalePill；focus 保留原生环；disabled 使用原生 Disabled，不能触发操作。普通操作无持久 selected 状态，默认模型使用勾号与“当前默认”表达。
- 输入保留原生编辑、IME、Password 和 focus ring；焦点增加 Accent 边框，hover 只过渡底色，不缩放文字或输入区。搜索空结果有明确反馈，loading/error/success 使用说明文字和对应语义色。
- 厂商菜单使用与聊天菜单一致的 Bg、MenuRim、ComposerMenuElevation 双层阴影和 120ms 缩放进出；选中带勾号、Checked 与 Press，键盘高亮使用 Hover。箭头旋转 120ms；展开模型仅做轻微入场位移，不插值列表宽高。移除确认使用同档进出场动效，长错误区可滚动，Escape 只关闭当前弹层。
- 回归范围、截图与行为验证见 [模型设置 UI 回归](model-settings-ui-regression.md)。


### 通用显示与输入偏好

- `MessageWidthMin=50 / Max=100 / Step=5`，`BubbleWidthDefault=80`、`FlatWidthDefault=100`，对应DS `themes.js`。宽度使用当前消息列百分比，不读整个窗口宽度；旧固定Assistant/User上限由百分比偏好取代。
- 宽度滑条使用`SettingsSliderWidth=144`。通用设置行标签/说明在左、控件在右，长值省略并保留tooltip。
- 主题切换使用框架帧级LightTheme/DarkTheme并重新应用PaletteFor语义色；系统模式保留系统跟随，强制模式使用不透明背景避免系统材质串色。
- 思考开关仅隐藏/显示原有折叠内容；Enter开关仅改变普通Enter的提交行为。原生Switch/StepSlider保留hover、pressed、keyboard focus和无障碍标签。
- 厂商模型展开按钮具有default/hover/press/focus/expanded；模型Switch具有checked/unchecked/disabled，保存中禁用，失败保持前一配置。移除在触发按钮旁使用 `ComposerMenuWidth=240` 的确认浮层，取消/Escape 不写配置；服务商编辑抽屉使用 `ProviderConfirmWidth=520`。

### 输入框添加与引用（2026-11-11）

- 左侧添加按钮与发送按钮均为 `ComposerActionSize=28`，圆形；加号 `IconSmall=14`，展开旋转 `ComposerPlusOpenAngle=45°`，颜色与旋转采用 `ColorFade`。主会话添加菜单和 @ 候选使用 `ComposerMenuWidth=240`。文件和图片操作各用两行展示名称、支持格式和单项上限，引用操作使用紧凑行。详情工具菜单使用 `ComposerAddMenuWidth=180`。
- 群聊输入区的群成员点名候选菜单使用 `GroupMentionMenuMinWidth=220` DIP 作为最小宽度。
- 无附件时编辑器与两个操作按钮同排。有附件时卡内上方显示横向滚动的附件列表，下方工具行显示已用数量、原始字节和上限。卡片宽 `ComposerAttachmentWidth=208`，图片在 `ComposerThumbnailSize=48` 的方框内等比完整展示。文件名与格式、大小分两行，移除按钮的无障碍名称包含文件名。
- 添加按钮状态：default 中性 Hover 表面和 Hairline 边框；hover/expanded 使用 Press，expanded 另有加号旋转；press 使用 PressScaleIcon；focus 原生焦点环；文件选择器开启时 disabled。
- 菜单行状态：default 透明，hover Hover，press/键盘高亮 Press，focus 原生环；引用候选用 Checked/ActiveDescendant 标记高亮；空结果独立展示。Escape/外部点击关闭，选择引用后焦点回到编辑器；方向键、Enter/Tab 选择，Enter 不泄漏成发送。
- 加载期间显示进度提示并禁止发送；格式、大小、读取错误显示 Danger，合法附件与草稿保留。移除按钮保留原生 default/hover/press/focus；附件和图片的已发送预览是只读展示。

## 动态鲸鱼（2026-11-11）

用户明确要求还原 DS-Bot 鲸鱼，组件规范、状态矩阵与对照证据见 [whale-component.md](whale-component.md)。`internal/whale` 是 app/chat 共享入口；`internal/theme/whale.go` 是鲸鱼关键帧、时长、缓动与交互幅度的唯一来源。鲸鱼专用墨色/腹部/阴影只从 `PaletteFor` 取值；原始美术顶点与 fill-box 坐标是保真几何例外。系统减少动态效果优先于组件动效配置；历史消息默认静态。

### 输入框行内对齐修正（2026-11-11）

- 编辑器显式使用 `WeightRegular`、`ComposerLineHeight=24` 和上下 `SpaceHalf=2`，单行总高 28，与两侧圆钮共享垂直中线；多行保留底部对齐。
- 单排容器不再额外设置 Gap；编辑器左右各 `Space2=8` 是按钮与文字之间唯一留白。占位提示收敛为“发消息…”，添加入口 tooltip 保留附件/@说明。
- 输入卡 default 保持 Hairline；hover/focus 使用 `ComposerBorderActive`（明 `#141414` 30%、暗 `#f2f2f2` 30%，参考 DS 的 ink 30% 边线），原生编辑焦点继续保留。下方模型名称使用 FontCaption/WeightRegular。

### DS 左侧边栏（2026-11-11）

固定参考 `styles.js` 的 `.bt-side-top / .bt-tile / .bt-row / .bt-rail`，主宽度仍为 280，拖拽范围 264–420，轨宽 88。品牌沿用 MyGo Pilot；助手入口是现有 Chat 路由，不创建或冒充 Main/Admin Bot。

| Token | DIP | 用途 |
|---|---:|---|
| `SidebarEdgeY` | 6 | 底部外边距、标题栏下余量、助手卡上内距 |
| `SidebarListGap` | 3 | 展开列表行间距 |
| `SidebarTileWidth` / `SidebarTileAvatar` | 95 / 64 | 居中助手卡与头像 |
| `SidebarTileBottom` | 15 | 助手卡下留白；上方 Space5=20 |
| `SidebarRailRow` / `SidebarRailAvatar` | 36 (=ControlHeightPill) / 28 (=SessionAvatarSize) | 轨上按钮/头像方格与头像；行间 Space1=4，标题只在 tooltip/无障碍标签 |
| `SidebarBrandFont` / `SidebarChipFont` | 15 / 11 | 品牌和小徽标，新增实际使用的字号档 |
| `SidebarSearchWidth` / `SidebarSearchHeight` | 520 / 380 | 本地搜索弹层宽度/列表高度上限，受视口进一步约束 |
| `SidebarSearchEmptyIcon` | 32 | 搜索空态图标，参考 DS-Bot |

- 顶行：品牌菜单、搜索、新会话；按钮 36×36、RadiusComposer、Bg/Hairline，hover/press 沿用 kit。展开与收起由会话顶部控件切换，macOS 顶部避让原生红绿灯。
- 助手卡：default 透明、hover Hover、press Press+缩放、selected Press+勾号+Checked、focus 原生环；始终可返回当前会话。头像轨同样保留可见选中勾号。
- 会话行：54 高、36 头像、8 内距、12 圆角；标题 14、副行 13，单行省略但保留完整 tooltip。default/hover/press/focus/selected 同上；运行和压缩期间真实 Disabled。
- 展开/头像轨/搜索/旧目录各有独立 ListState，共用真实会话数据。搜索匹配名称和首条消息，忽略大小写与首尾空白；输入自动聚焦，Tab/Enter 选择，Escape 关闭，查询变化重置结果滚动。搜索本身不改变草稿或当前会话。
- 主会话列表仅列出活动对话。“已归档”打开当前项目的独立列表，可查看和恢复对话。展开侧栏显示入口名称，收起时使用档案盒图标。
- 底部固定 36 DIP 圆形 Agent 状态按钮和后台任务入口，任务数大于零时显示角标。悬停与辅助说明给出连接状态或任务数。收起后搜索与新建、工作区与团队分别成对排列，页脚分为状态和工具两排。普通会话热区高 56 DIP，宽度按轨道可用空间计算，上限 `SidebarRailSessionWidth=80`。头像 36 DIP，短标题使用 12 DIP 单行居中显示，悬停可读全名。
- 状态和列表不依赖假 Bot/群数据，不把当前会话伪装成团队身份；连接状态仍展示实际 sidecar 状态。

- `ProviderMenuMaxHeight`：320 DIP，模型厂商下拉列表及拉取结果列表的最大高度；下拉在小窗口同时限制为窗口高度一半。厂商下拉使用 `IconBody` 品牌图标，选项高 `MenuRowHeight=30`、触发器高 `SettingsControlHeight=32`。


### 通用强调色

- `internal/theme/accent.go` 为预设/校验/文字对比度的唯一实现；色值来自固定 DS-Bot `inks.js`。默认、蓝紫、炭黑、石墨、玫红、天蓝、橘色、钴蓝与原生自定义拾色器；默认选项清空持久化 override。
- 色块 `AccentSwatchSize = ControlHeightSegmented`（24 DIP）；采用已有 pill 圆角、hairline 与 Space2 间距。default 为色块，hover 保持文字对比度，press 回常态填色，selected 有勾号及 Checked，focus 保留原生焦点环，disabled 继承父级。
- `PaletteFor(theme, preference)` 在应用根解析偏好；无偏好参数时把未修改的 MyGo 默认主题映射到 DS 默认，并从已定制的原生主题继承解析后的强调色。空字符串显式恢复默认，避免旧主题颜色残留；UI 组件不自行解析 hex。
- 自定义颜色接受 `#RRGGBB`，统一为小写；透明度不存储。预设深色有独立配色，自定义色不变。文字采用对比度更高的黑/白，hover 颜色向相反方向混合，保留至少4.5:1；错误/警告/成功的语义颜色不随强调色改变。

### 添加弹层（DS-Bot `.bt-menu` / `.bt-plus-menu`）

- 宽180、内边距6（`MenuPadding`）、行高30（`MenuRowHeight`）、行间距2；圆角12/行圆角6，边线0.5（`MenuBorderWidth`），锚定加号左上方8DIP。菜单不再继承36高的引用候选行。
- 行内容明确左对齐：16DIP静态线图标左右各1DIP，图文间距4；正文13/400、行高18（`MenuLineHeight`），内侧水平padding8。保留当前可用的四项操作。
- 表面使用Bg作为CSS玻璃的原生实色替代；MenuRim为明色ink9%/暗色白11%，MenuSheen为白82%/12%。两层阴影由`ComposerMenuElevation`统一提供：明色 `(y=8,blur=28,spread=-6,black8%)` 与 `(2,6,-1,black4%)`；暗色 `(12,32,-6,black42%)` 与 `(2,8,-1,black28%)`。
- 状态矩阵：default透明行；hover中性Hover；press中性Press并缩放；focus保留原生键盘焦点环；disabled禁止操作；动作菜单无selected状态。原生Menu/MenuItem语义、方向键/Enter、Escape和外部点击保留。
- 弹层从左下角向上4DIP/96%尺寸淡入，退出97%淡出，时长复用ColorFade。透明度和变换由MyGo transition处理，不创建自驱动重绘循环；没有模拟CSS blur退出滤镜。

### 单聊主界面（2026-11-27 更新）

固定 DS-Bot `styles.js:198–239,1050–1100,1139–1177,1208–1224`。此节替代前文关于欢迎标题、逐条助手头像、底部模型栏和正文气泡铺满的旧描述。

- 标题固定在消息滚动容器上方：`ChatHeaderHeight=60`、`ChatHeaderInset=10`、胶囊高 40、鲸鱼 `ChatTitleAvatarSize=24`、字重 `WeightMedium=500`。胶囊左右内边距 7.5/13.5，细边 `ChatGlassBorder=0.5`。箭头在 hover/focus/expanded 出现，展开时反向；原生 focus ring 保留。
- 标题两侧的目录、模型、文件改动和工具按钮常显，保留原生键盘焦点和 Disabled。`⌘F` 或「会话工具 → 在对话中查找」将当前栏替换为查找栏；`⌘K` 搜索导航。设置内 `⌘F` 仍定位设置搜索。
- 消息视口从标题下方开始，不再用列表内边距模拟悬浮标题的位置。默认左右留白 16；轮次轨可见时按实际聊天栏宽预留独立热区，避免覆盖第一列 Markdown。消息内容和单会话输入区共用最大 `ChatContentMaxWidth=720` 的居中列，消息间隔 12，长流式保留 FollowEnd 与滚动离开后的停跟行为。
- 单聊助手身份集中在标题；气泡按内容自然收宽，最大仍受 Bubble/Flat 百分比偏好约束。用户/助手圆角 18，内边距纵向 `ChatBubblePaddingY=7`、横向 12，正文 14，行高分别 22/24，段间距与列表项间距 `ChatParagraphGap=6`。工具与思考仍可展开；无正文时不渲染空灰气泡。
- 隐藏思考内容时，回复在首段正文或工具卡片出现前持续显示当前运行状态。开启思考显示时，思考过程自动展开，正文出现、工具开始或回复结束时自动收起。用户手动展开或收起后，该条消息沿用用户的选择。Bubble 和 Flat 都保留回复完成时的正文选区。
- 时间分隔高 28；首条上/下边距 17/12，后续 14/8；首次有效时间、跨日或间隔至少 5 分钟显示。只用已知时间，不给旧历史补造日期；新发送的用户消息记录实际发送时间。
- 重发操作为用户气泡左侧 24 热区/15 图标，hover/focus 可见，原生键盘 focus 保留，流式中不提供。显隐不占额外消息行、不使正文跳动。
- 输入框最大 992、下边距 `ChatComposerBottom=13`、内边距 `ChatGlassPadding=7.5`，加上 0.5 边框保持单行 44 高；附件与多行行为沿用现有组件。空态区分普通会话、Bot 身份与只读历史；群聊/自动化执行记录不显示可发送的私聊提示。模型移到标题栏，正常状态不再占用底部一行；真实连接失败保留重连入口。
- 发送/停止使用 `OnAccentIcon` 白色图符。自定义强调色使白色在常态或 hover 低于非文本 3:1 时，自动采用 `OnAccent`。正文按钮继续用原有 AA 文字规则。

边界：原生 Card/阴影作为 CSS glass 的替代；没有语音能力时保留真实禁用发送按钮，不放不可工作的麦克风/语音按钮。团队身份、群成员与第三方品牌不由此单聊布局伪造。

### 角色配色与截图形状库

`internal/theme/character.go` 保存 DS-Bot 的 19 种角色墨色、极光渐变、选择器尺寸和几何角色工作动效。`PaletteFor` 填充角色色板，`Palette.CharacterPaint` 解析独立角色颜色；空值才继承当前强调色。Grok Bot 截图的 13 个轮廓属于美术坐标，独立保存在 `internal/whale/reference_shapes.go`；不引入新的业务/协议逻辑。入口与状态矩阵见 [whale-component.md](whale-component.md)。

### 会话与设置细致回归（2026-11-11）

- 设置标题采用已有 15DIP 字号档、24DIP 行高及 600 字重；关闭改为 32DIP 圆形线图标按钮。通用行标签使用 13/400；路径与浏览器表单复用 `settingsInput` / `settingsAction` 的 32/28DIP 控件、hover/press、原生 focus 和 disabled 状态。
- 关闭按钮 default 使用 Hover 表面，hover 加深，press 使用 Press 与已有缩放，focus 保留原生环；无 selected 状态。设置导航、分组卡片和固定标题继续沿用原规范。
- 明暗主题切换立即更换设置按钮和输入框底色，避免新文字配色短暂落在旧表面上；同一主题内保留 120ms hover 过渡。
- 路径状态为 idle/editing/invalid/save-error/saved：校验或持久化失败使用 Danger 说明并保留草稿及已应用值；成功使用 Muted 提示生效时间。通用偏好的持久化错误放在固定标题下，滚动到输入偏好时仍可看到。
- 定时任务的间隔和限次分别使用完整设置行，数字输入宽度复用 `SettingsSliderWidth`，避免小窗口的增减按钮越出卡片。
- 已发送附件与用户气泡共用宽度百分比，长文件名省略并保留 tooltip；缩略图不收缩。纯附件不绘制空文本气泡，重发沿用同一 default/hover/press/focus/streaming-hidden 状态矩阵，放在最后一个附件旁。
- 消息时间先转换为系统本地时区再显示/分组；往年消息补充年份。用户正文显式采用 400 字重，不继承外层控件字重。

### 实机设置面板校准（2026-11-12）

- 本机 DS-Bot 的设置面板：`SettingsDialogRadius=16`，`SettingsRule=0.5`；`SettingsScrim` 浅色黑32%/深色黑50%，`SettingsShadow` 黑24%，Y24/blur80。
- 标题区高44，内边距16/56/4/20；关闭按钮绝对定位 top/right12，32圆形。导航仍为198宽、32行高，常规13号文字和16号线图标，选中使用中性背景，不额外添加勾号。
- 列表分组使用 Card 表面；`SettingsRowPaddingY=10`、水平12、分隔0.5；标题水平4。标签13/400，说明12；长路径在非列表表单继续省略并提供 tooltip。
- 消息布局分段使用 `SettingsSegmentWidth=220`、`SettingsSegmentHeight=34`；外观选择为3个等宽图标卡片，`SettingsAppearanceHeight=84`。
- 列表行状态：default透明、hover中性Hover、press中性Press；服务商摘要可展开/收起，保存或登录请求期间禁用切换。外观卡片、分段控件保留选中语义与原生键盘焦点。
- 这些数值校准不等于全页逐像素完成；字体细节和部分领域页仍需继续核对，见后续实机审计。

### 通用配色与字体（2026-11-12）

- 主题四组：默认、Mono、Paper、Moonlight。非默认主题的八种主色来自本机 DS-Bot 打包客户端 `src/client/themes.js`；提取文件 SHA-256 为 `eab092d7db79d3c3b5e87b6bb1d6dc109b1508ed698775883a3a4d8f495ac867`。默认保持 MyGo Pilot 品牌，未引入 DSH 或 CSS 运行时。
- `PaletteFor(native, accent, themeID)` 解析根偏好；子页面通过本帧 native theme 的 Background/Text 组合继承同一主题，再继承强调色。无全局可变配色。未知主题回退默认；自定义强调色不随主题切换丢失。
- 强调色圆点22，间距6，选中描边2；主题默认用中性斜线，自定义用 Palette 中8色圆锥渐变。点击打开原生 ColorPicker，保留输入、键盘和内层 Escape。修复绘图 Line 仅支持横/竖而导致斜线错画的问题。
- 会话/代码/终端字号默认14/11/13；可配置10–32、步长1。属于显式用户字体偏好，固定导航/控件字号仍使用原阶梯。字号控件宽72，文本编辑加竖向增减，避免框架 NumberInput 的固有子宽溢出；字体字段宽256。
- 字体家族支持逗号分隔的原生回退链。正文家族应用到界面与会话；代码家族与大小应用到 Markdown 代码与工具展开输出；终端家族与大小通过 Terminal.SetFont 应用到已有及新建PTY，不重启shell。
- 默认模型弹层宽420、内容最高320并受半窗口高度约束；触发器最大280。搜索/列表位于独立滚动弹层，选择失败保留旧值。新增配置读取失败不得覆盖原文件。

### 传输插件设置与会话日志

- `theme.PluginWordsHeight`：88，自定义脱敏词编辑区。
- `theme.PluginLogListHeight`：176，调用列表独立滚动区域，避免大量记录挤走详情。
- `theme.PluginLogDetailHeight`：390，格式化 JSON 只读详情。
- 卡片、按钮、开关、输入框复用设置页控件；选中记录用 `Palette.Press`，正文用 `Palette.Text`，说明用 `Palette.Muted`。
- 状态：未连接／未读取、加载／保存禁用、开关开／关、记录默认／选中、空记录、失败保留已应用设置、复制成功反馈；保留原生 hover／press／focus。

### 自动化任务列表与表单（2026-11-12）

复用设置页 `Card`/`Hairline`/`RadiusCard`、`FontSecondary`/`FontCaption`、`Space2`/`Space3`，不另建色值。筛选选中态使用 `Press` 与原生 Checked/focus，默认透明，hover/press 复用列表反馈。新建动作复用设置按钮；执行内容为多行原生输入。状态覆盖：各筛选空态、搜索无结果、详情展开/收起、编辑草稿、保存失败保留、暂停/恢复、运行中禁用、结束禁用恢复、删除确认/取消、历史加载/空/错误。失败用 Danger；已暂停的状态点可用 Faint，但正文保持 Muted/Text。

### 连接器目录与自定义表单（2026-11-12）

地址表单的入口旁 popover 直接使用共享浮层表面，不再在浮层内部重复绘制卡片边框；命令抽屉和完整 OAuth 弹窗保留表单分组卡片。

- `ConnectorMarkSize=36`，内图标 `ConnectorGlyphSize=24`；表单内容左缩进 `ConnectorFormInset=48`，与标记后的标题对齐。
- 双列目录列间距 `ConnectorGridGap=28`、项目最小高度 `ConnectorTileHeight=44`，其他间距、圆角、字号均复用现有设置 token。
- 分类默认透明/Muted、选中 Text 背景/Bg 文字；选中同步切换前景背景，避免动画期间出现不可读文字。原生 focus，hover 中性背景，press 缩放；分类不禁用。
- 服务项左对齐图标/名称、右对齐连接操作；连接中真正禁用写入，成功进入管理，失败显示 Danger 并恢复操作。搜索空态、详情返回、改名防重复、取消保留草稿、删除确认/取消均有行为回归。

连接器导入分段沿用 `SettingsSegmentHeight=34`，三段等宽：地址、命令、从其他应用导入。旧版 SSE 位于地址高级设置，编辑既有连接器只显示地址/命令。候选行标题 `FontBody`、来源说明 `FontCaption/Muted`、原生 Switch；选中/未选中、扫描中、空列表、局部读取失败、不可迁移定义禁用、保存中禁用、失败保留与取消均覆盖。导入操作沿用设置按钮；重扫不自动勾选新条目。

- 调用日志的查看入口位于会话详情，设置页仅显示调用日志开关。会话日志弹窗复用设置面板尺寸、间距及边框 token；查询、复制、清空均绑定入口所属会话。

### 能力技能表单（2026-11-12）

`CapabilityEditorHeight = 96`：来自本机 DS-Bot「能力 → 添加能力 → 技能」说明文本域的实机尺寸。表单沿用 Settings 的行分隔与 12DIP 横向内距。实机二次核对后，输入框采用已有 36DIP 高度、10DIP 内距；类型/传输选择为 34DIP 高、160DIP 宽（`CapabilitySelectWidth`）；标签为 13/500、18DIP 行高。操作采用共享 `settingsSoftAction`：28DIP 无边框胶囊、12DIP 字号，中性 Hover 表面，保留原生键盘焦点和禁用行为。强调按钮仍使用可读的 `OnAccent` 文字，这是已记录的对比度差异。项目级技能额外保留“保存范围”；当前尚未实现参考的能力包。

### 托管浏览器结果（2026-11-12）

`BrowserPreviewHeight=320` 复用既有 320DIP 尺寸档，截图按比例 contain；`BrowserTextMaxHeight=280` 将原浏览器提取面板的高度收进 theme。导航/新建/截图/关闭均使用共享 ghost 控件的 default/hover/press/focus/disabled 状态；忙碌时禁止重复发起，失败显示 Danger。标签 selected 以图标与文字同步标记，关闭不自动选中其他标签。截图为空时不占位，生成后显示预览及路径；操作记录只显示动作与成败，不含页面或输入正文。


### 会话消息操作（2026-11-27）

助手回复头部显示静态角色头像、真实 Bot 名称（普通会话为 Sable）和已有消息时间；长回复分块只在首块显示头部。头部复用 `AvatarSize`、`ChatTitleAvatarSize`、`RadiusSmall`、`Space2`、`AccentTint` 与语义文字色。完成的回复在正文下方显示复制和下载。Bubble 与 Flat 共用同一操作行，不遮挡正文链接，100% 气泡宽度也不把操作推到屏外。采用 `ChatActionSize` / `ChatActionIcon` / `RadiusSmall`；默认常显，hover/press 为中性表面，focus 为原生环，复制成功显示勾号。系统保存对话框未返回时只禁用下载，仍可复制；错误在该回复下方说明。流式回复没有完成态操作。用户气泡仍在 hover/focus 提供复制；详情面板的“分享对话”仅复制当前可见对话文本。


### 会话详情概览与编辑（2026-11-12）

详情默认 320DIP；顶部编辑/更多/分享/关闭均为 36DIP 圆形操作，间隔 Space2。头像 64，名称 FontTitle/WeightMedium/24 行高，单行省略并保留 tooltip；用途 FontCaption/16 行高。正文使用 Space5/Space4 内边距、Space4 分节间距和 MenuPadding 标签间距。模型卡片复用原生搜索菜单，详情和顶部各自拥有唯一弹层锚点；工作文件夹为真实项目的 file URL，正确编码中文及保留字符。

状态矩阵：按钮 default Card、hover Hover、press/selected Press、focus 原生环；空会话分享/ID/日志操作禁用。编辑为当前会话的独立子页，打开聚焦返回按钮，返回或 Escape 恢复编辑入口焦点；模型/更多菜单 Escape 仅关闭自身并返回触发器。关闭或切换详情清除子页与菜单状态。已有内容时模型选择仍只影响下一会话，概览分别显示实际模型与下一会话选择；不把选择值冒充已切换成功。

此轮未实现 DS-Bot 的原生顶部 40DIP 安全区域、详情宽度拖拽、浏览器标签、权限分段、记忆、用量或定时任务区，不表示整个详情功能已完成。

Computer Use：`ComputerHUDWidth=360`、`ComputerHUDHeight=144`，独立浮动停止面板；`ComputerPreviewHeight=320`，等比截图预览；`ComputerTargetListHeight=240`，限制目标列表高度以保留授权操作入口。沿用 4 DIP 网格和现有字号、间距、色板；授权目标行的 default/hover/press/focus/selected/disabled 状态复用原生控件及 listRowFeedback。


### 详情调宽（2026-11-12）

参考本机 DS-Bot `DETAILS_WIDTH=320`、`DETAILS_MAX=520`、`MIN_CHAT=420` 和 8DIP/−5DIP grip。详情左边框使用既有 `ChatGlassBorder=0.5`，hover/drag 显示 Hairline 的 SpaceHalf 宽竖线；focus 保留原生环。Left 增宽、Right 缩窄，步进 Space2，与鼠标拖拽共享上下限。drawer 弹层不显示拖拽柄。

宽度偏好由 App 持久化并传给新建/隐藏会话；实际布局再按窗口可用空间收窄，保留 420DIP 会话区域。窗口收窄不覆盖偏好；关闭重开详情、切换角色子页也不清除偏好。保存失败显示既有会话错误，不覆盖其他设置。

### 会话工作面板首批（2026-11-12）

工作面板与聊天并排，使用 `WorkspacePanelWidth=520`、`WorkspacePanelMinWidth=360`，由根窗口统一分配预算并保留 `ChatMinWidth=420`。这组默认宽度是首批暂定值；实机 DS-Bot 当前窗口的工作面板约 594DIP，尚需随其分栏/拖宽逻辑一起对齐，不把浏览器详情抽屉的宽度误作工作面板最终规范。

顶部安全区域使用既有 `topBar`，工具条沿用 `DetailToolbarHeight`；标签为 `ControlHeightRow`、正文 `FontBody`、图标 `IconNav`，关闭为独立兄弟按钮。选中背景 Press，hover/press 复用 listRowFeedback，focus 保留原生环；标签提供原生 Tab/TabList 语义。文件路径 FontCaption，刷新/访达/收起/展开按钮复用 iconButton；空目录为 Muted，读取错误为 Danger。新标签页为“开始”标签，工作区文件/新建终端入口使用 Card 圆角、Hairline 边框、Space4 内边距与同一交互反馈。

工作面板读取状态：目录/文件读取与终端创建均不占用 UI 事件线程，等待文案使用 Muted，正在读取时刷新按钮 Disabled；收起/关闭/切换保持可用。不添加固定动画延迟，真实完成事件驱动内容替换。

### W1 工作面板调宽、分栏与图片（2026-11-12）

- 工作面板调宽复用 `DetailResizeWidth=8`，热区完全位于面板内，Left/Right 步进 `Space2`；详情同样采用面板内热区，避免 CSS 负偏移在原生父容器外被裁剪。默认透明、hover/drag 显示 Hairline、focus 原生环。拖拽在输入事件中处理，保留窗口坐标，避免 move/up 同帧丢失。宽度受根窗口预算约束，收起重开保留当前会话偏好；鼠标松开或方向键后保存为新面板和重启的默认宽度，保存失败保留既有设置并显示错误。全屏或窄窗弹层不显示外部调宽柄。
- 窄窗空间不足时使用 DialogBase 的遮罩和焦点范围；面板距窗口边缘至少 `Space6`、圆角 `RadiusCard`，宽度不超过保存偏好。关闭/收起不释放隐藏 PTY/网页；Escape 先关闭嵌套 Select/Popover，再收起面板并恢复消息输入焦点。内联面板仅在自身有焦点时处理 Escape，不抢聊天输入的按键。
- 分栏初始比例 `WorkspaceSplitPercent=50`；两个面板各至少按 `WorkspacePanelMinWidth=360` 分配显示预算，不足时只显示当前标签并保留分栏选择。分栏按钮 default/hover/press/focus 复用 iconButton；标签不足两个或当前为开始页时禁用创建分栏，合并保持标签与 PTY。内部拖动/方向键复用原生 Split 控件。
- Shell 选择复用 `SettingsSegmentHeight`、`FontSecondary` 和原生 Select 的 default/hover/focus/selected 状态。只影响后续创建的终端，已有 PTY 保持。候选取本机可执行程序，参数以数组传递。
- 图片预览复用内容区尺寸与 `Contain`，等比显示；加载为 Muted、损坏/超限为 Danger，图片不参与模型载荷。支持 PNG/JPEG/GIF/WebP 静态预览，限制 5 MiB/2400 万像素，GIF 仅预览单帧。

### W3 Bot 聊天与记忆（2026-11-12）

团队侧栏沿用 RadiusCard、Space2 内边距与原生焦点环，名称 FontSecondary/WeightLabel、状态 FontCaption/Muted；selected 使用 Press，hover/press 复用 listRowFeedback，读取/写入期间 disabled。运行状态独立一行，操作按钮另起一行，避免长 Bot 名称挤占按钮；未知结果显示文本并阻止重复发送，恢复必须由用户输入新任务。

记忆弹层 `BotMemoryDialogWidth=560`、列表 `BotMemoryListHeight=220`，遵循既有 dialog 的窗口边距与高度限制；编辑器 6–8 行，正文沿用原生 TextArea，焦点环保留。标题 FontBody/WeightLabel，解释/状态 FontCaption/Muted，错误 Danger。状态矩阵包含 default/hover/press/focus、busy 禁止并发读写与编辑、dirty 明示未保存、saved 提示成功、conflict 保留正文并给出合并说明、empty 列表空态。关闭/Escape 保留草稿，返回列表的 dirty 态提供继续编辑或显式放弃，不能静默覆盖或丢弃。

人工处置弹层复用 520DIP 的紧凑确认预算及原生 Dialog，理由输入为 3–5 行；标题 FontBody/WeightLabel、说明 FontSecondary/Muted、辅助说明 FontCaption/Muted、错误 Danger。缺少 Main/理由或超过 2048 字时禁止提交；busy 显示关闭/核对进展并禁止再次提交，error 保留理由，取消/Escape 不写审计。结果核对/人工处置/恢复与记忆/详情/历史分行，保留原生 hover/press/focus。历史时间以 SDK 持久消息日期显示，刷新不改变分组时间，未知日期不伪造。

### W3 身份轨和 Bot 配置（2026-11-13）

身份轨复用 `SidebarRailRow/SidebarRailAvatar`，Bot 列表滚动预算为 `SidebarSearchHeight/2`，保留普通会话与底部工具空间。default 透明、hover/press 复用 listRowFeedback、focus 原生环、selected 为 Press+勾选+Checked、加载写入时 disabled；状态来自持久 Run，并在 tooltip/无障碍名称中明示。宽侧栏与管理卡片复用 `BotAvatarSize`，角色颜色仅取 Palette 的 CharacterPaint。

形象编辑复用 `characterPicker`、`CharacterPickerWidth` 和已有形状/颜色网格；Bot 使用草稿提交语义，普通会话保持原有即时保存语义。模型弹层复用 `SettingsDefaultModelMenuWidth`、`ControlHeightRow`、`RadiusCard/RadiusInput` 与 `Space2/Space3`；选中行有勾选和 Checked，加载时选项 disabled，错误为 Danger，空态与加载说明为 Muted。弹层按锚点上下较大可用空间减去 `Space3*2` 限高，内容区滚动，避免在表单中部展开时越出窗口。Escape/外部点击关闭选择器并保留表单草稿，保存后同步真实 Bot 的列表、标题和详情。

### W4 群配置（2026-11-13）

团队页 Bot/群聊分类复用 segmented 控件，群卡片复用 RadiusCard、Space3、Hairline、FontBody/WeightLabel，成员摘要为 FontCaption/Muted。群成员选择行复用 BotAvatarSize、Space2、原生 Checkbox；Admin 选择通过已有 settingsAction，保留原生 focus、hover/press、Checked。Admin 成员勾选不可取消，先转交才能移除；提交期间整体 disabled。成员列表使用 SidebarSearchHeight 上限，外页继续滚动以保持窄窗保存按钮可达。

状态矩阵：default 展示已保存群；create/edit 使用独立草稿；selected 为成员复选框/唯一 Admin；busy 禁用重复提交和成员编辑；invalid/conflict 使用 Danger，保留群名称、Admin、成员草稿；cancel 不写库并清除当前表单错误；empty/search-empty 为 Muted。群名为空或成员少于两人时保存 disabled，后端仍独立校验权限、成员、修订号和未决 Run。

### W4 群消息与投递（2026-11-13）

群消息页复用 `Space2/Space3`、`RadiusCard`、`BorderHairline` 和现有 settingsAction，不新增 token。正文为 FontBody/Text，目标状态为 FontSecondary/Text，说明和 SDK 引用计数为 Muted，输入/投递错误为 Danger。消息记录独立滚动，输入与发送位于固定底部；880×580 验证输入和按钮可达。群结果详情沿用原生 Chat，并显示所属群名及返回入口。

状态矩阵：default 展示持久记录；empty 提示 Admin/显式 @ 路由；hover/press 复用 kit，focus 保留原生环；busy 禁用发送、编辑与重复导航；invalid/conflict 保留输入；pending 为“等待投递”且无结果入口；accepted 后按真实 Run 显示运行/停止/失败/待确认/完成；配置撤销取消显示原因；结果详情保留停止/授权/提问，发送必须回到群消息页。草稿仅承诺进程内切换保留，重启恢复持久消息和 SDK 记录。

### W4 群目标（2026-11-13）

群目标为群消息内的可返回子页，复用 `Space2/Space3`、`RadiusCard`、`BorderHairline`、`FontBody/FontSecondary` 和 settingsAction，不增加 token。阶段、任务、验收证据使用 Text；辅助状态使用 Muted；错误沿用 Danger。内容整体滚动，任务会话入口直接使用 Goal 投递绑定，不依赖最近 50 条群消息。

状态矩阵：default/hover/press/focus 沿用原生控件与 kit，保留键盘焦点环；busy 禁用表单编辑和重复操作；draft 等待 Admin 制定计划；active 显示阶段和真实任务状态；paused 保留阶段并提示已接受任务可以结束，仅用户能恢复用户暂停；cancel 需理由、未填写时确认 disabled；completed 显示证据与总结，cancelled 保留理由且未通过阶段标为已取消；invalid/conflict 保留草稿。返回消息再进入保留未提交目标说明；成功后清空相应草稿。群消息展示任务说明，不直接展示内部工具名与调度参数。


### W4 群内协作交接（2026-11-13）

交接记录与群目标为互斥子页，复用 `Space2/Space3`、`RadiusCard`、`BorderHairline`、现有文字档和 settingsAction，不新增 token。卡片显示来源→目标、完整任务、父子关系、当前运行及回传状态；主体使用 Text，辅助说明使用 Muted，错误使用 Danger。列表独立滚动，任务和回传会话为独立按钮；取消理由使用既有 teamField，保持原生焦点环。

状态矩阵：default/hover/press/focus 沿用 kit；empty 解释同批等待规则；pending 无任务会话入口；running 显示真实 Run；子任务未结束时显示等待回传；settled 显示实际完成/失败/停止结果；unknown 保留待确认；cancelled 保存理由并区分运行事实，迟到终态不重新结算；return-waiting/pending/running/terminal 分别显示回传状态；busy 禁用重复提交和编辑。取消空理由时确认 disabled，返回/错误保留进程内按群草稿。明暗主题及 880×580 点击/重读测试连续五次通过。


### W4 Bot 定时任务（2026-11-13）

Bot 定时任务页复用 `Space2/Space3`、`RadiusCard`、`BorderHairline`、既有文字档、settingsAction 与普通自动化的调度/授权表单，不新增 token。模型与目录显示 Bot 绑定关系；任务历史读取真实 Run，取消意图和实际终态分开显示。页面整体滚动，880×580 下表单与保存可达；专属会话沿用 Chat，并提供返回 Bot 定时任务入口。

状态矩阵：default/hover/press/focus 沿用 kit 与原生焦点环；selected 为调度类型/会话复用方式/授权勾选；busy 禁编辑和重复提交；draft/error/conflict 保留进程内输入；paused 保留历史并允许明确手动运行；pending/accepted/running 按持久记录显示；unknown 暂停调度并显示待处理原因；cancel 理由为空时确认 disabled，已请求取消仍显示实际终态；限次结束保留次数与结果；archive 二次确认后只读保留历史。返回或切换 Bot 保留各自草稿，明确放弃才清除。明暗主题与窄窗行为测试连续五次通过，macOS 原生验证定时成功、运行中停止和重启后历史。


### W5 侧边问答（2026-11-13）

侧边问答复用 W1 工作面板标签/分栏/收起布局，BotFace 区分标签类型；主体采用 `Space2/Space3`、`RadiusCard`、`BorderHairline`、`FontBody/FontSecondary/FontCaption`，正文为 Text、辅助状态为 Muted、错误为 Danger，不新增 token。历史独立滚动，输入和提问/停止留在底部，Markdown 复用既有渲染器。420×580 面板离屏测试、880×580 原生窗口验证可达；明暗主题以同一 Palette 渲染。

状态矩阵：default/hover/press/focus 沿用原生按钮和焦点环；selected 为当前问答页/工作标签；empty 提示新建；loading/answering/stopping 禁止重复发送与切页；answering 保留独立 Stop；done 显示回答/快照并清空该页草稿；failed/cancelled/interrupted 显示真实状态、保留进程内草稿，interrupted 不自动重发；archived 输入禁用且可重新打开；error/conflict 保留输入。列表切页及多标签草稿彼此隔离；⌘Enter 仅作用于已聚焦问答子树。隐藏工作面板保留草稿/运行，关闭标签停止该标签请求并保留持久问答历史；重启恢复记录，不承诺恢复未提交草稿。


### W5 用量与能力记录（2026-11-13）

记录视图复用 W1 原生工作标签、`Space2/Space3`、`RadiusCard`、`BorderHairline` 与既有字号，不新增 token。主任务/侧边问答来源按钮保留原生 hover/press/focus，selected 使用 Press 背景与 WeightLabel；记录卡片主体为 Text，SDK 引用、统计和未知状态为 Muted，读取错误为 Danger。列表独立滚动，较新/较早分页固定底部；420×580 明暗离屏行为和 880×580 原生窗口可达性已验证。

状态矩阵：default 为本 Context 的记录；selected 明示来源；loading 禁切换/刷新/分页，清除旧结果；empty 不伪造零统计；unknown 保留缺失原因和未核价说明；partial 页面不展示全局汇总；error 清除陈旧页、保留当前来源并允许重试；关闭标签仅结束 UI 观察。所有读取不发送模型请求、不停止主 Run、不修改主聊天草稿。新 Run 显示接受时工具配置、实际工具返回及自动化授权的不同含义，不能把工具列表当作权限许可。


### W5 能力库与 Bot 分配（2026-11-13）

团队页第三分类复用 segmented；能力卡片、表单和分配页使用 `Space2/Space3/Space5`、`RadiusCard`、既有字号、settingsAction/settingsInput，不新增 token。MCP 连接字段与普通连接器共用组件；环境变量/请求头值使用 Password 输入，摘要不显示配置。批准和归档查看使用 Text 正文及真实无障碍名称，不用整块 Disabled 降低核对内容的可读性；名称、类型、修订、连接参数明确显示，秘密参数值保持掩码。

状态矩阵：default/hover/press/focus 沿用 kit 与原生焦点环；selected 为分类、连接方式、Pack/分配复选框；empty/search-empty 显示真实空态；pending MCP 显示待 Main 批准且不能直接分配；approve 固定已保存修订只读；busy 禁止重复读写/返回；invalid/conflict 保留草稿，显式重载才放弃分配草稿；archive 二次确认，使用中失败，成功后默认隐藏且可勾选查看只读历史。草稿按团队/Bot 在进程内保留，不承诺重启恢复未提交输入。整页滚动，880×580 原生分配页可达；明暗、冲突和忙态行为以五轮离屏回归核对。

用量卡片增加 Bot 修订与叶子能力修订，使用现有 Text/Muted 与换行布局；历史引用不随当前分配改变，空分配明确显示“无”，未知回执继续显示未知。

### 管理表单、详情子页与设置返回（2026-11-19）

Bot/群配置、能力库编辑沿用 `teamSubpage` 的固定返回行与独立正文滚动；详情中的能力/任务移除桌面顶部留白，内边距取 `Space3`，继续使用同一身份行和控件。记忆和用量沿用所属 Chat 详情边框及关闭工具栏，返回行固定，正文可滚动；记忆编辑/列表分别保存滚动，用量保留分页与滚动。全部使用已有 theme 档位，不增加数值或样式副本。

状态矩阵：default/hover/press/focus 沿用 kit 与原生焦点环；busy 禁止重复提交和字段编辑，详情关闭保留草稿；selected 沿用分段按钮和勾选；error/conflict 保留原输入；Escape 按选择器、确认、编辑、父页顺序处理；返回保留未提交内容，取消/放弃明确清除。恢复列表聚焦继续编辑，恢复详情聚焦发起入口并滚入视口。复制配置返回原编辑，两个 Bot 的详情不共享可见内容。

设置外跳页只有根层显示“返回设置”，子表单先退到列表；设置分类、导航与正文滚动、发起控件及原 Chat/分屏随来源恢复。关闭详情只清理所属导航层，不关闭会话。新增状态以行为回归和明暗窄窗 Tester 预览核验；原生窗口与系统 IME 仍需另验。

### 工作目录菜单与详情浏览器（2026-11-19）

工作目录复用详情路径按钮、`ComposerMenuWidth` 菜单、kit 行反馈和原生焦点环。路径菜单单行省略并提供完整提示，目录表单使用 `Space3` 内边距、固定返回和独立滚动；已有目录允许换行，手输字段保留水平编辑能力。创建新 Bot 的说明明确新旧身份与历史归属，不将历史目录固定约束伪装成可直接改写。

详情浏览器复用所属 Chat 的详情边框/关闭栏和原生 WebView，不新增渲染通道。详情/浏览器分段栏使用容器内边距，浏览器标签横向滚动；状态、导航、新建和地址栏分别安排，地址输入占一整行。所有颜色来自 Palette，宽度/字号/圆角/间距均取已有 theme 档位。

状态矩阵：default/hover/press/focus 继承 kit；selected 显示当前详情类型和浏览器页；loading 禁用未就绪的导航/重复创建；error 保留目录/地址并提供重试；conflict 保留自定义名称和路径，显式重新读取 Bot 配置；picker cancel 保留草稿，迟到结果不重开子页；closed 页不可复活，最后关页显示新建入口；返回保留浏览器目标、地址草稿和原会话，关闭页归还焦点。浏览器按所属 Chat 隔离，原生页面接管/停止沿用既有真实 Host 操作。

原生验收补充：系统目录选择器确认/取消/失败后，聚焦并滚入选择按钮；创建成功聚焦打开新 Bot，创建失败恢复提交控件。以上归还焦点绑定原表单的导航代次，退出后的迟到结果不改变当前焦点。原生 WebView 内 Escape 由网页和 IME 接收，容器控件内 Escape 返回详情；明确的详情标签始终可点击返回。880×580 应用最小窗口已实机核对明暗布局。

组合输入补充：共享团队/工作目录字段与浏览器地址栏在 composing 状态将 Escape 留给当前编辑器，父容器不同时返回；结束组合后恢复原 Escape 顺序。地址栏确认组合的 Enter 不导航，后续普通 Enter 才执行导航。保护只调整输入派发，无新增视觉 token。

中文 IME 实机反馈：用户已完成网页与原生名称字段的实体键盘确认/取消序列并报告正常；自动化已取得 WebView 组合事件。此结果限本机输入法与已走路径，不扩展为所有输入法或跨平台通过。

### 长名称与异步状态（2026-11-19）

团队选择动作限制在父容器宽度内，标题单行省略并提供完整提示。群成员、Pack 成员及能力分配共用 `namedCheckbox`：单行名称、完整提示与无障碍名称、原生 Checked/Space 切换；选中使用 Accent 与勾选，默认 Card/Hairline，悬停/按下共用行反馈，保留原生焦点环与继承禁用。群成员身份行的 `MemberIdentityMinWidth=160`；空间不足时 Admin 控件换到下一行，避免连短名称也被挤掉。

固定头部的错误使用共享 `settingsError`，`InlineErrorMaxHeight=4×MenuLineHeight=72`，全文可选择、独立滚动且可键盘聚焦；新错误重置其滚动位置。正文滚动与返回/保存/重试控件不随错误长度移出窗口。以上新增值均在 `internal/theme` 定义。

工作目录重读/创建另一个 Bot 的 busy 阶段将焦点交给固定返回；成功恢复重读按钮或名称字段，失败恢复重试，完成回调受导航代次约束。浏览器重试期间由稳定操作区持有焦点，成功交给地址栏、失败交回重试；用户已返回/换标签/移动焦点时不强行接管。启动失败与操作忙态分别显示真实状态。新增状态以 320×580 管理页、700×580 详情弹层的 MyGo Tester 与明暗预览核验，不扩大此前实机验收范围。

实机复验补充：Bot/群表单只由外层施加一次 busy 禁用，避免透明度叠加；固定头部的“正在处理”使用既有 Muted/正文档位及原生焦点环，承接禁用提交控件的焦点。失败恢复提交，成功恢复列表条目；返回或替换表单清理旧交接。浏览器重试在原生窗口非激活时保留交接请求，激活后仅在操作区仍持有焦点时恢复目标。880×580 原生窗口、约 320 宽详情与明暗主题已实测，不新增视觉 token。Bot 默认复制名称按共享 40 字符上限保留后缀，超限错误复用有限高度错误区。

### 定时任务与能力管理异步状态（2026-11-20）

任务、能力分配与能力库复用 `teamAsyncAction/teamAsyncStatus`：default/hover/press/focus 继承 kit；busy 使用单层禁用，固定头部以 Muted 正文显示进度并保留原生焦点环；error 用 `settingsError` 限高滚动并保留草稿；success 恢复原动作或仍存在的后继动作。交接记录包含来源导航代次，返回/关闭详情清理请求，后台完成不抢其他页面焦点。任务正文和成员列表继续独立滚动，操作行使用已有 `Space2` 并允许换行；没有新增视觉 token。

任务草稿存在时，列表编辑入口禁用，使用“继续编辑”或“放弃”明确处理；确认层 Escape 恢复其触发按钮，下一层才返回来源。开始另一项确认清除旧项错误，能力批准页保持已保存修订只读。880×580 原生窗口、约 320 宽详情及明暗状态已验收；320×580 独立管理页另有离屏行为回归。


### 窄窗响应断点与老设置控件清尾（2026-11-25）

- 新增响应式布局断点 token：`NarrowViewportWidth = 680`（低于此宽度时工作台水平页边距收敛为 `Space4`，设置弹窗外边距收敛为 `Space3`、内容区水平内边距收敛为 `Space4`、左侧导航栏收敛为 `SettingsNavNarrowWidth = 148`，在 540 DIP 窗口下保持约 335 DIP 正文宽度）；`ConnectorTwoColMinWidth = 780`（低于此宽度时连接器目录切换为单列布局，防止 540 DIP 下标题与按钮被挤压）。
- 剩余老设置表单控件全部收敛至 `internal/components/{input,selection,button}`：`settingsInput`/`settingsInputFeedback` 委派 `components.TextInput`/`StyleInputSurface`；全部设置开关委派 `components.Switch`；步进滑杆委派带离散刻度与 `EventTick` 音效的 `components.Slider`；字号与记忆容量步进器委派 `components.NumericInput`（`StepperStyle`）；插件自定义脱敏词多行编辑委派 `components.TextArea` 并具备中文 IME Escape 保护。
