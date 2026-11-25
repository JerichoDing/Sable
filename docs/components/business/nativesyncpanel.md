# Native Sync Panel（业务组件）

## 1. 目的、适用场景与边界

macOS EventKit 双向同步面板：日历/提醒事项权限状态、托管同步开关、外部日历连接列表与行内冲突解决卡片。

- **依赖方向**：严格单向依赖 `internal/theme ← internal/components ← internal/business/components/nativesyncpanel`，禁止反向依赖 `internal/app`、`internal/chat` 或 Sidecar。
- **源码**：`internal/business/components/nativesyncpanel/nativesyncpanel.go`
- **入口**：`nativesyncpanel.View(c, nativesyncpanel.Props{...})`

## 2. 状态矩阵

| 状态 | 视觉与交互表现 |
|---|---|
| `default` | 授权状态徽标 + 托管与外部连接 Switch |
| `busy (syncing)` | 「立即同步」按钮进入 Busy 态并防重复触发 |
| `error` | `p.DangerTint` 错误横幅展示最近同步失败详情 |
| `conflict` | `p.WarningTint` 行内冲突卡片提供保留本地/采用 Apple 版本 |
| `disabled` | 禁用所有权限请求、同步开关与冲突按钮 |

## 3. 验证

```bash
go test ./internal/business/components/nativesyncpanel/... -count=5
```
