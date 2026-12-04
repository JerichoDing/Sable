# Sable 架构地图与治理记录

治理分支从 `0509e61` 分出。该版本已包含 MyGo 0.10.0、Pi SDK 1.6.0、运行中追加与队列、codemode、图文附件和原子 Bot 引用。产品与验收历史见 [会话审查](orca-conversation-review.md)、[DS-Bot 对齐进度](ds-bot-alignment.md) 和 [团队运行设计](team-runtime-design.md)。

## 追踪运行时依赖

运行 `bun sidecar/scripts/architecture-deps.ts` 查看当前 Go 构建目标与 sidecar 的静态依赖图。核对可达性时分别从主进程、codemode worker 和测试子进程起查。反向 RPC、系统服务、资源和回调需沿运行时入口核对。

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
