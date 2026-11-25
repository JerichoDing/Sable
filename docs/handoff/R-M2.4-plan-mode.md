# R-M2.4 交接文档：计划模式（只读白名单）

> 交接对象：R-M2.5（环境检测）负责人
> 完成时间：2026-11-07 · 验收状态：**通过**（真实链路三态验证）

## 验收结果

| 验收项 | 结果 |
|---|---|
| 计划模式读可用 | ✅ readOnly 会话：`read` 正常执行并复述文件内容 |
| 计划模式写被拒 | ✅ 写文件请求被工具白名单拒绝（out.txt 未创建，Agent 报告被拒） |
| 正常模式对照 | ✅ 普通会话 + 权限允许 → 写成功 |
| UI | ✅ Chat 会话栏「计划模式（只读）」Toggle；开启即建新会话生效 |

## 实现内容

- 协议（可选字段，不递增版本）：`SessionRequest.readOnly`，双侧同步。
- sidecar：`options.tools = ["read","grep","ls","find"]`（SDK 原生白名单——写工具在 Agent 层不可见，模型不会尝试）。
- Go Chat：`planMode` 状态 + `togglePlan`（开启时新建会话立即生效）；Toggle 挂会话栏。
- e2e：`sidecar/scripts/e2e-plan.ts`（三态断言）。

## 设计说明

- 与权限确认（R-M2.1）分层：计划模式是**工具可见性**（模型不知道有写工具，prompt 更干净）；权限门是**执行前确认**。两者叠加时计划模式天然不触发写确认。
- 「开启 Toggle 即新建会话」：SDK 会话创建后工具集不可变（SessionFactory 时点决定），切模式需新会话——UI 语义直接表达这一点。
- 恢复会话（sessionId）时 readOnly 不回放（历史会话保持原工具集）；`CreateSession{readOnly:true, sessionId:旧}` 的行为：SDK 白名单作用于新会话——恢复带 readOnly 的组合留给 R-M2.x 细化（当前 UI 不会产生该组合）。

## 给 R-M2.5 的指引（环境检测，小任务收尾）

1. Agent 页加「环境」区：Go 版本（runtime.Version）、pi-sidecar 版本与协议版本（`chat.PI` 的 hello——目前 PI 面没有 Hello，扩一下或用 Connect 时缓存的 Hello）、`~/.pi/agent` 可写性（os.Stat/写探测）、`~/.pilot/mygopilot` 可写性、模型渠道数（channelModels 长度）。
2. 渲染成状态行（✓/✗ + 说明），无协议改动（除 PI 面扩 Hello——可选，或 App 启动时 Connect 前的 hello 缓存……更简单：sidecar READY 行已带版本，pi.Connect 握手时缓存到 client——给 `pi.Client` 加 `HelloInfo()` 或 App 层缓存）。
3. 测试：纯逻辑（可写性探测用 t.TempDir）。
4. 完成后更新执行计划 §9 的 R-M2 状态（已交付 2.1–2.5 + 口径调整；剩余子会话/并排会话两个大项）。

## 遗留

- 计划模式下 UI 无「正在计划」标识（仅 Toggle 态）；消息区顶部横幅后置。
- 会话列表未显示模式标记（sessionMeta 加 badge 后置）。
