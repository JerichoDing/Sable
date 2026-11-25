# R-M0.4 交接文档：Go 侧 Chat 视图

> 交接对象：R-M0.5（terminal 插件冒烟）负责人
> 完成时间：2026-11-07 · 验收状态：**通过**（60fps 帧预算达标；IME 自动化验证）

## 验收结果

| 验收项 | 结果 |
|---|---|
| `ui/markdown.Stream` 流式渲染（代码块/表格） | ✅ 代码块（含高亮+Copy）、表格、列表均渲染（`TestChatViewRenders`） |
| 中文 IME 输入 | ✅ `Tester.Compose` 模拟输入法组合→上屏→发送全链路（`TestChatIMEInput`） |
| 60fps / 50KB 不卡顿 | ✅ 50KB 混合 markdown 全程流式（3230 帧）：p99=8.0ms、worst=13.6ms（预算 16.7ms）；`TestChatStreamFrameBudget` |

## 实现内容

- `internal/chat/chat.go`：Chat 页完整实现——
  - 事件驱动状态机：`message-delta` 追加流式文本、`tool-call` 记为 blockquote 行、`session-end` 收尾（含错误呈现）；事件循环 16ms 合帧（`win.Update` 批量投递）；
  - 视图：`ui.List`（FollowEnd 即时跟随）+ `markdown.Stream`（流式）/`markdown.View`（完成态）+ `ui.TextInput`（IME）+ 连接状态点 + 停止按钮；
  - `/stress` 命令：本地 50KB 混合 markdown 流式压测入口；
  - sidecar 连接：异步 `pi.Connect` → `CreateSession`，失败降级显示（不阻塞 UI）。
- `internal/chat/stress.go`：压测载荷（~50KB 标题/代码块/表格/列表循环单元，UTF-8 安全切块）。
- `internal/app/app.go`：nav "chat" 挂 Chat.View；启动时 Attach 窗口并连接 sidecar（默认模型 `pilot-anthropic/glm-5.3`，即 0.2 的渠道桥接）。
- `internal/theme/tokens.go`：新增 `Surface`（气泡/代码块实底）与 `Success`（在线状态）token（design-tokens.md 需同步，见遗留）。
- 测试：状态机/载荷/渲染/IME 四组 + 两口径 bench + 官方基线对照（`official_bench_test.go`，含 50KB llm.md 基准拷贝至 `internal/chat/testdata/`）。

## 关键性能结论（R-M1 必读，两个 16 倍级的坑）

本任务大部分时间花在性能定位上。50KB 长流式下有两个独立的大坑，均已用配置绕开：

1. **`Reveal{Unit: ByWord}` 逐词淡入**：fade 动画期间整棵布局树每帧失效重排。50KB 流式 avg 30–45ms/帧。**改用 `AtOnce`**（流式直接追加显示，主流 chat 客户端做法）后 avg ~1.9ms。数据：ByWord+Advance 16B/帧全程 avg 30ms；AtOnce 同口径 1.86ms。分块渲染（把消息拆成独立 markdown view）不能救——546 块的布局开销更大（45.7ms）。
2. **`FollowEnd + FollowAnimation=Smooth` 滑行跟随**：内容每帧增长使滚动动画永续运行 → 每帧全视口重排。同一测试 nil=1.17ms/帧 vs Smooth=18.3ms/帧。**不设 FollowAnimation**（即时跟随）。官方 `examples/markdown-chat` 用了 Smooth，但那是短 canned 回复场景，长流式才暴露。
3. 帧成本与文档总长无关（增量解析 + 布局缓存有效：50KB 稳态 25–42µs/帧），只与每帧新增内容量成正比——reveal 已绕开，此条对 R-M1 追加功能时仍有参考价值。
4. 单帧 worst 曾见 100–490ms 尖峰：GC 停顿特征（长流下每帧 ~484KB 分配）。验收用 p99 口径；GC 优化（GOGC/arena/减少分配）是 R-M1 优化项。headless 测试的分配画像见 `BenchmarkChatStream50KRealPace`。

## 给 R-M0.5 的接入指引

目标：`terminal` 插件冒烟——真实 shell + 中文 IME + bun 可用；验收「内嵌终端可跑 `bun x tsc --version`」。

- 插件是官方 `terminal`（Ghostty libghostty-vt 纯原生）。找法：mygo 模块内 `plugins/terminal`（`go doc github.com/egoist/mygo/plugins/terminal` / 读源码）。首次构建会拉原生库缓存（`.mygo/`，已 gitignore）。
- 集成点：`internal/term` 新包 + app 侧栏加「终端」nav（icons.go 加图标）。Chat 页的 Column 结构可复用（侧栏 navItem 模式）。
- 注意 AGENTS.md：UI 测试只测会坏的行为；终端插件本身不测（依赖 PTY/原生库），冒烟走手工 + 文档。
- 侧栏当前三项（会话/渠道/设置）；加终端后注意 sidebar 宽度 232 与 navItem 复用。
- sidecar 集成已全通（0.1–0.3），Chat 真实对话链路可直接 `go tool mygo dev` 手工冒烟（需要 `ANTHROPIC_BASE_URL`/`ANTHROPIC_AUTH_TOKEN` env 或 `~/.pi/agent/auth.json` 有效凭据）。

## 遗留/风险

- `docs/design-tokens.md` 未同步 `Surface`/`Success` 两个新 token（R-M0.6 评审时顺手补）。
- tool-call 的 UI 呈现是临时的 blockquote 行；R-M1 Agent 工作台做工具卡片（输入参数/结果折叠）。
- 「停止」按钮当前只标记本地 done，不下发 abort（协议无 abort RPC；R-M1 协议冻结时加）。
- 多会话/会话切换/重发未做（R-M1.4）。
- Chat 与 pi.Client 的依赖经 `chat.Client` 子接口解耦（测试替身已验证）。
