# Fine-tune Card（业务组件 #13）

## 1. 目的、适用场景与边界

实现 Beautiful UI 的 **Fine-tune Card**：紧凑属性微调检查器，包含布局模式切换（Row / Column / Grid）、带范围限制的数值步进字段（Width / Height / Radius）、不透明度滑杆（0–100%）、可选类型下拉选择、错误校验以及显式 Cancel / Apply 操作。

- **适用**：存在真实可编辑几何或样式属性的检查器面板。
- **不适用**：无对应后端可持久化属性的设置页或会话页（**不得挂载无效假调节器**）。
- **基础组件依赖与边界**：仅依赖 `internal/components/{button,input,selection,surface,audio}`、`internal/icons` 与 `internal/theme`。

## 2. 文件路径与公开 Go API

- 源码：`internal/business/components/finetune/finetune.go`
- 包路径：`mygo-pilot/internal/business/components/finetune`

```go
type LayoutMode int
const (
    LayoutRow LayoutMode = iota
    LayoutColumn
    LayoutGrid
)

type Values struct {
    Layout  LayoutMode
    Width   float64
    Height  float64
    Radius  float64
    Opacity float64 // 0..100
    Kind    string
}

type Model struct {
    Key         string
    Title       string
    KindOptions []input.SelectOption // 非空时渲染类型下拉框
    MinSize     float64              // 默认 >0 边界约束
    MaxSize     float64
    MaxRadius   float64
    Disabled    bool
    Busy        bool                 // 应用中禁止重复提交
    ErrorText   string
    Dirty       bool                 // true 时启用 Apply 主按钮
}

type Props struct {
    Model    Model
    Values   *Values // 调用方持有的受控草稿值
    Sound    *audio.Service
    OnChange func(v Values)
    OnCancel func()
    OnApply  func(v Values)
}

func View(c *ui.Context, props Props) ui.Element
```

## 3. 最小可运行示例（Fixture 契约）

```go
// 离线 Fixture / Gallery 示例（非生产接线）
vals := finetune.Values{Layout: finetune.LayoutRow, Width: 320, Height: 180, Radius: 10, Opacity: 100, Kind: "card"}
finetune.View(c, finetune.Props{
    Model: finetune.Model{
        Key: "ft-demo", Title: "卡片样式微调",
        MinSize: 64, MaxSize: 1200, MaxRadius: 48, Dirty: dirty,
        KindOptions: []input.SelectOption{{Value: "card", Label: "Card"}, {Value: "panel", Label: "Panel"}},
    },
    Values:   &vals,
    Sound:    soundSvc,
    OnChange: func(v finetune.Values) { dirty = true },
    OnCancel: func() { vals = committed; dirty = false },
    OnApply:  func(v finetune.Values) { committed = v; dirty = false },
})
```

## 4. 状态矩阵、明暗 Token、动效、无障碍与音效

- **状态矩阵**：`default` / `dirty`（激活 `VariantPrimary` Apply 按钮）/ `busy`（锁定输入防重复应用）/ `error`（`Danger` 校验错误提示）/ `disabled`（全控件禁用）。
- **键盘与范围校验**：`NumericInput` 支持 `↑`/`↓`（`Shift×10`）步进与范围夹紧；无非法 NaN 写回。
- **音效**：布局/数值/下拉变更 `EventTick`，应用 `EventPulse`，取消 `EventRelease`。

## 5. 异步、生命周期、安全与性能边界

- 应用动作失败由调用方设置 `ErrorText` 并保持 `Dirty: true`，不丢失用户未保存草稿。

## 6. 生产接线状态、数据缺口与来源许可

- **当前状态**：**仅组件 + 离线 Fixture/Gallery + 接线契约交付（生产未挂载）**。
- **真实数据缺口**：当前 MyGo Pilot 产品无可视化画布/元素设计属性编辑后端；按计划不在生产页面暴露无后端的假检查器。
- **参考与许可**：[Beautiful UI `#fine-tune-card`](https://www.beautifului.dev/#fine-tune-card)（MIT License）；截图见 `docs/references/beautifului/screenshots/fine-tune-card-{light,dark}.png`。

## 7. 测试与验证命令

```bash
go test ./internal/business/components/gallery/... -count=5
```
