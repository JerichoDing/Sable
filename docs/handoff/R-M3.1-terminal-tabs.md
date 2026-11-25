# R-M3.1 交接文档：终端页增强（多 Tab）

> 交接对象：R-M3.2（MCP spike）负责人
> 完成时间：2026-11-07 · 验收状态：**通过**

## 验收结果

| 验收项 | 结果 |
|---|---|
| 多终端 Tab | ✅ `term.Page{tabs, active}`——独立 shell、Tab 条（激活态/✕ 关闭/＋ 新建；最后一个 Tab 不可关） |
| 工作目录 | ✅ 跟 `projectRoot`（App cwd） |
| 回归 | ✅ 原三条终端测试（bun/中文/IME）经 `NewPage` 适配全绿 |

## 实现内容

- `internal/term/term.go` 重写：`Tab`（terminal + err 降级）+ `Page`（NewTab/CloseTab/Terminal/View/Close）。
- App：`term *term.Page`；View 挂 Tab 条 + 激活终端。

## 给 R-M3.2 的指引（MCP spike——本批次核心）

1. **依赖**：`cd sidecar && bun add @modelcontextprotocol/sdk`（MCP TypeScript SDK）。
2. **配置约定**（自建，`~/.pilot/agent/mcp.json`）：
   ```json
   {"servers": {"<name>": {"command": "...", "args": [...], "env": {...}}}}
   ```
   （stdio server，对齐社区惯例；Pilot Electron 的 mcp.json 结构可对照但路径独立。）
3. **桥接**（`sidecar/src/mcp.ts`）：
   - `Client` from SDK + `StdioClientTransport`（command/args/env spawn）；
   - 启动时机：**首个 createSession 前**懒连接（sidecar 进程内单例；连接失败降级为「该 server 不可用」不阻塞会话）；
   - `listTools()` → `defineTool`（SDK 导出）包装：name（`mcp_<server>_<tool>` 防冲突）、description 透传、inputSchema 透传、execute=`client.callTool`；
   - `PiSession.create` 把 MCP tools 并入 `options.customTools`。
4. **协议**：`listMCPServers` RPC（name/tools 数/状态：ok|error|disabled）→ Agent 页 MCP 区从信息区换成真数据（保留「SDK 无内建」的说明改为「经 sidecar 桥接」）。
5. **e2e**：写最小 MCP server（bun 脚本：echo 工具，`server.notify` 能力）→ 配置进临时 HOME → createSession → prompt 调用 echo 工具 → 断言工具结果。注意 e2e 的临时 HOME 要设 `HOME` env 覆盖（sidecar 读 `~`）。
6. 风险：MCP SDK 的 ESM/bun 兼容（bun 对 CJS 依赖处理良好，stdio transport 用 node:child_process 应通）；customTools 的 defineTool 签名以 `core/tools` 类型为准。

## 遗留

- 主题跟随（`SetTheme`/`DarkTheme`）未接——Ghostty 默认主题在明暗窗口下的对比度可用，正式接在 QA 深浅色冒烟后。
- 字体缩放（Terminal.SetFont API 已有）无 UI 入口。
- Tab 无标题跟随 shell CWD（`Terminal.Dir()` 可取）；重命名无。
