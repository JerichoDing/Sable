# 内容脱敏与调用日志插件

调研日期：2026-11-12。Magpie 固定源码版本：`a6d84e13a9eeb7cdc07cc97fd2aa777d7690f0ad`。此实现参考其机制独立编写，未复制其 Go 规则库或引入网关进程。

## Magpie 实现核对

- [`internal/redact/redact.go`](https://github.com/yetone/magpie/blob/a6d84e13a9eeb7cdc07cc97fd2aa777d7690f0ad/internal/redact/redact.go)：规则、自定义词及可选模型识别敏感值，用带密钥的哈希产生稳定占位符；原文映射留在内存。已识别的值在后续上下文中继续替换。
- [`internal/redact/writer.go`](https://github.com/yetone/magpie/blob/a6d84e13a9eeb7cdc07cc97fd2aa777d7690f0ad/internal/redact/writer.go)：非流式响应整体恢复；SSE 按事件处理，按文本路径和内容索引暂存占位符尾部，处理跨事件分片、工具参数 JSON 转义及 keepalive。
- [`internal/gateway/redact.go`](https://github.com/yetone/magpie/blob/a6d84e13a9eeb7cdc07cc97fd2aa777d7690f0ad/internal/gateway/redact.go)：请求脱敏与响应恢复配对；要求脱敏但插件不存在或出错时阻止发送。即使本轮没有新匹配，也会恢复服务端上下文中的已有占位符。
- [`plugins/redact/redact.go`](https://github.com/yetone/magpie/blob/a6d84e13a9eeb7cdc07cc97fd2aa777d7690f0ad/plugins/redact/redact.go)：通过 manifest 注册脱敏插件，声明网关／设置依赖及释放回调；日志清理独立于可逆脱敏开关。

## Pilot 接入与使用

设置 → 插件。内容脱敏默认开启，调用日志默认关闭。每行可配置一个区分大小写的自定义词；保存后从下一次模型调用生效，正在进行的调用保留其配置快照。

设置中的调用日志仅保留开关。开启后发送消息，点击会话标题打开 **会话详情 → 调用日志**，自动读取本会话的调用记录。选择某次调用查看格式化 JSON，支持刷新、复制当前日志、复制本会话全部日志、清空本会话日志。并排会话分别绑定自己的会话 ID；未开始的会话不可发起查询，也不会退化成查看全部会话。关闭日志插件会清空已有日志并停止正在进行的调用继续写回。

日志只保存在当前 sidecar 进程内存中，最多 100 次调用、总计约 8 MiB，每次记录预算 256 KiB，达到上限显示截断标记。每次模型调用都有独立 ID，工具循环与重试也各有记录。从会话详情打开日志及手动刷新时读取最新快照；不是历史会话归档，也不回补启用前的记录。

记录包含会话、提供商、模型、时间、耗时、状态，以及以下阶段：

| 阶段 | 内容 |
| --- | --- |
| transport | API 类型、去掉凭据／查询参数的 endpoint、传输方式和 token 上限（SDK 提供时） |
| context | 经过插件处理的 SDK 上下文 |
| request | SDK `onPayload` 提供的实际 provider 请求体（回调支持时） |
| response | HTTP 状态与允许导出的响应头：content-type、request-id、retry-after、速率限制字段 |
| event | SDK 解析后的事件顺序、文本／思考／工具分片长度、完整内容块、最终回复及 usage |
| error | 经过清理的错误信息 |

它不是网络抓包：不记录鉴权头，不导出 cookie、签名、图片 base64 或原文映射，不保存原始 SSE 字节。分片正文可能把密钥拆开，因此仅记录其顺序和长度，完整内容块及最终响应统一清理；请求与响应正文中的已知敏感值也会清理，关闭可逆脱敏不会关闭日志清理。

## 边界与数据流

```mermaid
flowchart LR
  A[Pi SDK 上下文] --> B[传输插件请求钩子]
  B --> C[脱敏插件：本地映射]
  C --> D[Provider 请求体]
  D --> E[大模型]
  E --> F[SDK 流式事件]
  F --> G[占位符恢复]
  G --> H[Pi 工具执行与本地 UI]
  D -. 清理后 .-> L[调用日志插件]
  F -. 清理后 .-> L
```

- `sidecar/src/session.ts` 包装 `session.agent.streamFunction`。SDK 的普通 Agent 回合、工具循环、手动／自动压缩和分支摘要共用此函数；子会话经过相同工厂。Go 仅处理协议、设置 UI 和剪贴板。
- `sidecar/src/plugins/masking.ts`：每会话随机 HMAC 盐、双向映射、最长值优先替换、结构化 JSON 值处理。同一值在本会话中稳定，跨会话隔离；不持久化原文映射。单会话 10,000 个映射上限，超出则阻止调用。
- `privacy.ts`：出站最终处理，响应首先恢复。工具参数恢复发生在 Pi 收到终态消息之前；各内容索引独立处理分片。在关闭脱敏后仍可恢复该活动会话已知的占位符。
- `host.ts`：插件注册、配置验证与原子保存、限量日志、会话级清空。设置文件位于 `~/.mygo-pilot/mygopilot/transport-plugins.json`，权限 `0600`。不能读取设置时不静默关闭脱敏。
- `runtime.ts`：保留 SDK 已有回调，`onPayload` 的扩展修改也经过最后一次脱敏。变换插件错误阻止发送；日志观察器异常隔离，避免挂住流。
- 新增协议 `transportPlugins`：`get/configure/logs/clear`，Go／TS 字段同步，作为当前协议的兼容扩展（本功能不提升协议版本）。

## 识别范围与限制

首版识别常见 `sk-`／GitHub／AWS key、PEM 私钥、密码与 token 赋值、Bearer 值、连接字符串密码、邮箱、中国大陆手机号和自定义词。没有完整移植 Magpie 的国际证件／银行卡／地址／姓名规则、形状保留替换或本地 NER 模型，不承诺识别所有敏感信息。自定义词可补充业务敏感值。

只处理文本与工具参数的值；不修改工具名、schema 键、协议 ID，不对图片／附件二进制做 OCR。已签名推理块必须保持原样以维持提供商校验，属于不透明协议数据；已在启用前写入这种块的内容不会被重新脱敏。普通文本、工具参数和未签名思考可恢复。占位符被模型改写后无法精确恢复；未知占位符原样保留。重启后映射不保留，会话中的原文重新建立映射；供应商独有且本地已无原文的旧占位符不能恢复。

本地聊天历史仍是原文；传输脱敏不等于本地历史加密。插件开关和日志也不覆盖独立的渠道连通性测试、外部 CLI Agent、自行发起网络请求的第三方代码。

## 扩展插件

插件模式是受信任的 sidecar 代码注册机制；不执行用户下载的任意脚本，不包含市场或动态安装器。实现 `TransportPlugin`，在 `plugins/runtime.ts` 初始化时注册；其 manifest 自动出现在原生插件页，开关持久化。

```ts
transportPlugins.register({
  id: "example",
  name: "示例传输插件",
  description: "描述插件能力",
  defaultEnabled: false,
  order: 20,
  start(info, config, session, host) {
    return {
      request(value) { return value; },
      event(value) { return value; },
      observe(stage, value) { /* 可选诊断观察；不得自行输出原文 */ },
      finish(status) { /* 释放本次调用资源 */ },
    };
  },
});
```

`start` 每次模型调用执行一次；请求钩子依次执行，回复钩子逆序执行。脱敏始终为最后一个请求变换／第一个回复变换，不受第三方 order 覆盖。钩子为同步变换，回复钩子可返回事件数组以释放暂存的尾部。配置按调用快照隔离；不要跨会话保存原文。观察到的是 provider 边界数据；需要持久化时应自行应用与内置日志相同的清理策略。

## 验证

- 本地真实 OpenAI-compatible HTTP 服务：请求体确实不含测试原文，逐字符 SSE 返回恢复，SDK 回调保留。
- 遍历占位符所有切分位置、交错内容索引、字面量尾部、JSON 引号／反斜杠／换行、工具参数、会话隔离、错误阻断和签名／图片边界。
- 日志关闭／清空期间的迟到响应、跨会话清空、截断、隐私关闭下的日志清理、扩展钩子故障。
- 原生 `ui.NewTester`：开关保存／失败、编辑自定义词、从并排会话详情打开对应日志、选择记录、复制单条与本会话批量 JSON、按会话清空、隔离迟到请求与空会话；新 UI 测试按 `-count=5` 执行。
- 已编译 sidecar 的 Go RPC 测试覆盖读取、保存、筛选清空协议往返；真实 Pi 会话经本地 HTTP 提供商验证请求脱敏、逐字符回复恢复及日志清理。
- 回归覆盖 SDK 工具 schema 的函数／symbol 元数据保留，避免通用 structuredClone 阻断真实会话。
