# R-M3.2 交接文档：MCP spike（sidecar 桥接）

> 交接对象：R-M3.6（数学/Mermaid 评估）负责人
> 完成时间：2026-11-07 · 验收状态：**通过**（spike 目标达成：MCP 工具在真实会话可用）

## 验收结果

| 验收项 | 结果 |
|---|---|
| MCP server 连接 | ✅ stdio transport（`~/.pilot/agent/mcp.json` 配置，`@modelcontextprotocol/sdk@1.32.2`） |
| 工具并入 Agent | ✅ `defineTool` 包装（`mcp_<server>_<tool>` 命名防冲突；JSON Schema 经 TypeBox `Type.Unsafe` 透传）→ `createAgentSession({customTools})` |
| 真实调用 | ✅ echo server → 真实 GLM 调用 `mcp_echo_echo` → `ECHO:桥接成功` 结果复述（`e2e-mcp.ts`，含临时 HOME 环境注入） |
| Agent 页 MCP 区 | ✅ 真数据（server 卡：状态点/工具数/错误/工具清单）；无配置给说明文案 |

## 实现内容

- `sidecar/src/mcp.ts`：`MCPBridge`（懒加载幂等、进程单例、连接失败降级 error 态不阻塞会话）；`asCustomTools`；`list` 快照。
- 协议（向后兼容扩展）：`listMCPServers` RPC + `McpServerInfo`，双侧同步；Go `pi.Client.ListMCPServers` → `chat.PI()` 面 → Agent 页。
- 依赖：`@modelcontextprotocol/sdk`（+devDep `zod` 供 e2e 的 server 脚本用）。

## 关键结论（R-M2.3 口径修正）

**pi SDK 无内建 MCP 不再是阻塞**——sidecar 桥接方案验证可行，MCP 正式回归 R-M3 能力清单（R-M2.3 的「挪 R-M3 评估」已闭环）。后续增强：

1. **配置 UI**（写侧）：Agent 页加 server 编辑表单（command/args/env/disabled）→ 写 mcp.json → `bridge.reload()`（新增 RPC）；凭据 env 值经 `${ENV}` 模板（对齐渠道页模式）。
2. **热重载**：mcp.json 变更检测（fs.watch）或手动刷新按钮 → 断开重连。
3. **权限交互**：MCP 工具当前走 `CONFIRM_TOOLS` 之外（custom tool 名不在集合）→ 直接执行。建议把 `mcp_*` 前缀加入确认集合（写侧风险未知，保守确认）。
4. **OAuth/HTTP transport**：当前仅 stdio；SSE/streamable HTTP 后置。
5. 工具数上限与超时（callTool 无超时——挂起等 server；SDK signal 参数可接 abort）。

## 给 R-M3.6 的指引（数学/Mermaid 评估）

1. **现状**：`markdown.Options.Math/InlineMath/Code` 挂载点空闲——不接渲染器时数学显示 TeX 源码、Mermaid 显示代码块（执行计划 2.2 的首版降级口径，已生效）。
2. **数学**：无成熟纯 Go KaTeX。可选：a) Go 侧实现 TeX→文本的简化排版（上下标/分数线，工作量中、效果有限）；b) 框架 InlineObject 手绘（同 a）；c) 依赖 WebView（违背无 WebView 架构）。**建议结论：维持源码显示**，等框架或上游出现原生渲染器（fork-or-lock 决策的 P3 排序正确）。
3. **Mermaid**：同理——布局引擎（dagre 类）无 Go 原生可用库；mermaid-cli 是 headless Chrome。**维持代码块 + 语言标签**（当前 Code 挂载点未接时框架默认渲染为代码块，含语言标签与 Copy——已是合理降级）。
4. 若确认维持降级：更新执行计划 2.2 表述（「首版显示源码」→「维持源码显示，渲染器等上游」）+ 本批次 R-M3 收尾（更新 §9）。

## 遗留

- mcp.json 无写 UI/热重载（见上「后续增强」）。
- MCP 工具不进权限确认（建议尽快加 `mcp_*` 前缀确认——一行改动，R-M3.x）。
- server 进程生命周期：sidecar 退出时未显式 kill（stdio transport 的子进程随管道关闭退出——依赖该行为，QA 验证）。
