# PP-10 MCP 增强：Task 1–5 交接与 Task 6 回归

分支：`main`

## 已完成

- **Task 1 协议/配置面**：Go/TS `McpServerConfig` additive 增加 `type`（stdio/http/sse）、`url`、`oauth` 非敏感元数据；旧配置缺省 `type` 仍按 stdio 解析。
- **Task 2 sidecar 传输**：支持 stdio、Streamable HTTP、SSE；包含真实本地 Streamable HTTP 与 legacy SSE 握手测试。
- **Task 3 secret store**：macOS 默认调用 `security` CLI；测试/非 macOS 使用 `PILOT_MCP_SECRET_DIR` 或文件 fallback，secret 文件名 SHA-256 编码，目录/文件尽力使用 0700/0600。
- **Task 4 OAuth provider**：实现 PKCE、client information、tokens、state、discovery state secret 隔离；loopback `/oauth-callback`；state 校验、错误、超时、一次性关闭；HTTP/SSE 401 授权后重连。
- **Task 5 Agent 页 UI**：MCP 表单支持 stdio/http/sse、远端 URL、OAuth 元数据与 client-secret-required 开关；连接卡片显示传输类型、工具数、OAuth 状态、`needsAuth` 和授权/重新授权按钮；空配置时可直接添加 server。
- 新增真实 OAuth E2E：首次授权、受保护 MCP 工具列举、reload 后 token 复用、token 不落 `mcp.json`。

## Task 6 回归结果

- `go build ./...`：通过
- `go vet ./internal/...`：通过
- `go test ./internal/... -count=1`：通过
- `go test ./internal/pi/ -count=10`：通过
- `cd sidecar && bun run typecheck`：通过
- `cd sidecar && bun test`：192 pass / 0 fail
- `cd sidecar && bun run build`：通过，Pi SDK 0.85.1
- macOS `security` CLI add/find/delete smoke：通过
- `keychain.ts` 真实 security runner smoke：通过
- 本地 Streamable HTTP MCP 握手：通过
- 本地 legacy SSE MCP 握手：通过
- OAuth 本地 E2E：通过
- `go tool mygo build`：通过
  - DMG：`build/darwin-arm64/mygo-pilot-0.1.0-arm64.dmg`
  - 大小：20.0 MB
  - `codesign --verify --deep --strict`：通过
  - embedded `pi-sidecar` 与 `libghostty-vt.dylib`：存在且可执行
  - DMG SHA256：`093f58074a6eeb4702f59448b664cd89853af34ecd4033668f1718fcc855df75`

## 已知发布限制

- 尚未对第三方线上 OAuth provider 做人工浏览器授权测试。
- 尚未对第三方 SSE server 做线上兼容性测试；本地 SDK SSE server 已通过。
- macOS Keychain 实测已完成，但尚未进行跨用户/跨机器发布验证。
- DMG 是本地 ad-hoc 签名，未做 Developer ID 公证。
- 更新 manifest 的占位下载地址 `downloads.example.com` 无 DNS，导致增量更新远程检查跳过；不影响本地 DMG 构建。

## 后续建议

1. 配置真实下载 feed 后重新跑 updater 发布链路。
2. 用至少一个真实 OAuth MCP provider 做人工授权/刷新/失效重授权。
3. 通过第三方 SSE server 做兼容性回归。
4. 有 Developer ID 证书后完成签名、公证与 `spctl` 验证。
