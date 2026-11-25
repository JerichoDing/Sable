# 官方订阅模型配置

2026-11-12 对照本机 Proma「模型配置 → 添加官方供应商」实现。

## 使用入口

在「设置 → 模型 → 添加服务商」的同一个服务商下拉框选择账号订阅。未登录账号选中后自动启动官方授权，并在 SDK 返回授权地址时自动打开浏览器；状态轮询不会重复打开页面。已登录账号直接进入账号与模型管理。

| 订阅 | 授权方式 |
| --- | --- |
| ChatGPT 订阅 (Codex) | 浏览器回调、手动回填授权码/回调 URL、设备码 |
| GitHub Copilot 订阅 | GitHub 设备码；可填写 GitHub Enterprise 域名 |
| xAI 订阅 (Grok) | xAI 设备码 |

登录后，SDK 内置目录中的模型加入默认模型与会话选择器。「管理模型」可启停模型，选择保存在本机，影响新会话。退出登录需要确认；退出后清除本机凭据并移除订阅模型。关闭设置仍可在重新打开后继续授权；取消、连接断开或十分钟超时会终止授权等待。

Kimi Coding Plan、智谱 Coding Plan/团队版、MiniMax 编程包、火山 Coding Plan、通义千问 Token Plan、小米 MiMo Token Plan 在同一个下拉框中继续使用套餐专用端点与 Key 配置。账号订阅与平台 API Key 分开处理，不把 ChatGPT 订阅当作 OpenAI 平台 API Key。

ChatGPT 设备码登录需要个人账号安全设置或工作区权限允许。依据：[OpenAI 官方认证文档](https://learn.chatgpt.com/docs/auth?surface=cli)。实际可调用的模型与额度由账号订阅及厂商权限决定；页面显示 SDK 目录，不代表已经逐个验证账号权限。

## 实现边界

- Go 仅持有公开登录状态、一次性设备码和短暂的回填输入；access/refresh token 不通过协议返回。
- Pi SDK 负责 OAuth、凭据落盘、令牌刷新以及订阅请求鉴权。凭据独立保存在 `~/.mygo-pilot/agent/auth.json`，使用 SDK 的文件权限与锁。
- `models.json` 顶层 `subscriptionModels` 保存订阅模型选择；没有该项时使用完整 SDK 目录，空数组表示全部停用。API 厂商配置继续使用 `providers`。
- `openai-codex`、`github-copilot`、`xai` 为订阅保留 ID；已有同名自定义厂商不会被静默覆盖，需先处理冲突。
- `subscriptionAuth` RPC 支持 start/status/answer/cancel/logout，流程和连接绑定，回填携带 prompt ID 防止陈旧输入。
- Bun 单文件构建使用 SDK `registerBunOAuthFlows()` 静态注册，覆盖登录和后续刷新；不另写 OAuth/Agent 逻辑。
- UI 状态覆盖：未登录、准备中、授权中、选择方式、设备码、手动回填、成功、取消/超时、失败、退出确认、离线/禁用。

## 验证

- Go 原生 UI 测试：确认退出/取消、离线登录与模型切换、授权输入、busy 状态、窄窗口边界，重复运行 5 次。
- 编译产物 RPC：真实 Pi SDK 验证兼容的登录方式提示，以及直接选择浏览器方式产生授权 URL；两种流程均取消，不提交账号授权。
- 原生 Computer Use：选择 GitHub Copilot 后自动打开 GitHub 设备授权页面，未提交授权。
- Sidecar：模拟授权的提示/回填、失效 prompt、旧接口并发登录拒绝、显式切换登录方式时取消旧流程、默认 GitHub 域名自动跳过、连接断开、取消、错误脱敏。
- 隔离 HOME：SDK 目录接入、启停持久化、默认选择、停用模型拒绝、退出后拒绝新会话。
- 未用真实订阅账号执行授权或计费推理；真实账号登录与厂商权限验收需由账号持有人完成。

## 模型页面行为

模型页首先显示已保存服务商摘要。点击摘要展开密钥替换和模型清单，再点可收起；高级设置保留 URL 编辑、连通性测试、远程清单拉取。取消清除未保存密钥；保存失败保留草稿。默认模型从「通用 → 新会话」选择。

账号订阅的 ChatGPT 默认浏览器方式、Copilot 默认个人 GitHub 登录均无需多选一步。ChatGPT 设备码和 GitHub Enterprise 仍可从授权表单切换。切换账号时会终止前一个待完成流程；切回 API 配置或取消编辑也会取消待完成授权。
