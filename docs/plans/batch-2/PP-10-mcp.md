# PP-10 MCP 增强（http/sse + OAuth）执行计划

① sidecar MCP 桥补 http（StreamableHTTP）与 sse 传输；② OAuth 授权流（SDK auth() + 回调拦截）+ 凭据安全存储（macOS Keychain，磁盘无明文）；③ 连接卡片增强（传输类型/授权状态/工具列表已有）。

本计划已归档。实际交付、偏差及未验项目见[当轮交接](../../handoff/PP-10-mcp.md)。现行实现可从[相关源码或测试](../../../sidecar/src/mcp-oauth.test.ts)追溯。

## 原定验收条件

1. http MCP server（本机起一个测试 server）真实握手列出工具；
2. OAuth：完整流可走（fake 授权 server：discovery→register→authorize(code)→token）；token 落 Keychain（`security find-generic-password` 可查）；磁盘无明文；
3. sse 传输连通（测试 server 挂 sse 端点）；
4. 旧 stdio 配置零改动照常（回归）；
5. 连接卡片显示传输类型；OAuth 授权状态（未授权→「授权」按钮；已授权→绿点）。
