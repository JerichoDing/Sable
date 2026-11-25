# R-M1.6 交接文档：设置中心

> 交接对象：R-M1.2（Go 壳完善）负责人
> 完成时间：2026-11-07 · 验收状态：**通过**

## 验收结果

| 验收项 | 结果 |
|---|---|
| 外观 | ✅ 跟随系统（框架无窗口级强制明暗 API，light/dark 强制记遗留） |
| 数据目录 | ✅ 三处数据目录只读展示 + 「在 Finder 中打开」（`Services().OpenURL("file://…")`，目录不存在自动建） |
| sidecar 路径 | ✅ 编辑 + 持久化（settings.SidecarPath）+ 保存即注入 `MYGO_PI_SIDECAR` env（`internal/pi.sidecarBinPath` 优先读此 env）；启动时恢复 |
| 开机自启 | ✅ `mygo.App.SetOpenAtLogin/OpenAtLogin`（框架原生 LoginItem API，打包后生效） |
| 默认模型 | ✅ 只读展示 + 跳渠道页（单一编辑点，避免两处写） |

## 实现内容

- `internal/app/ui_settings.go`：设置页五区（默认模型/外观/数据目录/sidecar 路径/开机自启）；`settingsRow` 行组件复用。
- `internal/app/app.go`：`sidecarPathOverride` 字段；启动时恢复 sidecar 路径 env；nav "settings" 挂 `settingsView`。
- settings 结构的 `Appearance`/`SidecarPath` 字段此前已预留，本次接通 `SidecarPath` 全链路（UI → 持久化 → env → pi 连接）。

## 给 R-M1.2 的接入指引

目标：托盘、关窗隐藏（macOS）、单实例、深浅色跟随、窗口状态记忆。

1. **窗口状态记忆**：已由 `WindowOptions.StateKey: "main"` 覆盖（框架内建，无需做）。
2. **深浅色跟随**：已默认跟随系统（PaletteFor(c.Theme())）；设置页的强制切换依赖框架窗口级 API——**不存在**（只有 `SetWindowButtonsTheme(ThemeSource)`），记为向上游 feature 请求或 fork patch 候选（优先级低）。
3. **关窗隐藏（macOS）**：查 `WindowOptions`/`OnClosed`——框架行为：窗口关闭即销毁？需确认 `mygo.App.Run()` 在无窗口时的退出语义；实现口径：`win.OnClosed(func(){ win.Hide() })` 或不真正关闭（查 `SetClosable` + 拦截）。**关窗隐藏与托盘联动**：托盘图标点开恢复窗口。
4. **托盘**：查 mygo 托盘 API（`mygo.Tray`/`App.Tray`？grep 框架 `tray`）；无则记遗留（Electron 对标项）。
5. **单实例**：查 `mygo.App` 单实例/second-instance 回调；无则用文件锁（`~/.pilot/mygopilot/lock` + pid 校验）。
6. 平台差异项（Windows/Linux 关窗行为）标 TODO，QA 三平台冒烟。

## 遗留

- 外观强制 light/dark：等框架窗口级 API（上游 feature 或 fork patch；fork-or-lock-decision.md 的 P3 级）。
- 设置页无「恢复默认」；sidecar 路径无文件选择器（框架无 FilePicker，手输路径）。
- 开机自启在开发态（go run）切换会写系统 LoginItem 指向临时二进制——设置页文案已注明打包后生效，但切换本身没有环境判断（可加 `mygo.App` 打包态检测，若有）。
