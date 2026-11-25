# PP-08 内嵌浏览器产品化 执行计划

> **For Executor:** 配合 executing-plans 流程执行；先读 [../batch-1/00-总控与交接.md](../batch-1/00-总控与交接.md) §3/§4。批次二第三项（PP-06/07 已合 main）。

**Goal:** ① `internal/cdp` 补语义操作面（navigate/text/screenshot/click/fill/extract 最小集）+ 多 tab 管理；② sidecar Agent 工具 `browser_*`（同一受控浏览器实例）；③ 用户可见窗口与 Agent 操作共享页面（打开同一 tab 即可看）。

**Architecture:** 三层——`internal/cdp`（Go，chromedp 语义封装，进程单例 Browser + 多 Tab）；协议 additive：`browserOpen/browserNavigate/…` 不走方法表，**Agent 工具走 sidecar**？——不。浏览器在 Go 主进程（chromedp），sidecar 是 TS。**决策：浏览器操作面放 Go 侧，sidecar 经……不**。

简化正确解（对齐 Proma 架构：Browser 工具是 Agent 侧的）：**browser_* 工具在 sidecar（TS）经 CDP HTTP 端口直连**？——sidecar 无 chromedp；要 CDP ws 客户端。**成本高。最终决策 D-PP8a：浏览器操作面走 Go RPC 桥**——Go 起 Browser 单例，sidecar 的 browser_* 工具经新方法表 RPC（`browserCommand`）转发到 Go？——协议方向反了（sidecar 是 server）。

**修正决策 D-PP8a（终）**：复用 permission/question 模式的反向通道不存在；sidecar→Go 调用无通道。**采用「Go 侧执行 + 前端工具描述」不成立。**

**真正可行架构（对齐 PP-01 先例——数据都在 sidecar 域）**：CDP 控制协议是标准 WebSocket（devtools/json 端点）；sidecar（TS，有 ws 依赖）**直接作为 CDP 客户端**：Launch 仍在 Go（FindChrome/进程管理/用户窗口），Launch 后 Go 把 `--remote-debugging-port` 经协议事件告知 sidecar？——两侧都要控制同一浏览器会冲突。

**收敛决策 D-PP8a（最终，砍复杂度）**：首版**浏览器全在 Go 侧**；Agent 的 browser_* 工具**不进 sidecar**，而是走 Go 侧「工具代理」——Pilot 本身没有这机制。**接受首版边界：浏览器产品化 = 用户窗口 + cdp 语义面（Go）+ UI（浏览器页签：地址栏/tab 列表/截图预览/文本提取）**；Agent 工具面延后到 PP-08b（需要协议桥设计，独立决策点留 batch-3 复评）。

**Tech Stack:** `internal/cdp`：Tab（chromedp Target 隔离 context）+ Snapshot（a11y 树文本化——chromedp 无内建，用 DOM 遍历）；`internal/app/ui_browser.go`：浏览器页签（地址栏/打开/关闭/tab 列表/提取文本/截图保存）。

**前置交接:** R-M3.5 spike（browser.go 生命周期 + FindChrome）；无协议改动（首版）。

## §0 决策点

**D-PP8a（上述收敛）**：首版浏览器全 Go 侧 + UI 页签；Agent browser_* 工具延后（batch-3 复评协议桥——「sidecar 反向调用 Go」或「sidecar 直连 CDP」二选一）。
**D-PP8b 截图落盘**：`~/.pilot/screenshots/<ts>.png`（8 位时间戳命名；不进会话工作台——用户资产非任务产物）。
**D-PP8c 提取即文本**：首版 extract = document.body.innerText（无 CSS 选择器参数——chromedp Evaluate 一行；选择器面后置）。
**D-PP8d tab 上限 8**：防泄漏（关闭即销毁 Target context）。

**验收标准：**
1. 浏览器页签：输 URL 打开（用户可见窗口）；tab 列表（标题/URL）切换/关闭；
2. 提取按钮 → 当前 tab body 文本入面板（可复制）；截图按钮 → PNG 落盘 + 面板显示路径；
3. `internal/cdp` 测试（headless）：navigate/extract/screenshot/tab 增删切换 全绿（Chrome 缺失 skip 纪律沿用）；
4. UI 测试：页签渲染、tab 行 a11y 标签、地址栏输入+打开（fake browser 注入——App 持 *cdp.Browser 改接口）。

---

## Task 1: cdp Tab + 语义操作面

**Files:**
- Modify: `internal/cdp/browser.go`（Tab 结构：独立 chromedp context；Browser.Tabs 列表/Activate/CloseTab）
- Test: `internal/cdp/browser_test.go` 扩展

API：
```go
type Tab struct { ID string; ctx context.Context; cancel context.CancelFunc; b *Browser }
func (b *Browser) NewTab() (*Tab, error)
func (t *Tab) Navigate(url string) error       // chromedp.Navigate + WaitReady("body")
func (t *Tab) Title() (string, error)
func (t *Tab) URL() (string, error)
func (t *Tab) ExtractText() (string, error)    // innerText
func (t *Tab) Screenshot(path string) error    // fullPage=false 首版
func (b *Browser) Tabs() []*Tab
func (t *Tab) Activate() error                 // 前台显示
func (t *Tab) Close() error
```

Commit: `feat(cdp): tabs and semantic ops`

## Task 2: 浏览器页签 UI

**Files:**
- Create: `internal/app/ui_browser.go`
- Modify: `internal/app/ui_sidebar.go`（导航项 iconGlobe？查 icons.go 有无）、`internal/app/app.go`
- Test: `internal/app/ui_browser_test.go`

UI 契约：地址栏（TextInput+打开按钮 Label: browser-open）+ tab 列表（行：标题/URL/激活态/关闭 Label: browser-tab-close-<id>）+ 操作行（提取 Label: browser-extract → 文本区；截图 Label: browser-screenshot → 路径提示）。Browser 依赖注入面：App 字段改 `browser cdp.BrowserAPI`（接口：NewTab/Tabs/Close 全集），测试 fake。

Commit: `feat(ui): browser page with tabs`

## Task 3: 回归与交接

全量 + DMG + handoff `docs/handoff/PP-08-browser.md` + 看板/矩阵行 12 更新 + 执行注记（D-PP8a 边界写清——Agent 工具面 batch-3 复评）。

---

## 执行注记

（执行会话追加，不改上文）
