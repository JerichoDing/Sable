# MyGo v0.10.0 → v0.11.1 升级评审

## 上游实际发布了什么

官方 Git 标签依次指向 `v0.10.0`（`ebde9399`）、`v0.11.0`（`cb40805b`）、`v0.11.1`（`a6b14439`）。两个 v0.11 标签均于 2026-12-02（北京时间）发布。主要 API 和原生 UI 行为变化集中在 v0.11.0；两个端点的 MyGo 模块都声明 Go 1.27.3，直接依赖中 oggvorbis 从 v1.0.5 升至 v1.0.6。[完整标签差异](https://github.com/egoist/mygo/compare/v0.10.0...v0.11.1) · [旧 go.mod](https://github.com/egoist/mygo/blob/v0.10.0/go.mod) · [新 go.mod](https://github.com/egoist/mygo/blob/v0.11.1/go.mod)

| 领域 | v0.11.0 随版本交付的变化 | 上游依据 |
|---|---|---|
| 布局与列表 | `SplitSecond` 可将右侧或下侧面板的尺寸绑定到状态；`SplitLimits` 可分别限制两侧尺寸；`SplitGap` 可调节分隔间隙。表格启用 `VirtualColumns` 后只构建可见区及附近列，需要每列有宽度。 | [Split](https://github.com/egoist/mygo/blob/v0.11.1/docs-zh/ui/split.md) · [Table](https://github.com/egoist/mygo/blob/v0.11.1/docs-zh/ui/table.md) |
| 命令搜索 | 新包 `ui/command` 的 `Palette` 支持标题和关键词模糊匹配、CJK、禁用项、方向键、焦点恢复和无障碍结果列表。命令 ID 必须唯一且非空，业务侧接收选中的 ID 并执行，快捷键绑定也由业务侧负责。 | [命令面板和接口约定](https://github.com/egoist/mygo/blob/v0.11.1/docs-zh/ui/command-palette.md) |
| 聊天 Markdown | `Options.LinkColor` 可按目标给链接着色，流式链接目标完整前使用主题色；`Theme.InlineCodeSize` 可独立设置行内代码字号。Front matter 默认关闭，可用 `EnableFrontmatter` 显示可折叠的 YAML/TOML 原文。GFM 和 Default 新增 tag filter。 | [Markdown](https://github.com/egoist/mygo/blob/v0.11.1/docs-zh/ui/markdown.md) · [解析器默认值评审](https://github.com/egoist/mygo/commit/152534bc) |
| 编辑和补丁 | 富文本编辑器支持 Markdown 表格的读取、编辑与写回。差异视图支持拖动行号选择，`DiffPatch` 可从两段文本生成统一补丁，`FilePatch.Format` 和 `FormatPatch` 可输出补丁文本；二进制内容和 blob 哈希不在该模型中。 | [富文本编辑](https://github.com/egoist/mygo/blob/v0.11.1/docs-zh/ui/rich-text-editor.md) · [Diff](https://github.com/egoist/mygo/blob/v0.11.1/docs-zh/ui/diff-viewer.md) |
| UI 节点与交互 | 拥有同一身份的节点跨构建帧复用，覆盖层与打开它的元素身份关联。禁用的焦点控件不再处理输入；复合输入控件的编程式聚焦会落到内部输入目标。 | [节点复用](https://github.com/egoist/mygo/commit/8d4c4f69) · [覆盖层生命周期](https://github.com/egoist/mygo/commit/671b8c97) · [禁用控件](https://github.com/egoist/mygo/commit/9884f437) · [复合控件焦点](https://github.com/egoist/mygo/commit/3464c3ee) |
| 窗口与平台 | 保存的窗口恢复时会收进当前显示器工作区；macOS 托盘弹出面板改善外观同步和关闭行为；Core Text 按有限长度的窗口处理长段落。上游还新增 WebView 页面向绑定方法流式传值、IPC 中间件、下载进度及暂停/恢复/取消。 | [窗口恢复](https://github.com/egoist/mygo/commit/1b58eb4a) · [macOS 弹出面板](https://github.com/egoist/mygo/commit/d45857eb) · [Core Text](https://github.com/egoist/mygo/commit/d4cd369e) · [IPC Source](https://github.com/egoist/mygo/commit/c7ef7d73) · [中间件](https://github.com/egoist/mygo/commit/84b69e73) · [下载](https://github.com/egoist/mygo/commit/dc91e808) |

其他变化包括编辑器局部重排与 Markdown 列表续写、render 插件多核离屏渲染、移动端扫码和硬件键盘、音频波形、Windows 安装目录处理，以及构建产物的版本和大小预算。离屏渲染插件的多核加速仅适用于接入该插件的工作负载。上游列出的已知问题是 macOS 26 带标题栏窗口仍使用系统圆角。[v0.11.0 发布说明](https://github.com/egoist/mygo/releases/tag/v0.11.0)

### v0.11.1 的补丁范围

v0.11.0 之后有五个业务或测试提交。两个与表格相关，分别修正 Markdown 表格中反斜杠后的竖线，以及富文本表格位于空列表项开头时的归属。编辑器缩进检测会忽略块注释里星号前的单个空格。Flyout 新增 `BackgroundColor` 支持，提交内也修正了 macOS popover 安全区测量和边界报告。最后一个提交修正视频测试从 seek 之后开始计帧。[两个标签间的全部差异](https://github.com/egoist/mygo/compare/v0.11.0...v0.11.1) · [Flyout 实现](https://github.com/egoist/mygo/commit/fbe98f5f)

## 从 v0.10.0 升级的兼容性检查

| 触发条件 | 目标版本行为及核查方法 |
|---|---|
| 先读 `Clicked`、`Hovered`、`Local`、绑定焦点或构建子节点，再调用 `Element.Key` | 应用记录一次警告，`ui.Tester` 会 panic。动态行应先定身份，例如通过 `c.Key(id)` 构建；用插入、删除、重排后的实际点击验证。[官方迁移指南](https://github.com/egoist/mygo/blob/v0.11.1/docs-zh/ui/migration.md#v011) |
| 在原生 List、Table、Outline 的选中行里显式设置文字颜色 | 失焦选中背景改用 `SurfacePressed`。依赖强调色背景的文字应判断 `row.Emphasized()`；由搜索输入持有焦点的结果面板可按交互需要启用 `KeepAccent`。分别在两种主题下切换焦点检查对比度。[选中与焦点](https://github.com/egoist/mygo/blob/v0.11.1/docs-zh/ui/migration.md#v011) |
| 用空格触发按钮、程序控制滚动、多类型拖放或禁用控件提示 | 空格松开才激活，Enter 仍在按下时激活。直接写滚动偏移会终止正在执行的 `ScrollTo`。多次调用 `Drop` 或 `DragOver` 会累计类型。禁用控件支持悬停提示；原来用包装元素显示提示的组件要检查重复提示。[交互行为](https://github.com/egoist/mygo/blob/v0.11.1/docs-zh/ui/migration.md#v011) |
| 保存 `AutoFocus` 方法值，或在列表外使用行点击 API | `el.AutoFocus()` 原调用仍可编译；赋给 `func() ui.Element` 的方法值要改为闭包。列表或表格行外调用行点击查询时，应用记录一次，Tester 会 panic；此处应使用元素自身的 `Clicked` 或 `DoubleClicked`。[方法签名](https://github.com/egoist/mygo/blob/v0.11.1/docs-zh/ui/migration.md#v011) · [行点击语义](https://github.com/egoist/mygo/blob/v0.11.1/docs/ui/list.md) |

官方迁移指南末尾的 `command.View → command.Palette`、`ListState.ChosenColor → SelectionColor` 等重命名发生在两个发布标签之间，仅影响曾跟踪 main 的调用方。从 v0.10.0 起评审时应使用最终发布的名称。[上游迁移说明](https://github.com/egoist/mygo/blob/v0.11.1/docs-zh/ui/migration.md#v011)

## Sable 的采用顺序

| 优先级 | 现有入口 | 采用判断 |
| --- | --- | --- |
| 随依赖升级 | [聊天消息流](../internal/chat/chat_view.go)、[消息分块](../internal/chat/markdown_chunks.go) | macOS Core Text 修复直接作用于换行，尤其值得关注没有空行的长段落、含粗体和链接的文本。普通分块 Markdown 与单个超长段落的负载不同。保留现有分块、AtOnce 和即时跟随，分别测量再调整。[上游性能实验与适用条件](https://github.com/egoist/mygo/pull/2143) |
| 随依赖升级 | [原生终端](../internal/term/term.go)、[应用入口](../main.go) | macOS 自接管文本输入的视图恢复普通打字，Windows 终端可识别带盘符的完整路径。Sable 已使用终端插件和单实例锁，两者都能受益。测真 PTY 输入与二次启动唤起。打包版另外获得本地崩溃堆栈。[终端输入](https://github.com/egoist/mygo/pull/2570) · [单实例](https://github.com/egoist/mygo/pull/2544) · [崩溃日志](https://github.com/egoist/mygo/blob/v0.11.1/crash.go) |
| 随依赖升级 | [Vault 文件监听](../internal/vault/watch.go) | 现用递归 WatchFiles，目录替换时继续监听有实际价值。网络盘或挂载目录出现原生通知缺失时再评估 Poll。Sable 当前没有设置 HintsOnly，因此只影响该模式的修复应单独看待。[目录替换](https://github.com/egoist/mygo/pull/2325) · [轮询选项](https://github.com/egoist/mygo/pull/2268) |
| 第一个产品改动 | [Vault 阅读模式](../internal/business/components/doceditor/doceditor.go) | 文档读取已经用 markdown.View，WikiLink 预处理会跳过 YAML 元数据。阅读模式开启 Options.EnableFrontmatter() 就能把元数据默认折叠，编辑模式继续显示原文。若也支持 TOML 的 +++ 分隔符，相应预处理也要跳过其内容，避免误改元数据里的双链。[上游实现](https://github.com/egoist/mygo/blob/v0.11.1/ui/markdown/frontmatter.go) |
| 第二个产品改动 | [会话工作面板](../internal/app/ui_conversation_dock.go) | 当前按总宽判断是否显示双栏，宽度足够后使用 SplitPercent。给内部双栏设置 SplitLimits，把现有 WorkspacePanelMinWidth 施加到两边，防止拖动后其中一栏过窄。继续按窗口宽度决定何时切单栏。SplitSecond 适合按右栏绝对宽度保存的位置，现有百分比双栏可以保持原语义。[上游实现](https://github.com/egoist/mygo/blob/v0.11.1/ui/split.go) |
| 小范围采用 | [侧栏行](../internal/app/ui_sidebar_sections.go)、[工作面板标签](../internal/app/ui_conversation_dock.go) | 长标题确实被省略时再显示全文提示可用 Element.Truncated。已有禁用理由的控件可直接挂 Tooltip，配色和字号沿用 Sable 的主题 token。[上游原生 UI 说明](https://github.com/egoist/mygo/releases/tag/v0.11.0) |

### 值得保留的产品决定

- [导航搜索](../internal/app/ui_navigation_search.go)聚合项目、会话、页面与文件，还有业务排序和分页。command.Palette 对命令标题和关键词做模糊搜索，自带排序、焦点和键盘选择。适合独立的命令列表，替换现有搜索会多出两套匹配与排序语义。[Palette 源码](https://github.com/egoist/mygo/blob/v0.11.1/ui/command/command.go)
- [消息输入框](../internal/chat/chat_composer_editor.go)显式设置 NoMarkdown，提交时展开原子 Bot 引用并生成纯文本。richtext 的表格往返和单元格编辑适合需要保留 Markdown 结构的文档编辑器，聊天输出则已由 ui/markdown 渲染表格。
- MyGo 的 Source[T] 和 Intercept 属于 Web 页面与 Go 绑定方法之间的通信。Sable 的 Pi 会话由 Go 与独立 sidecar 通过[自己的协议](../internal/protocol/protocol.go)连接。这次框架升级无需调整那条链路。[上游 IPC 说明](https://github.com/egoist/mygo/releases/tag/v0.11.0)
- [当前产品交互规范](ds-bot-alignment.md)要求在操作旁确认特定的归档和删除。AlertDialogWith 的危险按钮可用于本来就该阻断工作流的操作。托盘当前使用[系统菜单](../internal/app/shell.go)，v0.11.1 的 Flyout 背景色可等到出现原生托盘面板需求再接。

## Sable 工作区验证（2026-12-04）

使用 Go 1.27.3、macOS arm64、Apple M1 Max。工作区含进行中的修改。Go 公共代理的 sumdb 校验请求超时，因此通过临时 Go 模块文件将 MyGo 指向官方 v0.11.1 标签的本地检出，对 Sable 原有代码运行编译、测试与基准。评审当时的正式依赖为 v0.10.0。随后按[实施计划与验收记录](plans/2026-12-04-mygo-0.11.1.md)完成官方模块校验和升级。

- **编译通过。** 候选版本可以直接构建 `./...`。
- **内部测试发现一处版本差异。** 对候选版本运行 `go test -count=1 ./internal/...`，唯一失败项为 [TestBusyRosterDisablesAvatarHover](../internal/app/ui_bot_motion_test.go)。单独运行该用例，v0.10.0 通过，v0.11.1 失败。[Bot 行](../internal/app/ui_sidebar_sections.go)同时设置了 Tooltip 和 Disabled，测试用悬停前后的整窗像素判断头像是否有反应。临时通过 Go overlay 只移除该行的 Tooltip，候选版本同一用例连续五次通过。建议把断言限定在头像区域，并单独验证忙碌行无法激活。提示层本身可以保留。[上游禁用控件提示](https://github.com/egoist/mygo/pull/1982)
- **100 KB 长回复尾部追加。** 对两个版本分别编译同一 [BenchmarkChatStream100KSteadyTail](../internal/chat/bench_test.go)，交替运行，每版五次、每次 300 次迭代。测试从约 96 KiB 的混合 Markdown 开始，每步追加 64 字节，运行一帧。以下为五次中位数。

| MyGo 版本 | 每次耗时 | 分配字节/次 | 分配次数/次 |
| --- | ---: | ---: | ---: |
| v0.10.0 | 1.995 ms | 101,848 | 524 |
| v0.11.1 | 2.104 ms | 87,752 | 511 |

这台机器上，候选版本单次分配量下降约 14%，耗时增加约 5%。基准覆盖分块富 Markdown 的尾部追加。超长单段文本、真窗口帧率以及整轮回答的 p99 需要分别测量。现有聊天逐块显示与即时跟随配置有理由继续保留。

**评审结论。** 建议推进 v0.11.1 的升级 PR，先收窄头像测试并复核两种主题的列表失焦态、中文输入法、PTY 输入与弹层焦点，再跑项目的 `scripts/e2e.sh` 和原生窗口冒烟。本轮未执行这两项发布验收。Vault 元数据折叠和会话分栏限宽可在升级后各自小步交付。
