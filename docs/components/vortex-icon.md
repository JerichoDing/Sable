# Sable 旋涡图标与系统托盘

应用内品牌标识使用 `assets.Vortex`。主会话首页使用 40 DIP 的静态标识，侧栏可通过真实运行状态选择活动形态。

| 状态 | 原生表现 |
|---|---|
| 空闲 | 三翼静止，运行收尾后平滑停下。 |
| 运行中 | 三翼旋转，按活动状态绘制呼吸和高光。 |
| 悬停、按下、焦点、选中 | 由包围标识的操作按钮绘制底色和焦点环，品牌标识本身保持原位。 |
| 减少动态效果 | 应用内标识静止。 |
| macOS Dock 激活 | 恢复并聚焦窗口，Dock 保持静态应用图标。 |

菜单栏使用 `assets.TrayFrame` 显示下列真实状态。点击图标聚焦窗口，菜单操作立即执行。

| 业务状态 | 旋转状态 | 圆点枚举 (`TrayBadge`) | 圆点颜色 | 渲染模式 |
| --- | --- | --- | --- | --- |
| 空闲待机（已连接） | 静止 (`step = 0`) | `TrayBadgeNone` | 无圆点 | `isTemplate = true`（系统原生着色） |
| Agent 运行中（无阻塞告警） | 缓慢旋转（`80ms/step`） | `TrayBadgeNone` | 无圆点 | `isTemplate = true` |
| 任务完成（未读完成） | 静止（若无其他运行中任务） | `TrayBadgeCompleted` | 绿色 `#22C55E` | `isTemplate = false`，旋涡随 `tray.Dark()` 黑白自适应 + 右下角隔离环绿点 |
| 需要用户操作（权限确认 / 提问 / 密钥 / 待介入） | 随是否有运行中任务旋转或静止 | `TrayBadgeAction`（最高优先级） | 红色 `#EF4444` | `isTemplate = false`，自适应旋涡 + 右下角隔离环红点 |
| 运行失败 / 连接失败 | 静止或随其他任务旋转 | `TrayBadgeError` | 橙/琥珀色 `#F59E0B` | `isTemplate = false`，自适应旋涡 + 右下角隔离环橙点 |
| Sidecar 离线 / 连接中 | 静止 | `TrayBadgeOffline` | 灰色 `#8E8E93` | `isTemplate = false`，自适应旋涡 + 右下角隔离环灰点 |
