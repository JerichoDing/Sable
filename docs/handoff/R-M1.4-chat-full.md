# R-M1.4 交接文档：Chat 完整页

> 交接对象：R-M1.5（会话持久化）负责人
> 完成时间：2026-11-07 · 验收状态：**通过**（对照 Pilot Electron 版 Chat 的功能面；性能基线保持）

## 验收结果

| 验收项（对照 Pilot Chat） | 结果 |
|---|---|
| 多会话侧栏 | ✅ 会话列表（`listSessions`）+ 当前高亮 + 新建/切换（恢复）；流式中禁止切换 |
| 流式渲染 | ✅ R-M0.4 基础上扩 thinking 折叠 + 工具卡片 |
| 停止 | ✅ abort RPC 接通（R-M1.1 协议），终态由 session-end 收尾 |
| 重发 | ✅ 最后一条用户消息 hover「↻」：截断其后消息重发；流式中禁用 |
| 代码块复制 | ✅ markdown 自带（Copy 按钮 + Shift+Cmd+C，框架内置） |
| 附件文本 | ✅ 拖文本文件到输入行（≤256KB）→ 附件 chip → 发送时拼「文件名标头 + 围栏正文」进 prompt |
| 60fps 基线 | ✅ 50KB 流式 p99=3.6ms（视图复杂度增加后仍优于 R-M0 的 8ms） |

## 实现内容

- `internal/chat/chat.go`（重构）：v1 事件面完整状态机——`message-start/end`（user echo 去重、全文兜底）、`thinking-delta`、`tool-start/update/end`（工具卡片状态机 running/done/error）、会话管理（newSession/openSession/refreshSessions/markCurrent）。
- `internal/chat/chat_view.go`（新）：三栏视图——左侧会话栏（220px：新会话按钮 + 列表项「标题/首消息预览/相对时间/条数」）+ 消息区（assistant = thinking 折叠 Collapsible + 工具卡片组 + markdown）+ 输入区（状态点 + TextInput + 停止/发送 + 附件拖放 `DroppedFiles` + 待发附件 chips）。
- `internal/chat/dial.go`：dialPi 包装（测试替身经 `dial` 变量注入）。
- 测试（chat_test.go 重写）：v1 事件状态机、工具错误态、重发（含流式禁用）、附件拼接、会话切换、渲染（工具卡片/thinking）、IME——8 个用例全绿。

## 设计说明（给 1.5 与后续）

1. **user echo 去重**：sidecar 恢复历史回放（R-M1.5）时也会发 user 消息事件——`onMessageStart` 对 role=user 一律跳过，本地消息由 UI 自己加。历史回放只需发 assistant 侧。
2. **工具卡片数据在消息上**（`m.tools []*toolCall`，全局 `findTool(id)` 配对）——跨消息的工具调用（理论不会，但 SDK 多轮）也能配上。
3. **附件口径**：文本文件内联进 prompt 文本（文件名标头+围栏），Pilot Electron 的「附件文本」同口径；图片附件协议未支持（SDK `PromptOptions.images` 在 sidecar 未透传——R-M2 评估）。
4. **openSession 恢复后消息区为空**：上下文在 sidecar（SDK 会话文件）里连续；历史回放属 R-M1.5（交接下条）。切换会话时旧消息清空。
5. **会话列表刷新时机**：session-end 后异步 `refreshSessions`（新会话首条消息落盘后出现）。

## 给 R-M1.5 的接入指引

目标：旧会话可打开浏览（`~/.pilot` 读兼容 + 历史回放）。

1. **历史回放（sidecar 侧，关键路径）**：`createSession` 带恢复 id 时，读 SDK 会话 entry，在 **RPC 响应之后**按 v1 事件序列补发历史（只发 assistant 侧 `message-end` 全文 + 工具卡片 `tool-start/end` 配对即可，无需 delta/thinking）。入口在 `sidecar/src/session.ts` 的 `PiSession.create`——`SessionManager` 的 entries API（`getEntries()`/`parseSessionEntries`）已可用；注意 custom/bash 等 entry 类型的过滤（只回放 message entry）。
2. **Pilot 旧格式（Go 侧）**：`~/.pilot/agent-sessions`（Electron 版 JSONL）读兼容放 `internal/sessions`，只读浏览（列表 + 打开只读视图），不做双向写。格式样本：`~/.pilot/agent-sessions.json` 索引 + 目录内会话文件。
3. **Chat UI 挂点**：`openSession` 里等历史事件灌完（如首个 `session-end`-like 的「回放完成」标记——建议 sidecar 在回放末尾发 `agent-end`，UI 以收到回放结束前的最后一条 message-end 为界解锁输入）。当前 openSession 已留 TODO 注释位。
4. **验收**：跑一次真实对话 → 重启应用 → 会话列表出现 → 打开 → 历史消息完整渲染（markdown/工具卡片）。加 Go 集成测试（pi 模式 + fake 历史）。

## 遗留

- 会话列表无删除/重命名（SDK SessionManager 无删除 API，文件系统删除即可——R-M1.x 小迭代）。
- `agent-end(willRetry=true)` 未驱动 UI（重试中状态）——真实自动重试场景出现时补。
- 会话栏在窄窗口（<880 最小宽）下的折叠未做（R-M1.2 壳完善时一并调）。
- 附件无进度/错误反馈（读失败静默跳过）；拖放只认文本文件。
