# Orca 对照审查：从侧栏选 Bot 到发送、停止与回读

**基线：** Sable `4470b78`（`dev`）；参照 [stablyai/orca](https://github.com/stablyai/orca) 在本机安装的 macOS **1.4.277**。对照对象是已发布客户端，而不是假设 GitHub 当前分支等于安装版本。沿「找到对象 → 确认身份 → 输入 / 投递 → 处理运行中输入 → 回读」审查。不移植 Electron，也不改变团队 Host 的授权边界。

## 功能矩阵

| 模块 | 核实的差距或原有能力 | 本轮处理 |
|---|---|---|
| 侧栏层级 | Orca 为 Bot 及项目导航分别留出空间。原 Sable 顶部七条全局路由，在最小窗口会先挤走实际会话。 | 展开态把会话、团队、置顶、Bot、最近对话、群聊排在工作台工具之前；工具不删除。收起态保留导航。 |
| 导航选择 | Orca 的 reveal 动作会定位当前目标。Sable 从搜索结果打开会话时，所属分区可能仍折叠；刷新中的灰色候选也可进入键盘选择序列。 | 展开目标分区；键盘跳过不可用项；候选在刷新中消失不执行旧操作。折叠分区上新建会话后显示新会话。`⌘K` 找 Bot、群聊或会话，不抢占对话内查找。 |
| Bot 身份与设置 | Orca 的设置与活动绑定 Bot，而原 Sable 空白私聊和只读回放都显示普通欢迎页；已有角色头衔未进入会话绑定。 | Bot 显示自己的头像、名字、职责；可从私聊直接查看资料、编辑职责、查看该上下文的运行与用量。私聊、群投递和定时任务不混用输入提示。未修改的设置重新打开时读最新值，有本地草稿则保留。 |
| 输入、运行和停止 | Orca 真机空稿不可发、多行草稿切换后仍在。原 Sable 点击和键盘不是同一条提交路径，有排队能力但运行时只显示停止；断连后仍可能消耗草稿。 | 单一提交入口；正常会话及 Host 已接受的 Bot 私聊分别提供排队和停止。排队失败、附件读取中、断连不清稿。停止保留草稿和队列；恢复后按先后发送，补上取走队首至下一次运行开始之间的顺序保护。组/自动化任务不能经私聊队列绕开 Host。 |
| 群聊输入 | 群聊已有点名和可靠投递，但原来确认点名会把成员名写进编辑器，编辑正文也可能改变收件人。 | 在输入卡内用 `@` 按钮或键入 `@` 选成员；点击、Enter 或 Tab 确认后生成可单独移除的区块，不发送。正文可独立多行编辑，空正文时退格移除最后一个区块。发送时显示 `@名字`；Store 在同一事务中校验所选成员身份、合并正文中直接键入的有效点名并去重，`@all` 可单独发送，未知成员不投递且保留整份草稿。Host 只消费已入队的成员投递。Shift+Enter 换行，⌘/Ctrl+Enter 提交。 |
| 阅读与查找 | Orca 有 Find in chat、Copy message、Jump to latest。Sable 已有回到底部、工具/思考折叠和轮次轨，但 `⌘F` 只找会话；轮次轨按整窗宽度判断，回复操作悬于正文边缘。 | `⌘F` 在当前栏的已加载正文内定位；方向键按钮或 Enter / Shift+Enter 切换命中段。固定标题不遮挡定位结果；轮次轨按实际栏宽留位。完成回复可一键复制原始 Markdown 或下载，两个按钮都不盖住正文。 |
| 顺手修复 | 聊天栏在不同 `Chat` 间复用原生编辑节点；工作台/媒体目录按字符串拼接 file URL。 | 编辑器、选区、焦点和查找按会话隔离；目录 URL 正确编码空格、`#` 等保留字符。 |

## 证据与复验入口

- **Orca 实机**：空闲 Bot 私聊从空稿到有稿，切换到另一对话再返回，确认多行草稿隔离；未向 Orca 发消息。安装资源位于 `Contents/Resources/app.asar.unpacked/out/`。侧栏依据 `shared/sidebar-list/sidebar-reveal-target.js`、`shared/bots/bot-sidebar-tree.js`、`shared/sidebar-bots-height.js`；详情依据 renderer 的 `BotPanelHeader`、`BotSettingsView`、`BotActivityPanel`；阅读区依据 renderer 的 `components.native-chat.find.label`、`copyMessage.copy` 和 `jumpToLatest`。由资源核实的能力不冒充实机交互结果。
- **Sable macOS 窗口**：从本次源码编译测试环境客户端；通过窗口无障碍树和截图确认 `⌘F` 聚焦本栏查找、侧栏打开 Chief、空态「查看 Bot 资料」进入对应私聊的职责和运行记录入口。窗口未调用付费模型。
- **交互回归**：侧栏用例见 `internal/app/ui_sidebar_alignment_test.go`；职责编辑与上下文见 `internal/app/ui_bot_session_settings_test.go`、`internal/chat/chat_bot_details_test.go`；排队/断连见 `internal/chat/chat_composer_test.go`；群聊点名、多行投递和重开见 `internal/app/ui_team_messages_test.go`；消息操作、窄栏和查找见 `internal/chat/chat_message_actions_test.go`、`internal/chat/chat_transcript_find_test.go`。新增 UI 行为按 `-count=5` 验证。Bot 停止/恢复、断连与队列交接另有 `-race` 验证。
- **端到端**：`scripts/e2e.sh` 的 19 条登记流程通过。`TestPiSDKChatUI` 使用编译后的 sidecar、真实 Pi SDK 与回环模型，重新打开持久化只读历史后先查找、再显式继续会话；群聊投递跑真实 sidecar。新增的 Bot 排队/停止/恢复流程用真实团队 Host 和 SQLite、测试传输，故不计作真实模型运行。

最终工作区通过 `go test -count=1 ./internal/...`（80 个包，1,511 项通过）、`go build ./...`、`go vet ./internal/...` 和 `git diff --check`。侧栏回归在 `880 × 580` 的窗口放入 3 个 Bot 和多条会话，验证无需滚动即可分别打开 Bot 和最近会话。进入「文件」等工作台页面后，侧栏会展开对应分区并标记当前页。

## 主会话附件复查

本机 Orca 渲染资源 `use-new-tab-agent-menu-rows-DtrsDTzN.js` 中，图片附件有独立的移除按钮和键盘焦点样式。Sable 在输入卡内展示可逐项移除的图文卡片，补上每项大小、每条消息的数量与字节额度。选择、拖放和粘贴共用读取检查。每条最多 8 项、合计 2 MiB，单个文本文件最多 256 KiB。预览仅保留缩略图，发送时使用原图。

复查发现两个影响发送的问题。首次加入附件会更换原生编辑器的父节点，导致光标位置丢失，现已固定编辑器身份。Pi SDK 的纯文本模型可能忽略图片，会话创建时现会返回实际模型的图片输入能力，含图草稿在发送和排队前即可得到提示。`TestPiSDKChatUI` 通过编译后的 sidecar 验证，拖入的 PNG 和文本均到达本地视觉模型，纯文本会话保留草稿，移除图片后可继续发送。交互状态与配额见[输入区组件文档](components/business/promptbar.md)。

### 点开草稿和已发送的附件

本机 Orca 1.4.278 的 `use-new-tab-agent-menu-rows-C9OdZh_I.js` 将图片草稿的 `View image` 和 `Remove attachment` 接到独立按钮。点击缩略图会打开有标题的图片查看器。消息 Markdown 渲染器 `NativeChatMarkdown-CIq1-LLM.js` 中的图片也有带名称的 `View image` 操作。文本预览还提供文件大小、复制内容与保存操作。这些观察来自已安装的渲染代码。

Sable 原先只能从草稿卡移除文件，发送后卡片仅供辨认。现在两处共用原生预览按钮；查看已读取的文件快照，即使源文件已被移走也可阅读。图片在打开时从已校验的原始数据生成较大预览，关闭后释放弹窗引用。文本可在弹窗内复制全文。实时回显会匹配带文本附件的完整请求，已发送卡片保留在原来的用户消息中。macOS 测试窗口已验证粘贴 PNG、打开大图、点击关闭和移除；键盘焦点归还及只读历史回放由 MyGo 交互测试覆盖。

## 会话引用与模型参数复查

本机 Orca 的编辑器为 Bot 引用生成带 `data-native-chat-bot-mention` 的不可编辑内联节点。Sable 使用 MyGo `richtext.Attachment` 在原句保留一个可选择、可删除、可撤销的对象。普通聊天把引用展开为提示词中的 `@名字`，群聊则通过独立收件人区块保存实际接收消息的成员。`TestPiSDKChatUI` 在回环服务端检查同一条请求的 `请 @bot …`、拖入的文本和 PNG。

对话左上角的模型菜单按当前模型和渠道提供思考强度及服务速度。交互验证覆盖 360 和 880 DIP 的明暗主题布局；服务档位通过真实 Pi SDK 与本地模拟服务验证请求参数。具体档位和适用范围见[会话模型选择器](components/business/model-selector.md)。

## 长列表侧栏与设置首帧（2026-11-28）

本机 Orca 1.4.278 的 `out/shared/sidebar-bots-height.js` 按内容分配 Bot 区高度，默认上限约为可用空间的 40%。Sable 将置顶和团队 Bot 放入独立滚动区，主导航与账户入口固定，最近对话、群聊及工作台共享余下空间。`TestLongBotListLeavesSessionVisibleAndRevealsSearchMatch` 在最小窗口增加 50 个 Bot，其中 25 个置顶，通过点击最近对话和键盘搜索末尾 Bot 验证切换及选中行的位置。

`BenchmarkOpenGeneralSettings` 在 M1 Max、1180×780 的 MyGo Tester 中测量通用设置首帧的构建、布局和绘制。每轮 15 次，三轮中位数从 11.31 ms 降至 7.18 ms。明暗基础色及 sRGB 亮度表在启动时计算一次。在临时 HOME 的 macOS 测试窗口实际读取登录项状态，首次开窗计数为 1，切换两个标签并再次绘制后仍为 1，关闭并重开后为 2。原生窗口验收观察了首次打开与重新打开，毫秒数来自 Tester 基准。

## 项目记忆与会话命名

`TestProjectMemoryFromChat` 从普通项目会话发送决定和更正，通过实际 Pi SDK 与本机回环模型验证工具写入。新会话能读取同一项目的最新记忆，其他项目独立。通用设置中的「随对话更新项目记忆」默认开启，可单独保存为关闭；记忆页可以查看和编辑写入内容。

普通会话成功回答后，Pi 用本轮实际回答的模型发送独立、无工具的标题请求。有效标题写入原生会话元数据，侧栏与会话页随后刷新。已有名称优先，失败可在后续成功回合重试。`TestPiSDKChatUI` 覆盖延迟返回及新进程读取，SDK 测试覆盖重叠请求和命名期间的手动修改。

## 对齐边界

查找按**命中的消息段**而非每个字符位置计数；不下载旧页，不读取工具参数或附件内容。草稿与队列隔离在当前进程内，未提供退出应用后的草稿恢复。Orca 的跨主机活动聚合与听写不是本轮 Sable 能力；未添加不能工作的入口。没有做 Windows/Linux 实机验收或逐像素复刻。原生状态矩阵见[侧栏](components/business/sidebarnav.md)、[输入](components/business/promptbar.md)、[队列](components/business/messagequeue.md)、[阅读和查找](components/business/conversation-transcript.md)。
