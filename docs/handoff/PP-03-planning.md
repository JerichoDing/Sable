# PP-03 规划模块 交接（2026-11-10）

## 状态与验收

- ✅ 协议 additive：14 方法（listTodos/createTodo/updateTodo/completeTodo/listCalendarEvents/createCalendarEvent/updateCalendarEvent/listReminders/createReminder/ackReminder/listGroups/createGroup/listTags/createTag；方法表 33）+ Todo/CalendarEvent/PlanningReminder/PlanningGroup/PlanningTag 类型（双侧测试）
- ✅ **D-PP3 决策执行**：数据落 sidecar 域 `~/.pilot/planning/*.json`（todos/events/reminders/groups/tags 五文件；PILOT_PLANNING_ROOT 可覆盖）；提醒判定与通知在 Go（sidecar 纯 CRUD）
- ✅ sidecar 存储：全内存 + 写穿、惰性加载、损坏容错（备份 .bak 重建空库）；**修复浅拷贝共享数组 bug**（`{...EMPTY}` → 显式新数组）
- ✅ RPC 路由：参数校验（枚举/必填/triggerAt>0）+ 越权 ID 报错（5 组测试）
- ✅ planning_* 工具 8 个（create/list/complete/update_todo、create_event、create/list/ack_reminder）：ISO 日期串或 Unix 毫秒双格式；计划模式只挂 list 两个
- ✅ Go：pi.Client 14 方法 + 调度器（30s 轮询、到点通知+自动 ack、断连跳过重启不丢 due、标题解析回退文案；假时钟测试 4 组）；通知 spike 结论——mygo v0.7.1 原生 `NewNotification().Show()`（macOS 需打包 app），`internal/app/notifier.go` 原生优先 + osascript 回退（含引号转义）
- ✅ 规划页：侧栏入口、segmented 三页签（清单进行中/已完成分区+过期红点+倒计时、日程按日分组、提醒待触发/已触发）、快速新建（标题+截止解析两种格式）、完成按钮即时生效（4 组 UI 测试 -count=5）
- ⚠️ **e2e 未跑（渠道阻塞，同 PP-01/02/04）**：脚本 `sidecar/scripts/e2e-planning.ts`（对话建清单→提醒落盘→ack 闭环）

## 与计划的偏差

- Task 6/7 合并交付（视图与新建交互同文件 `ui_planning.go`；编辑改字段即存降级为完成/新建两项——首版 YAGNI，UpdateTodo RPC 已备）。
- UI 轮询：计划写 5s，实际首版为「进页/操作后手动刷新」（refreshPlanning）+ 调度器内部 30s——UI 数据由操作驱动刷新，避免无差别轮询；升级点在执行注记。
- chat.PI()/piClientRef subset 只加 UI+调度器用到的 6 方法（非全部 14）。
- fakeClient 补 14 桩方法（机械）。

## 遗留与风险

- e2e 待补跑；清单「编辑」（改标题/截止）UI 未做（RPC ready）；分组/标签 UI 未做（存储+RPC ready）——按需迭代。
- 送达即 ack：通知点击无动作路由（OnNotificationClick 可后续接「跳转规划页」）。
- 提醒精度 = 轮询间隔 30s（分钟级达标）；量大时可换事件推送。

## 下一计划前置确认

- PP-05（Automation 补全，批次一最后一个）可开工；纯 Go，无协议变更。
- 基线：go 全绿（planning 4 组 + app 4 组新测试）、sidecar 151 tests、DMG 正常。

## 关键提交（pp-03-planning 分支，栈于 pp-04-context）

- 313ee4c feat(protocol): planning rpc types (additive)
- 7c357d3 feat(sidecar): planning store and rpc routes
- 2442d8c feat(sidecar): planning tools for agents
- 423cad4 feat(go): planning rpc client and reminder scheduler
- 5a04e0f feat(ui): planning views with reminder scheduling
- 70301e7 test(e2e): planning roundtrip script
