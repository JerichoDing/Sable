# Typography（Text / Icon / Badge / Chip）

## 1. 目的、适用场景与边界

提供绑定 `internal/theme` 字阶与 AA 对比色阶的文本、图标、状态徽标（`Badge`）与交互标签胶囊（`Chip`）。**严格禁止以 `Faint` 作为正文或可读说明文字**。

- **适用**：标题/正文/次级元信息/等宽数值、状态或数量计数徽标、附件或筛选标签 Chip。
- **不适用**：长篇 Markdown 富文本渲染（请用 `ui/markdown` 或 `streaming`）。
- **依赖与边界**：仅依赖 `internal/theme`、`internal/icons`、`internal/components/motion`、`internal/components/audio` 与 MyGo `ui`。

## Go API

[查看包定义](../../../internal/components/typography/)。


## 3. 最小可运行示例

```go
// 生产与组件通用示例
typography.Badge(c, typography.BadgeOptions{
    Text:    "运行中",
    Variant: typography.BadgeAccent,
    Pill:    true,
})

typography.Chip(c, typography.ChipOptions{
    Key:       "att-1",
    Label:     "design-tokens.md",
    Count:     "文件",
    Removable: true,
    Sound:     soundSvc,
    OnRemove:  func() { removeAttachment("att-1") },
})
```

## 4. 状态矩阵、明暗 Token、动效、无障碍与音效

- `Badge`：非交互状态展示，超长文案单行省略并通过 `Tooltip` 与无障碍标签保留全文。
- `Chip`：支持 `default` / `hover`（`ColorFade`）/ `press` / `focus` / `selected`（`AccentTint` + `AccentInk` + `Checked`）/ `disabled`；可移除模式带独立关闭图标按钮。
- **对比度**：`Ink` 全部语义前景色均由 `internal/theme/dsbot_test.go` 验证在普通/Hover/Press 表面上 ≥ 4.5:1。
- **音效**：`Chip` 点击触发 `EventTick`，移除点击触发 `EventRelease`；`Badge` 不发声。

## 5. 异步、生命周期、安全与性能边界

- 异步/取消：不适用（无状态渲染）。
- 安全：只做纯文本展示，不解析或执行富文本/脚本。

## 6. 使用页面、差异与来源许可

- **生产使用点**：`ui_delegation.go`、`approval`、`thinking`、`toolchips`、`taskrows`、`promptbar`、`contextcards`、`sidebarnav`、`insight`、`recommendation`、`selection`、`agentscreen`。
- **参考与许可**：Beautiful UI（MIT License）；MyGo 原生实现。

## 7. 测试与验证命令

```bash
go test ./internal/theme/... ./internal/components/gallery/... -count=5
```
