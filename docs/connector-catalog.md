# 连接器目录

2026-11-12：基于本机 DS-Bot 的搜索、分类、双列目录、服务详情与自定义连接器流程，以 MyGo 原生控件实现。目录项必须连到真实 MCP 配置和 sidecar，不能只展示装饰性按钮。

## 服务来源

以下地址已核对厂商官方文档。OAuth 服务使用 MCP OAuth discovery；公开服务不创建 OAuth 元数据。账号登录和工作区授权由用户在服务商页面完成。当前回归使用离线配置/本地 fixture，没有完成这些服务的真实账户授权，不能据此保证每个租户的权限或套餐可用性。

| 服务 | 传输地址 | 登录方式 | 官方说明 |
| --- | --- | --- | --- |
| Notion | `https://mcp.notion.com/mcp` | OAuth | [Get started](https://developers.notion.com/guides/mcp/get-started-with-mcp) |
| Linear | `https://mcp.linear.app/mcp` | OAuth | [MCP](https://linear.app/docs/mcp) |
| Sentry | `https://mcp.sentry.dev/mcp` | OAuth | [Sentry MCP](https://mcp.sentry.dev/) |
| DeepWiki | `https://mcp.deepwiki.com/mcp` | 公开服务 | [DeepWiki MCP](https://docs.devin.ai/work-with-devin/deepwiki-mcp) |
| Context7 | `https://mcp.context7.com/mcp/oauth` | OAuth | [All clients](https://context7.com/docs/resources/all-clients) |
| Microsoft Learn | `https://learn.microsoft.com/api/mcp` | 公开服务 | [Developer reference](https://learn.microsoft.com/en-us/training/support/mcp-developer-reference) |

未添加 Figma 的即点即连入口：其[官方客户端目录](https://www.figma.com/mcp-catalog/)和[接入说明](https://developers.figma.com/docs/figma-mcp-server/)要求客户端注册/申请。GitHub MCP 的授权也不能直接复用 GitHub Copilot 模型订阅。今后增加服务前须核实客户端条件，按需要提供明确的配置入口。

## 状态与行为

- 分类/搜索：保留搜索和分类，返回详情后不重置。分类选中使用反色文本和背景，切换立即同步，保留原生焦点环。
- 连接：新配置按端点匹配，重命名或状态刷新未返回时仍进入已有配置；名称碰撞添加递增后缀，不覆盖自定义服务。
- 保存：异步调用 sidecar，操作期间禁用重复写入；错误保留已应用配置和草稿。连接标记在失败后复位。
- 自定义：地址/命令/从其他应用导入，SSE 兼容选项位于地址高级设置；自动发现 OAuth，手动元数据放在高级设置。参数支持带引号文本及 JSON 字符串数组，编辑不丢空参数、空格和环境变量。删除需二次点击，可取消。
- 配置落盘：验证类型、名称唯一性、地址和参数后原子替换；拒绝覆盖无法读取或损坏的已有文件。
- 图标：服务标记来自本机 DS-Bot 客户端目录，转为主题单色 SVG。来源与修改见 `third_party/ds-bot/NOTICE`。不包含 DS-Bot 运行时或品牌外壳。

## 尚未对齐

目录只列出已核对接入方式的六项服务；没有完整复刻 DS-Bot 的所有服务和分类。重新连接目前通过 sidecar 重载整个 MCP 配置，尚无逐服务取消/重连协议。实际 OAuth 成功与拒绝流程需要在用户控制的账户中完成。


## 从其他应用导入（2026-11-12）

Computer Use 已查看本机 DS-Bot 的真实导入列表，并在重新编译的 MyGo Pilot 开发窗口验证扫描、勾选、取消与搜索/详情返回；没有点击真实配置的导入确认。

- 扫描 Claude Desktop、Cursor、VS Code 的用户配置，以及当前项目 `.cursor/mcp.json` / `.vscode/mcp.json`。仅进入导入分段时扫描，默认不选中，不启动或执行发现的命令。
- 支持 `mcpServers`、`servers`、旧式 `mcp.servers` 容器，JSONC 注释、尾逗号与 UTF-8 BOM；空文件/注释文件视为未配置，损坏文件单独报错。重复 JSON 字段拒绝导入，避免后面的配置静默覆盖前面的值。
- 参数、环境变量、工作目录、HTTP 请求头、OAuth 和停用状态进入同一配置保存流程。Go 协议先新增 `cwd`/`headers`，TS 同步；SDK 的 stdio/HTTP/SSE 传输以及状态读回完整保留。携带已有请求头的编辑不能把凭据直接搬到另一站点。
- 候选行只显示服务名、来源和命令/远程主机，不展示参数、环境变量、请求头或 URL 查询中的凭据。应用专有变量和未支持字段明确标记，不会丢弃字段后伪装导入成功。
- 取消保留选择和地址草稿，保存失败保留已应用配置；同配置重复导入跳过，重名但不同配置使用后缀。重新扫描移除已经不存在或不可导入的选择。

路径及字段参考：[Cursor MCP](https://prod.cursor.com/docs/mcp)、[VS Code MCP 配置](https://code.visualstudio.com/docs/agents/reference/mcp-configuration)、[MCP 官方客户端示例](https://github.com/modelcontextprotocol/docs/blob/main/quickstart/user.mdx)。导入不会复制原应用的信任记录或授予新账号权限。

尚未处理 VS Code 非默认用户 profile、SSH/容器远程配置、客户端交互输入变量和 envFile；这些情况需要在来源配置中补齐实际值，或者通过自定义连接器配置。
