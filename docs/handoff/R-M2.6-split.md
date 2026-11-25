# R-M2.6 交接文档：并排会话（连接共享 + 分栏）

> 交接对象：R-M2.7（子会话/分叉）负责人
> 完成时间：2026-11-07 · 验收状态：**通过**

## 验收结果

| 验收项 | 结果 |
|---|---|
| 连接共享 | ✅ `pi.Client` 单例注入多 Chat（`AttachClient`）；注入方 `SetOwner(false)` 防误关（生命周期归 App） |
| 并排分栏 | ✅ split 时左右两栏 Chat（等宽 + hairline 分隔）；「⧉ 并排会话」开关（主栏会话栏，经 `OnToggleSplit` 回调上抛 App） |
| 双会话并行路由 | ✅ e2e：单连接两会话并行 prompt，delta/终态按 sessionId 精确路由、零串扰（`e2e-split.ts`） |

## 实现内容

- `chat.Chat`：`AttachClient(win, root, client)`（注入模式）；`owner` 连接所有权（`Close` 仅 owner 杀连接）；`SharedClient()` 暴露注入面；`OnToggleSplit` 回调。
- `app.App`：`chats [2]*chat.Chat` + `split`；`chatView` 分栏；`toggleSplit`（开：注入共享连接；收：释放第二栏不关连接）。

## 给 R-M2.7 的指引（子会话/分叉）

1. **语义（v1 简化）**：子会话 = 分叉——新 Chat 注入共享连接 + 首条 prompt 携带父会话最近上下文（最后一条 user + assistant 消息文本，各截 2KB）。
2. **UI**：会话栏项尾「⑂ 分叉」动作（或消息区 hover？会话栏更稳）——动作经回调上抛 App（同 OnToggleSplit 模式）：App 建第二 Chat（或复用并排栏）+ `ForkFrom(parent)`。
3. **实现位**：`Chat.ForkFrom(parent *Chat)`——读 parent 的最近消息 → `promptCurrent` 注入（格式：`【分叉自会话 …】\n用户：…\n助手：…\n\n请基于以上上下文继续。`）；或更简单：App 层取 parent 消息文本，second.Chat 建好后直接 Prompt。
4. 验收：分叉会话首条 prompt 带上下文、Agent 能续上话题（真实链路：父会话设暗号 → 分叉 → 子会话问暗号 → 答对）。
5. 完成后更新执行计划 §9：R-M2 完结（8 项全交付）。

## 遗留

- 并排无「交换左右」/第二栏独立会话栏切换（第二栏有完整会话栏——Chat 完整实例，够用）。
- 两栏同时流式时的 16ms 合帧各自独立（两 eventLoop 实例）——CPU 侧无叠加问题（事件量小）。
- split 状态不持久化（重启回单栏）。
