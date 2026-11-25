# R-M1.5 交接文档：会话持久化（读兼容 + 浏览）

> 交接对象：R-M1.3（渠道管理页）负责人
> 完成时间：2026-11-07 · 验收状态：**通过**

## 验收结果

| 验收项 | 结果 |
|---|---|
| mygo-pilot 会话（SDK 格式）恢复浏览 | ✅ 真实链路 e2e（`sidecar/scripts/e2e-resume.ts`）：对话落盘 → **重启 sidecar 进程** → 按 sessionId 恢复 → 12 事件历史回放（1 user + 5 assistant + 2 工具卡片） |
| Pilot 旧格式读兼容 | ✅ `internal/sessions`：索引 `~/.pilot/agent-sessions.json` + 会话 JSONL（text/thinking/tool_use 块），实机样本结构测试通过 |
| 旧会话打开浏览 | ✅ 会话栏「Pilot 旧会话（只读）」分区 → 点击只读浏览（markdown/thinking/工具卡片渲染）→ 输入区禁用 + 「新建会话」出口 |
| Go 单测 | ✅ user echo/历史去重、只读标记清理等 10 用例 |

## 实现内容

- **sidecar 历史回放**（`sidecar/src/session.ts`）：`LocalSession.replay?()` 钩子；`buildReplay` 遍历 `SessionManager.getEntries()`，message entry → v1 事件（assistant：thinking 一次到位 + toolCall 块→tool-start/tool-end 配对 + message-end 全文；user：message-end）。`main.ts` 在 createSession 响应后 `queueMicrotask` 触发（时序：RPC 响应先于回放事件）。
- **user echo/历史去重规则**（Go `chat.onMessageEnd`）：role=user 的 message-end，若本地最后一条用户消息文本不同则补历史（完成态），相同则跳过（实时 echo）。该规则同时覆盖实时流与回放两个场景。
- **Pilot 旧格式**（`internal/sessions/store.go`）：`List()`（索引 + 文件存在过滤 + 按更新时间倒序）、`Read(id)`（JSONL 宽松解析：user/assistant 行，text/thinking/tool_use 块，其余行忽略）。只读，不做双向写（计划 2.3 的迁移工具 R-M4）。
- **Chat 集成**：`openPilotSession`（旧会话 → 只读消息流）；`loadPilotSessions`（最近 20 条）；`newSession`/`openSession` 清只读标记回正常对话。

## 数据位置速查（给 R-M1.3 与后续）

| 数据 | 位置 | 格式 | 读/写 |
|---|---|---|---|
| mygo-pilot 会话 | `~/.pilot/agent/sessions/--<encoded-cwd>--/<ts>_<id>.jsonl` | SDK SessionManager（entry 流） | sidecar 读写 |
| Pilot 旧会话 | `~/.pilot/agent-sessions/` + `agent-sessions.json` 索引 | Electron JSONL | Go 只读 |
| 渠道定义 | `~/.pilot/agent/models.json` | pi models.json（`${ENV}` 模板） | sidecar 生成（R-M1.3 接管） |

## 给 R-M1.3 的接入指引

目标：渠道管理页（模型列表/凭据/默认参数），增删改查 + 切换生效。

1. **数据面**：渠道 = `~/.pilot/agent/models.json` 的 provider（`sidecar/src/channel.ts` 现在自动生成 `pilot-anthropic`——渠道页接管该文件：读现有 providers → UI 编辑 → 幂等写回，**保留 `$comment` 与 `${ENV}` 模板**，不落盘明文凭据）。
2. **模型列表来源**：新增 sidecar RPC `listModels`（`ModelRuntime.getAllModels()`/`resolveCliModel` 检查可用性）或直接读 models.json+models-store；**注意这是 v1 协议的向后兼容扩展**（新增方法不递增版本），TS 的 Request method 联合类型加 `listModels`，Go 常量表同步。
3. **切换生效**：Chat 的 `defaultModel`（`internal/app/app.go`）改为设置项（存 settings，R-M1.6 一起做持久化）；新会话用新模型，已有会话保持原模型（SDK 会话保存模型，恢复时 `modelFallback` 提示）。
4. **测试**：models.json 读写往返（模板保留）；渠道切换后 `createSession.resolvedModel` 变化。
5. **凭据录入**：v1 口径是 env 注入（`${ANTHROPIC_AUTH_TOKEN}` 模板）；用户手填 key 的落盘决策（keychain vs models.json 明文）需要安全评审——建议 R-M1 只做「模板引用 + 指向 env」两种，明文落盘后置。

## 遗留

- 回放不含 toolResult 内容（SDK entry 里 toolResult 是独立 role 消息，回放时配对未做）——工具卡片详情无结果文本；影响小，R-M2 工具卡片完善时补。
- Pilot 旧会话的 goalSummary（索引里的目标摘要）未展示，只显示 title。
- 会话列表的旧会话无分页（20 条）；搜索框后置。
- 回放期间用户可以输入（无锁）——回放是 microtask 级瞬时完成，实测无感知；若后续回放量大会出现闪烁，加「回放中」状态即可。
