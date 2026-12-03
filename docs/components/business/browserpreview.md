# Browser Preview（业务组件）

## 1. 目的、适用场景与边界

内置受管浏览器安静模式悬浮缩略图卡片：呼吸状态点、实时页面预览帧、展开右侧面板与隐藏动作。

- **依赖方向**：严格单向依赖 `internal/theme ← internal/components ← internal/business/components/browserpreview`，禁止反向依赖 `internal/app`、`internal/chat` 或 Sidecar。
- **源码**：`internal/business/components/browserpreview/browserpreview.go`
- **入口**：`browserpreview.View(c, browserpreview.Props{...})`

## 2. 状态矩阵

| 状态 | 视觉与交互表现 |
|---|---|
| `default` | `p.Card` 浮卡位于聊天区右上角、标题栏下方，显示页面标题、URL 与安静模式徽标 |
| `active / loading` | `StatusPulseDot` 启用呼吸动效并展示加载文案 |
| `hover / press` | 缩略图点击可展开右侧浏览器面板 |
| `drag` | 从标题或卡片空白处按住并拖动，松手停在当前位置。拖动受聊天区边界约束，刷新预览保留位置。 |
| `focus` | 展开/隐藏按钮与预览帧保持焦点环 |
| `disabled` | 禁用预览点击与工具栏操作 |

## 3. 验证

```bash
go test ./internal/business/components/browserpreview/... -count=5
```
