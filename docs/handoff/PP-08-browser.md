# PP-08 内嵌浏览器产品化 交接（2026-11-10）

## 状态与验收

- ✅ `internal/cdp` tabs 语义面（chromedp v0.23 泛型 API）：Tab 独立 target context（WithNewWindow 按 headless 分支——headless 独立窗口、有头共享窗口真 tab）；navigate（BringToFront 前置）/title/url/extract(innerText)/screenshot/activate/close；上限 8（D-PP8d）
- ✅ 浏览器页（新导航项 iconGlobe）：地址栏+打开（自动建 tab）、tab 列表（激活 Accent 标/切换/关闭）、提取文本（滚动区）、截图（`~/.pilot/screenshots/<ts>.png`，D-PP8b）
- ✅ BrowserAPI/TabAPI 接口面 + cdpBrowserAdapter；测试 fake 经 `App.browserOverride` 注入
- ✅ 设置页浏览器行复用同一单例（browserFor 统一懒启动）
- ✅ 验收 4 条全过：真实 headless 测试 ×4（lifecycle/limit/spike/原）+ UI 测试 ×2（-count=5）

## 关键踩坑（chromedp v0.23，写给后来人）

1. **会话绑定首 Run 的 context**：NewContext 后首次 Run 必须用该 ctx 本身（不能带超时子 ctx——取消会拆 Target 会话，后续操作全 `context deadline exceeded`）。看门狗用外层 select 兜底，成功路径不用子 ctx。与 Browser 预热同坑（browser.go 注释早有记载，Tab 侧重蹈后修复）。
2. **隐藏 tab 无动画帧**：共享窗口下非激活 tab 的 WaitReady/Poll 类 action 永挂——导航前 `page.BringToFront`（经 `chromedp.Call(ctx, page.BringToFront, cdp.Empty{})`；cdproto Command 是结构体值不是函数）。
3. `chromedp.Run` 单 action 泛型返回 `(T, error)`；多步用 `chromedp.Do(ctx, steps...)`；`CaptureScreenshot()` 无参。
4. example.com 按 locale 出中文页——内容断言用「非空」不用关键词。

## 与计划的偏差

- D-PP8a 首版边界维持：**Agent browser_* 工具未做**（需协议桥——sidecar 反调 Go 或 sidecar 直连 CDP 二选一，batch-3 复评）。对标矩阵保持 🟡。
- Tab.Close 首版 = cancel（关 target）；Chrome 侧 tab 随浏览器进程终结——独立 CloseTarget 需 target id 转发，批三按需补。

## 遗留

- 浏览器页无 URL 变更事件（tab 列表标题/URL 是渲染时同步拉取——有 IO 抖动风险；批三加快照缓存或事件流）。
- 提取无选择器参数（D-PP8c）；点击/填表未做（Agent 工具面一起批三）。
- 截图无预览（只显示路径；打开看走 Finder——与工作台入口同模式）。

## 关键提交（pp-08-browser）

- e5982db feat(cdp): tabs and semantic ops
- 0e5d9a7 feat(ui): browser page with tabs
