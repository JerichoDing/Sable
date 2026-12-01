# Date Time Picker（业务组件）

## 1. 目的、适用场景与边界

日期与时间选择器：今天/明天/下周一/无日期快捷项 + 迷你月历网格 + 有时间切换回调时显示具体时间开关（默认 23:59）。

- **依赖方向**：严格单向依赖 `internal/theme ← internal/components ← internal/business/components/datetimepicker`，禁止反向依赖 `internal/app`、`internal/chat` 或 Sidecar。
- **源码**：`internal/business/components/datetimepicker/datetimepicker.go`
- **入口**：`datetimepicker.View(c, datetimepicker.Props{...})`

## 2. 状态矩阵

| 状态 | 视觉与交互表现 |
|---|---|
| `default` | 月历日期按钮使用 `VariantGhost` |
| `hover` | 快捷预设与日期格呈现悬停背景 |
| `press` | 更新选中日期并触发 `OnChange` |
| `focus` | 键盘可遍历各日期与月切换按钮 |
| `selected` | 当前选中日期使用 `VariantPrimary` 高亮 |
| `disabled` | 禁用所有预设、日期与时间开关 |

## 3. 验证

```bash
go test ./internal/business/components/datetimepicker/... -count=5
```
