# W2 团队持久层与运行边界（2026-11-12）

状态：W2 运行与持久层已实现，包括 Store/repository、Host、App 生命周期、进程独占、scope 隔离、持久结果/SDK 引用补账、人工处置与新 Run 恢复、升级备份和可续做的恢复安装。W3 已通过阶段验收；当前 Store 为 v8，W4 已接入群配置、显式 @/默认 Admin 路由、持久消息与投递、Goal 阶段闭环、群内 Handoff 及 Bot 自动化。下一入口为 W5 零工具侧边问答与能力/usage 账本。此文承接 [W1–W5 实施计划](ds-bot-alignment.md#五阶段开发计划)，不是全部团队协作功能完成报告。验证只使用临时数据库与本机 HTTP fixture，未迁移用户数据。

## 现有能力与实际缺口

| 边界 | 当前实现 | 持续约束 |
|---|---|---|
| 本机鉴权 | 协议 v2；`pi/transport.go` 带 Bearer；`sidecar/src/main.ts` 仅监听 loopback，比较启动 token，拒绝 Origin；关闭连接撤销审批并关闭其会话 | 复用，不新造登录或静态共享密码。团队身份必须由 Go repository 解析，不能相信模型传入的 Bot/角色 |
| 请求与 Run | 产品 request ID/规范化载荷摘要在事务内去重；sidecar 接受记录跨进程保留，提供结果查询 | JSON-RPC ID 不是跨重启请求键。不同载荷/context/恢复来源复用产品请求键必须拒绝 |
| 单消费者 | 数据库 context 唯一活跃 Run；提交后派发，manager 唯一读取循环持久化终态 | Go 只编排产品，不增加第二个 SDK follow-up 消费者 |
| 旧结果隔离 | client/session/Run 过滤、连接专属 Host、持久代次/连续事件与消息归属；重复补账无副作用 | Replay 不代表实时完成；旧 Host 关闭后不能写迟到结果 |
| 会话归属 | scoped SDK/记忆/规划目录；历史读取/搜索/归档/删除按同一 scope 处理 | 同 Bot 的不同对话必须用不同 context；Host 从 repository 解析身份，W3/W4 UI 不得自报路径或身份 |
| 恢复 | 重连补账；Main 可人工结束未知任务；显式新 Run 记录 resume_of；恢复安装保留原库并可续做 | interrupted/abandoned 不表示外部副作用已停止，禁止自动重放；W5 仍需原生跨平台及断电验收 |

`Event.requestId` 当前用于权限请求配对，不得复用为产品幂等键。`runId`、scope、结果查询和消息引用已在 Go/TS 对齐，不重复发明第二套 Run 标识。

后续 scope 批次已按 Go→TS 顺序增加可选 `SessionRequest.scope={teamId,botId,contextId}`；省略时沿用旧单聊目录。非空 scope 的 ID 仅允许 1–128 位字母、数字、下划线或短横线，缺字段/null/路径片段拒绝，不回退全局目录。sidecar 以规范项目路径和完整 scope 的摘要生成内部目录，不允许客户端提交存储路径。同目录不同 Bot/context/team 的 SDK transcript、记忆两层和规划数据隔离；live session 重用须匹配 scope，scoped 请求不覆盖全局旧委派模板。

当前 scope 是存储/会话归属边界，不代表 Private 已实现。list/search/read/archive/delete 的可选 scope 保留旧请求兼容；live 操作校验 scope/项目/连接，scoped 删除拒绝忙态，且保留独立 Run receipts。元数据的不同 Store 实例共用逐文件写队列，防止归档与实时发送互相覆盖。Go 客户端要求 `scoped-session-history` 能力，旧 sidecar 不得忽略 scope 后回退旧目录。Host 的历史/归档命令仅接受产品 context，由 repository 解析项目、Bot 和 SDK session；UI 入口在 W3/W5 接入。

## Schema 候选与验证入口

可执行候选：[team-schema.sql](../scripts/sqlite-poc/team-schema.sql)，行为验证：[team_schema_test.go](../scripts/sqlite-poc/team_schema_test.go)。继续使用 PoC 已锁定的 `modernc.org/sqlite v1.62.0`，未升级 MyGo。

正式版本由不可变 v1 [schema.sql](../internal/team/schema.sql)、v2 [migration_v2.sql](../internal/team/migration_v2.sql) 和 v3 [migration_v3.sql](../internal/team/migration_v3.sql) 组成，PoC 保留历史候选。`request_payload` 保留接受的载荷，按 JSON 对象规范化并保留数字精度；摘要识别冲突，正文不写进 audit。v2 增加 abandoned 及 run_resolutions；v3 增加 `bots.avatar_shape/avatar_color`，旧记录为空并回退到鲸鱼/主题强调色，升级前备份。形象属于有界展示配置，随 Bot 配置进行权限/版本校验和复制，Context 投影携带它，但不传入 Pi Agent 配置或改变 scope。敏感载荷保留/清理策略仍归 W5。

v4 [migration_v4.sql](../internal/team/migration_v4.sql) 增加群配置与成员表。Admin 为单一成员外键，延迟到提交时检查，允许一次事务转交 Admin 并移除旧成员。群必须对应 group 类型 conversation，身份不可更新；旧 direct 数据不自动变为群聊。

v5 [migration_v5.sql](../internal/team/migration_v5.sql) 增加不可变 `group_posts` 和 `group_deliveries`。用户消息、当时群 revision、目标名称/Context 与稳定请求键在同一事务提交；`pending → accepted + run_id` 与新 Run 的接受也在同一事务提交。accepted 永不退回 pending，实际执行结果从 Run 和 SDK 引用投影；队列状态不声称外部副作用已经完成。配置或发起者权限变化使未执行投递取消，保留原因，用户确认后以新消息发送。

`Open` 显式接收绝对路径，设置单连接、foreign_keys、busy timeout、FULL 和 immediate 事务。新库 0→1→2→3→4→5→6→7→8 同事务提交；既有旧版本在 `.backups` 下生成 0600 一致性快照之后才升级，失败保留升级前版本。表重建只在 Open 私有连接暂时关闭外键，提交前校验全部外键及必要结构/触发器，恢复外键后才返回 Store。拒绝较新版本、非应用库、结构缺损、损坏文件及未完成恢复标记，校验后启用 WAL。

`Backup` 先以 0600 独占创建空目标，再由 VACUUM INTO 输出完整快照并同步文件。`RestoreBackup` 是显式维护 API，必须先取得目标库独占锁；只接受无非空 WAL 的独立备份，以 immutable 只读检查源，避免 SQLite 读取时改写源 SHM。升级只发生在临时副本，随后重新物化独立安装快照。目标原数据库/WAL/SHM 字节先保存到 `.recovery/<id>/previous`，发布持久恢复标记后才替换。中断时 Open 拒绝目标，`ResumeRestore` 校验同一快照摘要并继续安装；完成才删除标记。正常启动不会自动恢复或覆盖数据库。恢复操作 UI 在后续数据管理中接入；Windows 目录同步及整机断电未验收。

Host 专用接口包括 `Bootstrap`、`RecordEvent`、`RecoverInterrupted`；这些不是 Agent 可调用工具。`AddBot`、`CreateContext` 和 `AcceptRun` 在事务内检查真实 Bot 归属/角色，Actor 必须由可信调用上下文提供，不能直接使用模型输入。单纯 Open 不改变任务；App 的 Service 先取得进程独占锁，再把前一进程的未确认任务标为 interrupted。它不声称旧外部副作用已停止，不自动重放。

| 表 | 权威与约束 |
|---|---|
| teams / workspaces | 团队及工作目录；团队内复合键禁止跨团队引用工作区 |
| bots | 团队内身份、Main/member、模型、说明和修订号；最后一个 Main 不可删除或降级。实际操作者权限仍须在 repository 命令内校验 |
| conversations / contexts | 对话与 `(team, conversation, bot)` 上下文；每个 context 独占 Pi session ID。群投递复用每群/每 Bot 的稳定 Context，独立于同 Bot 单聊 |
| group_posts / group_deliveries | 用户消息和目标清单为产品权威；稳定请求键对应每个目标的独立 Run。pending 可安全重启消费，accepted 只对账，不自动重放 |
| groups / group_members | 群名称、唯一 Admin、修订号与本团队成员；事务提交时 Admin 必须在册。成员变更不删除历史 Context |
| runs | 稳定请求键、载荷摘要、绑定代次、状态、恢复来源；身份字段不可修改；每个 context 最多一个未解决 Run |
| run_events | `(team, run, sequence)` 去重；代次通过复合外键对应 Run；事件写入前还须验证当前连接绑定 |
| message_ledger | 引用 SDK entry，不复制成第二份可编辑的会话正文；复合外键阻止把另一 Bot/context 的 Run 记入此消息 |
| audit | 事务内记录操作者、动作、对象和请求。生产层须裁剪敏感正文；候选 schema 本身不自动生成审计记录 |
| run_resolutions | Main 对未知结果的人工处置，保留请求键和理由；同请求重试无副作用，不同理由或操作者不能覆盖原处置 |

新建团队将 workspace、首个 Main 及审计一起提交；不暴露空团队作为已创建成功。W3 首批已实现 Bot repository 命令：校验 Main、乐观修订号、绝对工作目录及名称唯一性；每个 Bot 独立 workspace 行。复制只生成新成员身份与配置，不复制 context/记忆/历史，后续首次聊天再显式创建 context。删除只允许没有 context 的身份；有 context 后禁止改工作目录，有未解决 Run 后禁止改配置/删除。历史归属迁移必须显式确认映射，原 JSONL 保持可访问。

## Run 状态与恢复决策

`accepted → running → succeeded / failed / cancelled` 为常规路径；取消先进入 `cancelling`，等待 sidecar 权威终态，不把发送 abort 当成已停止。运行中断进入 `interrupted`，审批等需处理情况为 `needs_attention`。这两种未解决状态继续占用 context 的唯一消费者位置，直到对账或明确处置。

重连先核对 `(scope, session, run, generation)` 和已入账序号；有确定终态则原子补齐事件、消息引用和终态。无法确定是否产生外部副作用时保留待处理状态；人工确认结束旧 Run 后，恢复创建新的 Run 并记录 `resume_of`，不把旧 Run 改回 running。任何终态不能回到活跃状态。取消与成功交叉时保留 sidecar 实际终态，避免谎报“已取消”。

`Host.Abandon` 仅允许 Main、非空理由及尚未挂在当前连接上的 interrupted/needs_attention Run；attached 的未知任务须先关闭原连接/对账。状态进入 abandoned，审计明确 outcome=unknown。它不取消外部副作用、不派发任务。`Resume` 是独立的新请求，来源必须是同 context 的 abandoned/failed/cancelled Run；载荷由用户明确提供，禁止自动复用旧请求正文。原 Run 保持终态，新 Run 的请求键同时绑定恢复来源。

W3 产品入口现使用 `Host.ResolveUnknown`：先校验 Main、理由及未知状态，封锁该 context 的打开/提交，再调用 `quiesceRun` 关闭对应 SDK 会话并阻断旧 Run 的迟到派发。缺少 `scoped-run-quiescence` 能力时拒绝回退；sidecar 校验 scope/project/连接/Run，等待进行中的会话创建完成，明确传播关闭错误。缺失 receipt 只预留 accepted 障碍，不编造成功或取消；只对 exclusive-create 的明确重复异常复查，写入/fsync 错误直接失败并保留封锁。其他 Bot 不受影响。

收到匹配的 quiesced 确认后 Host 才移除该 Run 的活动绑定，重新查询持久结果；已知终态优先保留，仍未知才执行 `Abandon` 的事务审计并再次校验 Main。界面理由必填，错误保留草稿，关闭弹层不提交；恢复仍是另一次明确的新 Run。session close 不是外部副作用撤销证明，审计保持 outcome=unknown。

接入次序：

1. 生产 Store：单写连接、foreign_keys/busy_timeout、WAL/FULL；已接 v1→v2 升级前备份、事务 migration、进程锁和恢复安装。
2. repository：创建团队/Bot/context、权限检查、请求去重与载荷比较、接受 Run、事件/终态事务；添加同请求并发和故障注入测试。
3. 先在 Go 定义 scope、Run 查询/对账及事件序号，再同步 TS 和 round-trip 测试。scope 为空保留现有单聊；非空必须验证完整身份，不能悄悄回退到全局目录。
4. sidecar 继续独占 Pi SDK；添加 scoped SessionManager 和运行接受记录/终态查询，Go AgentHost 只做队列、授权和持久状态编排。
5. 用真实离线 SDK 测试断连前后、接受响应丢失、取消先到、迟到终态、不同 Bot/群上下文及记忆隔离；通过后再接 W3 UI。

### 已实现的 Host 与结果查询边界

`ContextBinding` 在 RPC 前预留稳定 session ID，`Host.Submit` 在 `AcceptRun` 提交后才创建 scoped Session 和派发 prompt；重复请求只返回存量 Run。Bot、团队和 context ID 在写入时遵守 TS scope 字符集/长度。Host 不拥有第二个事件消费者：App 为每个连接配置观察者，现有 manager 的唯一读取循环先持久化事件再送 UI。替换连接/断连/退出关闭对应 Host，旧 Host 拒绝迟到事件，UI 原有 client 过滤保持不变。

`RunStatusRequest` 包含 projectRoot、完整 scope、sessionId、runId；响应包含相同 sessionId/runId、state 和可选 error。sidecar 不必创建 Agent 即可读取对应 receipt。接受记录使用 exclusive create 防止进程/会话重开后重复派发，终态在原子替换并同步后发送。若落盘失败只报告 interrupted；损坏记录拒绝解析与重写。接收端不把 unknown/accepted 当成未执行或已完成。查询不是模型可用工具，授权在 Go repository 校验；它依赖现有本机鉴权 transport，不代表模型可以自报身份。

Host 的 `Reconcile` 只将匹配身份的已知结果原子补到账本，重复终态不追加事件，不打开 Agent、不发送 prompt；App 连接准备阶段通过 `ReconcilePending` 执行此查询。receipt 携带本轮 SDK 已提交 JSONL 的 entry ID/角色，状态与消息引用同事务落库；已有引用的 Run/角色/SDK ID 不可改变。运行前快照包含未 flush 的旧消息，避免跨轮误归属。

Service 在校验/迁移/恢复前取得规范路径的进程文件锁，直到应用退出才释放；锁文件不删除，避免多 inode 同时持锁。首次取得所有权后恢复未确认状态，重连不重发。应用首次使用新版 sidecar 或打开团队管理页时可创建空 `~/.mygo-pilot/team.db`，不自动创建团队/Bot、不导入旧历史；数据错误保留普通聊天并展示在设置页。`Service.Repository` 支持离线本地配置；W3 原生写入验收使用独立 HOME 下的隔离团队库。

W3 `ContextBinding` 读取 Bot 名称/职责/修订号，`AcceptRun.ExpectedBotRevision` 在接受事务中防止配置读取后发生编辑；已接受的重复请求优先返回原 Run。`SessionRequest.BotConfig` 双侧字段对齐，要求 `scoped-bot-config` 能力。sidecar 将职责注入 SDK 系统消息，配置不能授予 Main/工具权限；空闲时按新修订串行关闭重建实例，保持同 scope/session 和存量历史，运行中、旧修订或同修订不同内容拒绝变更。真实 SDK 离线 HTTP 回归验证前后两次 Run 的职责替换。

显式处置、resume_of、升级备份/恢复安装已接入。sidecar 强杀回归使用真实 SDK + 本机 HTTP fixture：执行开始后强杀，接受记录保持未知，新进程明确拒绝相同 Run ID。测试曾只检查“返回错误”，误把超时当作拒绝；现已修复文件系统字符串错误码透传 JSON-RPC 的问题，并严格断言数值错误码和拒绝信息。当前 v2 team 测试包的 Windows/Linux amd64 交叉编译通过，原生运行与断电耐久性未验收。

候选测试覆盖 migration 中途失败无部分表、重复迁移、新版本拒绝、Main 保护、跨团队工作区、context 去重、16 并发接受仅一胜出、重开后请求去重、未知终态禁止重放、终态不可恢复、消息/事件归属、备份重开及损坏文件不覆盖；另运行 race。关闭/重开测试不冒充进程强杀或真实 RPC 崩溃恢复验收。

## W3–W5 接口承接

- W3 已接真实团队/Bot 管理页、Main ACL、创建/编辑/复制/受限删除、侧栏与运行事件后的状态刷新。`DirectContext` 事务创建每 Bot 固定主会话，Manager 保留唯一事件流及独立草稿；发送/停止/新 Run 恢复/结果核对/未知 Run 人工处置经过所属连接的 Host。管理配置提交成功不自动创建 Agent 或发送 prompt。身份轨、形象和模型选择已完成阶段验收。
- W3 记忆管理按授权 context 派生 `MemoryContext`，画像/项目两层均属于 Bot/context；不继承普通全局/项目记忆。Agent 与管理 RPC 共用 store，跨实例按目录串行变更、锁内 CAS、同名新建拒绝覆盖。变更事件带完整 memoryContext，普通记忆页不消费 scoped 通知；旧 sidecar 缺少 `scoped-memory` 能力时 Go 拒绝降级。UI 保留冲突草稿，不暴露绕过修订号的强制覆盖。此处是产品命名空间隔离，不是 OS 沙箱。
- W4 群成员/Admin 与群消息已接入 v4/v5。Main 可创建/管理群，群 Admin 仅管理其群；GroupContext 为每个目标建立独立历史/记忆命名空间。ContextBinding/AcceptRun 检查成员与权限，进入 running 的事务再次校验发起者；SDK 创建期间失权时记录 failed 且不发送 prompt。未决群 Run 阻止群配置变更，移除保留历史，重新加入复用原 Context。队列在唯一事件消费者就绪后启动，同 Context 顺序接受、不同 Context 可并行；终态/停止/人工处置/重连唤醒队列。UI 在 SDK 创建前注册隐藏会话，保留流式结果、授权和提问，群详情禁止绕过 outbox 直接发送。Goal、Handoff 和 Bot 定时任务已复用此消费边界；不从助手文本里的 @ 自动调度其他 Bot。
- W5 侧边问答的零工具 RPC 与 Host 授权基础已按文末实现；独立面板标签、持久问答与重启恢复待产品接线。它不能使用目前仍允许只读文件工具的 `readOnly`，不得启动主 Run 或共享普通 Agent 队列。Private、usage 和团队搜索仍待真实权限/账本实现。

## W4 Goal 执行边界（2026-11-13）

Store v6 的 `goals/goal_posts/goal_commands` 将目标、阶段尝试、命令回执与已有群 outbox 连接。阶段任务与状态原子落库；单消费者仅派发当前可执行目标。paused 保留待执行任务，cancelled 取消 pending 并向已接受运行请求 Abort；未知 Run 不重放。每阶段尝试一次 Admin 评审，Pi Agent 通过 `group_goal` 决定通过、返工、修订或完成，产品侧强制 revision、证据及任务终态条件。

`group_goal` 只在 groupConversation 的非只读会话提供，通过既有认证 native RPC 回到 Host。工具参数不能指定 actor/team/context；Host 从运行中的 session/Run 推导，并在写事务再次核对来源及 Main/Admin 权限。用户暂停不能被 Agent 恢复。`readRunResult` 使用 receipt 的 SDK entry 引用读取助手正文；Host 复查作用域、分页、消息归属与读取后的权限，不从历史最后一条回复推断结果，不建立第二份助手正文库。

Goal 面板显示最新目标和阶段任务会话入口，旧目标保留在库中。每阶段尝试的评审不会无限自动催办；用户可在群消息中向 Admin 提供后续指令。Handoff 的来源/父子链/回传 outbox 已按下节接入；Bot 自动化按文末接入。


## W4 Handoff 执行边界（2026-11-13）

Store v7 的 `handoff_batches/handoffs/handoff_turns` 记录来源 Run、来源/目标 Context、父子工作、根 Run、稳定请求键、结果 Run 与回传投递。复合外键保证群和 Bot 归属，触发器禁止改写身份、终态和已提交批次。新请求与群 outbox 同事务提交；请求接受和回传接受都原子关联 Run，不新增 SDK follow-up 消费者。

`group_handoff` 只在活跃群 Run 中可用，Host 推导真实身份，send/cancel 在写事务复查来源。普通成员获得的只是对同群目标派发该项任务的授权；ContextBinding、接受与 running 事务均检查持久交接清单和成员资格，不扩大为 Admin 或任意 Context 访问。读取结果要求当前群权限及该工作/祖先的参与身份，授权限定到结算 Run；异步读取 SDK 结果后再次检查，不暴露同伴完整会话。

来源回合结束且同批所有工作结算后，事务只创建一个回传投递。嵌套交接的继续回合仍归原父工作，父工作等待它结束；自调用、祖先循环与超过 32 层的链拒绝。Goal 的阶段任务投影到根工作的最后继续回合，在交接未完成或结果未知时不触发通过/返工/自动评审。Goal 暂停阻止新任务及回传派发，已接受任务仍可结束；取消会停止附着的子任务和继续回合。

取消工作是持久的“不再等待”决定，与运行实际终态分开保存。pending 请求/子树回传取消，已附着 Run 请求 Abort，未知执行继续核对；迟到成功不得把工作改回 settled。确认丢失或 accepted 后重启只对账，pending 才可消费。主界面显示任务与回传状态，并通过既有会话读取真实 SDK 历史。

当前只覆盖同群排队交接，不支持单聊/跨群、运行中 steer 或 reply_to=user；未将 DS-Bot 全部消息机制照搬到 Go。Bot 定时任务已复用此唯一消费边界，旧普通自动化数据不隐式迁移。


## W4 Bot 自动化执行边界（2026-11-13）

Store v8 的 `bot_automations/automation_deliveries` 保存任务归属、Main 授权者、用户 revision、配置 revision、Bot revision、调度进度和不可变投递快照。暂停等状态修改增加用户 revision，不改变配置 revision；编辑配置撤销旧 pending，accepted 保留快照。稳定请求键在完成/取消之后仍返回原记录。投递接受与 Run 同事务提交，接受时间只写一次；接受凭据是 Go 私有字段，不能由调用者伪造普通 Prompt 取得授权。

Host 已有单消费者同时处理群、Goal、Handoff 与自动化。20 秒计时仅产生到期投递并唤醒消费者；按 Context 串行，同一任务未决时不生成后续运行。启动跳过离线错过的周期，过期一次任务需手动处理；持久 pending 可续投，accepted 和未知结果不能自动重放。消费者在事务提交后进程退出时，原 Run 恢复为 interrupted，任务暂停等待核对。

任务只由 Main 管理，所属 Bot/Main 可读历史。接受与进入 running 时复查原 Main、Bot 修订和取消意图；模型/目录来自 Bot，专属 Context 按任务及 sessionMode 派生，同日/长期/每次新建均不共享 Bot 主聊天历史或记忆。配置快照进入既有 `AutomationGrant`，nil 输入规范为显式只读授权；默认不能写入、Shell 或调用未授权外部工具。该边界是产品授权，不是 OS 沙箱。

取消先保存理由和意图，只对附着 Run 请求 Abort，真实终态仍由 SDK 回执决定；迟到成功按事实记录。两小时上限以持久 accepted_at 为起点，重启不延长；连续五个失败的已接受运行自动暂停，保存/明确启用重置失败基线。未知结果需先核对或人工处置，再明确启用。没有费用硬限额，不将这些运行保护宣传为预算控制。

原生任务页复用普通自动化的输入与授权组件，队列会话复用唯一 SDK 事件流，在 Create 前注册观察者；Create 失败也更新为实际失败。任务详情禁止直接发送以保持快照边界，普通自动化 JSON 不隐式迁移。任务历史暂未分页；群任务、Agent 调度工具和主聊天迁移另行设计。


## W5 零工具侧边问答基础（2026-11-13）

新增 `sideQuestion/cancelSideQuestion`，由 `zero-tool-side-questions` 能力协商，Go/TS 同步字段。Host 只接受产品 Context 标识，通过 repository 解析项目、scope、SDK session；允许所属 Bot/Main 的主聊天，拒绝群/自动化 Context。返回前再次检查角色和来源修订，Host 断连取消该请求。此调用不经 Run 接受事务、不写主 outbox，也不复用 Agent prompt/abort。

sidecar 读取 live SDK messages 或持久 SessionManager 的当前分支上下文，使用来源实际模型和一次固定文字快照。快照不含思考、图片二进制或项目系统指令，带 SHA-256、时间、条数和显式截断标记。直接通过 SDK ModelRuntime + 现有传输插件调用，工具列表为空，无 Agent/资源加载器/工具执行器；模型请求工具最多进行一次纯文本重试，此后失败。取消与连接关闭通过独立 AbortController 控制；即使 provider 迟到成功也不能覆盖已观察到的取消。

第二批已接 Store v9 与原生标签：`side_chats/side_questions` 保存授权来源和稳定请求；Host 接受事务先于 RPC，同键返回持久结果，跨连接不重放。每页最多一个 answering，请求身份与终态不可改写。Host 从同一授权页的成功记录组装最近 20 对/64 KiB 历史，带历史 ID 与裁剪标记；UI 不能自带其他会话正文。结果写事务复查授权、Context generation/session 和 Bot revision，失效时丢弃正文。

取消/归档先落 cancelled，再停止独立请求；断连/启动恢复落 interrupted，迟到成功不能改写终态。原生关闭标签取消其请求，隐藏面板保留运行；未发送草稿仅进程内保留。持久保存后 `acknowledgeSideQuestion` 释放 sidecar 大结果并保留摘要；256 个未确认预留、8192 个连接内身份上限，已确认的低层延迟重复明确拒绝。`persisted-side-questions` 是产品入口的额外能力门槛。原生调用只经 `SendSideQuestion`；基础直接问答 helper 为包内回归保留。

SDK token 计数仍是原始投影，未构成费用账本；未报告的零值和取消后未知消耗不能显示为真实零用量。下一批需要关联主 Run/侧边 question/实际工具执行、模型及授权快照，明示报告缺失和价格未知。


## W5 执行用量证据（2026-11-13）

Store v10 的 `run_execution` 是新 Run 的终态证据，与 SDK message 引用和 Run 状态同事务写入，拒绝修改、重复累计和跨 Run 引用。sidecar 在接受时投影 `ExecutionCapabilities`（只读模式、已注册工具名），结束时从已提交 SDK entry 读取助手 usage、模型与工具结果标识，再写入既有持久 receipt；Host 按原唯一事件消费者接收/对账。正文继续由 SDK 持有。自动化授权来自 Run 不可变 payload；已注册工具名不代表获准执行，ToolResult error 可能是实际失败或权限拒绝。

`UsageEvidence` 保留 input/output/cacheRead/cacheWrite/totalTokens、SDK model/responseModel/stopReason 和原始 SDK cost。统计缺失、全零或非法数字归 unknown；非零仅称 SDK 统计。SDK 没有统一的 provider-reported 标志，SDK cost 也不能证明配置价格真实，因此费用仍显示未知，不将零值称为免费或硬预算。侧边尝试复用同一投影，旧无 status 的记录保持未知。

repository 的 `RunUsagePage`/`SideUsagePage` 在同一读事务验证 Context 访问，独立游标、最多 100 行；UI 每页 50 行，不计算部分页的“总用量”。旧回执、未完成/未知 Run 不从列表消失，而是显示缺失证据。此处尚无历史回填、全局聚合或后台模型调用完整计量；MCP/Skill/Pack 能力库、按 Bot 分配和执行端快照限制是下一批，不以当前工具名投影替代。


## W5 能力库持久边界（2026-11-13）

Store v11 新增 `capabilities/capability_revisions/capability_pack_items/bot_capabilities/bot_capability_revisions`。定义的 team/name/kind/creator 固定，修订顺序递增；归档不可恢复/复用同名身份。定义历史保存完整配置，分配历史只保存选择与去重展开后的 name/revision 引用。当前列表不读取 spec，详细定义只允许 Main/创建者；不将配置写入审计或普通列表，也不把文件权限保护称为独立密钥管理。

创建者能管理自己未被其他 Bot 使用的定义；Main 可管理全部。只有 Main 能批准 MCP、分配 Bot；任何 MCP 新配置都先待批准，已使用的 MCP 修改执行配置前须解除分配。Pack 不嵌套，未批准的叶子可被保存到未使用的 Pack，但整个 Pack 不能分配。成员修改已分配给自己的 Pack 成员同样拒绝，避免间接绕过 Main 分配权限。更新已分配的 Pack 时，全部叶子重新校验，失败回滚定义、关联和 Bot 修订。

同一事务检查所有直接或 Pack 间接使用者的未决 Run 和 answering 侧边请求，然后修改定义、递增对应 Bot 修订并写入引用快照。当前的自动化 Bot 修订校验因此能拒绝旧配置任务；尚未接会话能力清单，不能据此声称普通会话已执行能力隔离。复制 Bot 只复制现有库引用，保留能力历史的 Bot 不可删除；归档要求先解除分配和 Pack 引用。迁移不导入现有全局 MCP/Skills，也不隐式授权。

`BotCapabilitySnapshot` 仅是当前修订下的无凭据配置投影，未暴露到 UI/Agent 工具。下一步必须由 Host 在授权 Context 内解析、绑定清单与 Bot 修订，并由 sidecar 从清单加载会话独立 MCP/Skill；不能把当前全局加载之后的工具名过滤当成隔离。该协议与原生界面尚未实现，新增功能尚无实机验收。


## W5 能力执行边界（2026-11-13）

`bindContext(..., withCapabilities=true)` 仅供 Host 创建/提交会话使用，授权、Bot 配置与展开清单在同一事务读取；普通 Context 仍是稳定的身份值，不包含可执行定义。接受 Run 继续检查 Bot 修订，未决运行阻止能力变更。协议通过 `scoped-capabilities` 协商，以 `BotCapabilityManifest` 传递清单；缺失支持时拒绝，不回退到全局资源。

scoped sidecar 使用独立 MCP 客户端和资源加载器。旧 scoped 调用没有清单时按空清单处理；未带 scope 的普通会话保留全局兼容。空 loader settings 阻止包安装和项目设置重新注入资源，关闭发现型扩展/Skill/模板/主题，仅安装内置可信扩展与分配的 Skill；项目指令和普通文件工具权限继续存在。Skill 元数据指向每个 session 独立的只读文件，PermissionGate 只增加精确文件 read，不增加目录或写授权。派生会话继承清单并拥有自己的资源。

MCP 必须在库内批准并由 Main 分配，启动/注册仅限这些定义，只读模式不启动任何 MCP。连接失败时整个创建失败并清理，不降级为全局连接；普通调用仍经过权限确认，自动化仍经过其授权快照。OAuth 凭据使用团队/配置隔离标识，禁止创建会话时隐式弹出登录，显式设置入口尚未实现。

清单进入 live 配置身份，同 Bot 修订改内容拒绝；新修订关闭旧 session 并恢复原 SDK 历史。创建期间断连关闭迟到结果，正常关闭/加载失败/配置替换清理 MCP 和 Skill 文件。强杀遗留的临时目录回收待下一批。能力分配属于资源加载和工具注册策略，不保证 OS 层隔离，也不抹除已写入历史的 Skill 内容。

`ExecutionCapabilities.botRevision/assigned` 只保存叶子能力修订引用，与原已注册工具、只读模式一起进入 receipt/终态事务；Go 校验历史定义及批准状态，并拒绝清单之外的已注册 MCP。MCP 的服务端错误经异常通道提交给 Pi SDK（正常 resolve 的结果即使带 isError 也会被 SDK 记为成功），实际工具调用是否成功继续以已提交的 SDK ToolResult 为准。原生展示这些修订和管理能力的入口仍待接线，未做新增原生验收。


## W5 原生能力接线与资源回收（2026-11-13）

原生能力库读取无配置摘要；仅进入编辑/批准时通过当前 Main 读取详细定义。保存、批准、归档和分配分别调用 repository，不能通过切换页面绕过权限或修订检查。批准是固定修订的只读核对，MCP 参数值掩码；Bot 分配草稿绑定读取时修订，冲突保留草稿，显式重载丢弃旧选择。只读任务失败不再显示误导性的“操作已保存”提示。原生执行视图读取 Run 的 botRevision/assigned，不读取当前配置替代历史。

Skill 目录格式为 `session-PID-NONCE-*`。每个 scope 打开（包括空清单）先回收自身格式下已确认不存在的进程目录；同 PID 不同随机标识视为旧进程遗留。活进程或权限不确定的目录保留，未知旧格式和符号链接不处理。正常 dispose 仍是主要清理路径；这不是全目录启动清扫，也不保证恶意本机同权限进程下的 OS 沙箱。

原生库、分配、实际 SDK 执行、撤销与重启已通过隔离验收，具体证据见对齐记录第六批。OAuth 仅保留既有定义和隔离凭据身份，显式设置/登录/撤销入口仍是下一批，未通过原生 OAuth 验收。
