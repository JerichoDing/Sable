# 2026-11-23 项目回归与分类修复

## 结论

本轮完成全量 Go/Sidecar 自动检查、分模块代码审查、针对性竞态检查与 macOS 隔离原生冒烟；已修复下列确定问题并补充回归。**不表示全部功能或发行已验收**：15:19 续修已解决工作台短 ID 碰撞、checkpoint 幂等并完成完整 app race；发行配置、崩溃后的通知去重及外部服务/跨平台运行仍有剩余工作。

没有升级 MyGo、改动协议、提交 Git 或操作用户已有 App 数据。源码改动保留在当前工作区。

## 已修复：安全与数据边界（P1）

| 编号 | 问题与证据 | 处理与覆盖 |
|---|---|---|
| S1 | 旧会话 ID 可用 `../secret` 读取目录外 JSONL；外链 symlink 可出现在列表并被读取 | `internal/sessions/store.go` 校验单段 ID，使用 `os.Root` 限定访问；目录穿越及外链回归 |
| S2 | 工作台接受空 ID/路径分隔符，外链项目目录可导致根目录之外写入 | `internal/workspace/workspace.go` 校验 ID，骨架/checkpoint 改为 rooted 操作；handoff 独占创建，避免并发覆盖 |
| S3 | OAuth 回调存储失败引发未捕获拒绝及 HTTP 悬挂，异常可能进入日志 | `sidecar/src/mcp-oauth.ts` 捕获异常、返回脱敏 500 并结束授权等待；用故障存储复现 |

这些是文件/API 边界缺陷；本轮未声称已构造远程攻击链或发现真实数据泄露。

## 已修复：运行、取消与界面状态（P2）

| 编号 | 问题 | 修复 |
|---|---|---|
| F1 | Go native 取消错误可能先于 abort RPC 到达 sidecar，将取消误判为 failed | `internal/pi/client.go`、`transport.go` 先尝试发送 abort，再取消本地 native，不等待 RPC 应答；增加顺序与应答前取消回归 |
| F2 | 历史读取/搜索断连后保持忙态，迟到结果覆盖当前状态 | `internal/chat/manager.go` 失效旧请求并释放忙态，保留草稿、允许重连重试 |
| F3 | Skill 安装期间切换项目，旧成功/失败污染新表单 | `internal/app/ui_agent.go` 校验项目及表单 epoch；过期回调不清草稿/关闭表单 |
| F4 | 提醒调度 Stop 不取消等待 RPC；已取消 Tick 仍可能通知 | `internal/planning/scheduler.go` 生命周期 context、发送前取消检查、串行 Tick |
| F5 | 已取消的旧会话迁移仍调用 Importer，甚至报告成功 | `internal/migration/migrate.go` 开始及循环中检查取消，返回部分统计和取消错误 |
| F6 | IPv6 loopback OAuth URL 拼接成非法 `http://::1` | host 正确加方括号 |
| F7 | OAuth 关闭后等待五分钟；监听尚未启动时关闭可能泄漏监听器 | 立即结束授权等待，等待启动竞态收敛后关闭监听器 |
| F8 | checkpoint Markdown 使用字面量 `\n`，破坏标题/代码块 | 写入实际换行并增加格式回归 |
| F9 | Git `status -z` 将文件名本身的引号删除 | `internal/git/git.go` 保留 NUL 格式的原始路径；真实临时仓库复现 `"literal.txt"` |
| F10 | worktree 行式解析截断包含换行或回车的路径 | `internal/git/worktree.go` 使用 `--porcelain -z`；中文/空格/换行/回车真实路径回归 |
| F11 | worktree 创建 goroutine 读取可变 repoRoot | 启动异步操作前捕获根目录快照 |

## 已修复：测试可信度与无窗口调用边界（P2）

- Sidecar Keychain/OAuth/MCP transport 测试与实现 API 脱节：初始 typecheck 21 条错误，测试 382 pass / 5 fail / 2 errors。修正测试 API、注入临时凭据存储，恢复本地握手覆盖；最终 396 pass / 0 fail。
- `TestTickLifecycle` 的并发 runner 写同一个 slice：加互斥保护观察数据。这是测试竞态，不误报为生产调度器竞态。
- UI 无 dispatcher 时，Changes/Worktree/压缩/思考档位/文件树后台回调与 Tester 渲染并发读写：无窗口且无 Manager 的调用同步执行；真实窗口和 Manager 保持后台工作及 UI dispatcher 回填。新增 managed dispatcher 行为回归。
- Question 测试 fake 共享 slice：加互斥和快照读取。
- 将依赖机器负载的 `TestBenchEventLatency` 拆成正确性测试 `TestEventBurstDelivery` 和 `BenchmarkEventLatency`。保留数量、内容、会话、终态、零丢失及连续运行断言，不用放宽时延掩盖正确性失败。30ms 目标属于单独性能评估，不再与 race 仪器开销混测。

## 验证结果

| 检查 | 结果及边界 |
|---|---|
| `go test -p 1 ./internal/... -count=1` | 最终全量通过；icons 无测试 |
| `go build ./...`、`go vet ./internal/...`、`git diff --check` | 通过 |
| `cd sidecar && bun run typecheck` | 通过 |
| `cd sidecar && bun test` | 396 pass / 0 fail，66 个文件，2081 次断言 |
| `cd sidecar && bun run build` | 通过，Pi SDK 0.85.1 |
| services、pi、team、workspace、planning、sessions、migration、memory、git、term 的 race | 最终通过 |
| browser、cdp、computer、review 的 race | 通过 |
| 完整 chat race | 修复后通过，约 158 秒 |
| UI 新增及受影响回归 | `-count=5` 通过；原 race 日志中 4 个 app、9 个 chat 失败用例定向 `-race -count=5` 通过 |
| 完整 app race | 初始发现竞态；修复后定向验证通过。15:19 续修执行 `go test -race -p 1 ./internal/app -count=1`，**完整通过，515.744 秒** |
| Windows amd64 / Linux amd64 `go build` | 交叉编译通过；不是这两个平台的运行验收 |
| Pi 延迟 benchmark | 子任务单独运行 5 轮得到 p99 4ms、约 21 万 events/s，仅代表本机当时状态 |
| `go tool mygo build -skip-dmg` | 编译/签名阶段通过，更新包阶段因缺少 `mygo-update.key` 失败；**发行构建未通过** |

首次 Go 全量扫描还出现 workspace 标准库 import 的构建中间态错误，当时并行修复正在改写该包。停止写入后最终全量编译测试通过，不把这条中间态单独列为已证实产品 bug。

## macOS 真实窗口验证

使用本轮源码重新 `go build` 的可执行文件及本轮构建的 sidecar，复用已存在 App 的静态图标/原生资源包装为独立 `Pilot Regression.app`；独立 bundle ID，启动脚本固定临时 HOME 和临时项目。它不是正式发行构建。

通过 Cua 后台 AX 点击与窗口截图验证：

1. 原生主窗口打开，Agent 显示已连接，日志确认本地 sidecar 启动。
2. 打开设置，选择深色，界面实际切换，隔离 settings.json 回读 `appearance: dark`。
3. 设置 → Bot → 原生团队管理空态 → 返回设置，恢复 Bot 分类。

![隔离原生深色设置验证](/Users/jericho/.proma/agent-workspaces/mygo-pilot/b07a22c1-6c8c-4890-a71a-5b16298fa37e/native-settings-dark.png)

本轮实机只覆盖以上冒烟路径；未把测试替身的断连、OAuth、工作树或取消用例描述为完整原生场景验收。未验证系统 IME、文件选择器、真实 WebView 全链路、全部窄窗/忙态。测试进程及其 sidecar/PTY 已结束，用户原有 MyGo Pilot Dev 保持不动。

## 尚未解决与建议顺序

| 优先级 | 项目 | 原因及下一步 |
|---|---|---|
| P1／发行阻塞 | 更新私钥缺失，更新 URL 仍为 `downloads.example.com` | 不能生成并替换发行身份冒充修复；需发行负责人确认真实更新地址、提供已有签名密钥，或明确单独设计无更新的开发打包模式 |
| P2 | 提醒发送后回执失败且进程崩溃，重启仍可能再次通知 | 已修复同一进程的重复通知，失败回执单独重试并记录脱敏日志；崩溃窗口仍非事务性，不能宣称 exactly-once |
| 兼容边界 | 无结构化身份的旧工作台不会自动绑定新会话 | 旧目录与产物原样保留，列为身份未知；新会话使用独立完整哈希目录。未自动搬迁或根据可编辑 handoff 猜测归属 |
| 验收缺口 | 真实 OAuth/MCP/Keychain/模型服务；Windows/Linux 运行；发行与原生复杂路径 | 分别安排隔离验收；本轮未接入真实凭据或外部服务 |

本轮未发现需要报告为 P0 的确定问题，但不构成“没有 P0”的保证。

## 15:19 续修结果

### 工作台与 checkpoint

- 新工作台以项目路径/完整会话 ID 的结构化元组 SHA-256 命名，并独立保存 JSON 身份，短 ID 只用于展示。
- 旧短目录只有结构化身份精确匹配时复用；未知或冲突目录不覆盖、不搬迁。`List.FullID` 使用验证后的完整 ID，`exists` 不再收到短 ID；未知目录保持可见但不绑定活跃会话。
- 列表及身份文件拒绝外部符号链接。并发 Ensure 保持同进程串行初始化；跨进程初始化尚未完成可能安全报错，不能宣称有跨进程事务。
- checkpoint 按既有约定 session/reason/entry/summary 使用 JSON 元组哈希，时间变化不再影响幂等性，分隔符也不会造成碰撞；SessionID 必须与目标一致。
- hard-link 原子发布，首次发布胜出，不覆盖已存在正文。旧时间戳 checkpoint 原样保留；升级首次重试可能新增稳定命名文件，此后幂等。未根据可编辑 Markdown 自动合并旧文件。

### 提醒回执失败

新增测试先复现连续三次 Tick 导致三条系统通知，再修复为一次通知、三次回执尝试。缓存键包含提醒 ID、目标类型/ID 和触发时点；snooze 或修改目标可以重新通知，重试保留首次送达时点，成功/删除/确认后清理缓存。错误日志不包含提醒正文或原始 RPC 错误。

该缓存仅在进程内有效，系统通知 API 也不提供实际展示回执；不宣称端到端 exactly-once 或崩溃恢复完成。

### 续修验证

- 完整 app race：通过，515.744 秒。
- `go test -race ./internal/planning ./internal/workspace -count=1`：通过。
- `go test -p 1 ./internal/... -count=1`：再次全量通过。
- `go build ./...`、`go vet ./internal/...`、`git diff --check`：通过。
- 本轮没有新增 UI 交互或协议变更；验证针对底层文件系统与通知 fake 故障注入，没有重复声称本轮完成新的原生通知/复杂窗口验收。
- 上轮改动已由外部操作暂存；本轮没有改动暂存区、提交 Git 或操作真实用户工作台。

## 证据与项目知识

本会话日志位于 `/Users/jericho/.proma/agent-workspaces/mygo-pilot/b07a22c1-6c8c-4890-a71a-5b16298fa37e/`：`go-baseline.log`、`go-final.log`、`race.log`、`race-ui.log`、`race-final.log`、`sidecar-final.log`、`native-build.log`、`native-runtime.log`；续修证据为 `race-app-complete.log`、`go-continuation-final.log`。

已按当前 `docs/ds-bot-alignment.md` 修正 AGENTS.md 的里程碑入口为 W1–W5，并核验现有命令及框架锁版本；未新增个人画像事实。此报告作为本轮回归的项目证据留存。
