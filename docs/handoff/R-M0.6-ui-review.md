# R-M0.6 交接文档：MyGo ui 包源码质量评审（R-M0 收官）

> 交接对象：R-M1（MVP）负责人——首个任务 1.1 协议冻结 v1
> 完成时间：2026-11-07 · 验收状态：**通过**（决策备忘已产出：`docs/fork-or-lock-decision.md`）

## 验收结果

| 验收项 | 结果 |
|---|---|
| markdown/editor/list 关键路径评审 | ✅ 实测驱动（R-M0.4/0.5 一手性能数据）+ 源码走读（view/spans/reveal/parser、buffer/input、list follow） |
| fork/锁版本决策备忘 | ✅ `docs/fork-or-lock-decision.md`（D1 决策：**锁版本 + patch-only 内部 fork**） |

## 评审结论摘要

**质量判定：生产可用，值得跟随上游。**

- 证据：测试代码约 11 万行（占全框架一半以上，含 AI review 回归测试系列）；editor 用 rope+版本化事务日志；markdown 增量解析 O(尾块)；纯 Go 无 cgo；API 有生成管线；五平台后端隔离；上游单日 5+ commits、v0.7.4 已发 tag。
- 两个实测的性能问题（均已配置绕开，补丁面见备忘）：
  - **P1**（`ui/markdown/view.go:386`）：全局 `!fading` 在淡入期间禁用所有段落缓存——16 倍级退化。上游修复约一行（段落级 `!pc.p.fading` 已存在）。需要逐词淡入时在 fork 打补丁并向上游提 PR。
  - **P2**（`ui/list.go` glideToEnd）：FollowAnimation 在持续增长内容上永续运行（1.2ms→18.3ms/帧）。设计选择，配置绕开，上游建议加策略开关。

## R-M0 整体收官状态

六个任务全部完成，**Go/No-Go 准则判定：Go**（0.2 真实多轮工具调用 + 0.4 Chat 60fps 双双通过）。

| # | 任务 | 验收 | 交接文档 |
|---|---|---|---|
| 0.1 | sidecar WebSocket JSON-RPC | ✅ 握手 | `R-M0.1-sidecar-rpc.md` |
| 0.2 | createAgentSession 真实接入 | ✅ 多轮工具调用+持久化+恢复 | `R-M0.2-agent-session.md` |
| 0.3 | 吞吐度量 | ✅ p99=2ms | `R-M0.3-throughput.md` |
| 0.4 | Chat 视图 | ✅ 50KB p99=8ms + IME | `R-M0.4-chat-view.md` |
| 0.5 | terminal 冒烟 | ✅ bun+中文 | `R-M0.5-terminal.md` |
| 0.6 | ui 源码评审 | ✅ 决策备忘 | 本文档 + `docs/fork-or-lock-decision.md` |

执行计划 §9 已更新。回归基线：`go build ./... && go vet ./... && go test ./internal/...` 全绿（sidecar 需先 `cd sidecar && bun run build`，集成测试在二进制缺失时自动 skip）。

## 给 R-M1 的启动指引

1. **1.1 协议冻结 v1**：当前协议三种事件（message-delta/tool-call/session-end）+ `ts`。冻结前需扩完整事件面：Pi SDK 的 `message_start/end`（分段/换气泡）、`tool_execution_update/end`（工具卡片状态机）、`thinking_delta`（是否显示 thinking 的产品决策）、`agent_end(willRetry)`、`queue_update`（steering/followUp，AskUser 场景）。规则不变：**Go 先改、再同步 TS、同 PR**。协议文件两侧均带对齐注释。
2. **1.4 Chat 完整页**：先读 R-M0.4 交接的「两个 16 倍坑」；tool-call 卡片、停止（协议加 abort RPC）、重发、代码块复制（markdown 自带 Copy，样式接 theme）。
3. **1.3 渠道管理**：`sidecar/src/channel.ts` 是雏形——渠道页生成 `~/.pilot/agent/models.json`（幂等、`${ENV}` 模板不落盘）；模型列表可从 `resolveCliModel`/ModelRegistry 拿。
4. **1.5 会话持久化**：`~/.pilot/agent/sessions/<--encoded-cwd-->/<ts>_<id>.jsonl` 结构已验证（SDK SessionManager 格式）；Pilot 旧格式读兼容从 `~/.pilot/agent-sessions` 入手。
5. **1.2 壳完善 / 1.7 打包**：终端 dylib 的打包路径（app resources + 签名）在 R-M0.5 验证过加载逻辑，打包时复核；`Made With: Pilot` 提交标识见 AGENTS.md。
6. 升级框架前跑决策备忘 §4.5 的升级流程（评估 tag → 全量测试 → 冒烟清单）。
