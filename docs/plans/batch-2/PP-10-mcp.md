# PP-10 MCP 增强（http/sse + OAuth）执行计划

> **For Executor:** 配合 executing-plans 流程执行；先读 [../batch-1/00-总控与交接.md](../batch-1/00-总控与交接.md) §3/§4。批次二第四项（PP-06/07/08 已合 main）。

**Goal:** ① sidecar MCP 桥补 http（StreamableHTTP）与 sse 传输；② OAuth 授权流（SDK auth() + 回调拦截）+ 凭据安全存储（macOS Keychain，磁盘无明文）；③ 连接卡片增强（传输类型/授权状态/工具列表已有）。

**Architecture:** 配置面 additive：`McpServerConfig` 加 `type`（stdio|http|sse，默认 stdio）+ `url` + `oauth`（元数据：clientId/authorize/token 端点）。token 存 Keychain——sidecar（TS）无 Keychain API → **Go 侧钥匙串服务 + RPC**：`mcpSecretSet/mcpSecretGet` 两方法（name→service `pilot-mcp-<server>`；additive 进方法表）。sidecar 的 OAuthClientProvider 实现经 RPC 读写 token；redirectUrl 用本地回环 `http://127.0.0.1:<port>/oauth-callback`（sidecar 起临时 http server 拦 code）。

**Tech Stack:** sidecar：`mcp.ts` 扩展（transport 工厂三态）+ `mcp-oauth.ts`（provider + 回调 server）；Go：`internal/keychain`（security CLI shell out：add-generic-password/find-generic-password）+ client 两方法 + Agent 页 MCP 表单扩展（type/url/OAuth 字段）。

**前置交接:** R-M3.2/3.4（stdio 桥 + 配置 UI + 热重载）全复用；PP-01 先例（协议 additive）。

## §0 决策点

**D-PP10a 配置向后兼容**：无 `type` 字段 = stdio（旧配置不动）；`url` 仅 http/sse 用。Go `McpServerConfig` 加字段 additive，TS 同步。
**D-PP10b Keychain 服务名**：`pilot-mcp/<server-name>`（gen-password；account="oauth"）；删除 server 时同步删 Keychain 条目（best-effort）。
**D-PP10c OAuth 流首版限定本地回调**：`redirectToAuthorization` = 打开系统浏览器（`open <url>`，Go 侧 c.Services().OpenURL 或 sidecar exec open）+ 本地 127.0.0.1 一次性 http server 等 code；超时 5 分钟。
**D-PP10d SSE 弃用提示**：sSE 传输保留（老 server 兼容）但连接卡片标注「legacy」；新配置默认 http。
**D-PP10e secret RPC 面**：`mcpSecretSet{name, value}` / `mcpSecretGet{name}`（返回 `*string`——不存在非错误）；仅 Go→sidecar 方向调用……方向反了：sidecar 是 server，Go 是 client——RPC 方法由 Go 发起。但 token 读写是 sidecar 需要 → **sidecar 无法调 Go**（同 PP-08 的桥问题）。**修正**：Keychain 操作改在 Go 启动时预取：Go 读 Keychain → 经环境变量/启动参数传 sidecar？token 是动态的（授权后写、刷新后更新）。**最终方案 D-PP10e（终）**：sidecar 直接 shell out `security` CLI（bun 有 exec）——不经 Go，不经 RPC；Keychain 交互本就是 CLI 面。测试用 `PILOT_MCP_SECRET_DIR` 覆盖（文件 fallback，测试隔离）。

**验收标准：**
1. http MCP server（本机起一个测试 server）真实握手列出工具；
2. OAuth：完整流可走（fake 授权 server：discovery→register→authorize(code)→token）；token 落 Keychain（`security find-generic-password` 可查）；磁盘无明文；
3. sse 传输连通（测试 server 挂 sse 端点）；
4. 旧 stdio 配置零改动照常（回归）；
5. 连接卡片显示传输类型；OAuth 授权状态（未授权→「授权」按钮；已授权→绿点）。

---

## Task 1: 协议 + 配置面扩展（type/url/oauth）

**Files:** `internal/protocol/protocol.go`、`sidecar/src/protocol.ts`、`sidecar/src/mcp.ts`（MCPServerConfig 类型）
- `McpServerConfig{Type string "stdio|http|sse,omitempty"; URL string; OAuth *OAuthMeta}`；`OAuthMeta{ClientID, AuthorizeURL, TokenURL, RegisterURL string, Scopes []string, ClientSecretRequired bool}`（全部非敏感元数据——secret 走 Keychain 不进配置）。
- 测试：roundtrip + 旧配置（无 type）解析为 stdio。

Commit: `feat(protocol): mcp transport and oauth config (additive)`

## Task 2: sidecar 传输工厂 + http/sse 连接

**Files:** `sidecar/src/mcp.ts`
- `makeTransport(sc)`：stdio 现状；http → `StreamableHTTPClientTransport(new URL(sc.url))`；sse → `SSEClientTransport`。
- 测试：本地起 StreamableHTTP 测试 server（SDK server 端）→ connect → listTools（真实握手）。

Commit: `feat(sidecar): mcp http/sse transports`

## Task 3: Keychain secret 读写（security CLI）

**Files:** Create `sidecar/src/keychain.ts`（setSecret/getSecret/deleteSecret；`security add-generic-password -a oauth -s pilot-mcp/<name> -w <val> -U` / `find-generic-password -w` / `delete-generic-password`；`PILOT_MCP_SECRET_DIR` 文件 fallback）
- 测试：CI 无 Keychain → 文件 fallback 路径测试；真实 Keychain 跳过（本地手测）。

Commit: `feat(sidecar): keychain secret store with file fallback`

## Task 4: OAuth provider + 本地回调

**Files:** Create `sidecar/src/mcp-oauth.ts`
- `PilotOAuthProvider implements OAuthClientProvider`：clientInformation/tokens/codeVerifier 经 Keychain 存取（state 拼在 secret 名后缀）；redirectUrl `http://127.0.0.1:<port>/callback`；redirectToAuthorization = `exec open` + 起 one-shot http server 捕 code（5 分钟超时）。
- 连接时序：`client.connect(transport)` 撞 401 → SDK 自动走 provider → auth() 完成后重试。
- 测试：fake 授权 server（SDK InMemoryTransport 不行——要真 http）；本机起 minimal OAuth endpoints（bun 起原生 http server 演 discovery/register/authorize redirect/token）+ StreamableHTTP MCP server 要求 auth → 全流程 connect 成功。

Commit: `feat(sidecar): mcp oauth flow with local callback`

## Task 5: Go/UI：表单扩展 + 卡片传输类型/授权态

**Files:** `internal/app/ui_agent.go`（mcpForm 加 type segmented/url/OAuth 折叠区；卡片显示 [http] 标记与「授权」按钮——授权触发 reload 连接走 OAuth 流）、`sidecar/src/mcp.ts`（status 暴露 needsAuth）
- UI 测试：表单分段切换显隐（fake 数据）。

Commit: `feat(ui): mcp form transport/oauth fields`

## Task 6: 回归与交接

全量 + DMG + handoff `docs/handoff/PP-10-mcp.md` + 看板/矩阵行 11。

---

## 执行注记

（执行会话追加，不改上文）
