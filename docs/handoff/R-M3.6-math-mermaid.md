# R-M3.6 交接文档：数学/Mermaid 评估（决策：维持源码显示）——R-M3 批次收尾

> 交接对象：R-M3 剩余（CDP/飞书/Automation）或 R-M4
> 完成时间：2026-11-07 · 验收状态：**决策文档化 + 降级行为测试锁定**

## 评估结论

| 项 | 评估 | 决策 |
|---|---|---|
| 数学（KaTeX 级排版） | 无成熟纯 Go 渲染库；WebView 方案违背无 WebView 架构；手绘 InlineObject 只能覆盖上下标等简单结构（工作量中、效果有限） | **维持 TeX 源码显示**（`Options.Math/InlineMath` 挂载点保持空闲），等框架/上游原生渲染器（fork-or-lock P3 排序维持） |
| Mermaid | 布局引擎（dagre 类）无 Go 原生可用库；mermaid-cli 依赖 headless Chrome | **维持代码块显示**（框架默认渲染：语言标签 + 高亮 + Copy，已是合理降级） |

降级行为已由 `TestMathMermaidFallback` 锁定（数学 TeX 源码、mermaid 源码均可见、不 panic）——若未来接渲染器，该测试改断言即可。

## R-M3 批次状态

| # | 任务 | 状态 |
|---|---|---|
| 3.1 | 终端页增强（多 Tab） | ✅ |
| 3.2 | MCP spike（sidecar 桥接） | ✅ 真实链路（含 `mcp_*` 权限确认补齐） |
| 3.6 | 数学/Mermaid | ✅ 决策维持降级 + 测试锁定 |
| — | CDP 托管浏览器 | 未做（chromedp 依赖 Chrome 本体，沙盒/分发可用性需 spike——建议独立会话） |
| — | 飞书桥接 / Automation | 未做（P2，R-M3 末期或 R-M4 并行评估） |

## 给后续的指引

1. **CDP（若做）**：chromedp 独立窗口模式（不嵌框架）；先 spike 本机 Chrome headless 连通性，再评估产品形态（Pilot 对标=托管浏览器 Tab）。分发包不带 Chrome——用户机器可用性检测（`google-chrome/chrome` 路径探测）是前置。
2. **飞书桥接（P2）**：oapi-sdk-go；依赖 Pilot 侧飞书应用凭据，范围对齐 Pilot Electron 版桥接面再裁剪。
3. **Automation（P2）**：定时任务面在 Go 侧（cron 库 or 时间轮）+ 会话驱动（prompt 定时下发）——与 sidecar 已有能力组合，无协议缺口。
4. **R-M4**（自动更新 + 数据迁移 + 灰度）不受 R-M3 裁剪影响：`mygo.Updater` + 签名密钥（keygen 已有 CLI）；迁移工具（Pilot 旧 JSONL → SDK 会话文件）可复用 `internal/sessions` 读侧。

## 遗留（R-M3 汇总）

- MCP：配置写 UI、热重载、HTTP transport、工具超时（见 R-M3.2 交接「后续增强」）。
- 终端：主题跟随、字体缩放 UI、Tab 标题跟 CWD。
- CDP/飞书/Automation 未启动（评估在案）。
