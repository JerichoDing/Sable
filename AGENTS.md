# AGENTS.md

## 常用命令

- 开发：`scripts/dev.sh`（Sable Dev，数据 `~/.sable-dev`）；打包：`scripts/build.sh`（生产 `~/.sable`）/ `scripts/build.sh --env test`（Sable Test、`.test` Bundle ID、`~/.sable-test`）；`go test` 恒用 `~/.sable-test`；环境判定只在 `internal/appenv`；编译检查：`go build ./...`
- 测试：`go test ./internal/...`（提交前必跑；新 UI 测试加 `-count=5`）
- Sidecar：`cd sidecar && bun install && bun run build`

## 架构边界

- Go 主进程：UI（`internal/app`）、业务、壳。Pi Agent 只经 sidecar 使用，**不在 Go 侧复刻 Agent 逻辑**。
- 协议即边界：`internal/protocol/protocol.go` 与 `sidecar/src/protocol.ts` 逐字段对齐；改协议**先改 Go、再同步 TS，双侧同 PR**。
- 设计系统单一来源：规范正文是 `docs/design-tokens.md`，token 代码唯一出处是 `internal/theme`。2026-11-24 用户批准 UI 全面迁移至 **Beautiful UI** 原生组件体系（主品牌源色 `#e4464e`、次要品牌源色 `#c74579`；克制紧凑中性灰阶表面、轻描边与层次阴影、胶囊/柔和圆角、细腻交互动效与双主题 AA 对比度），业务形态继续参考 DS-Bot 并基于 Pi Agent 补齐能力。颜色只经 `theme.PaletteFor`，字号/圆角/间距/动效只取档上值、不写魔法数；新值先进 theme 再用，例外须注释理由；Faint 不作正文，`FocusRing(false)` 必须有替代焦点指示。
- UI 保持 MyGo 原生实现；视觉/控件参考 [Beautiful UI](https://www.beautifului.dev/)，业务参考 DS-Bot（不引入 DSH 或复制其品牌身份）。通用基础组件放 `internal/components/`，业务组件放 `internal/business/components/`，严格单向依赖（`theme ← 基础组件 ← 业务组件 ← 页面`，禁止反向依赖 `internal/app`/`internal/chat`/Store/sidecar）；每个组件须在 `docs/components/` 交付独立文档并枚举状态矩阵（default/hover/press/focus/selected/disabled…）。
- mygo 框架锁版本（go.mod v0.7.1-0.20261027…）；升级须经评审（风险见 docs/执行计划.md §7）。

## 测试规范（继承 mygo-cloudmusic）

只测会坏的行为：输入（点击/按键/拖拽）及其导致的状态、纯逻辑（解析/格式化/队列）、修过的回归。不测：标签文案清单、默认设置排列、mygo 框架本身、依赖墙钟的内容。UI 测试用 `ui.NewTester` 按无障碍标签找元素。跳过不稳定的测试，修或删，不重试。

## 里程碑

当前执行 DS-Bot UI/功能对齐计划，按 W1–W5 阶段推进；持久实施状态与后续入口见 `docs/ds-bot-alignment.md`，T01–T18 仅为历史任务索引。`docs/执行计划.md` 的 R-M0 等阶段保留为早期重写规划，不再表示当前完成状态。

<!-- proma:memory:start -->
## 记忆维护

- **个人层（常驻）**：[user_profile.md](</Users/jericho/.proma/memory/user_profile.md>)，跨项目共享，仅记录换个项目也成立的个人背景与稳定偏好。
- **项目护栏层（常驻）**：本文件（AGENTS.md，预算 ≤4000 非空白字符），仅保留不看就会在本项目犯错的子项目结构、常用命令与全局红线；具体模块细节、排障经过和某日状态快照一律下沉到项目 memory/。
- **专题手册层（按需）**：[MEMORY.md](</Users/jericho/.proma/agent-workspaces/mygo-pilot/memory/MEMORY.md>) 仅维护一行一条的场景路由索引（预算 ≤3500 字符，不写长篇结论摘要），详细主题按索引按需读取；过期或已合并的存量文件（含历史 project-preferences.md）通过可恢复归档移出有效入口。读取不等于核验，不编造用户事实。
<!-- proma:memory:end -->
