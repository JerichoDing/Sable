# Message Queue（业务组件）

## 1. 目的、适用场景与边界

Go Deferred Queue 排队消息抽屉：运行中展示待发送队列，每项右侧提供「插队执行」图标按钮（立即终止当前运行并执行该项）、上移与移除。

- **依赖方向**：严格单向依赖 `internal/theme ← internal/components ← internal/business/components/messagequeue`，禁止反向依赖 `internal/app`、`internal/chat` 或 Sidecar。
- **源码**：`internal/business/components/messagequeue/messagequeue.go`
- **入口**：`messagequeue.View(c, messagequeue.Props{...})`

## 2. 状态矩阵

| 状态 | 视觉与交互表现 |
|---|---|
| `empty` | 队列为空时返回零值 `ui.Element{}` 不占布局空间 |
| `default` | `p.Inset` 容器 + 序号 + 预览文本 + 附件数徽标 |
| `paused` | 停止后显示「已暂停自动发送」徽标与「恢复发送」操作 |
| `hover / press` | 右侧「引导」（不终止当前运行）、插队执行（`icons.ArrowUp`）、上移、移除按钮响应交互 |
| `focus` | 全部按钮具备语义无障碍标签与原生焦点环 |
| `disabled` | 禁用插队、排序与清空操作 |

## 3. 验证

```bash
go test ./internal/business/components/messagequeue/... -count=5
```
