# R-M2.3 交接文档：Skills/MCP 配置页

> 交接对象：R-M2 后续（子会话/计划模式/并排会话/环境检测）
> 完成时间：2026-11-07 · 验收状态：**通过**

## 验收结果

| 验收项 | 结果 |
|---|---|
| Skills 列表 | ✅ `listSkills` RPC（sidecar 权威扫描：全局 `~/.pi/agent/skills` + 项目 `.pi/skills`，frontmatter name/description 解析）；本机 5+ Skills 可见 |
| 来源标注 | ✅ global（中性点）/ project（品牌色点） |
| MCP | ✅ 信息区（pi SDK 0.85.1 无内建 MCP，R-M3 评估）——如实呈现而非假实现 |
| 集成测试 | ✅ `TestListSkills`（结构断言） |

## 实现内容

- 协议（向后兼容扩展）：`listSkills` RPC + `SkillInfo{name, description, source, path}`，双侧同步。
- sidecar `main.ts`：目录扫描 + 轻量 frontmatter 解析（name/description）。
- Go：`pi.Client.ListSkills`；`chat.PI()` 统一为 App 各页共用面（ListModels + ListSkills）。
- `internal/app/ui_agent.go`：「Agent」导航页——Skills 卡列表（名称/描述/路径/来源点）+ MCP 信息区 + 刷新；启动时与渠道列表一起后台拉取。
- `iconAgent`（机器人脸，24pt 网格）。

## 重要口径决策（R-M2/R-M3 必读）

1. **Skills 的权威来源是 pi SDK 侧**（`~/.pi/agent`），不是 Pilot Electron 的 `agent-workspaces` 布局——两套并存但 mygo-pilot 的 sidecar 只认前者。Pilot 工作区 Skills 的迁移/同步是 R-M4（数据迁移）议题。
2. **MCP 现状**：pi SDK 0.85.1 **无内建 MCP 客户端**（全 dist 无 mcpServers 概念）。执行计划 R-M2 的「MCP 配置」在 SDK 侧不可实现——已降级为信息区，真正的 MCP 接入挪到 R-M3 评估（选项：a) sidecar 内嵌 MCP 客户端扩展；b) 等 SDK 上游）。**此口径需回写执行计划。**
3. Skills 启停（disable-model-invocation 等 frontmatter 开关的编辑）未做——写侧待定（编辑 SKILL.md 或 SDK settings）。

## 给 R-M2 后续的启动指引

剩余：子会话与任务、计划模式、并排会话、环境检测。

1. **计划模式**：Pilot 的计划模式=EnterPlanMode/ExitPlanMode。pi SDK 侧对应物：无直接 API；近似=「只读工具白名单」（`createAgentSession({tools: ["read","grep","ls","find"]})`）+ 权限门全拦写操作。协议路径：createSession 参数加 `readOnly bool`（sidecar 映射 tools 白名单），UI 侧栏加模式开关。**建议先做**（复用 2.1 的权限基建，改动小）。
2. **子会话**：Pilot 的 collaboration 子会话。SDK 侧：`createAgentSession` 多实例（sidecar 支持多会话 Map 已有）；协议已按 sessionId 路由事件。缺的是 Go 侧多会话 UI（Chat 的会话栏已具雏形——「子会话」= 第二个 Chat 实例并排）。**并排会话与子会话是同一基建的两个 UI 形态**，一起做。
3. **环境检测**：Go/bun/pi-sidecar 版本、`~/.pi/agent` 可写性、端口可用性——设置页或 Agent 页的「环境」区，纯 Go 直检，无协议改动。
4. 验收对照：Pilot Electron 版同名功能操作路径（R-M2 验收标准）。

## 遗留

- Skills 写侧（启停/编辑）未做；描述截断展示。
- Skills 无分组/搜索。
- MCP：等 R-M3 评估结论（见上）。
- `internal/app` 的包级全局（channelModels/agentSkills）在多窗口场景要下沉到 App——单窗口期可接受。
