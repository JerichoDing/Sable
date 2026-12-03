# AGENTS.md

## 最高规则
1. 不保留向后兼容，过时的东西直接删，别加兼容层、别写迁移脚本、别留备用回退方案。
2. 选能满足当前需求的最简单实现。别搞预防性抽象，也别加那些“万一以后用得上”的配置层。
3. 系统要分层生长。先跑通一个最小的端到端版本，能跑了再往上加东西。绝对不要因为未来可能出现的复杂度，就去拆掉一个当前能正常工作的东西。
4. 组件保持模块化，关注点要分离清楚。
5. 优先用成熟的、有人维护的第三方库。没有特别硬的理由，别自己重写。
6. 动手之前，先翻翻项目里已经有的依赖能做什么，再决定要不要加新包或自己写。别想当然地觉得库里肯定没有。
7. 架构决策要往长远做。不接受“先凑合用，以后再说”这种临时方案。
8. 先看成熟产品是怎么解决同一个问题的，用已经被验证过的模式，别从零开始发明。


## 常用命令

- 开发：`scripts/dev.sh`（Sable Dev，数据 `~/.sable-dev`）；打包：`scripts/build.sh`（生产 `~/.sable`）/ `scripts/build.sh --env test`（Sable Test、`.test` Bundle ID、`~/.sable-test`）；`go test` 恒用 `~/.sable-test`；环境判定只在 `internal/appenv`；编译检查：`go build ./...`
- 测试：`go test ./internal/...`（提交前必跑；新 UI 测试加 `-count=5`）
- 端到端：`scripts/e2e.sh`（编译 sidecar + 真实 Pi SDK + 本地假模型跑主流程，跳过即失败；`--full` 追加全部单测）；新增主流程须登记到脚本 flows 表
- macOS 每轮 E2E 先退出上一轮的 Sable 测试实例，确认窗口关闭后再启动本轮需要的测试窗口。`scripts/e2e.sh` 已内置清理；单独进行原生窗口验收时，启动前也运行 `scripts/close-test-windows.sh`。隔离 QA 包使用 `tech.bestfulfill.sable.qa.*` 标识。
- Sidecar：`cd sidecar && bun install && bun run build`

## 架构边界

- Go 主进程：UI（`internal/app`）、业务、壳。Pi Agent 只经 sidecar 使用，**不在 Go 侧复刻 Agent 逻辑**。
- 协议即边界：`internal/protocol/protocol.go` 与 `sidecar/src/protocol.ts` 逐字段对齐；改协议**先改 Go、再同步 TS，双侧同 PR**。
- 设计系统单一来源：规范正文是 `docs/design-tokens.md`，token 代码唯一出处是 `internal/theme`。2026-11-24 用户批准 UI 全面迁移至 **Beautiful UI** 原生组件体系（主品牌源色 `#e4464e`、次要品牌源色 `#c74579`；克制紧凑中性灰阶表面、轻描边与层次阴影、胶囊/柔和圆角、细腻交互动效与双主题 AA 对比度），业务形态继续参考 DS-Bot 并基于 Pi Agent 补齐能力。颜色只经 `theme.PaletteFor`，字号/圆角/间距/动效只取档上值、不写魔法数；新值先进 theme 再用，例外须注释理由；Faint 不作正文，`FocusRing(false)` 必须有替代焦点指示。
- UI 保持 MyGo 原生实现；视觉/控件参考 [Beautiful UI](https://www.beautifului.dev/)，业务参考 DS-Bot（不引入 DSH 或复制其品牌身份）。通用基础组件放 `internal/components/`，业务组件放 `internal/business/components/`，严格单向依赖（`theme ← 基础组件 ← 业务组件 ← 页面`，禁止反向依赖 `internal/app`/`internal/chat`/Store/sidecar）；每个组件须在 `docs/components/` 交付独立文档并枚举状态矩阵（default/hover/press/focus/selected/disabled…）。
- mygo 框架锁版本（go.mod v0.10.0）；升级须经评审（风险见 docs/执行计划.md §7）。

## 测试规范（继承 mygo-cloudmusic）

只测会坏的行为：输入（点击/按键/拖拽）及其导致的状态、纯逻辑（解析/格式化/队列）、修过的回归。不测：标签文案清单、默认设置排列、mygo 框架本身、依赖墙钟的内容。UI 测试用 `ui.NewTester` 按无障碍标签找元素。跳过不稳定的测试，修或删，不重试。

## 里程碑

当前执行 DS-Bot UI/功能对齐计划，按 W1–W5 阶段推进；持久实施状态与后续入口见 `docs/ds-bot-alignment.md`，T01–T18 仅为历史任务索引。`docs/执行计划.md` 的 R-M0 等阶段保留为早期重写规划，不再表示当前完成状态。


