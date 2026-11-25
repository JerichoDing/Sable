# D1 决策备忘：MyGo 框架 fork 与否（R-M0.6 产出）

> 依据：R-M0 全程实测（六个任务）+ `ui` 包关键路径源码评审（markdown / editor / list，锁定的 v0.7.1-0.20261027）。
> 结论先行：**锁版本 + 建内部 fork 镜像仓库（patch-only），不分叉开发**。与执行计划 §8 D1 的建议一致，本文是依据。

## 1. 评审范围与方法

- 实测驱动：R-M0.4/0.5 直接把 markdown、list、terminal 插件推到真实负载（50KB 流式、真实 PTY），所有结论有一手数据；
- 源码走读：`ui/markdown`（view/spans/reveal/parser）、`ui/editor`（buffer/input）、`ui/list`（follow/glide）、插件加载机制、构建管线；
- 横切面：测试体系、API 生成、平台后端、依赖面、上游活跃度（GitHub API，2026-11-06 查证）。

## 2. 质量证据（支持「锁版本可用」）

| 维度 | 证据 |
|---|---|
| 测试 | 全仓库测试代码约 11 万行（总量约 20 万行，占比过半）；`review_*_test.go` 系列是为 AI code review 建立的回归测试——维护者用 AI 辅助且有防回归意识 |
| 数据结构 | editor 用 rope + 版本化事务日志（undo/redo/语法高亮/差异增量跟随同源）；markdown 增量解析只重析变化块（`Document.Set` 前缀追加 O(尾块)） |
| 工程化 | `ui/api_gen.go` 由 go generate 产出（API 面有生成管线）；l10n catalog；`mygo vet` 生命周期检查器；五平台后端隔离（darwin/linux/windows/js/other） |
| 依赖健康 | 直接依赖极少（purego、go-text/typesetting 等），仅 1 个 indirect；**纯 Go 无 cgo**（终端库 libghostty-vt 经 purego 运行时加载） |
| 文档级注释 | 关键路径注释密度与质量高（list.go 的 glideToEnd 对滑行补偿算法的说明、Options 每字段的语义），可维护性强 |
| 上游活跃度 | 单人（egoist）但节奏极高：2026-11-06 单日 5+ commits；tag v0.7.0→v0.7.4 已发布（本项目锁 v0.7.1-0.20261027 pre-tag） |
| IME | `Tester.Compose` 把输入法组合做进测试框架；editor input.go 的组合/上屏处理完整——中文场景是框架的一等公民 |

## 3. 已知问题（fork 依据，均有实测数据）

### P1：markdown 段落缓存在淡入期间被全局禁用
- 位置：`ui/markdown/view.go:386` 段落缓存命中条件含 `!fading`（全局，`revealState.fading()` = marks 非空）。流式淡入期间**所有**段落（包括早已稳定的）每帧重建 spans。
- 实测：50KB 流式 ByWord 淡入 avg 30–45ms/帧；无淡入 25–42µs/帧（稳态），16 倍级。
- 上游修复面：**极小**。段落级检查 `!pc.p.fading` 已存在（spans.go:238 设置），去掉全局 `!fading` 条件（或仅在段落自身 fading 时失效）即可，一行级补丁 + 现成 review 测试框架可回归。
- 本项目当前绕开：`Reveal{Unit: AtOnce}`（无淡入）。

### P2：List FollowAnimation 在持续增长内容上永续运行
- 位置：`ui/list.go` `glideToEnd`（约 1547 行起）。内容每帧增长使滑行动画每帧 retarget，行位移+高度补偿持续执行。
- 实测：同负载 nil=1.17ms/帧 vs Smooth=18.3ms/帧。
- 定性：**设计选择而非缺陷**（"glide up as the reply grows" 是文档化行为），但对 LLM 长流式场景成本不可接受。上游可做「内容增长即跟随、用户滚动才动画」的策略开关。
- 本项目当前绕开：不设 FollowAnimation。

### P3（低）：长流下 GC 尖峰
- 50KB 流式全程每帧 ~484KB 分配，偶发 100–490ms 的 GC 停顿（量级与位置漂移，p99 口径规避）。属 Go 常态，框架侧可优化分配（`context.alloc` 热点），非阻塞。

## 4. 决策

1. **锁版本**：go.mod 当前锁 `v0.10.0`（2026-11-26 由 `v0.7.1-0.20261027023711-da3657e7f86a` 评审升级；P1 `ui/markdown/view.go` 全局 `!fading` 缓存条件与 P2 `ui/list.go` `glideToEnd` 均未变，继续保留现有 `Reveal{Unit: AtOnce}` 与不设 `FollowAnimation` 配置），升级须经评审（AGENTS.md 已有规则）。
2. **建内部 fork 镜像**：`git.bestfulfill.tech` 镜像 egoist/mygo（只读同步 + 我们的 patch 分支），作为上游消失/长期不合并 P1 补丁时的兜底。**不主动分叉开发**——上游活跃且质量高，跟随成本低于分叉维护成本。
3. **P1 补丁以最小 diff 维护在 fork 分支**：上游修复前，若需要逐词淡入体验（R-M1 产品决策），在 fork 上打 view.go:386 的段落级失效补丁；同步向上游提 PR（上游接受则回归官方版本）。
4. **P2 不打补丁**：配置绕开已满足需求；向上游提 feature 建议（follow 策略开关）。
5. **升级节奏**：每个里程碑（R-M1 起）评估一次升级到最新 tag，跑 `go test ./internal/...` + 手工冒烟清单（IME/深浅色/终端）。

## 5. 对后续任务的提醒

- R-M1 协议冻结与 Chat 完整化时，`Options.InlineMath/Math/Code` 挂载点与 `Block` 钩子是扩展数学/Mermaid 渲染的正确入口（无需 fork）；
- editor 的 rope/事务日志对多行输入框（若 R-M1 放开 TipTap 降级决策）是现成的高质量底座；
- 终端插件库加载四级 fallback（env → app 资源 → 可执行旁 → 缓存）已验证，打包路径在 R-M1.7 签名公证时复核。
