# Planning Nav（业务组件）

## 1. 目的、适用场景与边界

任务清单左侧导航栏：智能筛选（全部/进行中/今天/未来7天/已完成）+ 计数徽标 + 彩色分组入口与删除 + 标签筛选。

- **依赖方向**：严格单向依赖 `internal/theme ← internal/components ← internal/business/components/planningnav`，禁止反向依赖 `internal/app`、`internal/chat` 或 Sidecar。
- 新建入口提供锚点插槽，由页面管理表单和保存状态；组件不持有业务草稿。
- **源码**：`internal/business/components/planningnav/planningnav.go`
- **入口**：`planningnav.View(c, planningnav.Props{...})`

## 2. 状态矩阵

| 状态 | 视觉与交互表现 |
|---|---|
| `default` | 中性透明底 + `p.Text` 文本 + 计数中性胶囊 |
| `hover` | `p.Hover` 平滑过渡底色 |
| `press` | 触发 `components.EventPress` 音效 |
| `focus` | 沿用 MyGo 原生焦点环 |
| `selected` | `p.AccentTint` 底色 + `p.AccentInk` 文本 |
| `expanded` | 页面可在新建按钮旁显示分组表单；Escape 返回入口 |
| `disabled` | 禁用所有筛选/分组/标签与新建操作 |
| `empty` | 分组为空显示「暂无分组」提示 |

## 3. 验证

```bash
go test ./internal/business/components/planningnav/... -count=5
```
