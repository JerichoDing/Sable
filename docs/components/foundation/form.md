# Form（Card / Field / Row / Grid2 / InputWithAction）

## 1. 目的、适用场景与边界

提供 Beautiful UI 结构化表单容器与字段排布原语：
- `form.Card`：带 `.primitive-card-bar` 顶栏（标题、副标题、实时 `已修改` 绿勾或 `参数微调` 星标状态徽标）、`.primitive-card-pad` 表单域、错误横幅与 `.primitive-card-footer` 操作底栏（重置/取消/提交按钮）。
- `form.Field`：垂直表单字段包装器（12.5px 标题 + 可选 `*` 必填标记 + 右侧等宽 `Hint` + 控件插槽 + 底部说明或错误提示）。
- `form.Row`：水平内联表单行（左侧标签与说明，右侧紧凑控件插槽，可选底部分隔线）。
- `form.Grid2`：双列等宽紧凑属性网格（参考 `FineTuneCard` 的 `grid-cols-2 gap-2`）。
- `form.InputWithAction`：内凹组合输入栏 + 主提交按钮（参考 Beautiful UI `EmailCapture` 的 `h-9 rounded-control bg-inset px-3 shadow-hairline` + 右侧提交按钮）。

## Go API

[查看包定义](../../../internal/components/form/)。


## 3. 状态矩阵、明暗 Token、动效、无障碍与音效

| 状态 | 视觉与交互表现 |
|---|---|
| `default` / `clean` | 顶栏显示可选状态标签，提交按钮在 `Dirty == false` 时自动禁用防空提交 |
| `dirty` (`Edited`) | 顶栏右侧显示 `Success` 绿色勾 + `已修改` 标签，激活提交与重置按钮 |
| `focus` (`InputWithAction`) | 内凹输入框切换 `FocusRing` 边框与 `2.5px AccentTint` 聚焦光晕，支持中文 IME `Escape` 保护 |
| `error` | 显示 `DangerTint` 警告横幅或字段下方 `Danger` 错误文案，保留用户草稿 |
| `busy` / `disabled` | 提交按钮进入 `Busy` 防重入态，禁用取消/重置与内部输入 |

## 4. 使用页面与组件组装

- **业务组件组装**：`internal/business/components/finetune/finetune.go`（使用 `form.Card` + `form.Field` + `form.Grid2` 完整组装 Fine-tune Card）、基础组件 Gallery (`internal/components/gallery/gallery.go`)。
- **参考与许可**：Beautiful UI（MIT License）；MyGo 原生实现。

## 5. 测试与验证命令

```bash
go test ./internal/components/gallery/... ./internal/business/components/gallery/... -count=5
```
