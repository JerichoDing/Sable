# Beautiful UI 参考采集与复刻验收矩阵（P0）

- **参考站点**：[https://www.beautifului.dev/](https://www.beautifului.dev/)
- **参考许可**：[MIT License](https://www.beautifului.dev/license) — `Copyright (c) 2026 Shane Levine`
- **采集时间**：`2026-11-24T05:47Z`（本地 `2026-11-24 13:47 +08:00`）
- **采集方式**：无头 Google Chrome（1440×900, DPR 1.5, CDP）实时加载原站、切换 Light/Dark 主题、逐项点击模式/展开态、采集计算样式与 MIT 公开源码规格，并保存双主题截图至 [`screenshots/`](screenshots/)。
- **品牌色约定**：本站默认强调色为蓝色系（`oklch(62.6% 0.205 254.9)` / `oklch(68% 0.173 253.3)`）；本项目按用户要求采用 **主品牌源值 `#e4464e`**、**次要品牌源值 `#c74579`**，中性灰阶与层次沿用 Beautiful UI 语义结构。
- **素材与许可声明**：全部 UI 控件使用 MyGo 原生代码重新实现，不直接搬运 React/CSS 源码或远程视频/图片资源；图标延续本项目自有 24×24 线框 SVG 集（`internal/icons`）；点击音效采用本地实时合成波形（`github.com/egoist/mygo/audio`，无外部音频文件依赖）。

---

## 1. 站点测得明暗设计 Token 对照

| 语义变量 | Light（原站实测） | Dark（原站实测） | 本项目映射（`internal/theme`） |
|---|---|---|---|
| `--page` | `oklch(98.5% .001 286.4)` (~`#fafafa`) | `oklch(20.9% .004 264.5)` (~`#18181b`) | `Bg`（主工作区背景） |
| `--canvas` | `oklch(96.1% .002 247.8)` (~`#f2f3f5`) | `oklch(23.1% .004 264.5)` (~`#1d1d21`) | `Canvas` / `Sidebar`（画布/侧栏分层） |
| `--surface` | `oklch(100% 0 0)` (`#ffffff`) | `oklch(26.0% .006 271.2)` (~`#242429`) | `Card` / `Surface`（卡片/面板表面） |
| `--inset` | `oklch(97.9% .002 247.8)` (~`#f7f8fa`) | `oklch(24.3% .004 264.5)` (~`#202025`) | `Inset` / `CodeBg`（内凹与代码块底） |
| `--field` | `oklch(96.1% .001 286.4)` (~`#f2f3f5`) | `oklch(29.3% .006 271.2)` (~`#2c2c32`) | `Field`（输入域与活跃 Tab 底） |
| `--hover` / `--hover-2` | `oklch(97% .002 248)` / `oklch(93.3% .003 248)` | `oklch(28.9% .006 271)` / `oklch(31.8% .007 275)` | `Hover` / `Press`（交互叠层） |
| `--line` / `--line-soft` / `--line-strong` | `94.6%` / `96.6%` / `91.2%` | `30.8%` / `27.8%` / `35.6%` | `Hairline` / `LineSoft` / `LineStrong` |
| `--ink` / `--ink-2` / `--ink-3` | `24.7%` / `50.6%` / `69.5%` | `96.4%` / `73.1%` / `54.1%` | `Text` / `Muted` / `Faint`（AA 对比校验后微调） |
| `--accent` / `--accent-ink` | 站点蓝（替换为主色） | 站点蓝（替换为主色） | `PrimarySource=#e4464e` + AA 达标 `Accent`/`AccentInk`/`AccentTint` |
| 次要品牌色 | 原站无独立次品牌色 | 原站无独立次品牌色 | `SecondarySource=#c74579` + AA 达标 `Secondary`/`SecondaryInk`/`SecondaryTint` |
| `--green` / `--orange` / `--red` | `60.3%` / `68.9%` / `62.1%` + tint | `70.5%` / `74.6%` / `66.6%` + tint | `Success`/`Warning`/`Danger` 及对应 `*Tint`（绝不与次要品牌色混用） |
| 圆角阶梯 | `--radius-window: 14px`, `card: 10px`, `control: 8px`, `chip: 6px`, pill `999px` | 同左 | `RadiusWindow=14`, `RadiusCard=10`, `RadiusControl=8`, `RadiusChip=6`, `RadiusPill=999` |
| 字体与字号 | `Inter, ui-sans-serif, system-ui`, 正文 `14px` / `1.5`, 次级 `12.5–13px`, 标签 `11.5–12px` | 同左 | 尊重系统字体与中文回退，复用 `theme` 整数 DIP 阶梯（12/13/14/17/19/22/30） |
| 缓动与动效 | `--ease-out-strong: cubic-bezier(.23,1,.32,1)`, `100–200ms` 过渡, `pixel-on 650ms` | 同左 | `MotionFast=100ms`, `MotionBase=150ms`, `MotionSmooth=200ms`, `MotionPixelDrive=650ms` |

---

## 2. 站点音频交互实测记录

通过 CDP Hook `AudioContext` 及检查原站运行时脚本（`InteractionSounds`）确认：
- **原站机制**：点击文档捕获阶段触发，基于 WebAudio 合成 5 种语义短音（总增益约 `0.32`），受 `localStorage("bui-sounds")` 控制，跳过 `[data-sound-silent]` 与 `:disabled`/`[aria-disabled='true']`。
- **5 种语义音色参数（原站实测）**：
  1. `press`（普通点击）：白噪高通 `2400Hz`（`0.3ms` 起音 / `9ms` 衰减, gain `0.13`）+ 正弦 `680Hz`（`0.6ms` 起音 / `22ms` 衰减 / `8ms` 释音, gain `0.24`）。
  2. `tick`（切换/复选/单选/Tab/输入）：方波 `2100Hz` 带通 `2600Hz` Q=`1.6`（`0.4ms` 起音 / `28ms` 衰减, gain `0.24`）。
  3. `release`（关闭/取消/删除/收起）：白噪低通 `1600Hz` Q=`0.9`（`1ms` 起音 / `55ms` 衰减, gain `0.32`）。
  4. `page`（导航/链接切换）：正弦扫频 `430→640Hz`（`2ms` 起音 / `110ms` 衰减 / `30ms` 释音, gain `0.40`）。
  5. `pulse`（发送/保存/提交/创建）：正弦 `330Hz` 低通 `2200Hz`（`2ms` 起音 / `130ms` 衰减 / `40ms` 释音, gain `0.50`）。
- **本项目策略（近似合成实现）**：
  - 使用 Go + `github.com/egoist/mygo/audio` 离线预合成 44.1kHz 单声道短 PCM 波形，**无外部音频文件与版权争议**；因 DSP 滤波器与 WebAudio 实现差异，标注为**近似实现**，不宣称逐采样原声复刻。
  - 按计划要求：应用设置默认**关闭**（`ClickSounds=false`），显式开启后生效并提供试听按钮；遵守单次动作最多一次、防抖限流、hover/焦点/禁用/流式/重绘/失败静默。

---

## 3. 16 个必交业务组件参考采集矩阵

> 截图路径均位于 `docs/references/beautifului/screenshots/`。未在站点交互中实际触发的状态明确标注为 **未观察**。

| # | 组件 / 规定模式 | URL 锚点 | 明暗截图 | 交互状态与展开/折叠 | 动画关键帧 / 节奏 | 尺寸与文字规格 | 键盘 & 音效 | 原生 MyGo 实现差异与原因 |
|---|---|---|---|---|---|---|---|---|
| 01 | **Loading State** (`Drive`) | `#loading-state` | `loading-state-drive-{light,dark}.png` | 运行中/模式切换；禁用/错误状态在原站为**未观察** | 3×3 像素网格（4px 方格, 1.5px 间距, 1px 圆角）；Drive 波前延迟 `(col + \|row-1\|) * 90ms`，周期 `650ms`，`pixel-on` 透明度 `0.15 → 1.0 → 0.15`；标签扫光 `shimmer-text`；外部计时 `0.0s` | 网格 `15×15`，状态文 `13px medium`，计时等宽 `12px muted` | 模式按钮 `press`；计时纯展示不可聚焦 | MyGo 无 CSS `background-clip: text` 渐变扫光，改用 `Painter` 逐帧柔和亮度过渡 + `ReduceMotion` 静态定格；计时完全由调用方传入，不在组件内私建定时器 |
| 02 | **Thinking** (`Steps` / `Reasoning` / `Search` / `Coding`) | `#thinking-state` | `thinking-state-{steps,reasoning,search,coding}-{light,dark}.png` | 折叠/展开（`aria-expanded`）；hover 按钮 `hover-2`；完成态头文切换；错误/空态为**未观察** | `Steps` 逐行 spinner→勾号；`Reasoning` 散文段落流式显现；`Search` 查询条+来源阅读行；`Coding` 读/改(`+74 -41`)/运行命令轨迹 | 折叠触发行高 ~28–30 DIP，圆角 `8px`，内容缩进左竖线或紧凑列表，`12.5–13px` | 头部按钮支持 Enter/Space 折叠展开；触发 `press` / 收起 `release` | 原站用固定时序演示；本项目改为完全受控状态 + 真实增量事件，四种模式均可独立切换且在无后端事件时不编造内容 |
| 03 | **Streaming Text** | `#streaming-text` | `streaming-text-{light,dark}.png` | 流式增量→完成→底部操作栏+来源胶囊+后续问题行；取消/失败态在原站为**未观察** | 逐词淡入揭示（55ms/词），完成后显示操作图标与后续问题行 | 正文 `14px/1.5`，来源胶囊 `6px` 圆角，操作按钮 `24×24`，后续问题 `12.5px` 带底部分隔线 | 后续问题与操作按钮支持 Tab/Enter；`press`/`page` | 原生使用 `ui.Text` / `markdown.Stream`（保留文本选择与 60fps 帧预算，不做每词 blur 滤镜重绘）；链接经调用方安全回调处理 |
| 04 | **Approval Card** | `#approval-card` | `approval-card-{light,dark}.png` | 单选/自定义输入("Something else…")/步骤分页 `1/3`（上一题/下一题禁用态）/Skip/Continue/Dismiss；提交忙态与错误重试为**未观察** | 选项选中切换平滑背景与高亮；卡片圆角 `10px` 轻描边阴影 | 卡片宽 ~360–480 DIP，按钮 `height 28–32`，选项内边距 `6–8px` | 方向键/Tab 选项切换，Escape 关闭；选项 `tick`，确认 `pulse`，跳过/关闭 `release` | 本项目显式区分 `KindQuestion`（问答）与 `KindAuthorization`（工具执行授权），拒绝/关闭/超时语义严格沿用既有权限门控 |
| 05 | **Tool Chips** | `#tool-chips` | `tool-chips-{light,dark}.png`, `tool-chips-expanded-{light,dark}.png` | 收起汇总（`4 tool calls, 2 messages`）↔ 展开子项列表（思考/写文件/命令）；运行中/失败/取消态在原站为**未观察** | 展开/收起过渡，子项按行展示图标+主文+次级文件名/路径 | 汇总触发 `12.5px ink-2`，圆角 `8px`；展开子项行高 ~28–32 DIP | 触发与子项可键盘聚焦激活；`press`/`release` | 收起时显式保留失败计数徽标（`Failed` 状态不随折叠丢失）；所有工具入参/输出保持脱敏后只读展示 |
| 06 | **Task Rows** (`List`) | `#task-rows` | `task-rows-list-{light,dark}.png` | `List` 模式（及 `Capsules` 切换）；行点击展开步骤详情；运行/完成/失败+重试状态；取消态为**未观察** | 列表错峰入场，环形进度扫动，展开子步骤 | 行高 `44px`，左右内边距 `10px`，状态胶囊 `11.5–12px` | 行与重试按钮可键盘聚焦激活；`press`/`tick` | 进度与状态严格来自真实运行/自动化/任务事件；稳定 Key 防止重排或迟到事件串行 |
| 07 | **Prompt Bar** (`Pill`) | `#prompt-bar` | `prompt-bar-pill-{light,dark}.png` | `Pill`（及 `Rounded`）；多行输入自动延展、`+` 附件/来源、`@`/`/` 菜单、模型选择、发送/停止；禁用态在发送空输入时观察到 | 发送按钮启用/禁用背景与微缩放（`200ms`）；语音/光晕 shader 在桌面原生不引入 WebGL | Pill 圆角 `22–28px`（单行全胶囊，多行平滑增高保持大圆角），动作按钮 `28×28` | Enter 发送 / Shift+Enter 换行（尊重用户设置），IME 组合保护；发送 `pulse`，菜单 `press` | 不引入 WebGL `glimm` 彩虹 shader（以主题强调色描边替代）；语音按钮仅在调用方声明真实可用时显示 |
| 08 | **Recommendation Card** | `#recommendation-card` | `recommendation-card-{light,dark}.png` | 主建议卡 + 置信度徽标 + `Alternatives` 展开切换备选项 + `Accept` 主操作；忙态/错误/空态为**未观察** | 抽屉展开列出备选，选中后提升为主建议 | 卡片圆角 `10px`，备选项行高 ~36px，主次按钮靠右对齐 | 备选项与操作按钮键盘可达；选择 `tick`，接受 `pulse` | 仅当调用方传入真实置信度文本时显示置信度徽标，不编造数值分数；当前后端无推荐数据源，交付完整组件与 fixture 契约 |
| 09 | **Context Cards** | `#context-cards` | `context-cards-{light,dark}.png` | 顶部计数（`All chunks 32`）+ 片段卡片（标题/字数/摘要/类型徽标 PDF/CSV + 来源链接）；展开/复制/无来源态为**未观察** | 卡片入场 `fade-up` | 卡片圆角 `10px`，摘要 `12.5px`，来源徽标 `6px` 圆角 | 卡片展开/复制/打开支持键盘；`press` | 接入真实 `ui_memory` 记忆/知识库条目；路径与打开动作经应用安全检查，缺来源时明确标注“来源未知” |
| 10 | **Search** | `#search` | `search-{light,dark}.png` | 实时过滤输入 + 分组结果列表 + 空结果兜底；加载中/异步报错态在原站为**未观察** | 悬停/选中高亮平滑移动 | 输入区圆角 `8–10px`，列表行高 `32–36px`，空态居中图标+双行提示 | `↑`/`↓` 移动选中、`Enter` 执行、`Escape` 关闭并归还焦点；IME 组合期间不误关闭；选择 `tick`/`press` | 接入现有 `chat_search_palette` 与侧栏搜索，保留异步历史查询 epoch 隔离，不在生产预填推荐示例 |
| 11 | **Sidebar Nav** | `#sidebar-nav` | `sidebar-nav-{light,dark}.png` | 工作区切换器、折叠/展开侧栏、搜索、可折叠分组、聊天列表、滑动 hover 指示；禁用态为**未观察** | 导航行悬停滑动胶囊（Glide hover） | 侧栏宽 `232 DIP`（窄窗图标轨 `56 DIP`），导航行 `32–34 DIP`，圆角 `8px` | 完整键盘聚焦、快捷键保留；导航切换 `page`，折叠 `release`/`press` | 保留用户拖宽记忆、红绿灯边距、Bot/群聊运行态与私密锁标；Glide 轨道在 `ReduceMotion` 时直接跳转 |
| 12 | **Insight Cards** | `#insight-cards` | `insight-cards-{light,dark}.png` | 分页头（`Insights 3 ‹ ›`）、数值摘要、趋势折线图探查、后续问题触发；无数据/错误态在原站为**未观察** | 卡片翻页过渡；指针悬停图表探查数据点 | 卡片圆角 `10px`，大数字 `22px bold`，涨跌徽标 `12px`，图表区高 ~120–140 DIP | 左右翻页键、图表支持键盘左右步进探查数据点；翻页 `tick` | 原生 `Painter` 绘制折线/柱形与焦点十字标；仅在调用方提供真实序列点时渲染图表，仅汇总数据时不虚构曲线 |
| 13 | **Fine-tune Card** | `#fine-tune-card` | `fine-tune-card-{light,dark}.png` | 布局切换（Row/Col/Grid）、数值字段（W/H/Radius/Opacity）拖拽微调与键入、Type 下拉；校验报错与取消/应用为**未观察** | 下拉菜单平滑过渡 | 紧凑卡片 ~280–320 DIP 宽，数值框高 `28px`，圆角 `6–8px` | 支持 `↑`/`↓`（Shift×10）微调、输入校验、Escape 取消；切换 `tick`，应用 `pulse` | MyGo 文本输入配合步进按钮/滑杆实现原生微调；无真实设计编辑场景，交付完整组件与 gallery，不伪造属性保存 |
| 14 | **Selection Actions** | `#selection-actions` | `selection-actions-{light,dark}.png` | 选区锚定操作条（Explain/Improve/Shorten/Tone/Grammar）+ 自定义改写输入；应用/取消确认态为**未观察** | 浮层 `pop-in`（`0.95 → 1.0`） | 浮层圆角 `10px`，动作按钮高 `26–28px`，自定义输入高 `30px` | Escape 关闭并还焦点；执行改写前明确预览+Apply/Cancel，绝不静默覆盖；动作 `press`，应用 `pulse` | 当前 MyGo 原生文本选区范围 API 有限，交付受控选区组件+预览确认契约与 gallery，仅在可读选区的文本场景安全接入 |
| 15 | **Code Block** (`Code` / `Diff`) | `#code-block` | `code-block-code-{light,dark}.png`, `code-block-diff-{light,dark}.png` | 文件名顶栏 + `Copy`（复制反馈）+ `Code`/`Diff` 切换；Diff 含旧/新行号、绿红左竖条与底色、行内词级高亮；空/大文件态为**未观察** | 复制图标短暂切换为勾选状态 | 等宽字体 `12px`，行高 `18–20px`，左色条 `2–3px`，卡片圆角 `10px` | Copy 按钮与模式切换可键盘操作；支持全文选择复制；复制 `press`，切模式 `tick` | 同时显示 `+`/`-`/` ` 符号与色条（绝不单靠红绿表达 diff）；内置轻量语法高亮与横向滚动，接入 `chat_changes`、`ui_files`、`ui_review` |
| 16 | **Agent Screen** (`Working` / `Loading`) | `#agent-screen` | `agent-screen-working-{light,dark}.png`, `agent-screen-loading-{light,dark}.png` | `Working`：带边框桌面画面 + hover 浮现 `Open` 主色胶囊；`Loading`：像素/骨架加载占位；未授权/断连态在原站为**未观察** | Working 悬停显示 Open；Loading 骨架与像素加载动效 | 卡片圆角 `12–14px`，16:10 预览比例，Open 胶囊居中/右下浮现 | Open/关闭可键盘聚焦与 Escape 退出；`press`/`release` | 仅接入真实的 `computer` 屏幕快照与 `browser` 页面预览；未授权/无画面显示明确提示，**绝不伪造直播流、教学录制或 REC 红点** |

---

## 4. 站点其余 5 个非必交组件的业务映射决策

| 站点组件 | 业务映射决策 |
|---|---|
| `Chat` (`#chat-composer`) | 现有 `internal/chat` 会话主区与多会话/分屏已覆盖，统一迁至 Beautiful UI 令牌与 `Loading`/`Thinking`/`Streaming`/`ToolChips`/`PromptBar`。 |
| `Diff Table` (`#diff-table`) | 现有代码审查与变更场景以文件级 unified diff 为主，由 `Code Block (Diff)` 承载；不凭空添加表格式 AI 编辑功能。 |
| `Records Table` (`#records-table`) | 现有设置/连接器/Bot/密钥列表均采用分组列表与卡片，统一复用基础 `ListRow`/`Badge`/`Card`；不凭空造 CRM 表。 |
| `Filter Table` (`#filter-table`) | 现有用量时间窗、能力/技能/任务筛选复用基础 `Tabs`/`Segmented`/`Chip` + `Task Rows`。 |
| `Flowchart` (`#flowchart`) | 现有产品无节点流编排后端，不凭空增加假流程图页面。 |
