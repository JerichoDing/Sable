# R-M2.5 交接文档：环境检测（R-M2 本批次收官）

> 交接对象：R-M2 剩余大项（子会话/并排会话）
> 完成时间：2026-11-07 · 验收状态：**通过**

## 验收结果

Agent 页「环境」区六项状态行（✓/✗ + 明细）：

| 项 | 数据源 |
|---|---|
| Go 运行时 | `runtime.Version()` |
| Pi sidecar | `pi.Client.HelloInfo()`（Connect 握手缓存：sidecar/SDK/协议三版本 + 协议匹配 ✓/✗） |
| 模型渠道 | channelModels 数量 |
| Skills | agentSkills 数量 |
| 数据目录可写 | `~/.pilot/agent` 写探测（probe 文件） |

## 实现内容

- `pi.Client.HelloInfo()`（握手缓存）→ `chat.PI()` 面 → App `piClientRef` 统一面扩 `HelloInfo`（chat.Client 接口与测试替身同步）。
- `internal/app/ui_agent.go`：`envSection`/`envRow`（状态色：Success/Accent）+ `dirWritable` 探测。

## R-M2 批次状态（本会话交付）

| # | 任务 | 状态 |
|---|---|---|
| 2.1 | 权限确认（Approval 通路） | ✅ 真实链路双向 |
| 2.2 | 文件栏 | ✅ |
| 2.3 | Skills 页（MCP 口径调整：SDK 无内建，挪 R-M3） | ✅ |
| 2.4 | 计划模式（readOnly 白名单） | ✅ 真实链路三态 |
| 2.5 | 环境检测 | ✅ |
| — | 子会话与任务 / 并排会话 | 未做（见下） |

## 给 R-M2 剩余（子会话/并排会话）的启动指引

1. **同一基建**：sidecar 的会话 Map + 按 sessionId 路由事件已就绪；缺的是 Go 侧多会话并行 UI。
2. **并排会话**：App 持 `chats []*chat.Chat`（当前单例），主窗口左右分栏两个 Chat 视图；「+ 并排」按钮克隆会话上下文。注意 Chat 的 `dial` 复用同一 sidecar 连接（`pi.Connect` 目前每 Chat 一条连接——并排应共享一条：把 Client 提升到 App 层注入 Chat）。
3. **子会话（Pilot collaboration 对标）**：Go 侧「子会话=新 sessionId + 父会话上下文摘要」；SDK 无原生子会话概念，做法=父会话 prompt 让 Agent 汇总交接 → 新会话首条消息注入摘要（或直接共享 projectRoot 让 SDK 上下文自然衔接）。设计决策多，建议独立小节推进。
4. UI 布局：侧栏「会话」区加「并排」入口；窗口最小宽 880 下分栏各 ~430 可用。

## 遗留

- 环境检测无刷新联动（数据在页面构建时读缓存；「刷新」按钮只刷 Skills/模型——envRow 的 sidecar 行随连接状态变化需要 invalidate 时机，当前够用）。
- `~/.pi/agent`（SDK 侧）与 `~/.pilot/agent`（mygo-pilot 会话侧）目录语义在环境区只显示了后者——前者可写性对 Skills 安装有意义，可加一行。
