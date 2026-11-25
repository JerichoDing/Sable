# Input（TextField / TextArea / NumericInput / Slider / Select）

## 1. 目的、适用场景与边界

提供单行文本、多行文本、数值步进输入、范围滑杆、受控下拉选择器以及中文 IME 组合态 Escape 保护工具，确保桌面端编辑体验与焦点安全。

- **适用**：设置表单、搜索输入、数值微调、自定义回复输入、声音音量调节、下拉配置项。
- **不适用**：带附件/模型选择器/@ 补全的聊天主输入壳（请用业务组件 `promptbar`）。
- **依赖与边界**：依赖 `internal/theme`、`internal/icons`、`internal/components/{motion,audio,overlay}` 与 MyGo `ui`；`Select` 复用 `StylePopoverPanel` 装饰原面板，不重建触发器；不持有业务草稿持久化逻辑。

## 2. 文件路径与公开 Go API

- 源码：`internal/components/input/input.go`
- 包路径：`mygo-pilot/internal/components/input`

```go
type FieldOptions struct {
    Key         string
    Label       string       // 无障碍名称
    Placeholder string
    Error       string       // 非空时切换 Danger 描边并显示错误提示文本
    Disabled    bool
    ReadOnly    bool
    Password    bool
    AutoFocus   bool
    Height      float32      // 可选固定高（TextArea 默认 84 DIP）
    Prefix      func()       // 可选前置插槽
    Suffix      func()       // 可选后置插槽
    OnChange    func(string)
    OnSubmit    func(string)
}

type NumericOptions struct {
    Key          string
    Label        string  // 短前缀，如 "W"、"H"、"Radius"
    Aria         string  // 完整无障碍标签
    Unit         string  // 可选后缀，如 "px"、"%"
    IncLabel     string  // 可选增大按钮无障碍名称（默认 "增加 " + Aria）
    DecLabel     string  // 可选减小按钮无障碍名称（默认 "减少 " + Aria）
    Width        float32 // 可选固定宽度
    Height       float32 // 可选固定高度（StepperStyle 默认 SettingsControlHeight）
    StepperStyle bool    // 紧凑纵向双箭头步进器样式（设置页字号/容量）
    Min          float64
    Max          float64
    Step         float64
    Disabled     bool
    Sound        *audio.Service
    OnChange     func(float64)
}

type SliderOptions struct {
    Key       string
    Label     string
    Min       float64
    Max       float64
    Step      float64
    Width     float32
    ShowTicks bool // 轨道下方绘制离散刻度线
    Disabled  bool
    Sound     *audio.Service
    OnChange  func(float64)
}

type SelectOption struct {
    Value    string
    Label    string
    Subtitle string
    Leading  func() // 可选前置图标或厂商 Logo
    Disabled bool
}

type SelectOptions struct {
    Key          string
    Label        string
    Placeholder  string
    DisplayValue string // 可选触发器展示文本覆盖（如 ID→展示名）
    Leading      func() // 可选触发器前置图标/Logo
    Options      []SelectOption
    Disabled     bool
    Width        float32 // 可选固定宽度
    FillWidth    bool    // 撑满可用宽度
    Height       float32 // 默认 SettingsControlHeight (32)
    MenuWidth    float32 // 可选固定弹层宽度；<=0 时跟随触发器宽度
    MenuLabel    string  // 可选弹层无障碍名称
    Sound        *audio.Service
    OnChange     func(string)
}

func ProtectIMEEscape(el ui.Element)
func StyleInputSurface(c *ui.Context, el ui.Element, disabled bool)
func TextInput(c *ui.Context, value *string, opts FieldOptions) ui.Element
func TextField(c *ui.Context, value *string, opts FieldOptions) ui.Element
func TextArea(c *ui.Context, value *string, opts FieldOptions) ui.Element
func NumericInput(c *ui.Context, value *float64, opts NumericOptions) ui.Element
func Slider(c *ui.Context, value *float64, opts SliderOptions) ui.Element
func Select(c *ui.Context, value *string, opts SelectOptions) ui.Element
```

## 3. 最小可运行示例与受控约定

```go
// Fixture / 设置表单示例
query := ""
input.TextField(c, &query, input.FieldOptions{
    Key:         "demo-field",
    Label:       "名称",
    Placeholder: "请输入…",
    Error:       validationErr,
    OnChange:    func(s string) { validationErr = "" },
})

vol := 80.0
input.Slider(c, &vol, input.SliderOptions{
    Key: "vol", Label: "提醒音量", Min: 0, Max: 100, Step: 5, Width: 140,
})
```

- **受控所有权**：`value` 指针由调用方持有，输入校验与保存失败回退由调用方负责；`NumericInput` 在上下键（`Shift×10`）与按钮步进时自动做 `[Min, Max]` 裁剪。

## 4. 状态矩阵、明暗 Token、动效、无障碍与音效

| 状态 | Token 表现 | 行为 |
|---|---|---|
| `default` | `Card` / `Field` 底 + `Hairline` 边 + `Text` | 支持原生文本选择与粘贴 |
| `hover` | `LineStrong` 边框 | `motion.ColorFade` 过渡 |
| `focus` | `FocusRing` 边框 + `2.5px AccentTint` 聚焦光晕 (`--shadow-inset-field`) | 中文 IME 组合中按 `Escape` 仅取消输入法候选，不关闭父弹层；`Select` 弹出层支持 `Escape` 关闭并将焦点归还触发器，列表超过最大高度时可独立滚动 |
| `error` | `Danger` 边框 + `2px DangerTint` 错误光晕 + `Danger` 辅助文案 | 保留用户输入草稿 |
| `disabled` / `readonly` | 降不透明度 + `Disabled`/`ReadOnly` | 屏蔽编辑与音效 |

- **音效**：`NumericInput` 步进与 `Select` 选择项触发 `EventTick`；纯键入文本与聚焦移动不发声。

## 5. 异步、生命周期、安全与性能边界

- 无内部异步任务或 goroutine；密码字段使用 `Password: true` 启用原生掩码。
- `ProtectIMEEscape` 通过 `el.Composing()` 拦截组合态 Escape，防止误触退出弹窗。

## 6. 使用页面、差异与来源许可

- **生产使用点**：`ui_kit.go`（`protectIMEEscape`）、`chat_view.go`、`chat_search_palette.go`（IME 保护）、`ui_sounds.go`（音量滑杆）、`approval` / `promptbar` / `search` / `finetune` / `selection` 业务组件。
- **参考与许可**：Beautiful UI（MIT License）；桌面原生由 MyGo 文本编辑器承载，支持系统级 IME 与剪贴板。

## 7. 测试与验证命令

```bash
go test ./internal/components/gallery/... ./internal/app -run "TestFoundation|TestUICompletionSound" -count=5
```
