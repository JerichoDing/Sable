# R-M1.7 交接文档：打包（R-M1 收官）

> 交接对象：R-M2（Agent 工作台）负责人
> 完成时间：2026-11-07 · 验收状态：**通过（本地口径：DMG 可构建、本机可运行）**；正式签名公证待证书（步骤已文档化）

## 验收结果

| 验收项 | 结果 |
|---|---|
| `mygo build` 产物 | ✅ `build/darwin-arm64/MyGo Pilot.app`（78.1MB）+ `mygo-pilot-0.1.0-arm64.dmg`（19.4MB），20.4s |
| sidecar 随包 | ✅ `mygo.json resources` 配置 → `Resources/pi-sidecar`（执行位保留，独立可跑，READY 行 protocolVersion=1） |
| terminal dylib 随包 | ✅ `Resources/libghostty-vt.dylib` |
| 启动冒烟 | ✅ `open .app` → 主进程 + pi-sidecar 同驻（Resources 自动发现链生效） |
| 签名 | ✅ ad-hoc（本机可跑）；正式签名公证步骤见 `docs/release.md`（待 Apple Developer 证书） |

## R-M1 整体收官状态

七个任务全部完成。回归基线：`go build/vet/test ./internal/...` 全绿（5 个测试包）；sidecar `bun run typecheck && bun run build` 通过；真实链路 e2e（多轮工具调用、历史回放）全 PASS。

| # | 任务 | 交接文档 |
|---|---|---|
| 1.1 | 协议冻结 v1 | `R-M1.1-protocol-v1.md` |
| 1.2 | 壳完善 | `R-M1.2-shell.md` |
| 1.3 | 渠道管理页 | `R-M1.3-channels.md` |
| 1.4 | Chat 完整页 | `R-M1.4-chat-full.md` |
| 1.5 | 会话持久化 | `R-M1.5-sessions.md` |
| 1.6 | 设置中心 | `R-M1.6-settings.md` |
| 1.7 | 打包 | 本文档 + `docs/release.md` |

执行计划 §9 已更新。

## 给 R-M2 的启动指引

1. **权限确认（首任务建议）**：协议 v1 已预留权限组（`permission-request` 事件 + `resolvePermission` RPC 的 TS 类型在 Request 联合里）。接入路径：sidecar 的 Pi SDK extension 事件（`BeforeAgentStart`/`ToolCallEvent` 系）→ 权限请求事件 → Go 弹确认 → resolvePermission。双侧常量一起加（Go 侧还没加，避免误导）。
2. **文件栏**：`internal/app` 加「文件」导航页（项目树 = 简单目录树 ui.Outline；预览 = ui/markdown/代码高亮 ui/editor 只读）。数据不经 sidecar（纯 Go 侧）。
3. **Skills/MCP 配置**：读 `~/.pilot` 工作区结构（本 Pilot 环境的 Skills/MCP 布局是现成参照：agent-workspaces/<proj>/{skills,mcp.json,AGENTS.md}）；写侧经 sidecar 还是直接文件操作待设计（配置是 SDK 侧消费，建议 sidecar 加 RPC 或直接文件——先读后写）。
4. **计划模式/AskUser/子会话**：协议事件 `queue-update`（steering/followUp）已预留；AskUser 对应 SDK 的 input 事件（extension 系），与权限组同批接入。
5. **对照验收**：Pilot Electron 版同名功能操作路径（执行计划 R-M2 验收标准）。
6. 每任务模式不变：完成 → 交接文档 → 下一个；三平台冒烟项集中 QA。

## 遗留（R-M1 汇总，R-M2 顺手项）

- Cmd+Q 应用菜单缺口（R-M1.2 遗留：自定义应用菜单 + Dock 点击唤起）。
- 外观强制 light/dark（等框架窗口级 API）。
- 渠道新建/编辑表单（明文凭据落盘需安全决策）。
- 图片附件（SDK PromptOptions.images 未透传）。
- 回放 toolResult 配对、Pilot 旧会话 goalSummary 展示。
- CI：三平台构建矩阵 + 签名流水线（release.md 已列步骤）。
