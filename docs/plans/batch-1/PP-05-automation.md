# PP-05 Automation 补全实现计划

> **For Executor:** 配合 executing-plans 流程执行；先读 `00-总控与交接.md` §3/§4。

**Goal:** 把现有 Automation（interval/daily/once）补到 Proma 对标面：weekly/monthly、每日活跃窗口、周内运行日、maxRuns、运行历史、立即运行、暂停恢复。

**Architecture:** 纯 Go 侧工作——调度模型与运行历史在 `internal/services/automation`（本地 JSON/JSONL 存储），UI 在设置或独立任务页。不动协议、不动 sidecar（现有「新会话 prompt」触发机制沿用）。

**Tech Stack:** Go；表驱动单测覆盖时间计算纯逻辑；e2e 用 once 任务真跑一条历史。

**前置交接：** `docs/handoff/PP-03-planning.md`（无硬依赖；若 PP-03 有存储层可复用惯例则顺延引用）。

**验收标准：**
1. 七种调度（interval/daily/weekly/monthly/once + interval 的活跃窗口与周内运行日）各有一条真实运行记录可查；
2. maxRuns 到达后任务自动停用且有明确状态；
3. 运行历史页：按任务过滤、展示状态/起止/错误/输出摘要，保留策略生效（每任务最近 200 条）；
4. 暂停/恢复/立即运行三个操作即时生效；
5. 旧任务文件（interval/daily/once 格式）无迁移损坏，读侧向后兼容。

---

## Task 1: 调度模型扩展（纯逻辑） ✅

**Files:**
- Modify: `internal/services/automation/automation.go`
- Test: `internal/services/automation/automation_test.go`（扩展，表驱动）

**Step 1:** 失败测试（表驱动，注入基准时钟）：
- weekly：指定周几的 HH:MM 下一触发点（跨周）；
- monthly：1–31 号边界（31 号在短月落到次月最后一天或跳过——决策：钳制到当月最后一天，测试固定该行为）；
- interval + activeWindowStart/End：窗口外顺延到次日窗口开；窗口跨界（End < Start 视为跨午夜）；
- interval + weekdays：非运行日顺延；
- maxRuns：达到后 `nextRun=0` 且状态 `stopped`；
- 旧格式（无新字段）解析不炸、语义等同全周全天。

**Step 2:** 实现调度计算函数化（`nextTrigger(spec, from) time.Time` 纯函数），存储结构加字段（json tag 均可缺省）。Commit：`feat(automation): weekly monthly window weekdays maxruns scheduling`

## Task 2: 运行历史 ✅

**Files:**
- Create: `internal/services/automation/history.go`
- Test: `internal/services/automation/history_test.go`

**Step 1:** 失败测试：appendRun 落 `runs-<taskID>.jsonl`；读取按新→旧；截断保留最近 200；损坏行跳过（容错计数）。
**Step 2:** RunRecord：`{id, taskID, startAt, endAt, status(running|done|error), error, summary(输出前 200 字)}`；运行开始即落一条 running，结束补写终态行（简化：终态整行重写，测试固定）。Commit：`feat(automation): run history with retention`

## Task 3: 生命周期操作 ✅

**Files:**
- Modify: `internal/services/automation/automation.go`（Pause/Resume/RunNow）
- Test: 扩展 `automation_test.go`

**Step 1:** 失败测试：RunNow 不清下次常规触发；Pause 后调度器跳过且不推进 nextRun（恢复后按原周期续算）；maxRuns 计数含手动运行（决策：含，测试固定）。
**Step 2:** Commit：`feat(automation): pause resume run-now`

## Task 4: 任务编辑 UI 补全 ✅

**Files:**
- Modify: `internal/app/ui_settings.go`（或既有 automation 任务编辑处，随现状）
- Test: 对应 UI 测试扩展

**Step 1:** 编辑表单补：weekly 星期选择（7 toggle）、monthly 日期输入、活跃窗口双时间输入、weekdays 多选、maxRuns 数字输入（空=不限）；按 scheduleType 动态显隐。
**Step 2:** a11y：`auto-weekday-<n>`、`auto-dom`、`auto-window-start/end`、`auto-maxruns`；状态矩阵照 kit 惯例。
**Step 3:** Commit：`feat(ui): automation schedule fields`

## Task 5: 运行历史页 ✅

**Files:**
- Create: `internal/app/ui_autohistory.go`，Modify: `internal/app/ui_sidebar.go` 或设置入口（随现状）
- Test: `internal/app/ui_autohistory_test.go`

**Step 1:** UI 契约：任务选择下拉 + 记录列表（状态色点：running 蓝/done 绿/error 红；error 行可展开看错误与摘要）；立即运行按钮在任务行。a11y：`auto-history-list`、`auto-run-now-<taskID>`、`auto-history-error-<runID>`。
**Step 2:** 测试先行 + 实现 + `-count=5`；Commit：`feat(ui): automation run history`

## Task 6: e2e——once 真跑一条 ✅（服务层全链路；对话级待渠道）

**Files:**
- Test: `internal/services/automation/automation_e2e_test.go`（真实 spawn 会话链路，参照 R-M3.3 既有 e2e）

**Step 1:** 建 once 任务（立即触发，prompt 固定「回复 OK」）→ 等运行完成 → 断言历史一条 done、摘要含 OK；再测 error 注入（坏 prompt/sidecar 参数）一条 error。
**Step 2:** Commit：`test(e2e): automation run history records`

## Task 7: 回归与交接 ✅

**Step 1:** 全量回归；dev 冒烟：建 weekly 任务看编辑表单、暂停→恢复、立即运行出历史。
**Step 2:** 写 `docs/handoff/PP-05-automation.md`（记录存储文件最终路径与 maxRuns 语义决策——PP-16 跨工作区会引用）；更新总控与执行计划；按总控 §6 检查批次一是否收口。
**Step 3:** Commit：`docs: PP-05 handoff`

---

## 执行注记

（执行会话追加，不改上文）

### 执行注记（2026-11-10，执行会话）

- monthly 31 号在短月钳制到当月最后一天（2 月同理）；决策在测试固定。
- maxRuns 含手动运行（RunNow 计数）；RunNow 不影响常规 NextDue 节奏。
- UI 编辑锚点教训：ui_agent.go 的表单块缩进与直觉不同（switch 内 5 tab），python replace 的 oldText 必须逐字对齐缩进——多次断言失败均为缩进错位而非逻辑错误。
- 历史展开区在 Agent 页任务卡内（非独立页）；「运行中」态首版未用（record 一次落终态）。
