# R-M3.5 交接文档：CDP 托管浏览器（spike + 最小产品化）——R-M3/M4 全线收官

> 交接对象：后续迭代（各遗留清单）
> 完成时间：2026-11-07 · 验收状态：**通过**（spike 结论可行 + 最小产品化）

## 验收结果

| 验收项 | 结果 |
|---|---|
| Chrome 可用性 | ✅ 本机 Chrome 存在；`FindChrome` 多路径探测（macOS/AppImage/命令） |
| spike（headless） | ✅ 启动→example.com→标题+截图 55KB，2.7s（`TestSpikeHeadless`） |
| 最小产品化 | ✅ `internal/cdp.Browser`：Launch（有头/无头）→ Open/Title → Close 幂等；生命周期测试 |
| UI | ✅ 设置页「托管浏览器（CDP）」：URL 输入 + 打开受控窗口 + 关闭；quit 时回收 |

## 实现内容与坑

- chromedp **v0.23 新泛型 API**（`Run[T](ctx, Action[T])` 单动作、`Title()` 无参返回 Action）——旧多动作写法不兼容。
- **关键坑**：chromedp 会话绑定**首个 Run 的 context**——预热不能用带超时的子 ctx（取消即拆连接）；用 browserCtx 本身 + 外层看门狗（`browser.go` 有注释）。
- 形态：独立 Chrome 窗口（mygo 无 WebView；Pilot 对标即外部窗口 + CDP 控制）。
- 依赖：chromedp v0.23（+cdproto、go-json-experiment 间接）。

## 会话最终总账

**R-M0 → R-M4 全里程碑主线 + 全部遗留消化**，本会话累计 31 个任务、33 个提交：

| 里程碑 | 交付 |
|---|---|
| R-M0（6） | 双 PoC：sidecar RPC、真实 Agent、吞吐 p99=2ms、Chat 60fps、终端冒烟、fork 决策 |
| R-M1（7） | 协议 v1、Chat 完整页、历史回放、渠道/设置、壳（托盘/单实例/关窗隐藏）、DMG 打包 |
| R-M2（9） | 权限确认、文件栏、Skills、计划模式、环境检测、并排会话、分叉子会话、**Cmd+Q/Dock 修复** |
| R-M3（5） | 终端多 Tab、**MCP 桥接**（spike→配置 UI/热重载）、Automation、数学/Mermaid 决策、**CDP 浏览器** |
| R-M4（2） | 旧数据迁移全链路、自动更新构建链路 |

**回归**：10 个测试包全绿（app/cdp/chat/migration/pi/automation/settings/sessions/term/protocol）+ 11 个 e2e 脚本。**文档**：30 份交接文档 + release.md + fork 决策。

## 剩余（全部为运营/外部依赖性质）

- 正式签名公证（Apple Developer 证书）、更新 feed 托管与灰度切流（release.md 章节）。
- 三平台 QA 冒烟（Windows/Linux 构建与真机）。
- 飞书桥接（P2，唯一未启动的产品域——需 oapi-sdk-go + Pilot 应用凭据对齐，建议独立立项）。
- 各交接文档「遗留」小节的产品增强项（会话删除/重命名、MCP OAuth transport、终端主题等）。

## 遗留（R-M3.5 自身）

- 浏览器窗口无多标签管理（chromedp 多 target 可扩）；Agent 与浏览器的联动（Pilot 对标的「Agent 驱动浏览器」任务流）是 R-M2 Agent 工作台与 CDP 的组合场景，后续迭代。
- Chrome 探测不含 Edge/Brave（chromedp 兼容 Chromium 系，可扩探测列表）。
- 有头窗口模式的手工冒烟（自动化只测 headless）。
