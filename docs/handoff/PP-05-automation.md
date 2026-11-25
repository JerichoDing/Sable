# PP-05 Automation 补全 交接（2026-11-10）

## 状态与验收

- ✅ 调度模型：`nextTrigger` 纯函数统一五种形态——weekly（周几+跨周）、monthly（1–31 短月钳制到月末）、interval 活跃窗口（End<Start 跨午夜双向判定）、interval 周内运行日、maxRuns（含手动运行）；旧格式语义等价（表驱动 6 组测试）
- ✅ 运行历史：`history.go`（runs-<taskID>.jsonl、新→旧、截断保留 200、损坏行跳过；Append/Finish/List）
- ✅ 生命周期：Pause/Resume（恢复时过期 NextDue 续算）、RunNow（常规节奏不动、maxRuns 计入、历史标「手动运行」）；maxRuns 达标自动停用（tick 双重防御）
- ✅ UI：五段 segmented + 按型显隐专属字段（窗口/周内日 toggle×7/星期/日期/限次）、任务行「立即运行」、详情含新形态文案与「已跑 n/m 次」、历史展开区（状态色点/时长/错误摘要；2 组 UI 测试）
- ✅ e2e：`automation_e2e_test.go` 服务层全链路（真实文件系统：到期→执行→历史 done/error→once 停用→RunNow 补录）；**渠道无关，已跑通**（对话级 once 真跑需渠道，同批次前四个的阻塞项）

## 与计划的偏差

- Task 6 计划写「真实 spawn 会话链路」：Runner=Chat.RunPrompt 需模型渠道（阻塞）；降级为服务层全链路（调度器→存储→历史真实文件路径），对话级补验并入批次统一的渠道恢复清单。
- Task 4/5 原计划独立页面：历史做成 Agent 页任务卡内展开区（免新导航项）；表单在原 automationSection 就地扩展。

## 遗留与风险

- maxRuns 判定在 UpdateRun（tick 侧有预检）；RunNow 也会停用——语义「手动运行计入限额」已在测试固定。
- 历史无事件推送：展开时拉取一次（刷新=收起再展开）。
- 运行中状态（running）首版未用：record 一次性落终态（粒度足够，注记已写）。

## 批次一收口检查（总控 §6）

- ✅ 5 份交接文档齐（PP-01/02/03/04/05）
- ✅ 全量回归：go 全绿、sidecar 151 tests、`go vet` 干净
- ✅ DMG 产出正常（7.6s）
- ✅ 执行计划.md 五条完成记录
- ⚠️ 渠道恢复后补跑 5 条 e2e：`e2e-memory / e2e-askuser / e2e-attached / e2e-planning`（脚本在 sidecar/scripts/，一条命令一个）+ automation 对话级 once
- 五分支栈式未合 main（用户 WIP 在场）：pp-01-memory ← pp-02-askuser ← pp-04-context ← pp-03-planning ← pp-05-automation

## 关键提交（pp-05-automation 分支）

- e100f11 feat(automation): weekly monthly window weekdays maxruns scheduling
- 6a2f00c feat(automation): run history with retention（若 hash 有出入以 git log 为准）
- 5ed75e7 feat(ui): automation schedule fields and run history
- b224b63 test(e2e): automation run history records
