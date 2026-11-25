# DS-Bot 视觉基线审计

日期：2026-11-11。用途：DS 对齐计划 T01/T03 的设计证据，不是新界面已经完成的验收报告。

## 1. 目标和边界

用户已明确选择“视觉也尽量接近 DS-Bot”，保持 MyGo 原生 UI + Pi sidecar。旧 mygo-cloudmusic 规范继续提供可访问性、token 单一来源和组件复用方法，但不再是默认颜色/界面结构的最终目标。

采用固定参考提交 [`8e0013e077eaeccc137327956e18425e73a5bb8c`](https://github.com/Fei2411/DS-Bot/tree/8e0013e077eaeccc137327956e18425e73a5bb8c)，不跟随 main 漂移。实际实现 token 以 `internal/theme` 为唯一来源，规范见 [design-tokens.md](design-tokens.md)。

本次已读取主题与布局源码，下载固定 SHA 下的三张原始截图，并用 Pillow 验证尺寸及主色像素。**视觉模型因平台密钥禁用返回 403，未完成语义视觉审阅；未安装/运行 DS-Bot，也未宣称完成像素级复刻。** 真窗口、字体/材质和细节评审仍在后续 UI 检查点。

## 2. 可追溯来源

- [themes.js](https://github.com/Fei2411/DS-Bot/blob/8e0013e077eaeccc137327956e18425e73a5bb8c/ds-bot/src/client/themes.js)：颜色、Bubble/Flat 和消息宽度策略。
- [frame-layout.js](https://github.com/Fei2411/DS-Bot/blob/8e0013e077eaeccc137327956e18425e73a5bb8c/ds-bot/src/client/frame-layout.js)：左栏/头像轨与右面板空间分配。
- [styles.js](https://github.com/Fei2411/DS-Bot/blob/8e0013e077eaeccc137327956e18425e73a5bb8c/ds-bot/src/client/styles.js)：基础控件、身份行、胶囊、气泡。
- [群聊截图](https://github.com/Fei2411/DS-Bot/blob/8e0013e077eaeccc137327956e18425e73a5bb8c/docs/images/group.zh.png)、[详情截图](https://github.com/Fei2411/DS-Bot/blob/8e0013e077eaeccc137327956e18425e73a5bb8c/docs/images/details.zh.png)、[用量截图](https://github.com/Fei2411/DS-Bot/blob/8e0013e077eaeccc137327956e18425e73a5bb8c/docs/images/usage.zh.png)。

截图只作外部设计依据，不把第三方头像或品牌资产复制进应用。新增 Bot 形象采用原创几何 SVG/用户头像。若未来复用代码/资产，应另核查 Apache-2.0、NOTICE 和第三方归属，不以仓库总许可证覆盖所有素材。

## 3. 颜色基线

下表是 DS-Bot deepseek 主题原始语义，不是对所有 theme 预设的概括。

| 语义 | 明 | 暗 | 本项目接入 |
|---|---|---|---|
| 主背景 | #fcfcfc | #141414 | Bg / WindowBackground |
| 侧栏 | #f7f7f7 | #1b1b1b | Sidebar |
| 普通气泡 | #eeeeee | #262626 | AssistantBubble / Surface |
| 卡片 | #ffffff | #1f1f1f | Card |
| 正文 | #141414 | #f2f2f2 | Text |
| 用户气泡 | #070707 | #f2f2f2 | UserBubble |
| 用户气泡文字 | #fcfcfc | #141414 | OnUserBubble |
| 强调 | #4d6bfe | #5b7bff | Accent |

辅助文字沿用语义层次，但不直接照搬低对比度。Muted 必须可读，Faint 只用于装饰/禁用；危险操作使用独立 Danger，不再依赖原来红橙 Accent 暗示风险。等待/警告用 Warning 并配文案/符号，不仅靠颜色。

### 截图数字校验

三张 PNG 均为 **2800×1720** 原始像素。不根据此尺寸擅自推断 CSS viewport 或设备倍率。

| 截图 | 主背景 #fcfcfc 像素 | 侧栏 #f7f7f7 像素 | 气泡 #eeeeee 像素 |
|---|---:|---:|---:|
| details.zh.png | 2,917,585 | 854,265 | 546,963 |
| group.zh.png | 2,319,380 | 840,279 | 1,199,270 |
| usage.zh.png | 534,526 | 582,993 | 不作主要区域指标 |

这些值只确认图片中确有源码所列颜色，不证明组件布局或视觉相似度已经通过。

## 4. 布局与控件基线

来自 frame-layout 源码：

| 参数 | 参考值 | 采用时机 |
|---|---:|---|
| 默认侧栏宽度 | 280 | T04 |
| 可拖动范围 | 264–420 | T04 |
| 头像轨宽 | 88 | T04 |
| 聊天最小宽度 | 420 | T04 |
| 详情/side 面板最小宽 | 320 | T04 |
| browser 面板最小宽 | 360 | T04/browser 扩展 |

侧栏先 open→rail；面板主动打开时可以让位，仍不足才覆盖。详情、浏览器、side、Changes 互斥。不能一边保留旧功能栏/会话栏、一边再加 Bot 栏。

来自 styles 源码的控件候选：身份列表行 min-height 54、Radius 12；头像轨行 56；标题胶囊高度 40；消息气泡圆角 18；正文 14。以上不是立即批量塞入主题常量的清单——只在对应组件实际实现时新增 token，避免预建无用配置。

## 5. 本批落地与后续范围

T03 负责：明暗主题、独立危险/警告与气泡语义、原创 Bot 身份/状态基础控件、行为和像素/几何回归。现有用户 UI 修复要保留。

T04/T05 负责：团队导航、互斥面板、真正 Bubble/Flat 消息接线、标题胶囊、设置中心、完整输入交互。本批增加 token 不等于上述用户功能已经实现。

## 6. 验收矩阵

- 容器：880×580、1180×780、宽屏；依据实际可用宽度，不能误用全窗口 Context.Size 判断内嵌区预算。
- 主题：明/暗分别初始化 Tester，避免共享滚动/选择状态。
- 输入：点击、键盘焦点、长名称/路径、真实 Disabled、中文 IME 由真窗口补验。
- 状态：default/hover/press/focus/selected/disabled；异步 loading/empty/error/retry。
- 身份：Main/Admin 与 running/waiting/failed/offline 有可理解文字或符号，不仅不同颜色。
- 动效：保留减少动态效果选项；本批原创头像静态，不引入全窗口高频重绘。
- 真窗口：macOS 材质/标题栏和 Windows/Linux 平台差异仍需人工验收；测试图像不冒充完整应用运行截图。

## 7. 2026-11-11 原生聊天细节续作

已查看固定 SHA 的 `details.zh.png` 与本项目明暗 Tester 预览，继续采用 `styles.js` 的结构：居中 40DIP 标题胶囊、54DIP 列表行、默认 44DIP 单行输入框、28DIP 发送钮、22DIP 输入圆角。标题两侧保留等宽操作槽，避免按钮数不同导致标题偏心；计划/效率与工作台等次级操作移入可滚动工具菜单。

详情使用原创静态会话图标、名称和真实信息卡片。输入框以原生 Card/细边/浅阴影替代参考的 glass CSS；保留直接模型选择、禁用发送钮、原生焦点和输入行为。没有复制 DS-Bot 品牌、创建 Bot/群 fixture，或引入 DSH。该审阅仅覆盖参考图片与离屏渲染，不是像素相似度、macOS 材质或真实中文 IME 验收。

## 2026-11-11 动态鲸鱼专项

用户本轮明确授权按参考鲸鱼还原，更新了此前“原创静态头像”的选择。以固定 SHA 的 BotMark 为范围，复用原始轮廓与状态动画参数，原生实现及对照证据见 [鲸鱼组件](whale-component.md)。九种状态 480ms 同相位的源码 Chrome/原生对照已生成；平均每通道像素差 0.235–0.470 / 255，仍有渲染器抗锯齿差异。该结果不等于启动水池流程或全应用像素级验收。

## 2026-11-11 左侧边栏专项

重新直接查看固定 SHA 的 `details.zh.png`，核对 `styles.js` 的 95DIP 助手卡、54DIP 身份行、36DIP 操作按钮、56/44DIP 轨行/头像，以及 20/15DIP 卡片上下留白。原生实现已按这些结构重排；顶部搜索和新建、居中助手、消息预览行、底部固定入口均接入真实现有功能。

有意保留的差异：品牌是 MyGo Pilot；生产数据仍是会话而非尚未实现的团队 Bot/群；助手入口不赋予 Main/Admin 权限标识；底部为真实设置/连接状态/收起操作。系统标题栏避让、可读辅助色和焦点环沿用原生实现。

[明色离屏预览](previews/dsbot-sidebar-light.png) / [暗色离屏预览](previews/dsbot-sidebar-dark.png) 使用测试会话 fixture，仅用于布局检查，不是用户数据或真窗口截图。已经目视检查截图并验证原生几何与输入，不宣称跨平台逐像素一致。

## 2026-11-11 单聊主界面对照

本轮直接读取上述固定源码及 `details.zh.png`，将原来沉底、逐条头像/模型名、欢迎大标题与底部模型栏的布局替换为 DS 的顶部对话流、自然宽度气泡、时间分隔、悬浮标题和贴底输入框。具体 token 与控件状态见设计规范末节。

新增 [明色主区预览](previews/dsbot-chat-main-light.png) / [暗色主区预览](previews/dsbot-chat-main-dark.png) 为 900×780 Tester 离屏图，消息是测试 fixture。另通过 CUA 实际查看已热更新的 MyGo Pilot Dev 窗口，确认标题/单聊消息/输入框新布局生效；只读观察，没有发送模型请求或修改现有会话。

不能把此次观察称为全应用逐像素一致：MyGo 字体光栅化、CSS glass/原生表面、系统标题栏与参考有差异；模型和现有工具以可键盘访问的悬停操作区保留，语音入口没有对应能力。侧栏/设置/鲸鱼的并行修改不算作本轮主区交付。

## 2026-11-11 操作图标专项

逐项读取固定 SHA 的 `ds-bot/src/client/icons.js`，核对其 20 格 viewBox 和 1.5/1.6/1.8 内在描边。原项目存在实心会话图标、复杂齿轮、24 格重复箭头、emoji 附件和字体选择符混用的问题。

本轮把对应线稿适配到 `internal/icons`，覆盖导航、设置、聊天头部、附件菜单、消息附件、发送/停止、模型/厂商下拉、文件树和终端。没有对应参考的少量图形按相同边距与线条补画。品牌/模型 logo 和角色头像仍走现有资产来源。

[明色图标预览](previews/dsbot-icons-light.png) / [暗色图标预览](previews/dsbot-icons-dark.png) 由 `scripts/icon-preview` 的原生离屏渲染生成；每格分别展示 14、16、17DIP。用于目视检查小尺寸轮廓、线重及背景对比，不冒充操作系统真窗口截图。

实际组件补验：[附件菜单明色](previews/dsbot-icon-menu-light.png) / [暗色](previews/dsbot-icon-menu-dark.png)。已查看菜单和侧栏原生离屏图，核对图标不挤压文字、替换后按钮热区保留；附件添加/移除、发送、选择、键盘焦点由原有行为回归覆盖。
