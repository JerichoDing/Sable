# R-M3.3 交接文档：Automation（定时任务）

> 交接对象：R-M4.1（数据迁移）负责人
> 完成时间：2026-11-07 · 验收状态：**通过**（调度逻辑全覆盖；Runner 链路复用已验证的 prompt 路径）

## 验收结果

| 验收项 | 结果 |
|---|---|
| 三种调度 | ✅ interval（分钟）/ daily（HH:MM）/ once（触发即停用并落 RunOnce） |
| 触发链路 | ✅ Scheduler tick（20s 粒度）→ Runner（主 Chat 新会话 + prompt，与手动发送同路径）→ 结果记录（LastRun/LastErr）+ NextDue 推进 |
| 存储 | ✅ `~/.pilot/mygopilot/automations.json`（Upsert/Delete/UpdateRun） |
| UI | ✅ Agent 页「自动化」区：任务卡（状态点/调度详情/下次/上次/Prompt 预览）+ 启停/删除 + 新建表单（名称/调度 Segmented/Prompt/参数） |
| 测试 | ✅ nextDue 三调度/tick 生命周期（含停用任务不推进、once 停用）/错误路径 |

## 实现内容

- `internal/services/automation`：`Task`/`Store`/`Scheduler`（tick 可测）；`Chat.RunPrompt`（onMain 主线程安全 + 超时保护）。
- App 装配：`startAutomation`（启动即恢复调度）+ `reloadAutoTasks`。

## 设计说明

- **触发=新会话**（Pilot 的 fresh 模式语义）；「复用会话/指定会话」后置（Runner 参数化即可）。
- 调度精度 20s tick（分钟级任务足够；测试直接调 tick 不等真实时间）。
- 结果不推送通知（会话内可见）；通知系统（mygo Notification）可后置接。

## 给 R-M4.1 的指引（数据迁移）

目标：Pilot 旧 JSONL → SDK 会话文件，迁移后 mygo-pilot 会话列表可见可开。

1. **读侧已有**：`internal/sessions.Read(id)` → `[]Message{Role,Text,Thinking,Tools}`。
2. **写侧**：SDK 会话文件格式 = JSONL（首行 header `{type:"session", id, cwd, ...}` + message entry `{type:"message", id, parentId, timestamp, message:{role, content:[{type:"text"|"thinking", ...}]}}`）。**精确字段对照**：直接读一个真实会话文件（`~/.pilot/agent/sessions/--…--/*.jsonl`）取字段名——SDK 的 `SessionManager.appendMessage` 序列化是权威，或 TS 侧调 `SessionManager` 写（更稳：**sidecar 加 `importSession` RPC**，Go 传消息数组、SDK API 落盘——零格式漂移风险）。**建议 sidecar 方案**。
3. **parentId 链**：SDK entry 树按 parentId 串（默认线性链）；import 时按序生成。
4. **UI**：设置页「迁移 Pilot 旧会话」按钮 → 预览（N 个会话）→ 执行 → 完成后 refreshSessions。
5. 验收：真实旧会话迁移 → Chat 会话列表出现 → 打开 → 历史消息渲染。

## 遗留

- weekly/monthly 调度未做（Pilot 有；nextDue 加两个 case 即可）。
- 任务无运行历史（仅最近一次）；无手动「立即运行」按钮。
- maxRuns（跑 N 次停）未做。
