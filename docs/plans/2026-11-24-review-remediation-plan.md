# MyGo Pilot 审查问题修复与回归记录（2026-11-24）

> §0–5 保留初审问题与实施计划。§6 记录本轮修复和验证，§7 记录采用的产品行为。
> §1 保留审查时的现场记录。实施状态、验证范围和剩余风险见 §6。
> 基线 commit：`c3de754ab85e2b3cc7543431feafdad412d95e31`（分支 `dev`）。
> 审查时工作区包含大量未提交改动（已暂存 + 未暂存 + 未跟踪）；不要把 HEAD 当成实际代码。

---

## 0. 给执行模型的硬性约束

1. **先读项目规则**：`AGENTS.md`、`README.md`、`docs/design-tokens.md`、`docs/ds-bot-alignment.md`、`docs/team-runtime-design.md`，以及本批次直接相关的源码/测试。
2. **不要重写工作区**：开始前执行 `git status --porcelain=v1 -uall`、`git rev-parse HEAD`、`git diff --stat`，记录快照。审查期间已观察到工作区被并发修改（`ui_plugins.go`、`ui_session_character.go`、`ui_settings_usage.go` 等），编辑前先重新读取目标文件，禁止用旧快照覆盖别人的改动。
3. **不读取、不输出真实密钥**：不要读取 `sidecar/undefined/.mygo-pilot/agent/auth.json` 的内容；不要打印任何 `.secrets.json`、`auth.json`、Keychain 值、模型 API key。测试只用模拟值。
4. **不触发真实外部服务**：除非用户明确授权，不连接真实模型/MCP/OAuth/付费 API，不向真实 Bot 发消息，不执行真实调度任务。需要外部环境时先标记 BLOCKED。
5. **使用隔离数据**：测试/原生验收使用临时 `HOME`、临时项目和临时团队库；不操作用户已有 App 数据、不迁移用户真实库。
6. **协议改动顺序**：先改 `internal/protocol/protocol.go`，再同步 `sidecar/src/protocol.ts`；同一 PR，逐字段对齐。不要引入第二套身份/Scope。
7. **不升级 MyGo 框架**：`go.mod` 锁定的 mygo 版本不可作为默认修复手段；升级需单独评审。
8. **设计 token 单一来源**：颜色经 `theme.PaletteFor`；字号/圆角/间距/动效取 `internal/theme` 档位；新值先入 theme，例外注释理由。
9. **测试策略**：先写失败用例，再修；UI 测试用 `ui.NewTester` 按无障碍标签找元素；新增 UI 测试跑 `-count=5`；不稳定的测试修或删，不重试掩盖。提交前跑完整门禁（见 §5）。
10. **不要提交/暂存/清理工作区**，除非用户明确要求。提交时不要包含 `auth.json`、`.secrets.json`、`sidecar/undefined/` 等敏感/临时文件。
11. **行号会漂移**：本计划的 `文件:行号` 基于审查时快照；修改前用符号名/函数名重新定位。
12. **不要凭空补产品语义**：遇到“产品是否接受 skipped schedule / 浏览器是否逐次确认 / 私密隔离强度”等决策，标记 BLOCKED 并列出问题，不要自行发明。

---

## 1. 基线与当前验证状态

| 项 | 值 |
|---|---|
| Commit | `c3de754ab85e2b3cc7543431feafdad412d95e31` |
| 分支 | `dev` |
| 工作区 | 审查开始时 131 项未提交状态；约 117 个已暂存、39 个未暂存、3 个未跟踪；审查期间 3 个 UI 文件又出现并发修改 |
| 未跟踪敏感/临时项 | `sidecar/undefined/.mygo-pilot/agent/auth.json`（111 bytes，未读取内容；不得提交） |
| Go 编译 | `go build ./...` 通过 |
| Go vet | `go vet ./internal/...` 通过 |
| diff 空白 | `git diff --check` 通过 |
| Sidecar 类型 | `cd sidecar && bun run typecheck` 通过 |
| Go 全量测试 | **失败**：`internal/cdp TestBrowserSameAndCrossSiteFrames`；单独运行通过（时序/负载相关） |
| Sidecar 测试 | **398 pass / 1 fail**：`delegation/engine.test.ts` 首个用例（`Bun.sleep(10)` 时序）；单独运行通过 |
| 原生 App | 未启动；未做 VoiceOver/IME/真实 WebView/系统选择器验收 |
| 外部服务 | 未连接真实模型/MCP/OAuth/Keychain |
| 发行构建 | 未执行；`mygo.json` 更新 URL 仍是占位、私钥缺失 |

> 执行模型应在自己的环境重新跑这些命令并把实际结果追加到 §6 状态表；不要把本文件的“审查时结果”当成当前结果。

---

## 2. 问题分类与批次

### 2.1 类型

| 类型 | 含义 | 主要风险 |
|---|---|---|
| **T1 不可信输入/路径安全** | 项目内容、模型工具参数、符号链接、目录边界 | 本机文件读取、代码执行、凭据外泄 |
| **T2 凭据/权限/私密隔离** | Secrets、脱敏、权限确认、MCP env、OAuth、私密 Bot、文件权限 | 密钥泄漏、越权、误授权 |
| **T3 数据完整性/存储** | 设置、vault、备份/恢复、迁移、用量账本、锁/事务 | 数据丢失、恢复不一致、账本错误 |
| **T4 后台运行/委派/异步** | Host/Queue/RPC/Delegation/Chat 状态机、取消、重启、分页 | 挂起、丢事件、重复工作、状态错乱 |
| **T5 UI/交互/可访问性** | 导航、空/忙/错态、草稿、焦点、读屏、Token 一致性 | 流程断裂、草稿丢失、用户误导 |
| **T6 测试/发行/文档** | 门禁、发行配置、协议漂移、文档过期 | 不可发布、回归不可信、交接误导 |

### 2.2 批次总览（按依赖顺序，不是简单按 P 排序）

| 批次 | 主题 | 主要类型 | 目的 |
|---|---|---|---|
| **B0** | 基线、隔离与状态表 | T6 | 保护工作区、建立可复现测试环境 |
| **B1** | 阻断性安全边界 | T1 | 先堵住“打开仓库/模型参数 → 本机读取或代码执行” |
| **B2** | 凭据、权限与私密隔离 | T2 | 让密钥存储/注入/脱敏/确认/私密目录形成真实边界 |
| **B3** | 数据完整性与账本 | T3 | 防止设置/备份/队列/用量静默丢数据 |
| **B4** | 后台运行、委派与异步 | T4 | 让所有 Run 可观察、可停止、可对账、可分页 |
| **B5** | UI 状态、导航与可访问性 | T5 | 修完用户能感知的流程断裂和草稿/焦点问题 |
| **B6** | 测试、发行与文档 | T6 | 把门禁变绿、发行配置可落地、文档不再误导 |

**执行原则**：B1 必须先做；B2 依赖 B1 的目录/信任模型；B3 依赖 B2 的 vault/备份设计；B4 可在 B1/B2 后并行推进；B5 依赖 B3/B4 的状态模型；B6 最后收口，但每个批次都要补自己的测试。

### 2.3 类型 × 批次矩阵

| 类型 | B1 | B2 | B3 | B4 | B5 | B6 |
|---|---|---|---|---|---|---|
| T1 不可信输入/路径 | SEC-01/02/03/11 | SEC-04 |  |  |  |  |
| T2 凭据/权限 |  | CRED-01/02/03、SEC-05/06/07/08/10、DATA-02/08、DOC-01 |  |  |  | DOC-01（最终核对） |
| T3 数据完整性 |  |  | DATA-01/03/04/05/06/07/09 |  |  |  |
| T4 后台/委派/异步 |  |  |  | RUN-01..11、DATA-11..17 |  |  |
| T5 UI/可访问性 |  |  |  |  | UI-01..09 |  |
| T6 测试/发行/文档 |  |  |  |  |  | TEST-01/02/03、REL-01、PROTO-01、DOC-01/02 |

### 2.4 问题索引

> 这是执行清单；每项只在一个“主批次”中实现。优先级用于同批次内排序。

| ID | P | 类型 | 主批次 | 位置（审查快照） | 问题摘要 | 修复方向 | 最小验证 |
|---|---|---|---|---|---|---|---|
| SEC-01 | P0 | T1 | B1 | `sidecar/src/runtime/team-tools.ts:115-134,191-229`；`internal/team/team_tools_host.go:212-247,609-618,664-666`；`internal/team/groups.go:35-50`；`internal/team/context.go:118-125`；`internal/team/sections.go:115-156` | 模型可用 `create_bot.projectRoot`/`create_group/update_group.workDir` 指定任意绝对路径；read/grep/ls/find 不需确认；可读团队 DB/vault/auth/SSH；群 workDir 还会使旧结果不可读/会话分叉 | 删除模型可写目录字段或强制用户批准；Host canonical 校验团队根/应用数据/私密目录；群 workDir 必须绝对、存在、历史后冻结 | 传团队根外路径/`/`/相对路径/私密根均拒绝；已有历史改 workDir 被拒或旧结果可读 |
| SEC-02 | P0 | T1 | B1 | `sidecar/src/prompt.ts:246-276`；`sidecar/src/runtime/toolchain.ts:172-178` | `.context/README.md` 跟随 symlink 读取项目外任意文件并注入系统提示词；设备文件可挂起/OOM | `lstat` 拒绝 symlink；realpath 确认在 projectRoot 内；只读普通文件+大小上限 | 临时 symlink 指向外部文件被拒；`/dev/zero` 有上限不阻塞 |
| SEC-03 | P1 | T1 | B1 | `sidecar/src/runtime/toolchain.ts:180-197`；SDK `settings-manager.js:169`、`package-manager.js:1977-2005` | 普通聊天默认 `projectTrusted=true`，执行项目 `.pi/extensions` 代码；无 Workspace Trust | 默认不加载项目扩展；增加显式信任 UI/持久设置；未信任不执行 | 临时 `.pi/extensions` 写标记，未信任不执行 |
| SEC-11 | P1/待验证 | T1 | B1 | `sidecar/src/channel.ts:9-11`；`runtime/store.ts:15`；`keychain.ts:9`；`sidecar/src/rpc/models.test.ts:298-301`；`.gitignore` | 仓库出现未跟踪 `sidecar/undefined/.mygo-pilot/agent/auth.json`（111B，未读内容）；路径字面量 `undefined`；测试脚本未校验 HOME；不 gitignore | 用用户批准删除该目录并轮换可能凭据；`.gitignore` 加 `**/.mygo-pilot/`；所有 home 路径 fail-closed/校验绝对路径；测试显式校验 HOME | `git status` 不再出现；测试在 HOME 缺失时失败而非写 `undefined/` |
| CRED-01 | P1 | T2 | B2 | `internal/team/secrets.go:125-157`；`internal/app/ui_secrets.go:189-191`；`docs/ds-bot-alignment.md:13` | Secrets 实际是 0600 明文 JSON；UI/文档说“安全加密存储/密文值” | 优先加密/Keychain；若不加密，改文案为“0600 明文”并标风险；迁移/版本 | 临时保存模拟值，磁盘无明文（若加密）或 UI 文案准确；文档一致 |
| CRED-02 | P1 | T2 | B2 | `sidecar/src/session.ts:167`；`rpc/history.ts` readSession/searchSessions；`runtime/replay.ts:43-84`；`internal/chat/history.go:118-125`；`chat.go:1259-1271` | 脱敏只在实时 emit；历史回放/搜索返回原始 toolInput/toolResult/text/firstMessage | Go Host/History 在读路径用授权密钥脱敏；sidecar 持久化/读取层补元数据；搜索摘要同样处理 | 模拟密钥转录经 readSession/search 不出现明文 |
| CRED-03 | P1 | T2 | B2 | `internal/team/secrets.go:186-204,278-325`；`context.go:136-147`；`store.go:68,77`；`host.go:70-89,114-128` | `SaveSecret` 先 vaultMu 后 DB；`authorizedSecretsTx` 先 DB 后 vaultMu；单连接下 ABBA，10s 阻塞/潜在永久死锁 | 统一锁序；事务外快照 vault；禁止事务内等待 vaultMu；超时/重试 | 并发 SaveSecret+bindContext 在 100ms 内完成；`-race` 通过 |
| SEC-04 | P2 | T2 | B2 | `internal/team/bots.go:134-156`；`sections.go:115-156`；`sidecar/src/permissions.ts:169-194` | 私密目录用词法 Clean/前缀；大小写/符号链接别名可重叠；shell 只做字面 substring；文档承认非 OS 沙箱 | realpath+卷大小写折叠检测；protected paths canonical；私密 Bot shell 禁用或显式授权；UI/文档改称 best-effort | 大小写/symlink 别名创建私密 Bot 被拒；shell symlink/相对路径读取被拒 |
| SEC-05 | P1 | T2 | B2 | `sidecar/src/permissions.ts:11,249`；`runtime/browser-tools.ts:18-39`；`internal/browser/service.go:264-313` | browser_click/fill/select/navigate/new 不进入确认；可代用户提交表单/购买 | 副作用浏览器动作逐次确认或 per-session grant；预览 URL/元素/输入 | browser_click 产生 permission-request 或拒绝；不能无审批执行 |
| SEC-06 | P1 | T2 | B2 | `sidecar/src/permissions.ts:67-86`；`internal/chat/chat_view.go:223-256` | 权限弹窗隐藏命令/脚本/写入正文/MCP 输入；用户盲批 | 显示脱敏后的命令/参数/路径/diff 摘要；保留展开 | `echo TOPSECRET` 预览可见且不含模拟密钥 |
| SEC-07 | P1 | T2 | B2 | `sidecar/src/mcp.ts:29-38`；`main.ts:188-192`；`internal/pi/process.go:77-89`；`runtime/toolchain.ts:91-99` | MCP stdio 继承全量 env（含模型 key）；每个已分配 MCP 拿到 Bot 全部团队密钥 | env 白名单（PATH/HOME/locale）；不继承 provider key；按 server/密钥逐项授权；删除时撤销 | fake MCP 看到的 env 不含 ANTHROPIC/未授权团队密钥 |
| SEC-08 | P2 | T2 | B2 | `sidecar/src/keychain.ts:113-149`；`mcp.ts:134-139`；`mcp-oauth.ts:63-69,224-226,305-316`；`internal/app/ui_capabilities.go:304-311` | OAuth identity 只按 server name；改 URL path 复用旧 token；删除不清理；Keychain 失败静默明文；`security -w` 暴露 argv；Windows `cmd start` 注入面 | identity 用 URL+配置哈希；删除/停用 revoke；Keychain 失败提示/拒绝 fallback；安全打开 URL | 改 URL path 不复用 token；删除后 secret 不存在；Keychain 失败有提示；Windows 待验证 |
| SEC-10 | P2 | T2 | B2 | `sidecar/src/runtime/secrets.ts:22-30,51`；`internal/team/secrets.go:178-182` | 1–3 字符密钥注入但不脱敏；短值明文进入 tool_result/UI | Go/sidecar 统一最低长度（或短值不注入）；短密钥拒绝保存 | 3 字符密钥保存被拒或注入后仍脱敏 |
| DATA-02 | P1 | T2 | B2 | `internal/team/store.go:122-157`；`restore.go:171-180,263-274`；`secrets.go:96-101` | Team Backup/Restore 只处理 DB/WAL/SHM，不含 `.secrets.json`；恢复后元数据与值错配/越权；忽略 `-journal` | vault 纳入备份（加密+摘要），DB+vault 原子恢复；处理 `-journal`；明确迁移/版本 | 备份→改 scope/删密钥→恢复后值/scope 自洽；旧 journal 不污染 |
| DATA-08 | P2 | T2 | B2 | `internal/services/settings/settings.go:145,152`；`internal/workspace/workspace.go:129-181`；`internal/team/store.go:60-65` | settings 0644、workspace 0755/0644；已有 team.db 不 chmod；`~/.mygo-pilot` 可能先被 0755 创建 | 统一 0700 目录/0600 文件；打开时收紧已有文件；测试权限 | 临时 HOME 权限正确；旧 0644 被收紧 |
| DATA-01 | P1 | T3 | B3 | `internal/services/settings/settings.go:141-153`；`internal/app/app.go:202-204`；`ui_settings_controls.go:41-52` | settings 直接 `os.WriteFile` 截断；损坏后回退默认且拒绝保存；无备份/修复 | temp+sync+rename+last-known-good；损坏可修复；0600 | 模拟写失败旧文件完整；半截 JSON 可恢复 |
| DATA-03 | P1 | T3 | B3 | `internal/team/groups.go:237-239`；`group_posts.go:308,461`；`group_queue.go:100-117,161-201`；`goal_review.go:64-69`；`handoff_queue.go` | 任意群编辑 bump revision → 取消 pending Goal review/Handoff 回传/draft；`goal_posts` 去重使 review 永不重排；单个 Abort 失败短路整个队列 | 区分语义/展示 revision；一次性投递可重排/attention；按条目隔离错误 | 改名不丢 review/return；Abort 失败其他队列继续 |
| DATA-04 | P2 | T3 | B3 | `internal/team/migration_v12.sql:81-102`；`usage_overview.go:105-126`；`ui_settings_usage.go` | v12 不回填 `run_timestamps`；24h/7d/30d 静默漏掉升级前 Run；`UndatedMain` 不展示 | 回填可用时间或显示 undated 计数/未计入说明 | v11→v12 后 24h 有 undated 提示或回填 |
| DATA-05 | P2 | T3 | B3 | `internal/team/secrets.go:278-325`；`ui_settings_dsbot.go:265-266` | `last_used_at` 每次 bindContext 都更新；UI 显示“最近使用”但未真实使用 | 改文案“最近加载”或记录真实注入/使用事件 | 打开会话不执行命令不更新；或文案准确 |
| DATA-06 | P2 | T3 | B3 | `internal/workspace/workspace.go:129-169` | 先 Mkdir 后写 identity；失败留下无 identity 目录；后续 Ensure 永久失败 | 原子创建（temp+rename）或失败清理；修复/隔离入口 | 模拟 identity 写失败可重试成功或可修复 |
| DATA-07 | P2 | T3 | B3 | `internal/team/store.go:68,159-169`；`usage_overview.go:101`；`host.go:232-258` | 所有读走 IMMEDIATE 写事务；用量全量扫描可占唯一连接；终态写入 busy 5s 后失败、无重试 | 只读查询用 read-only/直接 query；终态写入重试/attention；大团队测试 | 并发 UsageOverview+recordTransition 不丢终态 |
| DATA-09 | P3 | T3 | B3 | `internal/migration/migrate.go:27-72`；`sidecar/src/rpc/import.ts:13-35`；`internal/sessions/store.go:157-168` | 旧会话迁移无幂等台账；重试重复导入；坏行静默跳过；当前无生产调用方 | 稳定请求键/导入台账；坏行计数/报错；补测试 | 同源重试两次只一份；截断文件报失败 |
| RUN-01 | P1 | T4 | B4 | `internal/team/team_tools_host.go:499-505,551-561`；`host.go:148-169`；`group_queue.go:214-228`；`internal/chat/team.go:107-110`；`manager.go:420-426` | Bot-to-Bot direct Run 无 Chat 视图；`TrackQueuedRun` 拒绝 direct；权限/提问事件被丢弃；Run 挂起/历史不补 | 支持 direct Bot 隐藏视图或禁止交互工具；事件宿主/对账 | 子 Run permission 事件可操作或明确失败 |
| RUN-02 | P1 | T4 | B4 | `sidecar/src/runtime/toolchain.ts:125-126`；`questions.ts:29-39`；`permissions.ts:250-262`；`session.ts:181-190`；`manager.go:420-425` | 委派子会话无条件挂 ask_user，且可触发权限确认；子会话无 view，事件丢弃；永久挂起并占池槽 | 子会话移除交互工具或建立父子事件路由/超时回滚 | 子 Agent ask_user/permission 在限定时间内失败或可操作 |
| RUN-03 | P1 | T4 | B4 | `sidecar/src/rpc/delegation.ts:12,22-40,78-87`；`session.ts:181-190`；`internal/chat/chat.go:1100-1105` | engines 表从未被填充；stopDelegation 必失败；Go 忽略错误 | 创建引擎时登记/统一 engineFor；错误可见 | running/pending 停止成功且状态 stopped |
| RUN-04 | P1 | T4 | B4 | `sidecar/src/rpc/delegation.ts:14-17`；`registry.ts:146-158`；`engine.ts:106-115`；`main.ts` | reconcileStale 启动未调用；重启后 running/pending 永久不结算；pending 可被重新执行 | 启动/首次 RPC 前 reconcile；running/pending→interrupted；不重放 | 重启后 interrupted 且不派发 |
| RUN-05 | P2 | T4 | B4 | `internal/pi/transport.go:150-180`；`sidecar/src/main.ts:119-157`；`session-lifecycle.ts` | ctx 超时只删本地 pending，不通知 sidecar；CreateSession/InstallSkill 可能幽灵成功 | 增加 request cancel/幂等 receipt；创建类可对账；超时清理 | 慢 CreateSession 超时后不留下未登记会话 |
| RUN-06 | P1 | T4 | B4 | `internal/chat/manager.go:327-344`；`chat_view.go:786-792,825-837` | CreateSession/prepare 失败写 connErr，但 UI 只在 client==nil 显示；composer 永久禁用、无错误/重试 | 增加会话级错误/重试；prepare 失败显示；删除/停止失败同样可见 | fake client 失败时聊天页错误+重试可见 |
| RUN-07 | P2 | T4 | B4 | `internal/chat/history.go:127-137`；`manager.go:285-292,533-537`；`chat_view.go:834-837` | 离线“继续此会话”把只读变活会话，prepare 早退；ready 永不关闭、无错误 | continue 检查 Client；失败保持只读/显示错误；重连重试 | 离线继续只读或明确错误，不出现死 composer |
| RUN-08 | P2 | T4 | B4 | `team_tools_host.go:373-447,449-510,540-565`；`group_posts.go:137-156`；`team-tools.ts:173-188` | Bot 互发/everyone 群无 hop/depth/rate 上限；可无限唤醒/扇出 | hop/预算/未决上限/attention；测试 A↔B 循环 | N 跳后拒绝/暂停且可见 |
| RUN-09 | P2 | T4 | B4 | `team_tools_host.go:757-777`；`ui_secrets.go:156-170`；`team_tools_host.go:223-241,605-621`；`bots.go:195-198`；`groups.go:189-191`；`team_tools_host.go:311-341`；`host.go:123-142` | 群 request_secret 建到私聊并谎称已展示；create requestId 重试冲突/重复群；stop_bot 随机停一个/旧角色快照 | 群内显示或拒绝；create 查回/upsert；stop 支持 context/全部并重查角色 | 群密钥卡片可见或明确拒绝；重复 create 返回原实体；降权 stop 拒绝 |
| RUN-10 | P2 | T4 | B4 | `team_tools_host.go:664-667`；`context.go:119-123`；`groups.go:205-239`；`session-lifecycle.ts:144-147` | 群空闲但 sidecar live session 仍在时改 workDir；同一 session 新 root → `session project mismatch`，后续 Run 持续失败 | 改 workDir 前关闭/重建 live session；或禁止有历史后改；测试 | 改 workDir 后下一次 Run 成功或明确阻止 |
| RUN-11 | P2 | T4 | B4 | `internal/team/automation_queue.go:184-217`；`internal/services/automation/automation.go:36-73,287-352,419-496`；`group_queue.go:26-34` | 错过的周期触发静默跳过、无 audit/attention；无 per-task timezone；DST 规则未定义 | 定义跳过/补跑/attention；任务时区；DST 测试 | 休眠跨 daily 有 attention/补跑；DST gap/overlap 符合定义 |
| DATA-11 | P3 | T4 | B4 | `sidecar/src/delegation/registry.ts:134-143`；`rpc/delegation.ts:58-62` | `fullText` 随列表/事件越过协议面，载荷膨胀 | list/event 一律 stripFull；仅显式结果查询可拿全文 | listDelegations 响应不含 fullText |
| DATA-12 | P2 | T4 | B4 | `sidecar/src/delegation/engine.ts:189-214` | `continue_delegation` 把用户指令写入 fullText，新回答丢失 | 新建文本捕获；不把 message 当结果 | continue 后 fullText 含新回答、不含指令 |
| DATA-13 | P2 | T4 | B4 | `sidecar/src/session.ts:181-190`；`runtime/session-lifecycle.ts:192-205,291-298`；`runtime/events.ts:56-61` | 子会话事件被盖父 runId；子失败可改写父 lastOutcome；非法 sessionId/runId 配对 | 子事件独立作用域/不写父终态；事件归属校验 | 子失败后父终态不变 |
| DATA-14 | P2 | T4 | B4 | `internal/pi/client.go:249-259` | QuiesceRun 先 endNativeRun 再 RPC；失败后 sidecar Run 仍在但 native 调用被拒 | 等 RPC 成功再 forget；失败回滚/保留并报错 | quiesce 失败后 native 仍可用或明确恢复 |
| DATA-15 | P1/P2 | T4 | B4 | `sidecar/src/rpc/history.ts:97-103`；`runtime/replay.ts:24-30,89`；`internal/pi/transport.go:57`；`sidecar/src/main.ts:57` | readSession 每页带全部 toolResult、无字节上限；>64 MiB 触发读限断整条连接；O(n²) | 按字节分页/toolResult 独立游标/图片按需；响应远低于 64 MiB | 大会话分页读取不断连 |
| DATA-16 | P2 | T4 | B4 | `sidecar/src/rpc/history.ts:59-88`；`internal/chat/history.go:147-233` | 搜索用实时重排列表 offset 分页；并发写入重复/漏项 | 稳定复合游标/搜索 revision；变化重置 | 并发改 modifiedMs 分页不重不漏 |
| DATA-17 | P2 | T4 | B4 | `internal/chat/chat.go:1370-1380,1530-1537`；`manager.go:471-504` | 首个 assistant 前失败时错误拼到上一条 done 回复或丢失 | 当前 Run 占位/独立错误消息；不改旧回复 | 无 assistant 事件失败出现独立错误，旧消息不变 |
| UI-01 | P1 | T5 | B5 | `internal/app/ui_settings_dsbot.go:55,66-72,138-146,179-193`；`ui_team.go:265`；`ui_skeleton.go` | 加载/失败显示为“无团队/无群/无密钥”；错误不可见；可重复初始化团队；骨架屏未接线 | loading/empty/error/retry 状态机；未加载完成禁用初始化；接线骨架 | 慢/失败 store 不显示空态、按钮禁用、错误可见 |
| UI-02 | P1 | T5 | B5 | `ui_sidebar.go:59-60,671-675,768-770,846-850`；`ui_settings_dsbot.go:381-389`；`ui_team_route.go:258-274`；`ui_team_forms.go:43-58` | 创建/编辑 Bot、配置群聊、预设创建 Bot 被 navigate→openTeamHub 立即挂起 | 保留新建表单意图或直达表单；只挂起非本次表单 | 点击创建后编辑器可见，不是草稿横幅 |
| UI-03 | P2 | T5 | B5 | `chat_view.go:806-818`；`chat.go:779-788`；`manager.go:272-275`；`team.go:291-300` | 空会话切模型/开计划丢 input/pending；团队拒绝时已有新草稿则丢原 text/files | 重建迁移输入态；拒绝始终恢复/合并原草稿 | 切模型后草稿仍在；团队拒绝附件不丢 |
| UI-04 | P2 | T5 | B5 | `ui_sidebar.go:321-323`；`ui_team.go:164-166,229-243`；`ui_secrets.go:61-65`；`ui_team.go:250-264,431-463`；`ui_sidebar.go:781-856`；`group_posts.go:238-319`；`ui_team_messages.go:165-190` | 群页切团队失败；初始化成功迟到抢导航；新群侧栏未接线；群 Bot 发言显示“你” | 统一团队路由状态/代次；清理 group；按 actor 渲染；接线或删重复组件 | 群页切团队成功；初始化不抢页；Bot 发言显示名称 |
| UI-05 | P2 | T5 | B5 | `ui_settings_dsbot.go:40-45,400-402`；`ui_settings_dialog.go:85-96,121-135,242-255`；`ui_sidebar.go:328-338`；`ui_secrets.go:230-248` | 设置内“前往模型设置”不清 query/不加载；“选择工作区文件夹”退到数据页；预设删除无确认；聊天密钥卡片失败无反馈 | 统一设置路由并清 query/加载；原生目录选择；删除确认；卡片显示 teamUI.err | 跳转后模型页加载；目录选择器打开；删除需确认；卡片显示失败 |
| UI-06 | P2 | T5 | B5 | `ui_settings_controls.go:80,140`；调用点；`ui_settings_dialog.go:156-174`；`ui_bot_session_settings.go:384`；`ui_settings.go:102,171,232,385` | a11y label 是内部 key；Tab 顺序先导航后搜索；部分输入缺 IME Escape 保护 | 分离 key/label；修 Tab 顺序；补 protectIMEEscape；测试按 a11y label | VoiceOver 读用户文字；Tab 先搜索；IME Escape 不退页（实机） |
| UI-07 | P2 | T5 | B5 | `app.go:369-381`；`manager.go:613-643,748-756`；`chat_navigation.go:405-408`；`ui_team.go:418-426`；`scoped_history.go:41-47` | 非聊天页删主会话留下悬空 a.chat；跨项目归档行被当 scoped preview 静默忽略 | 删除清理 a.chat/docks/projectChats；归档行独立类型，仅 team 搜索走 preview | 删除后不回选已删会话；跨项目归档可打开 |
| UI-08 | P2 | T5 | B5 | `chat/history.go:109-125`；`chat.go:1252-1266,1289-1313`；`app.go:580-581`；`session_manager.go:257-262` | 历史回放 tool-start/end 写入 Terminal AgentOutput，污染实时账本 | 回放过滤 tool 事件或 sink 忽略 replay/history-only | 打开历史不改 Terminal 输出 |
| UI-09 | P3 | T5 | B5 | `ui_sidebar.go:250,266,402,611,725,756`；`ui_kit.go:37`；`ui_settings_dialog.go:108,156,179,220` | 大量魔法数绕过已有 theme 档位 | 先入 theme 再引用；例外注释；扫描回归 | 无新增无注释魔法数；主题/缩放一致 |
| TEST-01 | P2 | T6 | B6 | `internal/cdp/frames_test.go:42` | 全量跑 cdp 帧测试失败；单跑通过；固定等待/frame 数 | 轮询条件到 deadline；修 fixture；不重试 | 全量+`-count=5` 绿 |
| TEST-02 | P2 | T6 | B6 | `sidecar/src/delegation/engine.test.ts:58-70` | 10ms sleep 后断言 completed；全量负载下失败 | 改 promise/signal 同步；不重试 | 全量 bun test 绿 |
| TEST-03 | P1 | T6 | B6 | 跨批次 | 新增安全/委派/草稿/分页/权限回归缺失 | 每个批次先写失败测试；补 fake/故障注入 | 每项有对应回归 |
| REL-01 | P1 | T6 | B6 | `mygo.json:21-25`；`docs/release.md:53-56` | 更新 URL 是 `downloads.example.com`；私钥缺失；发行构建不可用 | 真实 feed+密钥或明确无更新开发模式；构建验收 | 隔离环境构建/更新 manifest 通过或明确阻断 |
| PROTO-01 | P3 | T6 | B6 | `sidecar/src/protocol.ts:Request.method` 联合；`SessionRequest.noDelegation` | TS 联合类型落后实际方法表；noDelegation 为 TS 单侧内部字段 | 更新类型声明；保持注释；不需要协议版本变更 | `bun typecheck`；无运行时影响 |
| DOC-01 | P1 | T6 | B2/B6 | `docs/ds-bot-alignment.md`、`ui_secrets.go`、`docs/team-runtime-design.md` | “密文/加密存储”“子会话无 ask_user”“W1–W5 完成”等描述与实际不符 | 在对应批次修正文案/文档；明确 best-effort/未验收边界 | 文档与代码一致；审查报告引用可追溯 |
| DOC-02 | P2 | T6 | B6 | `docs/ds-bot-alignment.md`、`docs/regression-2026-11-23.md`、`docs/design-tokens.md` | 历史状态/测试数量/“全绿”结论过期；当前全量门禁为红 | 以实际命令/日志更新状态；区分历史记录与当前结论；链接本计划 | 文档不再把旧结果当当前结果 |

---

## 3. 批次执行计划

### B0 — 基线、隔离与状态表（先做，不改代码）

**目标**：让后续每个批次可复现、可回滚，不碰用户真实数据。

**步骤**
1. 记录 `git rev-parse HEAD`、`git status --porcelain=v1 -uall`、`git diff --stat`、`git diff --cached --stat`。
2. 确认 `sidecar/undefined/.mygo-pilot/agent/auth.json` 仍在且未被暂存；**不要读取内容**。在状态表标记“待用户批准删除/轮换”。
3. 建立临时 HOME（如 `mktemp -d`），后续 Go/Bun 测试、原生验收都用它；不修改真实 `~/.mygo-pilot`。
4. 跑基线命令并记录（见 §5）。已知红测：`internal/cdp`、`sidecar/src/delegation/engine.test.ts`；不要用重试掩盖。
5. 复制本文件的“问题索引”到状态表（§7），标记 TODO/DOING/BLOCKED/DONE。

**DoD**：有 commit/工作区快照、基线日志、隔离 HOME、状态表；没有修改代码。

---

### B1 — 阻断性安全边界（P0）

**目标**：先堵住“打开不可信仓库/模型工具参数 → 本机文件读取或代码执行”。

**任务顺序**
1. **SEC-02**（最小、独立）：`readProjectContext` 加 `lstat`/realpath/大小上限；先写临时 symlink 失败测试。
2. **SEC-03**：普通聊天默认不加载项目扩展；增加 Workspace Trust 设置/首次提示。先写临时 `.pi/extensions` 标记测试。
3. **SEC-01**：移除/限制模型可写目录；Host 校验团队根；群 workDir 绝对/存在/历史后冻结。先写 `HandleTeamCall` 拒绝测试。
4. **SEC-11**：home 路径 fail-closed；`.gitignore` 加 `**/.mygo-pilot/`；与用户确认删除 artifact/轮换凭据；测试脚本显式断言 HOME。

**文件冲突提示**：`sidecar/src/prompt.ts`、`runtime/toolchain.ts`、`runtime/team-tools.ts`、`internal/team/team_tools_host.go`、`groups.go`、`context.go`、`sections.go`、`.gitignore`。

**DoD**
- 临时仓库 `.context` symlink 不越界；项目扩展未信任不执行；模型无法把 Bot/群根设到团队根外；`sidecar/undefined` 不再产生。
- 新增测试（Go/Bun）全绿；`go build ./...`、`go vet`、`bun typecheck` 通过。
- 不读取/提交任何真实密钥。

**工作量**：中（约 3–7 天，取决于 Workspace Trust UI）。

---

### B2 — 凭据、权限与私密隔离（P1/P2）

**目标**：让 Secrets 的存储、注入、脱敏、确认、备份、私密目录形成真实边界。

**任务顺序**
1. **CRED-01 + DATA-02 + DATA-08**：先定义 vault 方案（加密/Keychain 或明确 0600 明文）；同步备份/恢复、文件权限、UI/文档文案。**这是设计决策，先标 BLOCKED 等用户确认是否必须加密。**
2. **CRED-03**：修锁序（可与 vault 方案分开）；并发 `-race` 测试。
3. **CRED-02**：历史回放/搜索脱敏；Go Host + sidecar 测试。
4. **SEC-06 + SEC-05**：权限预览可读化 + 浏览器副作用确认/grant。
5. **SEC-07 + SEC-08 + SEC-10**：MCP env 白名单/分密钥授权；OAuth identity/revoke/Keychain；短密钥下限。
6. **SEC-04**：私密路径 canonical/大小写；shell 策略；文档改 best-effort。

**文件冲突提示**：`internal/team/secrets.go`、`store.go`、`restore.go`、`internal/app/ui_secrets.go`、`ui_settings_dsbot.go`、`sidecar/src/permissions.ts`、`runtime/secrets.ts`、`mcp.ts`、`mcp-oauth.ts`、`keychain.ts`、`runtime/history.ts`、`runtime/replay.ts`、`docs/*`。

**DoD**
- 模拟密钥不在历史/搜索/日志/权限预览中出现；MCP 看不到未授权 key；锁序并发测试通过；备份/恢复 DB+vault 自洽；短密钥不注入或可脱敏。
- 浏览器 click/fill/navigate 有确认或 grant；权限弹窗能看见脱敏后的真实命令。
- 文档不再声称“加密存储”除非实现加密。

**工作量**：大（约 1–2 周，vault/OAuth/Windows 部分取决于范围）。

---

### B3 — 数据完整性与账本（P1/P2/P3）

**目标**：设置、队列、用量、工作台、迁移不再静默丢数据。

**任务顺序**
1. **DATA-01**：settings 原子写 + last-known-good + 修复入口。
2. **DATA-03**：群 revision 语义拆分；一次性 Goal review/Handoff/draft 可重排/attention；队列按条目隔离错误。
3. **DATA-04 + DATA-05 + DATA-07**：用量 undated/回填、真实 last-used、只读事务/终态重试。
4. **DATA-06**：workspace identity 原子创建/修复。
5. **DATA-09**：迁移幂等/坏行报告（当前无生产调用方，最后做）。

**文件冲突提示**：`internal/services/settings/settings.go`、`internal/team/groups.go`、`group_queue.go`、`goal_review.go`、`handoff_queue.go`、`usage_overview.go`、`workspace/workspace.go`、`migration/migrate.go`、`internal/app/ui_settings_usage.go`。

**DoD**
- 故障注入下旧 settings 保留；群改名不丢 review/return；用量窗口显示 undated；并发读写不丢终态；工作台 identity 失败可修复；迁移重试不重复。
- 新增测试 + `-race`。

**工作量**：中（约 5–8 天）。

---

### B4 — 后台运行、委派与异步（P1/P2）

**目标**：所有后台 Run 都有事件宿主、可停止、可对账；历史读取不会拖垮连接。

**任务顺序**
1. **RUN-02 + RUN-03 + RUN-04**：委派子会话交互工具策略、引擎登记、启动对账。先写 running/pending 停止与重启测试。
2. **RUN-01 + RUN-06 + RUN-07**：Bot-to-Bot direct view/事件宿主；Chat prepare 错误/重试；离线 continue。
3. **DATA-15**：readSession 字节分页/大小上限；大会话断连测试。
4. **DATA-12 + DATA-13 + DATA-14**：continue 文本、子事件父 runId、Quiesce 顺序。
5. **RUN-05 + DATA-16 + DATA-17**：RPC 取消/幂等、搜索稳定游标、session-end 错误归属。
6. **RUN-08 + RUN-09 + RUN-10 + RUN-11 + DATA-11**：Bot 消息上限、团队工具状态机、workDir/session mismatch、调度语义、fullText 投影。

**文件冲突提示**：`internal/team/host.go`、`team_tools_host.go`、`group_queue.go`、`internal/chat/team.go`、`manager.go`、`chat.go`、`history.go`、`internal/pi/transport.go`、`sidecar/src/rpc/delegation.ts`、`delegation/engine.ts`、`registry.ts`、`runtime/session-lifecycle.ts`、`rpc/history.ts`、`runtime/history.ts`。

**DoD**
- running/pending 可停止；重启后 interrupted 不重放；子 Agent 交互明确失败/可操作；Bot-to-Bot 权限事件可见；prepare 失败有错误/重试；大会话不断连；搜索分页稳定；错误归属正确。
- 每个修复有 fake/fault-injection 回归。

**工作量**：大（约 1–2 周；委派/队列状态机重构占大头）。

---

### B5 — UI 状态、导航与可访问性（P1/P2/P3）

**目标**：修完用户能直接感知的流程断裂、草稿/焦点丢失、误导状态。

**任务顺序**
1. **UI-01 + UI-02**：设置三态 + 入口表单不被 navigate 挂起（核心流程）。
2. **UI-03 + UI-07**：草稿/附件迁移；删除/归档视图清理。
3. **UI-04 + UI-05**：团队导航/群归属；设置跳转/目录选择/删除确认/密钥卡片错误。
4. **UI-06**：a11y label/Tab/IME。
5. **UI-08 + UI-09**：历史回放不污染 Terminal；token 清理。

**文件冲突提示**：`internal/app/ui_sidebar.go`、`ui_settings_dsbot.go`、`ui_settings_dialog.go`、`ui_team.go`、`ui_team_route.go`、`ui_team_forms.go`、`ui_secrets.go`、`internal/chat/chat_view.go`、`chat.go`、`history.go`、`manager.go`。

**DoD**
- 880×580 / 1180×780、明暗、键盘、VoiceOver、中文 IME 实机检查；新增 UI 测试 `-count=5`。
- 创建/编辑入口直达表单；慢/失败有状态；草稿不丢；群 Bot 发言归属正确；a11y label 是用户文字。

**工作量**：中（约 5–8 天 + 原生验收）。

---

### B6 — 测试、发行与文档（P1/P2/P3）

**目标**：门禁变绿、发行可落地、文档不再误导。

**任务**
1. **TEST-01 + TEST-02**：修 cdp/delegation 时序测试；不重试。
2. **TEST-03**：把 B1–B5 的关键回归纳入全量门禁。
3. **REL-01**：真实更新 URL/密钥或明确无更新开发模式；隔离构建验收。
4. **PROTO-01**：更新 TS `Request.method` 联合类型；保留 `noDelegation` 注释。
5. **DOC-01/02**：修正“加密存储”“子会话无 ask_user”“W1–W5 完成/测试全绿”“私密=强隔离”等过期描述；把本计划链接到 docs 索引。

**DoD**
- `go test -p 1 ./internal/... -count=1`、`bun test`（隔离 HOME）、`bun run typecheck`、`go build ./...`、`go vet ./internal/...`、`git diff --check` 全绿。
- 发行构建在授权环境通过，或明确记录为什么不能发布。
- 文档与实际状态一致。

**工作量**：小到中（约 3–5 天 + 发行协调）。

---

## 4. 跨批次技术决策（先定，避免反复返工）

1. **路径授权**：目录是“用户授权”，不是“模型参数”。所有模型可写目录字段必须删除或经用户确认；Host 是唯一权威。
2. **后台 Run 事件宿主**：任何 Host/Engine 派发的 Run（群、Bot-to-Bot、自动化、委派子会话）都必须有可注册的事件接收者；交互工具要么有 UI，要么禁用。
3. **凭据权威**：vault 存储、注入范围、脱敏、备份/恢复必须同一设计。不要在不加密的 vault 上宣称加密；不要给 MCP 全量密钥；不要在历史路径漏脱敏。
4. **队列语义**：区分“配置 revision”和“投递有效性”；Host 生成的一次性投递失败必须 attention/可重排；单个错误不能短路全局。
5. **协议取消**：长操作需要 request-scoped cancel 或幂等 receipt；超时不能只删本地 pending。
6. **历史读取**：按字节/toolResult 分页，单响应远低于 64 MiB；搜索用稳定游标，不用实时排序 offset。
7. **UI 状态所有权**：`a.chat`、`projectChats`、docks、history-only、hidden background chats 必须有明确 owner/generation；删除/切换/迟到回调都要校验。
8. **测试可信度**：不稳定的 sleep/固定 frame 数一律改条件同步；不通过重试变绿。

---

## 5. 验证命令与门禁

### 5.1 每个批次至少跑

```bash
go build ./...
go vet ./internal/...
git diff --check
(cd sidecar && bun run typecheck)
go test -p 1 ./internal/... -count=1
(cd sidecar && HOME="$(mktemp -d)" USERPROFILE="$HOME" bun test)
```

### 5.2 针对性测试

```bash
# 并发/锁/队列
go test -race ./internal/team ./internal/chat ./internal/workspace -count=1

# UI 新增/受影响
go test ./internal/app ./internal/chat -count=5

# CDP/委派
go test ./internal/cdp -run TestBrowserSameAndCrossSiteFrames -count=5
(cd sidecar && bun test src/delegation/engine.test.ts src/rpc/delegation.test.ts)
```

### 5.3 原生验收（B5/B6）

- 使用临时 HOME + 临时项目/团队库；不调用真实模型/MCP/OAuth。
- 覆盖 880×580、1180×780、明暗主题、键盘 Tab/Escape、VoiceOver、中文 IME、窄窗。
- 桌面端截图/日志只作为本轮证据，不替代跨平台运行验收。

### 5.4 发行

- 需要真实的 `updates.url` 与 `mygo-update.key`；没有时标 BLOCKED，不要伪造发行成功。
- 隔离环境运行 `go tool mygo build -skip-dmg`，检查更新 manifest；记录实际命令/结果。

---

## 6. 实施记录与验收范围

> 各项列出实现入口和验证边界。真实服务授权、跨平台运行与公开发行另计。

| ID | 状态 | 负责人 | 证据（commit/测试/日志） | 剩余风险/备注 |
|---|---|---|---|---|
| SEC-01 | 已实现 | Codex | team_tools_host.go、groups.go | Host 拒绝模型指定目录，群有历史后冻结目录 |
| SEC-02 | 已验证 | Codex | prompt.context.test.ts | 外部链接测试，限制普通文件读取大小 |
| SEC-03 | 已实现 | Codex | toolchain.sdk.test.ts、ui_settings_regression_test.go | 普通聊天默认禁用项目扩展，用户按真实目录显式信任并可撤销 |
| SEC-11 | 已实现 | Codex | home.ts、.gitignore | 本轮基线未见旧凭据文件 |
| CRED-01 | 已验证 | Codex | credentials.go、TestLegacyVaultMigratesAndRestoreRequiresReentry | 旧库在系统凭据库写入并逐项校验后删除原明文，自动测试使用内存凭据库 |
| CRED-02 | 已实现 | Codex | runtime/secrets.ts、team/history.go、run_result.go | 新会话在 SDK 落盘前脱敏；已有转录读取时遮盖当前已知值，历史上已删除或轮换的旧值无法追溯 |
| CRED-03 | 已实现 | Codex | context.go、secrets.go | 两条路径统一先取 vault 锁 |
| SEC-04 | 已实现 | Codex | bots.go、permissions.security.test.ts、ui_settings_dsbot.go | 应用层真实路径保护和 Shell 限制，界面说明隔离边界 |
| SEC-05 | 已验证 | Codex | sdk_integration_test.go | 当前逐次确认浏览器副作用 |
| SEC-06 | 已实现 | Codex | permissions.ts、permissions.security.test.ts、chat_view.go | 权限卡可展开脱敏预览，按动作显示命令、URL、修改片段或 MCP 参数摘要 |
| SEC-07 | 已实现 | Codex | mcp.ts、toolchain.ts | stdio 继承 SDK 白名单，按连接器配置解析密钥引用 |
| SEC-08 | 已实现 | Codex | keychain.test.ts、mcp.ts、mcp-oauth.ts | 系统凭据库故障显式返回错误；端点/配置参与身份，停用、修改和移除触发撤销；未连接真实 OAuth 服务 |
| SEC-10 | 已实现 | Codex | secrets.go、runtime/secrets.ts | 短值拒绝保存和注入 |
| DATA-02 | 已验证 | Codex | store.go、restore.go、review_regression_test.go | 先生成并清理临时快照再发布；恢复保留元数据和授权，需重新录入；旧 journal 一起处理 |
| DATA-08 | 已实现 | Codex | store.go、workspace.go、settings.go | Unix 目录 0700 / 文件 0600；Windows ACL 未实机验证 |
| DATA-01 | 已验证 | Codex | settings.go、TestCorruptSettingsRecoverAndRepair | 原子替换及上次有效备份；双份损坏时界面允许保留原件再修复 |
| DATA-03 | 已实现 | Codex | group_queue.go、group_posts_test.go | 展示编辑保留待投递记录；影响接收方的变更使一次性投递进入需关注状态，失败按条目隔离 |
| DATA-04 | 已实现 | Codex | ui_settings_usage.go | 有时间筛选时显示无日期记录数 |
| DATA-05 | 已实现 | Codex | ui_secrets.go | 展示最近加载时间 |
| DATA-06 | 已实现 | Codex | workspace.go | 临时目录完整初始化后发布 |
| DATA-07 | 已验证 | Codex | store.go、TestWALUsageSnapshotDoesNotBlockWriter | 并行 WAL 读快照，终态写入对 SQLite 锁冲突做有界重试 |
| DATA-09 | 已实现 | Codex | migration/migrate.go、rpc/import.ts | 来源 ID 去重，损坏 JSONL 返回错误 |
| RUN-01 | 已实现 | Codex | host.go、chat/team.go、group_run_test.go | 后台直聊在派发前注册视图；群会话密钥请求返回明确错误 |
| RUN-02 | 已实现 | Codex | runtime/toolchain.ts | 子会话禁用 ask_user |
| RUN-03 | 已实现 | Codex | delegation/engine.ts、rpc/delegation.ts | 按委派 ID 查找活动引擎 |
| RUN-04 | 已实现 | Codex | main.ts | 接受 RPC 前先对账 |
| RUN-05 | 已实现 | Codex | transport.go、rpc/sessions.ts、rpc/resources.ts | 超时通知 sidecar；阻止失效创建返回和安装目录的迟到提交 |
| RUN-06 | 已实现 | Codex | chat/chat_view.go | 显示会话准备错误和重试入口 |
| RUN-07 | 已实现 | Codex | chat/history.go、history_disconnect_test.go | 离线保留只读记录，重连可再次继续 |
| RUN-08 | 已验证 | Codex | wake_budget.go、TestWakeBudgetTracksFanoutAndDurableDepth | 同一用户任务跨接收方最多 4 跳、16 次；达到上限写入持久提示，团队页和设置页可确认 |
| RUN-09 | 已验证 | Codex | team_tools_host.go、TestModelCreateReceiptsAndHostOwnedRoots | 创建按请求键返回原收据；停止前重查角色及目标运行；群密钥请求明确拒绝 |
| RUN-10 | 已实现 | Codex | groups.go | 已有上下文或消息时冻结工作目录 |
| RUN-11 | 已实现 | Codex | automation_queue.go、services/automation、ui_automation.go | 累计遗漏提示由用户决定是否补跑；每任务指定时区，夏令时不存在的时刻跳过，重复时刻只取第一次 |
| DATA-11 | 已实现 | Codex | delegation/registry.ts | 全文只在读取结果时返回 |
| DATA-12 | 已实现 | Codex | delegation/engine.ts | 继续委派取子会话实际回复 |
| DATA-13 | 已实现 | Codex | delegation/engine.ts | 子事件经委派汇总，避免套用父 Run ID |
| DATA-14 | 已实现 | Codex | runtime/session-lifecycle.ts | 确认 quiesce 后才释放资源 |
| DATA-15 | 已验证 | Codex | rpc/history.ts、rpc/history.test.ts | 每页只读取本页所需工具结果，限制响应字节数；超大单项显示有标记的预览，原始转录保留 |
| DATA-16 | 已实现 | Codex | rpc/history.ts、chat/history.go | 续页校验修订号 |
| DATA-17 | 已实现 | Codex | chat/chat.go | 失败运行单独展示错误 |
| UI-01 | 已实现 | Codex | ui_settings_dsbot.go、ui_team.go | 区分加载中、读取失败、可重试和真正空状态 |
| UI-02 | 已实现 | Codex | ui_sidebar.go | 先导航再初始化表单 |
| UI-03 | 已实现 | Codex | chat_navigation.go、session_manager.go | 空会话重建保留草稿与附件，团队会话避免覆盖 |
| UI-04 | 已实现 | Codex | ui_team.go、ui_sidebar.go、group_posts.go | 跨团队清理群筛选，阻止迟到回调抢页；生产侧栏显示群头像与活动，持久记录 Bot 作者 |
| UI-05 | 已实现 | Codex | ui_settings_dialog.go、ui_sidebar.go、ui_secrets.go | 设置跳转清搜索并加载；工作区调用目录选择器；删除预设需确认，密钥错误显示在卡片内 |
| UI-06 | 自动化覆盖 | Codex | ui_settings_controls.go、ui_settings_dialog_test.go | 设置页使用可读操作名并保护组合输入，键盘/组合输入用 MyGo Tester 验证；VoiceOver 与系统中文输入法尚未实机验收 |
| UI-07 | 已实现 | Codex | app.go、chat/history.go | 归档历史所有者、删除后的缓存清理 |
| UI-08 | 已实现 | Codex | chat/chat.go | 历史回放跳过终端副作用 |
| UI-09 | 已实现 | Codex | ui_sidebar.go、ui_kit.go、ui_settings_dialog.go、theme/tokens.go | 将审查定位的侧栏、设置页及共用控件字号、间距、图标和半径接入 theme；非本批既有组件未做全库视觉重写 |
| TEST-01 | 已验证 | Codex | frames_test.go | 条件同步，指定 CDP 用例 -count=5 |
| TEST-02 | 已验证 | Codex | delegation/engine.test.ts | 用子会话提示事件同步 |
| TEST-03 | 自动化门禁 | Codex | §5、下方验证记录 | Go、Bun、并发、CDP、UI 重复和独立构建分别记录 |
| REL-01 | 本地构建通过 | Codex | mygo.json、docs/release.md | macOS arm64 无更新开发包；本地签名完整性校验，未做 Developer ID 分发签名或公证 |
| PROTO-01 | 已实现 | Codex | protocol.ts | 补齐 method 类型及侧边问答 |
| DOC-01 | 已实现 | Codex | README.md、ds-bot-alignment.md | 更新密钥保管、备份恢复、项目扩展信任及私密保护说明 |
| DOC-02 | 已实现 | Codex | README.md、ds-bot-alignment.md | 区分历史里程碑和本轮验收范围 |

实施基线为干净的 `dev` 分支，提交 `fed5779`。所有数据操作在临时 HOME、临时项目与测试库内完成。验证日志目录为本机 `/tmp/mygo-review.BnQgqb/`。

### 验证记录

- `delivery-go.log` 记录 `go test -p 1 ./internal/... -count=1`，25 个含测试的包全部通过，另有 2 个包没有测试文件。
- `delivery-ui.log` 记录 `go test ./internal/app ./internal/chat -count=5`，两个包连续 5 轮通过。
- `delivery-build.log`、`delivery-vet.log` 和 `delivery-diff.log` 分别对应 `go build ./...`、`go vet ./internal/...`、`git diff --check`，均以 0 退出。
- `release-race.log` 记录 `go test -race ./internal/team ./internal/chat ./internal/workspace -count=1`，三个包均通过。
- `delivery-bun.log` 和 `delivery-types.log` 记录 Bun 全量测试（68 个文件，408 通过、0 失败）和 TypeScript 类型检查。
- `release-cdp.log` 记录真实本地 Chrome 的跨站帧回归连续运行 5 次。
- `delivery-sidecar-build.log`、`delivery-package.log` 和 `delivery-native.log` 记录 Sidecar 打包、macOS arm64 开发包构建、签名完整性校验与 4 组窗口截图（1180×780、880×580，分别使用明暗主题）。
- 设置搜索默认获得焦点，组合输入期间按 Escape 保留窗口，已通过 `TestSettingsSearchCompositionKeepsDialogOpen -count=5`。原生测试窗口取得了四组截图；向非活动窗口发送按键的探测未能确认设置对话框交互，VoiceOver 朗读和系统中文输入法候选窗仍需人工验收。
- 系统凭据交互在自动回归中使用模拟值及替身。未连接真实模型、真实 OAuth 或付费服务，未进行 Windows / Linux 原生验收。

## 7. 产品行为

用户已确认以下五项。

1. 团队密钥值由系统凭据库保管，恢复备份后重新录入。
2. 普通聊天默认禁用本地 Pi 扩展，用户可对项目逐一授予或撤销信任。
3. 休眠遗漏周期任务后记录并提示，由用户决定是否补跑。
4. 每条用户任务自动唤醒上限为 4 跳、累计 16 次，到限提示。
5. 私密 Bot 采用应用层路径保护，界面说明保护范围。

本轮对其余事项采用逐次确认浏览器副作用、保留展示性群编辑前的待投递记录、按时间筛选时单列无日期运行数。补跑按一次人工决策提交一次；夏令时跳时跳过、回拨取第一次。

---

## 8. 交接备注

- 本计划优先修复“不可信输入路径 + 后台 Run 可观察/可停止/可对账 + 凭据边界”；不要先做大范围视觉改版。
- 每个批次单独分支/提交（若用户要求提交），不要把多个批次混在一个巨大 diff 中；不要提交工作区里与本次无关的并发改动。
- 遇到行号漂移，用函数名/符号定位；遇到与现有设计文档冲突，先在计划/状态表记录 BLOCKED，不要静默改产品语义。
- 完成后把实际命令、测试日志路径、原生验收截图/说明补到状态表，并把本文件状态从“计划”改为“实际结果+剩余风险”。
