# 会话、提醒、浏览器与 Computer Use 实施记录

## 已批准目标（2026-11-12）

本文件是本轮跨会话续做入口，不替代 `docs/ds-bot-alignment.md` 的设计约束。

- 随时切换会话，原任务后台继续；保留各会话草稿、附件、输出、滚动位置、审批和提问。项目切换、收起并排视图不关闭运行会话。
- 历史覆盖所有已登记项目，默认当前项目；标题／正文搜索、分页、活动／归档筛选、只读查看、恢复继续。阅读历史不初始化模型。不自动导入 Proma 数据。
- 归档仅隐藏，持久化但不删除或重写 SDK JSONL。运行中可归档，后台任务入口仍可找到；完成不解归档，查看不解归档，显式恢复或继续发送才解归档。删除为独立操作。本批不做自动归档。
- 前台／后台成功和失败都播放一次对应声音；手动停止、历史回放、重试中及工具阶段结束不响。总开关、成功／失败开关、音量、试听，默认开启；音频故障不影响执行。
- 浏览器采用独立受控 Chrome 窗口，保留 MyGo 原生 UI 与锁定版本。补完整 Agent 浏览器操作与用户共享页面，不要求内嵌 WebView。
- Computer Use 同时覆盖 macOS 和 Windows：显示器／窗口选择、截图、点击／双击／右键、输入、快捷键、拖拽、滚动；会话授权、权限引导、可见控制状态及紧急停止。Linux 暂不支持。
- Pi Agent 编排仍在 sidecar；Go 只管理产品生命周期、UI、浏览器与系统执行能力。

参考本机 Proma `4e96c5e859302c4a34618d45db352b29a7ebeb28`。源码确认了归档、完整浏览器工具面与完成通知；未找到 Computer Use 实现。声音按用户选择覆盖成功和失败，不照搬 Proma 仅成功提示的策略。

## 实施顺序与验收边界

| 阶段 | 必须交付 | 当前状态 |
|---|---|---|
| 1 后台会话基础 | 应用级会话管理器、单连接事件路由、运行实例复用、稳定 run ID、可靠终态与传输、视图切换不停止 | **已接入：应用管理器、后台切换、跨项目缓存、并排视图生命周期与运行终态；继续随后续能力回归** |
| 2 历史与归档 | 全项目历史／搜索／分页、无模型读取、归档与恢复入口、后台运行入口 | **已实现：全项目搜索、分页只读历史、归档/恢复、后台入口；真实 macOS 窗口已检查** |
| 3 完成声音 | 应用级终态去重、MyGo audio、成功／失败声音与设置 | **已实现：成功/失败原生声音、设置与试听；策略/UI 测试通过** |
| 4 原生调用通道 | 现有 WS 的反向请求、启动令牌、能力协商、会话／运行归属、超时取消 | **已实现：协议 v2、Bearer 握手、反向 RPC、默认关闭的能力协商及运行归属；真实 Go/Bun 往返与取消验证通过** |
| 5 浏览器 | 下面定义的完整操作集与 UI、会话标签归属、用户和 Agent 活动标签分离、取消、Windows 浏览器查找 | **进行中：App/Agent 已共享 Service，25 个工具、隔离下载、异步原生 UI 与真实 SDK 集成已接入；iframe 已接入并验证，完整双平台窗口验收待完成** |
| 6 Computer Use | macOS／Windows 原生后端、授权、多屏坐标、控制锁、停止与实机验证 | **进行中：macOS/Windows 后端、会话授权面板、独立停止 HUD/快捷键与 10 个 Agent 工具已接入；模拟桌面、UI 和 SDK 测试通过，实机权限/输入及双平台验收未完成** |

### 浏览器最终范围

导航、前进／后退／刷新；标签管理；observe/find/wait；点击、填表、按键、悬停、拖拽、滚动、选择；提取、截图、上传／下载；受审批脚本；本地 HTML 预览；present 交付。页面代际使旧元素引用失效。上传和预览复用项目／附加目录边界，下载到会话工作台。浏览器使用专用配置，不接管日常用户 Chrome。UI 显示缓存标签状态、截图预览和脱敏操作记录，不在渲染时同步查询 CDP。关闭 Agent 工作标签不得隐式操作别的标签。

### Computer Use 最终范围

macOS 原生屏幕捕获与 Quartz 输入，分别检测录屏和辅助功能授权。Windows 原生捕获／窗口 API／SendInput，处理 DPI、多屏负坐标及权限限制，不绕过 UAC 安全桌面。默认关闭，按会话授权，重启不保留授权。桌面全局单会话控制锁；占用时其他会话收到明确状态。始终可见控制者／目标／停止按钮，并注册全局紧急停止快捷键；停止时清空操作队列并释放键鼠。截图带尺寸、坐标变换与捕获标识；窗口／显示布局变化要求重新观察。

## 当前实现细节与续做入口

- 协议先 Go 后 TS：`Hello.capabilities`、`SessionRequest.reuseLive`、`PromptRequest.runId`、事件 `runId/replay/outcome`、会话归档字段、列表 `archive=active|archived|all` 和 `setSessionArchived`。
- `runtime/session-lifecycle.ts` 在 sidecar 按连接／项目保留实例，并发恢复 single-flight；拒绝重叠 prompt 与重复 run ID。只有 prompt settlement 发权威 session-end，取消优先于错误，SDK assistant 的 error stopReason 也能识别为失败。正常返回不再一概视为成功。
- `reuseLive=true` 已由应用级缓存使用。旧客户端缺省仍可在空闲恢复时获得回放，但复用原 Agent；运行中不重放。首次恢复回放显式标记 `replay=true`；`SessionResponse.replayEvents` 给出事件数量，UI 必须等独立事件队列排完回放才允许发送，防止 RPC 响应先到时混入新一轮消息。
- `runtime/session-metadata.ts` 将归档状态写入会话目录内按项目路径哈希区分的 side file，避免 SDK 目录编码碰撞；串行合并、临时文件加原子替换，损坏数据报错不覆盖，拒绝元数据／容器符号链接。不移动 JSONL。发送之前完成解归档写入，失败不启动推理。
- Go `internal/pi/event_queue.go` 将事件交付与 socket 响应处理分离，不再满 4096 条就驱逐旧事件；网络断开先排空已收到事件，应用主动退出释放 pump。当前是内存 FIFO，应用管理器已统一消费；历史阅读分页，SDK 恢复仍按完整事件流回放。
- `internal/chat/manager.go` 已统一持有连接和稳定会话模型，先注册 ID 再调用 create；按会话/run ID 路由，切换保留草稿、附件、滚动状态、审批、提问和输出。`internal/app/session_manager.go` 切换的是展示资源，项目切换/收起并排不关闭任务；同一模型不会同时渲染到两个 pane。自动化创建独立后台会话。断连保留输出并标记 interrupted，不重跑。
- `AbortRequest.runId` 在 Go/TS 同步；提前取消保留 run ID，迟到 prompt 不会启动；旧 run 的延迟 abort 不会停止新一轮。终态按 run ID 去重。
- `rpc/history.ts` 使用 SDK SessionManager 的只读文件接口，不初始化模型或 Agent。`searchSessions` 接收已登记项目范围、标题/正文 query、归档筛选和分页；`readSession` 返回每页最多 100 条消息及 replay events，携带文件 revision，翻页时文件变化要求重新加载。工具结果跨页仍附到原调用；兼容 SDK 用户消息 string content。
- 历史 UI 在侧栏搜索入口，默认当前项目/活动会话；可切换全部项目和已归档，搜索需 Enter 或点击搜索。记录先只读打开，后续分页按需读取；点击继续才恢复 Agent。恢复失败保留可读历史；重发/压缩/模型切换在只读时不可用。已经活跃的缓存会话直接切回原模型。
- 右键会话可归档（隐藏）或恢复；运行中允许归档，后台入口仍可找到。查看归档记录不恢复、不生成活动占位。删除保持独立，运行中的目标先停止。长标题预览限制到 200 字符，避免整篇消息进入 AX/tooltip。
- `internal/notification` 使用 MyGo audio 合成两种轻提示音，成功上行、失败下行；应用管理器只发一次终态，声音层只接收 succeeded/failed。设置位于通用→任务提醒：总开关、两类开关、音量和独立试听；默认开启，显式静音可持久化。取消、断连、回放、工具阶段及重试不响；音频错误不进入任务状态。
- 阶段 4 使用协议 v2（握手变更不向旧客户端降级）：每次启动生成随机令牌，仅通过子进程环境传递；WS 仅绑定 loopback、恒定时间比较 Bearer，拒绝浏览器 Origin；令牌不写 URL/READY/日志，并在 SDK 初始化前移除环境变量。反向 ID 为递增 `native:<n>`，不与数字正向 ID 混用。
- `internal/pi/native.go` 从主进程已创建的会话复制项目/附加目录与只读状态，绑定当前 run ID；拒绝错误归属、过期/重复请求、计划模式和未启用能力。反向操作离开 socket reader 执行，限并发、限超时；工具取消、run 终态、能力撤销与断连均取消后端。后端仍须在各副作用前检查 context 并释放键鼠，不能把 transport 超时当作操作已停止。
- `native/bridge.ts` 与 lifecycle 的会话闭包绑定会话/run/项目，不允许模型提供这些归属值。权限/提问/停止/关闭路由均验证连接归属；字符串 `"false"` 不可作为允许审批。factory 的 ID 冲突拒绝替换既有实例。`importSession` 经检查只写 SDK 历史文件，实际打开仍通过 live registry；导入项目根已统一规范化。
- App 现在在创建 SDK 会话前宣告 browser/computer 并绑定各自 host Service；computer 仍默认无授权。下一步完成浏览器完整窗口验收及 Computer Use 双平台实测。macOS/Windows 桌面权限、多屏及紧急停止实机验收均未完成。

## 验证要求

- 会话：两个任务并发，反复切换会话／项目／历史／并排，不串消息、不丢输出、不重复 Agent，独立草稿、审批与提问保留，终态去重。归档运行会话、恢复、重启、跨项目与损坏文件场景。
- 声音：成功、失败、取消、重试、重复／过期终态、断连、历史回放；两个视图只能响一次。
- 浏览器：本地测试站验证表单、多标签、失效引用、上传下载、预览和取消，不依赖公网时序。
- 桌面：macOS 和 Windows **实机**验证权限、多屏／缩放、中文输入、窗口变化、控制竞争与紧急停止。交叉编译不等于 Windows 验收。
- `go test ./internal/...`、新增 UI 测试 `-count=5`、`go build ./...`；sidecar typecheck/test/build；保留聊天性能门槛，明暗主题和真实窗口检查。
- 保留工作区开始前已有修改，不替用户提交／发布；逐阶段更新实际证据，全部六阶段与双平台验收通过前不得标记目标完成。

## 2026-11-12 第一批验证证据

- `go test -p 1 ./internal/... -count=1`：18 个有测试的包通过，包含现有聊天帧预算与真实 sidecar RPC。
- `go build ./...`、`go vet ./internal/pi ./internal/protocol`、`git diff --check` 通过。
- `go test -race ./internal/pi -run 'TestTransportReplay|TestEventQueue' -count=1` 通过：真实 WebSocket 发送 12,000 条事件，消费方等待 RPC 返回后才读取，严格验证顺序与数量；另覆盖断连排空和无人消费时主动退出。
- `TestSessionArchiveAndRunIdentityRoundTrip` 通过：隔离 HOME、编译 sidecar、真实 WebSocket、能力握手、归档 RPC、复用会话、run ID 透传及重复 ID 拒绝，不调用付费模型。
- sidecar `bun run typecheck` 通过；完整 `bun test src`：**305 pass / 0 fail / 46 files**。新增覆盖并发复用、连接／项目归属、运行中归档、取消、SDK 错误 stopReason、重试后成功、回放标识、元数据并发合并／重开／损坏／目录编码碰撞／符号链接。
- sidecar `bun run build` 已重建本机可执行文件（Pi SDK 0.85.1）；随后完整 `go test ./internal/pi -count=1` 验证最新二进制。
- 本批没有改 UI，未宣称用户可在运行中切换，也未进行声音或桌面控制实机验收。所有目标保持进行中。

## 2026-11-12 第二批验证证据

- 应用会话管理器测试覆盖提前回放、缓存复用、后台审批与草稿、关闭 pane 不停止、过期/重复终态、提前取消、断连重连不重跑，以及 RPC 响应早于历史事件时禁止发送。
- 历史测试覆盖跨项目正文检索、活动/归档筛选、列表分页、消息分页与跨页工具结果、文件 revision 变化、错误项目拒绝、只读期间文件与归档不变；Go 覆盖不创建 Agent、继续后权威回放、失败保留已读记录、归档运行任务不取消。
- 声音测试注入音频出口，验证成功/失败策略、关闭/静音/分项开关、取消/中断静默、试听、设置重开及音频错误隔离。MyGo 原生音频不在单元测试中实际播放。
- 隔离 HOME 的 `Pilot Session QA`（echo 后端，无付费模型、无真实用户会话）在 macOS 实际窗口确认独立草稿、历史只读入口、任务提醒控件、归档隐藏、已归档筛选、正文关键词检索和显式恢复；已触发两类试听且没有可见错误。没有声学回采，不把它写成听感/设备兼容性验收；echo 不模拟 Pi 的完整恢复推理。
- 本批首轮 `go test -p 1 ./internal/... -count=1` 全部通过（19 个有测试包）；`go build ./...`、`go vet ./internal/chat ./internal/pi ./internal/notification`、`git diff --check` 通过。
- sidecar `bun run typecheck`、完整 `bun test src`（310 pass / 0 fail / 47 files）、`bun run build` 通过；补充回放数量断言后生命周期/历史 9 项定向测试通过。
- 会话/历史管理器定向 `-race` 通过；新增 `TestUIManagedSessionSwitchDuringRunAndNewConversation`、`TestUIHistoryReadMoreContinueAndProjectFilter`、`TestUICompletionSoundSettingsAndAudition` 均 `-count=5` 通过。
- 工作区同时发生了自动化设置页改动：后续全量检查的 `internal/app` 曾出现 `TestAutoFormSegments`、`TestFunctionalAuditAgentFormAndBottomReachable`、`TestSettingsScheduleControlsStayInsideCard` 失败（旧测试按默认展开表单找控件）。本轮新增声音 UI `-count=5` 仍通过；未回退这些并行改动。相关测试入口随后更新，3 个用例加声音 UI 的定向复核全部通过，当前 `go build ./...` 与 `git diff --check` 也再次通过。
- 阶段 4–6 尚未完成，整体目标保持 active。未提交、未发布；未改动真实用户会话数据。

## 2026-11-12 第三批验证证据（持续更新）

- 原生通道：`go test -race ./internal/pi -run 'TestNative|TestTransportReplay|TestEventQueue' -count=1 -v` 通过，确认 `TestNativeCrossLanguageRoundTripAndAbort` 实际执行（未跳过 Bun fixture）。覆盖真实 Bearer 握手、Go→Bun→Go 往返、并行正向 RPC/事件、取消与晚到结果、只读/错误归属拒绝、断连/终态/撤销取消和子进程回收。
- sidecar typecheck 与原生/权限/提问/lifecycle 定向测试 **32 pass / 0 fail / 6 files** 通过。此前全量测试曾受并行规划工具/UI 改动影响，完整回归结果须以本节后续记录为准。
- CDP 修正可见窗口错误继承 headless；使用私有临时配置，保留正常 Chrome 安全默认值；查找增加 Windows 用户/Program Files 安装路径。导航不再自动 BringToFront；只有 present/显式激活才切到前台。启动、标签创建及每标签操作支持取消，创建中标签计入上限，浏览器关闭不持锁等待 CDP。
- 新增 `internal/cdp/operations.go` 与隔离世界 `world.js`：导航/历史/刷新、观察/查找/等待、点击/双击/右键/悬停/拖拽、中文填表/按键/选择/滚动、提取/截图/上传与底层脚本接口。脚本的审批、上传根边界由待接入 host/sidecar 层实施；这些底层接口尚未对 Agent 开放。当前 DOM 观察以顶层文档及开放 shadow roots 为主，跨 iframe 操作仍待补齐。
- 元素引用放在单独 CDP isolated world，用系统唯一 execution context ID 调用；页面脚本无法替换引用表。跨标签、导航/刷新和已移除节点的引用拒绝，点击前检查可见/遮挡/禁用状态；每标签队列取消后不继续执行，鼠标按下后的错误路径兜底释放。
- `go test -race ./internal/cdp -count=1` 通过。浏览器测试改用本地 HTTP fixture，不再访问 example.com；覆盖中文/emoji 表单、真实点击与双击、选择/按键、上传、截图、前后退/刷新、引用隔离、等待取消、取消后仍可操作及并发标签上限。macOS 可见共享窗口与 Windows 实机尚未验收。
- `internal/browser.Service` 统一懒启动、按会话串行执行、标签所有权与独立 Agent 活动标签；关闭后保留失效选择，不自动改选。`tabs/select_tab` 不激活用户窗口，`present` 才激活。脱敏操作记录仅留会话/标签/动作/成败/时间，不存脚本、输入、页面文本、URL 或原始错误。
- 文件边界：上传以 host scope 项目/附加目录校验，`os.Root` 读入临时副本后交给 Chrome，操作结束删除；本地预览只绑定 127.0.0.1，随机 URL 前缀、Host 检查、无目录列表，每个资源重新验证授权根并拒绝隐藏文件；标签关闭/预览替换/service 关闭会释放 HTTP 服务。截图以 root-relative 文件 API 写入工作台并加完整会话哈希目录，拒绝逃逸符号链接。
- `go test -race ./internal/browser -count=1 -v` 通过：跨会话拒绝、只读拒绝、已关闭目标不替换、预览/截图/服务关闭、上传副本与清理、项目/附加目录与符号链接、预览 Host 约束、工作台符号链接越界不写文件。
- `runtime/browser-tools.ts` 通过 `SessionServices.native` 注入 24 个结构化工具，只在 host 宣告 browser 且非计划模式时安装；子委派不继承。截图以 SDK image content 返回，不把 base64 放进文字。`browser_script` 加入既有 SDK PermissionGate；停止后拒绝迟到调用。无人值守自动化暂拒绝这组工具，待 host 实施站点授权，不能仅凭工具名白名单放行。
- `TestBrowserRenderUsesCachedMetadata` 与既有浏览器 UI 用例 `-count=5` 通过；生产渲染不再同步查询标题/URL。当前 UI 启动、标签创建/关闭仍有旧路径，App 与 Service 单例还需统一，不能宣称共享窗口 UI 已完成。
- 本批全量 sidecar 在加入工具组前为 **348 pass / 0 fail / 53 files**；Go 全量检查仅 `TestFunctionalAuditAgentFormAndBottomReachable` 因并行技能页改动找不到旧 `skill-source` 控件失败，其他包通过。未改动那组并行 UI/断言。新增工具组后 typecheck 和原生/浏览器工具定向 **8 pass / 0 fail** 通过。
- 工具组加入后的全量 sidecar：**352 pass / 0 fail / 54 files**；typecheck/build 通过（构建时显式把 `~/.bun/bin` 加入 PATH，修复 shell 找不到 bun 的环境问题）。`go test -race ./internal/browser ./internal/cdp -count=1` 再次通过；Windows amd64 的 browser 包测试二进制交叉编译通过，这不代表 Windows 实机验收。
- 最新 `go build ./...` 与 `git diff --check` 通过。并行技能页文件补齐后，全量 `go test -p 1 ./internal/... -count=1` 只在 `TestSkillsNewValidationCancelAndBusy` 的 `missing name validation` 断言失败；包括新增 browser 在内的其他所有包通过。未重试该 UI 失败，也未覆写正在编辑的技能页。

## 2026-11-12 第四批验证证据（持续更新）

- App 与 Agent 已统一使用 `browser.Service`，管理器在创建 SDK 会话前配置 native handler。浏览器控件异步执行，可停止；关闭目标后不自动选择其他标签，结果按操作序号丢弃过期返回。界面提供导航/历史/刷新、提取、截图预览、下载地址、会话归属和脱敏记录。
- 下载采用浏览器全局串行租约，默认拒绝自发下载；仅显式 URL/ref 下载临时放行到独立隔离目录，校验来源 frame 和 GUID 后写会话工作台。上限 128MiB；取消会停止尚未形成 GUID 的页面请求，并取消已开始下载。不把浏览器全局下载目录指向某个会话。
- `TestBrowserRealSDKTransportAndChrome` 使用真实 Pi SDK、Go/Bun 原生通道与本地 Chrome，验证预览、观察、中文填表、脚本审批拒绝不触达 host、允许后执行及截图落盘。修复工具失败返回值不产生 SDK error 事件的问题，改为抛出异常。
- 下载/跨标签拒绝、浏览器与 Service `-race`、ConfigureClient 顺序/失败路径测试通过。新浏览器 UI `-race -count=5` 通过，修复关闭标签时两次读取 activeTab 导致的空指针竞态。
- 系统环境一度导致工作区文件读取阻塞，同时可见 Chrome 启动超时；未认定两者因果，也未更改系统权限。用户自行处理身份验证弹窗后，文件读取恢复。随后 `go test ./internal/...` 全部通过。
- 恢复后的隔离 `Pilot Browser QA` 实际窗口中，新建受控 Chrome、导航本地 HTTP 页面和截图预览成功；截图保存到该隔离会话工作台。仍需完成多标签用户操作、iframe、明暗主题与 Windows 实机验收。

### 阶段 5 后续入口

1. iframe 已接入；继续完整窗口验收。元素坐标支持嵌套/缩放/边框；旋转或透视 frame 会明确报错，避免错误点击。
2. macOS 可见窗口完整验证用户活动标签与 Agent 选择、手动导航/关闭、预览/下载/上传；再做 Windows 浏览器实机测试。
3. 阶段 6 原生桌面后端及授权、全局控制锁、紧急停止、多屏/DPI 与双平台实机验证。全部完成前不标记整体目标完成。

## 2026-11-12 第五批验证证据（持续更新）

- Go/TS 协议同步增加 frameId、观察结果的 frames 和元素所属 frame。只从当前标签的 frame tree 与 Chrome 权威父 frame 信息发现跨站目标，再验证 owner DOM 节点；不按 URL 猜归属，不关闭站点隔离。
- 同源/跨站/嵌套 frame 使用各自隔离 world，输入送往所属 CDP target；沿父 frame 检查遮挡、边框和缩放。实际指针到达目标后才按下。frame 导航、进程切换、移除和错误标签引用均被拒绝。
- `TestBrowserSameAndCrossSiteFrames` 验证真实 OOPIF 存在，中文键入、缩放点击、上传、隔离下载、遮挡拒绝、跨标签限制及跨进程导航后旧引用失效。坐标/路由回归修复后五次通过；补齐文件与失效场景后 CDP `-race` 通过。
- SDK 集成测试同步验证 frame 列表、frameId 透传、跨文档输入/点击/提取，仍使用真实 SDK/native transport/Chrome，未调用付费模型。
- SDK 集成测试一度稳定卡在 Chrome 启动；真实进程采样确认在 `SecItemAdd → defaultKeychainUI → AuthorizationCopyRights` 等待系统认证。只给无界面、临时配置的测试 Chrome 添加 `use-mock-keychain`，用户可见 Chrome 保持正常凭据存储。修复后 `go test -race ./internal/browser ./internal/cdp -count=1` 全过（5.4s/13.0s）；没有增加超时或掩盖失败。
- 新一轮 `go test ./internal/...` 全过，`go build ./...`、sidecar typecheck/build 通过，完整 `bun test src` **353 pass / 0 fail / 54 files**。
- Computer Use host 契约已新增：默认无授权、仅原生 UI 可授权目标、全局单会话/run 控制租约、截图一次性引用、负坐标/缩放转换、焦点/布局验证、停止取消运行和排队动作、清理失败时拒绝新控制者。`go test -race ./internal/computer -count=1` 通过。尚无平台原生实现、UI、sidecar 工具或实机验收；computer 能力仍未宣告。


## 2026-11-12 第六批验证证据（持续更新）

- macOS 原生后端已实现：现代系统使用 ScreenCaptureKit，macOS 13 使用其可用的旧截图 API；Quartz 输入，录屏/辅助功能分别检查。捕获前后验证窗口、显示布局；每次输入检查坐标、焦点和持有键鼠，取消路径释放自身注入的输入。
- Windows 原生后端已实现：显示器、窗口/DPI/生命周期身份、SendInput、Unicode、负坐标多屏转换。PrintWindow 在可超时终止的独立子进程中执行，避免目标窗口无响应卡住主进程；窗口截图不退化成其他窗口遮挡后的桌面裁剪。Unicode 按键和按钮释放覆盖错误路径，紧急 mouse-up 不依赖旧显示坐标。Windows amd64 交叉编译通过，**尚无 Windows 实机证据**。
- App 已接入电脑控制页：权限检查、目标选择、仅预览、授权当前会话、撤销、全局停止。授权不持久化，历史/规划模式拒绝；同时只有一个会话/run 控制桌面。独立无父窗口 Panel 提供控制者、目标、停止按钮；macOS 注册 Cmd+Shift+Escape，Windows 使用 Ctrl+Shift+F8 保留系统任务管理器快捷键；未注册成功不能授权。主窗口隐藏后停止面板仍独立存在；断连、任务结束、退出接入清理。
- 新增 computer 工具组 10 个工具；模型不能选择目标或授予自身权限。截图以图片内容返回，观察 ID 每次输入后失效。无人值守自动化即使把 computer_* 放进工具白名单也不能调用。
- `TestUIComputerPreviewGrantSwitchAndStop` 与 `TestUIComputerHistoryCannotGrant` 在 `-race -count=5` 通过，覆盖预览不授权、会话切换不转移控制权、全局停止与历史拒绝。`TestComputerRealSDKTransportGrantObserveInputAndStop` 用真实 Pi SDK/native transport 及模拟桌面验证默认拒绝、截图→一次性引用→点击→撤销；不注入真实系统输入、不调用付费模型。
- 停止会使尚未完成的授权检查失效；HUD 未准备完成时不返回截图或执行输入。新增并发回归通过。输入错误的释放清理在同一全局操作锁内完成；普通失效截图可立即重新观察，释放失败则保持拒绝控制状态直到明确重试停止。
- 全量 Go 回归曾因新增异步错误清理使旧截图测试的下一次观察遇到短暂 stopping 而失败；已改为操作锁内同步清理，computer `-race` 包通过，等待最终全量复核。sidecar computer/automation 定向测试 5 pass，typecheck、Go build 通过。
- 已构建隔离应用 `Pilot Computer QA`（独立 HOME/项目、离线 SDK provider），实际 macOS 窗口确认电脑控制入口、权限缺失时授权禁用、停止快捷键注册成功。系统设置出现身份验证框，已请求用户自行处理并决定是否开启测试应用录屏/辅助功能；未代替用户确认身份或批准权限。真实截图/输入/紧急停止暂待该权限步骤，Windows 环境亦已询问用户。

- 后续发现并修复 Chrome 被外部关闭后的缓存状态：连接断开会关闭托管对象、移除活动 UI 标签；只有显式“新标签”才重新启动，旧 ID 不复用。页面导航/加载事件触发后台标题刷新，不在渲染线程调用 CDP。`TestExternalBrowserCloseAndUserNavigationMetadata` 与 `TestExplicitNewRestartsClosedBrowserWithoutRetargetingOldIDs` 通过；完整 browser/CDP `-race` 再次通过。
- 电脑控制目标列表限制高度，授权行支持窄窗口换行；新增多目标滚动、最小窗口授权入口及 HUD 停止交互测试。三组新 UI 测试 `-race -count=5` 通过，并人工检查明暗主题截图；这些是模拟桌面渲染证据，不替代原生权限/输入验收。
- 最新完整 Go 测试、Go build、相关包 vet、sidecar typecheck/build 通过；完整 sidecar **356 pass / 0 fail / 55 files**。最后新增会话删除撤销回调和输入释放失败回归后，全量 Go 测试、相关包 vet 和 Windows computer 交叉编译再次通过。
- 当前外部依赖：用户处理测试应用的录屏/辅助功能权限；Windows 实机或远程测试环境。隔离可见 Chrome 再次在调试端点启动阶段超时，尚未完成本轮所有可见窗口步骤；没有放宽浏览器安全选项。整体目标仍未完成，未提交或发布。

- 原生打包发现 `mygo.json` 重复显式列出 `resources/default-skills` 与 `resources/skill-provenance.md`；固定版本 MyGo 会自动包含整个 `resources/`，重复列表导致同目标路径冲突。只移除这两条冗余配置，保留技能文件及其自动打包行为，未更改框架版本。

- 正式 `go tool mygo build` 已通过编译、签名和 DMG 创建，最终因未配置 `mygo-update.key` 无法生成更新签名。未生成或替换正式密钥、未更改正式更新配置；在独立源码副本去除更新配置后，成功生成本地 macOS arm64 预览 `.app`/DMG：`build/preview/darwin-arm64/`，包含 sidecar、default-skills 和 skill-provenance。该预览包未发布、未启动操作真实用户数据。
