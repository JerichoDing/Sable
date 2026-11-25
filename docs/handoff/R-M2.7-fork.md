# R-M2.7 交接文档：子会话（分叉 + 上下文注入）——R-M2 完结

> 交接对象：R-M3（扩展能力）
> 完成时间：2026-11-07 · 验收状态：**通过**（R-M2 全部八项完结）

## 验收结果

| 验收项 | 结果 |
|---|---|
| 分叉上下文注入 | ✅ `ForkFrom`：最近 user+assistant 消息（各截 2KB）→ 新会话首条 prompt |
| 上下文接续（真实链路） | ✅ 父会话暗号「蓝色海豚 77」→ 分叉 → 子会话直接问 → 答对（`e2e-fork.ts`） |
| UI | ✅ 会话栏「⑂ 分叉到并排栏」（经 `OnFork` 回调上抛 App；已开并排时在第二栏重建会话注入） |

## 实现内容

- `chat.Chat.ForkFrom(parent)`：上下文拼装（【分叉会话】标头 + 用户/助手消息 + 继续指令）+ `promptCurrent` 注入。
- `NewSession` 导出（App 层分叉重建）；`OnFork` 回调；App `forkToSplit`。

## R-M2 完结状态（本里程碑 8 项全交付）

| # | 任务 | 验收 |
|---|---|---|
| 2.1 | 权限确认 | 真实链路双向 |
| 2.2 | 文件栏 | ✅ |
| 2.3 | Skills 页（MCP 挪 R-M3） | ✅ |
| 2.4 | 计划模式 | 真实三态 |
| 2.5 | 环境检测 | ✅ |
| 2.6 | 并排会话 | 双会话零串扰 |
| 2.7 | 子会话（分叉） | 暗号接续 PASS |
| — | 并排会话布局/交换等增强 | 遗留（见各交接文档） |

执行计划 §9 已更新为 R-M2 完结。

## 给 R-M3 的启动指引（扩展能力，按优先级裁剪）

执行计划 R-M3 排序：终端增强 → CDP 托管浏览器 → 飞书桥接 → Automation → 数学/Mermaid。**结合本项目现状修订建议**：

1. **终端页增强（P1，改动最小）**：R-M0.5 的 terminal 是独立页。Pilot 对标=Chat 内嵌终端 Tab + Agent 可见。建议：多终端 Tab（`[]*term.Term`）+ 工作目录跟 Chat projectRoot + 字体缩放/主题跟随（`SetTheme`）。
2. **MCP（R-M2.3 挪入，P1）**：两个方向二选一——a) sidecar 内嵌 MCP 客户端（TypeScript MCP SDK，把 MCP 工具桥接为 SDK customTools）；b) 等 pi SDK 上游。建议 a 的可行性 spike 先行（`defineTool` + MCP client 连接管理，工作量集中在 sidecar）。
3. **CDP 托管浏览器（P1）**：chromedp 依赖 Chrome 本体；沙盒/分发环境可用性要先 spike。mygo 框架无内建 WebView（mygo.json webview:false）——Pilot 的托管浏览器=独立 Chrome 窗口 + CDP 控制，与框架无关，可直接 chromedp。
4. **飞书桥接（P2）/Automation（P2）**：依赖 oapi-sdk-go/定时器——按 Pilot 对标范围裁剪，建议 R-M3 末期评估优先级。
5. **数学/Mermaid（P3）**：markdown.Options 的 Math/InlineMath/Code 挂载点已备（fork-or-lock-decision.md §5），接渲染器即可。

每任务完成写交接文档的模式延续；R-M3 结束后 R-M4（自动更新 + 数据迁移 + 灰度）收尾。

## 遗留（R-M2 汇总，均为增强非阻塞）

- 并排/分叉：split 不持久化、无左右交换、第二栏无独立压缩布局。
- 分叉只取最后两条消息（长上下文分叉需 SDK 会话文件级复制——`SessionManager` 的 branch API 可做，R-M3+）。
- 权限「记住选择」、计划模式横幅、会话列表模式 badge。
