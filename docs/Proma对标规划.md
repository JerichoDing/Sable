# mygo-pilot × Proma 功能对标任务规划

> 基准：Proma 桌面客户端当前产品能力面（2026-11 盘点，17 个功能域）。
> 目标：以功能完备度为准绳，识别差距、分批补齐，形成接续 `docs/执行计划.md`（R-M0~R-M4）的新里程碑序列 **PP（Proma Parity）**。
> 原则不变：协议即边界（先改 Go、再同步 TS、同 PR）；sidecar 无业务决策；设计 token 唯一出处 `internal/theme`。

## 1. 对标矩阵（现状 × 差距）

| # | 功能域 | Proma 能力 | mygo-pilot 现状 | 判定 |
|---|--------|-----------|----------------|------|
| 1 | 会话与对话 | 多会话/流式/thinking/工具卡片/停止重发/附件/插队与排队（steering/followUp） | R-M1.4 + 迭代轮已覆盖主体；`queue-update` 事件已有但无插队 UI | 🟡 差插队/排队交互 |
| 2 | 上下文管理 | 附加目录授权、会话工作台（per-session 工作目录）、项目级 `.context/`、会话压缩与交接（compact+handoff）、每轮动态注入 | PP-04 工作台/附加目录/`.context` + PP-11 SDK compaction 与 `generated/checkpoints/` 交接摘要 | 🟢 核心已补；UI 历史仍显示完整回放，LLM 使用 SDK 压缩上下文 |
| 3 | 记忆系统 | 三层：全局画像 + 项目地图(AGENTS.md) + 索引/专题；版本历史、复查状态、归档、检索 | 无 | ❌ 缺失 |
| 4 | 规划模块 | 清单/日程/提醒三件套 + 分组/标签/优先级/截止 + macOS 原生提醒事项与日历投影（写回需确认） | 无 | ❌ 缺失 |
| 5 | AskUser 结构化问答 | 选项卡式交互横幅（单选/多选/预览），阻塞式收集用户决策 | 仅有 allow/deny 权限确认（R-M2.1） | ❌ 缺失 |
| 6 | 协作子 Agent | 并行真实可见子会话、批量委派、thinking 档位、等待屏障收敛、结果精读、追加指令、阻塞问题代答 | 委派全链路（PP-06）：registry/engine 并发池/8 工具/看板 UI；thinking 档位与阻塞代答未做 | 🟢 核心已补 |
| 7 | Automation | interval/daily/weekly/monthly/once、每日活跃窗口、周内运行日、maxRuns、运行历史、立即运行、暂停恢复、会话模式 | interval/daily/once + 新会话 prompt（R-M3.3） | 🟡 约五成 |
| 8 | 内嵌浏览器 | 受管浏览器全工具面：语义化 observe/click/fill/extract/screenshot…、tab 管理、present 交付页、本地 HTML 预览 | cdp tabs 语义面 + 浏览器页（PP-08）：tab 管理/提取/截图/用户共享窗口；Agent 工具与点击填表批三 | 🟡 核心已补 |
| 9 | 终端体系 | Agent 终端 × 用户可见终端双轨、输出读取回注上下文、中断/关闭、复用策略 | PP-09：Agent bash 只读输出投影 + 用户 PTY 多 Tab；Pi SDK 负责上下文回注与取消 | 🟢 双轨最小实现；缺交互式 Agent PTY/跨重启输出索引 |
| 10 | Git/Worktree | status/diff/log 直入上下文、Changes 面板、worktree 创建与绑定、commit/PR 规范 | Changes 面板 + worktree 管理与会话绑定（PP-07，只读首版）；log 入上下文与 commit 规范未做 | 🟡 核心已补 |
| 11 | MCP | stdio/http/sse 三传输、OAuth 授权流、凭据安全存储（系统钥匙串）、握手验证 | stdio/http/sse + OAuth 本地回调 + 配置/状态卡片（PP-10 Task 1–5）；本地 SSE、Keychain smoke 与 DMG 已验证，第三方 SSE/provider、正式签名与 feed 发布待补 | 🟡 核心已补，发布验证待补 |
| 12 | Skills 生态 | 自动触发路由、市场安装（find-skills）、创建/优化/评测（skill-creator） | PP-12：Agent 页本地目录/直链 `SKILL.md` 安装、校验、全局/项目作用域与启停；SDK 负责新会话加载 | 🟢 安装流已补；缺市场/eval/创建优化工作台 |
| 13 | 模型与渠道 | 模型目录、子会话/委派指定模型、thinking 档位、效率模式 | R-M1.3 渠道页 + PP-15 thinking 档位/效率模式/委派指定模型 | 🟢 核心已补；缺模型市场与能力预览 |
| 14 | Vault（Obsidian） | 知识库打开/聚焦、双链、引用 chip、长期沉淀 | PP-13：Vault 根目录设置、只读 `vault_list/vault_read`、路径/symlink 边界校验、文件夹打开入口 | 🟢 只读最小能力已补；缺双链/chip/自动沉淀/写回 |
| 15 | 视觉与媒体 | 图像生成直显协议（Markdown 回显本地图片/播放器）、generated-media 工作台 | PP-14：工作台 `generated/media`、Markdown 本地图片白名单回显、媒体目录入口；真实 provider 后置 | 🟡 安全回显已补；缺图像生成 provider/播放器/灯箱 |
| 16 | 多工作区 | 多项目工作区、managed 项目、跨工作区自动化 | PP-16：设置保存多个 projectRoot、显式切换重建 Chat/终端、Automation 指定 projectRoot 使用临时 Chat 执行 | 🟢 最小能力已补；缺 managed project/跨工作区统一视图 |
| 17 | 会话证据回顾 | 历史会话分批提炼、渐进式读取 | PP-17：当前项目 JSONL 会话筛选、50 条分页证据、20 会话本地 Markdown 导出、来源/行号/分支边界 | 🟢 最小核心已补；缺模型辅助归纳与旧格式批量回顾 |

## 2. 分批任务规划

工作量口径沿用执行计划：1 Go 桌面 + 1 Node 全栈 + 0.5 QA，净工期。

### 批次一 · P0 核心体验（8–10 周）

> 已拆解为可交接执行计划：见 `docs/plans/batch-1/`（总控 `00-总控与交接.md` + PP-01~PP-05 各一份，含验收标准、任务分解与会话交接协议）。

> 判据：缺了它们，mygo-pilot 与 Proma 的日常使用体感差距最大。

| # | 任务 | 内容与落点 | 验收标准 | 估算 |
|---|------|-----------|---------|------|
| PP-01 | 记忆系统（三层） | sidecar 新增记忆工具组（读写/版本/归档/检索，文件落 `~/.pilot/memory` 与项目 `.context`）；Go 侧记忆管理页（画像/索引/历史/归档 UI）；协议加 memory 组 RPC | 新会话冷启动能引用上一会话确认的稳定偏好；记忆超预算有归档路径；双侧协议同步 | 3–4 周 |
| PP-02 | AskUser 结构化问答 | 复用 permission-request 信封模式：`question-request` 事件 + `resolveQuestion` RPC（选项/多选/预览字段）；Go 侧交互横幅组件（入 ui_kit，枚举状态矩阵） | Agent 提问→横幅出选项→选择回填→Agent 继续的端到端链路；与权限横幅视觉一致 | 1–1.5 周 |
| PP-03 | 规划模块 | Go 侧 `internal/planning`（清单/日程/提醒三存储 + 分组标签优先级截止）+ 侧栏日程视图；原生集成首版只读投影（EventKit），写回需用户确认后放开 | 创建/完成/提醒触发全链路；提醒到期有系统通知；数据本地可迁移 | 2.5–3 周 |
| PP-04 | 上下文管理 | 会话工作台（`~/.pilot/workspaces/<project>/<session>`：计划/交接/生成产物目录）+ 附加目录授权（Settings 里管理，注入 sidecar 会话）+ 项目级 `.context/` 读取 | 新会话能看到工作台交接文件；授权目录外访问被拒且有提示 | 1.5–2 周 |
| PP-05 | Automation 补全 | 补 weekly/monthly/活跃窗口/周内运行日/maxRuns；运行历史页（状态/耗时/摘要）、立即运行、暂停恢复 | 每种调度各有一条真实运行记录可查；失败任务可从历史页看到错误 | 1.5–2 周 |

### 批次二 · P1 工作台深度（10–14 周，可裁剪顺序）

| # | 任务 | 内容与落点 | 验收标准 | 估算 |
|---|------|-----------|---------|------|
| PP-06 | 协作子 Agent | sidecar 多会话并行管理 + 委派组概念（父子关系/标题/角色）；Go 侧委派面板（并行进度/结果折叠）；阻塞问题代答复用 PP-02 | 一条 prompt 并行派 2+ 子会话，父会话可等待收敛再回复；子会话结果可展开精读 | 3–4 周 |
| PP-07 | Git/Worktree | Go 侧 `internal/git`（status/diff/log 包装，go-git 或 shell out）+ Changes 面板（Chat 页侧挂）；worktree 列表与绑定（会话可切 worktree） | 修改文件后 Changes 面板实时可见 diff；worktree 绑定后 Agent cwd 切换且不串扰 | 2–3 周 |
| PP-08 | 内嵌浏览器产品化 | 在 chromedp spike 上补语义操作面（截图+点击+填表+提取为最小集）+ tab 管理；Agent 工具与用户查看窗口分离；本地 HTML 预览 | Agent 能完成「打开页面→读取内容→汇报」闭环；用户可随时打开查看同一页面 | 3–4 周 |
| PP-09 | 终端双轨 | 终端页拆 Agent 终端/用户终端两类；Agent 终端输出可读取回注（截尾摘要进上下文）；中断/关闭生命周期 | 已完成：sidecar bash 输出只读投影、Chat/终端页可读、按 session/tool 隔离、Abort/Close 复用既有生命周期；未做交互式 Agent PTY | 2 周 |
| PP-10 | MCP 增强 | sidecar 补 http/sse 传输；OAuth 元数据配置（token 走系统钥匙串，不落明文）；连接卡片（状态/工具列表/启停） | 已完成本地受保护 HTTP MCP OAuth 握手、reload 复用 token、磁盘不落 token、三态 Agent 页配置与状态卡片；第三方 provider/SSE/Keychain 实机与存量 sidecar 时序失败待补 | 2 周 |
| PP-11 | 会话压缩与交接 | 长会话手动/自动压缩（生成摘要检查点落工作台，PP-04 之上）；恢复时从检查点续跑 | 已完成：SDK `compactSession`/compaction 事件桥、空闲手动入口、自动压缩事件、checkpoint 原子幂等写入；恢复由 SDK `buildSessionContext` 权威完成 | 1.5–2 周 |
| PP-12 | Skills 生态 | Skills 页补安装流（URL/本地目录导入 + SKILL.md 校验）；与渠道页同级的启用开关；评测（eval）后置 | 已完成：本地目录/文件与直接 http(s) Markdown URL 导入、路径/重名校验、全局/项目作用域、SKILL.md.disabled 启停；市场/eval/创建优化后置 | 1.5 周 |

### 批次三 · P2 增值（6–8 周，按需裁剪）

| # | 任务 | 内容与落点 | 验收标准 | 估算 |
|---|------|-----------|---------|------|
| PP-13 | Vault（Obsidian） | 只读打开/聚焦某笔记（open -a 或 Obsidian URI）；写盘保持原始 Markdown；首版不做自动沉淀 | 设置里配 Vault 根目录后，Agent 可引用并展示指定笔记 | 1–1.5 周 |
| PP-14 | 视觉与媒体 | 图像生成渠道接入（复用渠道体系加图像类 provider）；Markdown 直显协议（本地图片/播放器回显，路径白名单限工作台目录） | 已完成最小安全回显：`generated/media` 自动创建、Markdown 图片 loader realpath 白名单、远程/data/绝对/越界/symlink 拒绝；图像 provider 与播放器后置 | 2 周 |
| PP-15 | 模型深度 | 会话内 thinking 档位切换；效率模式开关（注入系统提示风格）；委派指定模型（依赖 PP-06） | 已完成：SDK clamp 的 thinking RPC/事件、Chat 循环按钮、新会话效率模式提示、委派 model 参数透传；模型市场/能力预览后置 | 1 周 |
| PP-16 | 多工作区 | 工作区列表/切换/新建（项目根多个）；Automation 跨工作区（依赖 PP-05） | 已完成：项目根列表/切换、Chat/终端/文件树重建、Automation 目标工作区；每个项目继续隔离 session/memory/.context/workbench | 2 周 |
| PP-17 | 会话证据回顾 | 历史会话按时间/项目分批提炼为 Markdown 报告（渐进读取，不整库加载） | 选定范围能产出一份含结论与链接的回顾报告 | 1–1.5 周 |

### 依赖关系

- PP-02（AskUser 信封）→ PP-06（阻塞问题代答）。
- PP-04（工作台）→ PP-11（交接文件落点）、PP-14（媒体白名单目录）。
- PP-05 → PP-16（跨工作区自动化）。
- PP-01（记忆文件规范）建议最先冻结格式，PP-16 多工作区要按工作区隔离记忆。

## 3. 明确不做 / 维持原决策

| 项 | 处置 | 理由 |
|---|---|---|
| Open API / 应用密钥（Proma 的 SaaS 面） | ❌ 不做 | 超出桌面客户端范围；无对应商业模式 |
| 飞书桥接 | 维持执行计划 §R-M3 决策 | 独立立项 |
| 桌宠/语音输入、钉钉/微信 | 维持执行计划 §2.2 | 不变 |
| 原生日历/提醒**写回** | 首版只读投影 | 写回副作用大，等 PP-03 验收后再评估 |

## 4. 协议影响汇总（先改 Go、再同步 TS、同 PR）

- v2 候选内容：memory 组、question-request/resolveQuestion、delegation 组（子会话管理）、git 组（若走 RPC 而非 Go 本地）、浏览器工具参数面。
- 优先级建议：**PP-01/PP-02 一次冻结进 v2**，避免半年内两次破坏性变更；其余走可选字段扩展不递增版本。
- SDK 能力前置 spike（各 0.5 天内）：Pi SDK 0.85.x 是否内建 ask-user 语义（决定 PP-02 是工具级还是信封级）、多会话并发上限（PP-06）、thinking 档位透传（PP-15）。

## 5. 风险与应对

| 风险 | 等级 | 应对 |
|---|---|---|
| 记忆/规划文件格式演进 | 中 | PP-01 冻结格式时留 schemaVersion 字段，读侧容忍未知字段 |
| Pi SDK 无 ask-user 原生语义 | 中 | PP-02 按 permission 信封同构实现，不依赖 SDK 特性 |
| EventKit 权限与沙盒冲突 | 中 | PP-03 原生投影放最后子任务，纯本地存储先行 |
| 并行子会话资源占用 | 中 | PP-06 设并发上限（默认 3），超限排队 |
| 协议 v2 变更面过大 | 中 | 按 §4 拆分：破坏性变更集中一次，其余可选扩展 |

## 6. 建议排期

- **批次一（P0）**：立即启动，完成即达成「日常主力可用」的对标线；
- **批次二（P1）**：按 PP-06 → PP-07 → PP-08 → PP-10 → PP-09 → PP-11 → PP-12 顺序（协作与 Git 价值最高）；
- **批次三（P2）**：按用户反馈裁剪，PP-13/PP-14 可与批次二并行插空。
