# R-M1.2 交接文档：Go 壳完善

> 交接对象：R-M1.7（打包）负责人
> 完成时间：2026-11-07 · 验收状态：**代码完成，三平台冒烟待手工**（见清单）

## 验收结果

| 验收项 | 结果 |
|---|---|
| 单实例 | ✅ `RequestSingleInstanceLock`（main.go，Run 前调用）+ `OnSecondInstance` 唤起既有窗口 |
| 关窗隐藏（macOS） | ✅ `win.OnClose` + `PreventDefault` + `Hide`（quitting 标记放行真退出）；非 macOS 保持关窗即退出 |
| 托盘 | ✅ `mygo.NewTray`（ID/main、模板图标、菜单「显示/退出」、点击唤起）；占位图标 `internal/app/tray_icon.png`（16×16 模板圆点，正式图标随 R-M1.7 resources） |
| 深浅色跟随 | ✅ 默认跟随系统（`PaletteFor(c.Theme())` 全视图；强制切换待框架 API，见 R-M1.6 遗留） |
| 窗口状态记忆 | ✅ `StateKey: "main"`（R-M0 起已内建） |

## 实现内容

- `internal/app/shell.go`：`setupShell()`（WhenReady 内装配）——关窗隐藏（darwin 分支）、OnSecondInstance 唤起、托盘（菜单 + OnClick 唤起）；`quit()`（标记真退出 → chat/term 清理 → App.Quit）。
- `main.go`：单实例锁（二实例把命令行交给首实例后直接 return）。
- `app.go`：`tray` 字段；窗口关闭清理逻辑移入 `quit()`（托盘退出与 Cmd+Q 都走它；注意 Cmd+Q 走框架 App 菜单——当前未自定义应用菜单，框架默认 Quit 不经 `quitting` 标记，macOS Cmd+Q 在隐藏态可能不清理 sidecar——见遗留）。

## 三平台手工冒烟清单（QA）

| 项 | macOS（本机可验） | Windows | Linux |
|---|---|---|---|
| 单实例 | 启动两次：二进程退出、首窗口前置 | 同左（Unix socket→命名管道路径） | 同左 |
| 关窗隐藏 | 关窗 → 菜单栏图标仍在 → 点图标恢复 | 预期：关窗即退出（无隐藏分支） | 同 Windows |
| 托盘 | 菜单弹出/点击唤起/退出 | 通知区图标 | 面板图标（框架文档：Linux 面板自放置） |
| 深浅色 | 系统切换明暗 → UI token 跟随 | 同左 | 同左 |
| 窗口状态 | 位置/尺寸重启记忆 | 同左 | 同左 |
| 开机自启 | 设置页切换 + 登出登录验证（需打包态） | 同左 | 同左 |

## 给 R-M1.7 的接入指引

1. **构建**：`go tool mygo build`（自动带 terminal 插件的 libghostty-vt 到 app 资源并 ad-hoc 签名——R-M0.5 验证过加载 fallback 链）。验收「DMG 可分发」的本地口径：**无开发者证书时产出未签名 DMG**（本机可打开），签名公证步骤文档化（`docs/release.md`）：证书 → `mygo build` 的签名配置（查 mygo.json 的 signing 字段）→ `xcrun notarytool`。
2. **sidecar 随包分发**：`sidecar/dist/pi-sidecar` 要进 .app 的 Resources/MacOS——查 mygo build 的资源打包机制（mygo.json `out`/resources 字段或 `mygo-plugin.json` 式资产声明）；`internal/pi.sidecarBinPath` 已支持「可执行文件旁」查找。**这是本任务最可能要补配置的点。**
3. 托盘正式图标（resources/ 下 SVG→PNG 32×32 模板）替换占位。
4. 三平台交叉构建：`mygo build --platform ?`（查 CLI flags）；Windows/Linux 产物在本机只能构建不能跑，冒烟交 QA。
5. 打包后验证清单：单实例（.app 双击两次）、开机自启、终端 dylib 加载（R-M0.5 的四级 fallback 第一级命中 app 资源）、sidecar 自动发现。

## 遗留

- **Cmd+Q 清理缺口**：框架默认应用菜单的 Quit 不经过我们的 `quitting` 标记——隐藏态 Cmd+Q 可能遗留 sidecar 进程。修法：自定义应用菜单（`RoleAppMenu` + Quit 项接 `quit(a)`）；R-M1.7 打包时一起做（应用菜单本来就要配）。
- 托盘图标是占位（16×16 模板圆点）。
- Dock 点击（macOS 应用图标点击）唤起窗口未挂（`OnActivate` 可做，隐藏态点 Dock 图标应恢复窗口）——并入 Cmd+Q 修复的应用菜单迭代。
- 窗口关闭时 sidecar 是杀进程式回收（pi.Close）；优雅退出（SIGTERM → SDK 落盘 flush）已有（R-M0.1 shutdown 路径），但未验证会话写入竞态——R-M2 联调时看。
