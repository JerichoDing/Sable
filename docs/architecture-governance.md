# Sable 架构地图与治理记录

治理分支从 `0509e61` 分出。该版本已包含 MyGo 0.10.0、Pi SDK 1.6.0、运行中追加与队列、codemode、图文附件和原子 Bot 引用。产品与验收历史见 [会话审查](orca-conversation-review.md)、[DS-Bot 对齐进度](ds-bot-alignment.md) 和 [团队运行设计](team-runtime-design.md)。

## 依赖图与复验

仓库根目录运行 `bun sidecar/scripts/architecture-deps.ts > /tmp/sable-deps.tsv` 可生成完整的本地直接依赖表。每行是种类、来源、目标。`go-package` 枚举当前构建目标下根 Go 模块的包，`ts-module` 枚举 `sidecar/src` 下非声明 `.ts` 文件，含无本地依赖的叶节点。相对导入可指向扫描范围外的脚本或静态资源，这些目标仅出现在边中。`go` 取自当前目标的 `go list`；`runtime` 和 `dynamic` 取自 Bun 擦除类型后的 JS；`source-only` 表示源码中出现、发射的 JS 中消失的模块引用。导入方文件名以 `.test.ts` 结尾时，边带 `test-` 前缀。同一类别内按来源和目标去重。生产可达性需从实际入口遍历。包管理器的外部依赖版本分别以 `go.mod`、`sidecar/package.json`、`sidecar/bun.lock` 为准。

| 图中需要另外解释的连接 | 运行时依据 |
| --- | --- |
| 主程序 → `app` → `chat`、`team`、各宿主服务 | `main.go` 进入 MyGo 应用。`internal/app` 装配权限、导航、Store、客户端和回调；业务组件仅接收页面给出的状态和操作。 |
| 页面 → 三个门面 → 各自的实现 | `internal/components` 暴露基础控件，`internal/business/components` 暴露受控展示组件，`internal/business` 暴露规则及投影。基础组件从 `theme`、`icons` 取值。`business/domain` 的投影可消费 Team、Planning、Review 的数据类型。 |
| Chat / Team → Pi 客户端 → sidecar | `internal/pi` 启动子进程并建立认证 WebSocket。普通会话由聊天管理器调用；团队运行由 Host 先登记运行再派发。请求、响应和主动事件共用 v2 协议。 |
| Sidecar → Pi → 反向宿主调用 | `sidecar/src/main.ts` 安装 RPC 表。`session.ts`、`runtime/session-lifecycle.ts` 和 `runtime/toolchain.ts` 组装 SDK 会话与授权工具。`native/bridge.ts` 回调 Go `internal/pi/native.go`，由宿主分派到规划、浏览器、Vault、协作、自动化、计算机和团队能力。 |
| Codemode → 独立 worker | `sidecar/build.ts` 把 `src/runtime/codemode-worker.ts` 作为第二入口编译，`runtime/codemode.ts` 选择二进制内或源码下的入口。worker 的文件名引用不形成模块 import 边。 |
| 测试入口 | `src/rpc/child-runner.ts` 是隔离 HOME 的子进程，`src/rpc/testing.ts` 提供路由测试夹具。`scripts/e2e.sh` 以 Go 测试名称选择正常入口的 19 条流程，跳过或未匹配会使门禁失败。 |

本轮 Darwin/arm64 图包含 82 个 Go 包和 287 条一方包导入边。sidecar 下 81 个非 `.test.ts` 的源模块有 162 条同类别去重后的运行时相对导入（包括一个 JSON 目标）。从主入口能到达 77 个 TS 模块，单独的 worker 入口再覆盖 1 个；剩余三个是 RPC 子进程夹具、路由测试设施和 `watcher.ts`。检查这些模块的静态运行时边，未发现环。

图不含另一个 GOOS 选择的原生实现、Go 测试导入、反向 RPC、回调、文件监听、模板字符串构造的模块路径和操作系统服务。站点在 `website/`，应用资源和预置 Skill 在 `resources/`；这些由页面或发布构建消费。主程序、codemode worker、测试子进程和静态资源分别从自己的入口核对可达性。

## 技术选型与辅助模块

原生界面和渲染由锁定版本的 MyGo 管理，`paneresize` 处理拖动，`notification` 处理声音，`internal/assets` 通过 `go:embed` 嵌入图标与品牌资源。`internal/git` 按工作区目录调用系统 Git，`services/connectors` 管理连接器导入与配置合并。站点使用 HTML、CSS 和 JavaScript。宿主持久化使用现有的 `modernc.org/sqlite` 驱动，sidecar 复用已安装的 Pi、WebSocket、YAML 和 QuickJS 依赖；新增协议检查和依赖盘点使用 Go 标准库、Bun 及已有的 TypeScript 编译器。

## 状态所有权与变更入口

| 状态或契约 | 权威写入者 | 消费者与验证 |
| --- | --- | --- |
| 项目、侧栏、分栏、当前页及弹窗焦点 | `internal/app` 装配导航与工作区，`internal/workspace` 管理工作区身份 | Chat、Team、文件与设置页面；MyGo 输入和焦点测试。 |
| 主会话草稿、选区、引用和附件 | `internal/chat` 的 richtext Document 拥有编辑和撤销历史；`projectPrompt` 生成投递文本；附件托盘在草稿阶段执行配额 | 提交、剪贴板、队列和拒绝恢复；`TestPiSDKChatUI` 与 composer 交互测试。 |
| 普通会话队列与暂停 | `internal/orchestration/queue` 协调队首和恢复；`chat.Manager` 关联活动会话及事件 | 编辑器和会话栏订阅结果；停止、恢复、断连、顺序回归。 |
| 群聊收件人、Bot 配置、成员、目标、交接、运行与证据 | 页面 `groupComposer.mentions` 持有发送前选定的收件人，`Store.PostGroup` 校验成员并持久化投递。Host 持有活动运行的上下文绑定、派发标记和取消函数 | `group_posts.go` 校验成员；运行结果和用量读取已提交记录；迁移、归档恢复和隔离 E2E。 |
| 会话 transcript、SDK 条目及持久回执 | Pi SDK 与 sidecar `runtime/store.ts`、`runtime/run-receipts.ts` | Go Host 对回执做身份及运行状态核对，团队账本存证；断开或晚到事件经 reconcile 恢复。 |
| 模型、思考档和速度 | `SessionRequest` 绑定模型，`SessionResponse.ModelControls` 返回可用档位。Chat 保存选择，并随每轮 `PromptRequest.ThinkingLevel` 和 `ServiceTier` 提交。团队 Host 仅允许符合条件的直接会话使用这两个选项 | 模型选择器、普通会话和 Bot 私聊；SDK 请求字段与 `TestHostRealSDKBotConfigurationChangesBeforeNextRun`。 |
| 配置、环境与凭据 | Go `appenv` 决定宿主环境与数据根；`services/settings` 管设置文件；sidecar 的 `home.ts` 解析启动环境；模型凭据供 SDK 使用，宿主凭据由 `services/credentials` 封装 | Go 子进程启动显式传入环境数据根；模型、订阅、MCP 和会话存储按各自生命周期读取。 |
| 自动化、协作、规划 | `orchestration/automation`、`orchestration/collab` 和 `planning` 各管理独立 SQLite 库 `automation.db`、`collab.db`、`planning.db` | UI 和 NativeBridge 走各领域服务；自动化授权、群任务和 NativeBridge E2E。 |
| 项目记忆、Vault 与回顾 | sidecar `memory/` 管项目记忆操作；Go `internal/pi` 承担读写 RPC，`internal/memory` 提供冲突错误分类与 UI 预算。`internal/vault` 管用户配置的库、文档和监听，`internal/review` 读写回顾数据 | 记忆许可、工作区边界、Vault 原生调用和回顾投影。项目数据与用户环境根有不同的归属。 |
| 权限、原生能力和运行证据 | Go NativeBridge 与领域所有者核对作用域，sidecar `permissions.ts` 和 `runtime/capabilities.ts` 控制工具可见性与调用；`browser`、`computer`、`term` 执行各自原生动作 | 只读副会话、团队身份、自动化 grant、撤权和取消均有真实 sidecar 用例。 |
| 诊断和错误呈现 | sidecar `runtime/telemetry.ts` 保留完整 trace；Go `internal/diagnostics` 清理并导出诊断。传输错误由 `internal/pi` 处理，SDK 重试事件经事件流呈现 | `runtime/telemetry.test.ts`、RPC 诊断和宿主导出测试。业务错误、数据库写锁和模型重试分别在持有恢复信息的层处理。 |

## 决策、重复实现与进度

| 决策 | 调用方或删除依据 | 验证入口 |
| --- | --- | --- |
| `fe96d67` 由 `sableAgentDir()` 解析 sidecar 目录 | 模型、凭据、会话和启动器需要启动时路径；MCP 每次读取配置时解析。保留两种读取时机 | `rpc/models.test.ts` 的双环境 RPC 写入、HOME 子进程夹具 |
| `7a96eff` 遥测按整条已结束 trace 淘汰 | 每次淘汰重复扫描 span 的代价集中在 recorder；同一轮统计每条 trace 的数量。活动 trace 必须完整 | `runtime/telemetry.test.ts` 与 SDK 一致性测试 |
| `6532b81` Store 提交后 Host 才更新并释放运行 | 提交失败、取消、主动事件、回执对账共用一次发布。Store 选择事件序号并在写锁重试时复用同一负载 | 终态事务回滚后仍能接收事件，重试之后晚到事件只留下一个成功终态 |
| `7a8606a` 删除 `internal/uimotion` | 仓库内无生产导入。动效状态和六个旧入口的实现已在基础组件。11 项交互测试跟随实现迁移；当前组件指南改用模块名 `sable` | `go test -count=5 ./internal/components/motion ./internal/components/gallery` |
| `d73413c`、`6337ea3` 共用 Go 导入扫描 | 两个 Gallery 及页面门面规则此前各自遍历解析 Go 源；页面漏查子目录。共享扫描器保留各层的测试文件范围和按包匹配，补查组件直连 Pi 及领域 Store | 三类反例分别被拒绝；`TestBusinessFacadeIsHeadless` 另行检查传递依赖 |
| `6478d53` 提及候选共用 rune 替换范围 | 各输入入口经 chatcore 定位，富文本编辑器一次编辑完成替换。删除只有测试调用的旧纯文本适配，群聊继续独立解析收件人 | 反向选择、Unicode、整块引用及撤销的 MyGo 五轮回归 |
| `4e946a8` 收敛群聊点名菜单宽度 | 页面内联 `220` 迁入有明确用途的 `GroupMentionMenuMinWidth`，保留既有几何 | 群聊候选交互与设计 token 文档 |
| `e4666df`、`def84f8` 环境根归 `appenv` | 25 个文件覆盖宿主调用及测试，Pi、Review 和 Workspace 移除对 settings 的路径依赖。保留显式 home、原错误语义、三个环境及团队数据库的工作目录保护 | 三环境路径、settings 文件位置、编译 sidecar 启动与隔离团队流程 |
| `8de7a5d` 校验前向 RPC、事件与 JSON 字段 | 移除 TS 中两个未注册的方法及重复的取消声明，`noDelegation` 归 sidecar 运行时，Go 消费方改用协议定义的资源事件常量 | `sidecar/src/protocol.test.ts` 对比 63 个方法、21 个事件、170 对对象的 852 个顶层 JSON 字段名和缺省标记。3 个推断或组合类型另列，字段值域、`null` 和序列化由专项测试负责 |

## 优化任务池和决策边界

- **待产品确认**：直接在应用外编辑 Skills/MCP 文件，是否应自动刷新桌面？`WorkspaceResourceWatcher` 当前仅由测试实例化。已接线的部分 Skills RPC 在写入后发布 `resourceChanged`，Go 随后刷新资源；MCP 配置写入更新 bridge 并返回。确定对外行为后才能决定监听范围、生命周期和首次创建目录的处理。
- 保留三门面。页面依赖其受控入口，移除会让实现子包直接扩散到页面，并取消已有编译期类型与导入契约。
- 保留群聊收件人和主聊天引用两种模型。群组以成员身份投递，普通聊天把引用投影为提示词。共享样式和编辑规则可以独立验证。
- 保留团队、协作两套终态语义。`interrupted` 对团队上下文意味着占用并等待对账，对协作委派意味着本次委派结束。合并会改变恢复与再次派发的条件。
- 保留 SQLite 的既有版本迁移、持久回执以及事务范围内的授权检查。存量数据库的读取和运行历史是明确契约。跨库合并涉及数据所有权与恢复策略，需要单独决策。
- `internal/app` 与 `sidecar/src/session.ts` 聚合多个模块；依赖数量主要来自启动装配。进一步拆分须给出独立状态所有者、真实调用方或可重现的并发问题。
- Go/TS 协议仍由两侧分别声明。改协议先改 Go，再同步 TS，并从实际发起方检验序列化、默认值和事件订阅。协议代码生成会改变发布与构建边界，需单独决策。

## 复验环境

在独立 worktree 安装 sidecar 的锁定依赖，再运行 `scripts/e2e.sh --full`。脚本先生成本 worktree 的 `sidecar/dist/pi-sidecar`，运行类型检查、Go 构建、vet、全部登记流程及 Go/Bun 单测。新 worktree 首次直接运行 Go 测试缺少本地 sidecar，20 项失败；构建该二进制并显式指定 `MYGO_PI_SIDECAR` 后的整合运行有 1,530 项通过。并行修改期间的数字仅用作环境诊断。新 UI 交互单独跑五轮；集成测试使用临时项目和本地模型夹具。

最终 `scripts/e2e.sh --full` 通过全部 19 条登记流程、Go 构建与 vet、TypeScript 类型检查及 485 项 Bun 测试（78 个文件）。另一次使用编译 sidecar 的无缓存 `go test -json -count=1 ./internal/...` 录得 1,543 项通过、2 项跳过、0 项失败。79 个包中 52 个执行了测试，27 个无测试文件。提及与动效的集成交互子集跑五轮；终态回滚、队列停止和工作目录保护通过定向 race 检查。两个中途的 E2E 尝试在并行编写代码时遇到短时探针目录消失和未完成测试的未使用导入，均已消除。以上为 Darwin/arm64 自动化验收。
