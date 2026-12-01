# Todo Row（业务组件）

## 1. 目的、适用场景与边界

任务清单单行条目：完成勾选框、优先级色条、到期/逾期 Danger 胶囊、分组/Apple 外部来源标与快捷动作。删除入口可提供浮层锚点，由页面负责确认与持久化。

- **依赖方向**：严格单向依赖 `internal/theme ← internal/components ← internal/business/components/todorow`，禁止反向依赖 `internal/app`、`internal/chat` 或 Sidecar。
- **源码**：`internal/business/components/todorow/todorow.go`
- **入口**：`todorow.View(c, todorow.Props{...})`

## 2. 状态矩阵

| 状态 | 视觉与交互表现 |
|---|---|
| `default` | `p.Card` 表面 + `p.LineSoft` 轻描边 |
| `hover` | 主体区呈现 `p.Hover` 叠层 |
| `press` | 触发选中回调与按压音效 |
| `focus` | 主体、复选框与快捷按钮保留焦点环；收起详情后可恢复到主体 |
| `selected` | `p.AccentTint` 底色 + `p.AccentBorder` 描边，主体报告展开状态 |
| `disabled / busy` | 锁定勾选与删除/Agent 按钮防重复提交 |
| `confirmation` | 删除入口旁显示确认；取消和 Escape 返回入口，保存中禁用 |
| `overdue` | 到期胶囊切换为 `BadgeDanger` 语义色 |

## 3. 验证

```bash
go test ./internal/business/components/todorow/... -count=5
```
