# Calendar Grid（业务组件）

## 1. 目的、适用场景与边界

周/月双视图日程网格：支持重叠多泳道排布（`ComputeLanes`）、Todo/Automation 叠加与按日槽位新建。

- **依赖方向**：严格单向依赖 `internal/theme ← internal/components ← internal/business/components/calendargrid`，禁止反向依赖 `internal/app`、`internal/chat` 或 Sidecar。
- **源码**：`internal/business/components/calendargrid/calendargrid.go`
- **入口**：`calendargrid.View(c, calendargrid.Props{...})`

## 2. 状态矩阵

| 状态 | 视觉与交互表现 |
|---|---|
| `default` | 按周 7 列或按月网格渲染 `p.Inset` 日格 |
| `hover / press` | 日程胶囊与新建槽位按钮响应悬停/点击 |
| `focus` | 分段切换与日程胶囊保留键盘焦点 |
| `selected` | 选中日程切换为 `VariantPrimary` |
| `disabled` | 禁用周期翻页、模式切换与新建 |

## 3. 验证

```bash
go test ./internal/business/components/calendargrid/... -count=5
```
