# Reminder List（业务组件）

## 1. 目的、适用场景与边界

规划条目提醒列表：6 档相对预设（准时/5m/15m/30m/1h/1d）与单条 Snooze / 确认 / 删除。

- **依赖方向**：严格单向依赖 `internal/theme ← internal/components ← internal/business/components/reminderlist`，禁止反向依赖 `internal/app`、`internal/chat` 或 Sidecar。
- **源码**：`internal/business/components/reminderlist/reminderlist.go`
- **入口**：`reminderlist.View(c, reminderlist.Props{...})`

## 2. 状态矩阵

| 状态 | 视觉与交互表现 |
|---|---|
| `default` | `p.Inset` 卡片展示各提醒及状态徽标 |
| `fired` | 到期未确认状态采用 `BadgeWarning` |
| `hover / press` | 预设与操作按钮遵循 `components.Button` 状态矩阵 |
| `focus` | 全部按钮具备无障碍标签与原生焦点环 |
| `disabled` | 锁定预设添加与单条操作 |
| `empty` | 显示「暂无提醒」可读次要文案 |

## 3. 验证

```bash
go test ./internal/business/components/reminderlist/... -count=5
```
