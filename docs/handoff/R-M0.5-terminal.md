# R-M0.5 交接文档：terminal 插件冒烟

> 交接对象：R-M0.6（MyGo ui 包源码质量评审）负责人
> 完成时间：2026-11-07 · 验收状态：**通过**

## 验收结果

| 验收项 | 结果 |
|---|---|
| 真实 shell | ✅ 交互 zsh（login shell）+ `Send` 键盘输入路径（`TestBunTscVersion`） |
| 内嵌终端跑 `bun x tsc --version` | ✅ 输出落屏（正则 `Version \d+\.\d+` 匹配；回退口径为 `Command` 直跑） |
| 中文 IME | ✅ VT 中文渲染+PTY 回显（`TestChineseEcho`）；headless `Compose` 组合事件→上屏→PTY（`TestTerminalIMECompose`）。系统输入法候选窗的肉眼体验属手工冒烟（见遗留） |
| bun 可用 | ✅（同 tsc 验收） |

## 实现内容

- `internal/term/term.go`：Terminal 封装（懒加载、`OptionAsAlt`、创建失败降级为错误占位页不阻塞应用）+ `View`/`Close`。
- `internal/app`：侧栏新增「终端」导航（`iconTerminal`，24pt 网格 stroke 1.75 与现有图标一致）；`App.term` 于启动时创建（cwd 为项目根）；窗口关闭时 `chat.Close()` + `term.Close()`（本次顺带给 `chat.Chat` 补了 `Close`）。
- 原生库：`terminal.Load()` 首次调用自动从 GitHub Releases 下载 `libghostty-vt.dylib` 至 `~/Library/Caches/mygo/natives/<sha>/` 并以 purego 动态加载（**无 cgo**）。本机已完成缓存。
- 测试（`internal/term/term_test.go`）：三条验收测试，bun/库缺失时 skip。

## 关键结论（R-M1 必读）

1. **terminal 插件生产可用**：编程读屏（`Terminal.Text()`）、键盘注入（`Send`）、生命周期（`Done()/ExitCode()/Close()`）API 完整，headless 可测。R-M1/R-M3 的终端页增强（分页、字体缩放、主题跟随 `SetTheme`）都有现成 API。
2. 库加载四级 fallback：`MYGO_GHOSTTY_VT` env → app resources（`mygo build` 打包路径）→ 可执行文件旁 → 用户缓存。**打包时** `mygo build` 会自动把 dylib 放进 .app 资源并签名（R-M1.7 验证点）。
3. 交互 shell 的 headless 测试技巧：`Send("…\r")` 键入、等输出落屏后 `Send("exit\r")` 让 `Done()` 关闭；`Text()` 是整屏文本（含提示符），断言用正则而非全等。
4. 中文路径已通：`Compose`（组合）不写 PTY，`Type`（上屏）写 PTY，VT 渲染正确。

## 给 R-M0.6 的接入指引

目标：评审 mygo `ui` 包 markdown/editor/list 关键路径源码，产出 fork/锁版本决策备忘（docs/）。

- **R-M0.4 的性能结论就是最重的输入**（docs/handoff/R-M0.4-chat-view.md）：两处 16 倍级问题——`Reveal{ByWord}` 的 fade 使整树失效重排；`FollowAnimation` 在持续增长内容上永续运行。评审时判断这是「文档缺陷/可上游修复」还是「设计如此」：
  - `ui/markdown/view.go` 的 build/revealState 与失效传播；
  - `ui/list.go` 的 follow 逻辑（1547 行附近注释 "FollowAnimation below their place"）；
  - 若上游可修（如 reveal 失效只标脏动画 span 所在段落），fork 预案的优先级和补丁面会小很多。
- 评审范围补充建议：`ui/editor`（R-M1 的多行输入框会用）与 `ui/markdown/parser`（协议冻结后的完整事件面渲染）。
- 产出物：`docs/fork-or-lock-decision.md` 决策备忘（D1 决策点的依据），结论写入执行计划 §9 进度。

## 遗留/风险

- 系统输入法真实组合体验（候选窗、标记文本、Esc 取消）需在真窗口手工冒烟：`go tool mygo dev` → 终端页 → 中文输入法键入。
- 终端主题未接明暗切换（`SetTheme`/`DarkTheme` R-M1 接）。
- Windows/Linux 的终端路径未冒烟（QA 三平台项）。
- 首次运行需联网下载原生库（约 2MB）；离线环境需预置 `MYGO_GHOSTTY_VT`。
