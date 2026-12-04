# Surface / Card / Divider / ScrollEdge（基础组件）

## 1. 目的、适用场景与边界

提供 Beautiful UI 统一的表面语义层次（Page/Canvas/Card/Inset/Field/Popover/Tint）、描边与层级阴影、1-DIP 分隔线及顶底边缘毛玻璃条。

- **适用**：卡片容器、分组列表外框、内凹详情块、浮层面板底板、区块分隔线。
- **不适用**：可点击交互按钮（请用 `button` 或 `list.ListRow`）。
- **依赖与边界**：仅依赖 `internal/theme`、`internal/components/motion`、MyGo `ui` 与 `plugins/glass`；不注入任何业务字段。

## Go API

[查看包定义](../../../internal/components/surface/)。


## 3. 最小可运行示例

```go
// 生产卡片示例（如 ui_review.go / ui_delegation.go）
surface.Box(c.Key("card-1"), surface.Options{
    Tone:      surface.ToneCard,
    Elevation: surface.ElevationCard,
    Padding:   theme.Space3,
    Gap:       theme.Space2,
}, func() {
    typography.Text(c, "标题", typography.RoleTitle, typography.ToneDefault)
    surface.Divider(c, false)
    surface.Inset(c, "card-1-detail", func() {
        typography.Text(c, "内凹详情区", typography.RoleCaption, typography.ToneMuted)
    })
})
```

## 4. 状态矩阵、明暗 Token、动效、无障碍与音效

- **状态矩阵**：纯布局展示容器，无 hover/press/focus/selected/disabled/音效状态。
- **明暗层次**：浅色 `Bg(#fafafa) → Sidebar(#f5f6f8) → Canvas(#f2f3f5) → Inset(#f7f8fa) → Card(#ffffff)`；深色 `Bg(#16171a) → Sidebar(#1b1c20) → Canvas(#1d1e22) → Inset(#1f2025) → Card(#23242a)`，深色非简单反相。
- **动效**：`ScrollEdge` 与壳层自绘的滚动边缘都使用 `motion.EdgeShown`，仅在 `shown` 变化时渐变不透明度（`ReduceMotion` 直接切换），静止时不调度重绘帧。

## 5. 异步、生命周期、安全与性能边界

- 异步/取消/数据安全：不适用（无状态纯视图原语）。
- 性能：静态几何与零堆分配背景映射，避免多层叠加高模糊阴影。

## 6. 使用页面、差异与来源许可

- **生产使用点**：`ui_browser.go`（提取文本内凹区）、`ui_delegation.go`（委派卡片）、`ui_review.go`（会话证据卡）、`approval` / `recommendation` / `insight` / `finetune` / `selection` 业务组件。
- **参考与许可**：Beautiful UI（MIT License）；MyGo 原生重新实现。

## 7. 测试与验证命令

```bash
go test ./internal/components/gallery/... ./internal/theme/... -count=5
```
