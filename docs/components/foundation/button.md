# Button / IconButton（基础组件）

## 1. 目的、适用场景与边界

提供符合 Beautiful UI 规范的语义按钮（主操作、次操作、中性、幽灵、危险）及纯图标操作按钮，内置防重复提交（`Busy`）、禁用隔离、明暗双主题与语义点击音效。

- **适用**：表单提交、工具栏动作、卡片内次级动作、弹窗确认/取消、行内图标操作。
- **不适用**：多选/单选状态切换（请用 `selection.Checkbox` / `selection.RadioGroup` / `selection.Switch`）或长列表导航行（请用 `list.ListRow` / `sidebarnav.NavRow`）。
- **依赖与边界**：仅依赖 `internal/theme`、`internal/components/motion`、`internal/components/audio` 与 MyGo `ui`；不持有业务状态、不直接发起异步请求。

## 2. 文件路径与公开 Go API

- 源码：`internal/components/button/button.go`
- 包路径：`mygo-pilot/internal/components/button`

```go
type Variant int
const (
    VariantNeutral   Variant = iota // 默认：Card 底 + LineStrong(浅)/Hairline(深) + --shadow-btn
    VariantPrimary                  // 主品牌色 Accent 底 + OnAccent 文字 + 轻阴影
    VariantSecondary                // 次品牌色 Secondary 底 + OnSecondary 文字 + 轻阴影
    VariantGhost                    // 透明底，悬停垫 Hover
    VariantDanger                   // Card 底 + Danger 文字与描边
    VariantSoft                     // Field 底 + LineSoft 边框（.records-select-button）
)

type Size int
const (
    SizeDefault Size = iota // 32 DIP, RadiusControl (8)
    SizeCompact             // 28 DIP, RadiusControl (8)
    SizePill                // 36 DIP, RadiusPill (999)
)

type Options struct {
    Key         string         // 可选，建议同级多按钮时显式传入稳定 key
    Label       string         // 必填（或配 Icon）：可见标题
    AriaLabel   string         // 可选：无障碍标签，默认回退为 Label
    Description string         // 可选：无障碍补充描述
    Tooltip     string         // 可选：悬停提示
    Icon        *ui.SVG        // 可选：左侧图标
    Variant     Variant        // 默认 VariantNeutral
    Size        Size           // 默认 SizeDefault
    Selected    bool           // 选中态（Checked 语义）
    Disabled    bool           // 禁用态（阻止点击、不发声）
    Busy        bool           // 忙态（显示加载状态、阻止重复触发、不发声）
    FullWidth   bool           // 占满父容器宽度
    Silent      bool           // 静默模式（如显式试听按钮，防止双重发声）
    Sound       *audio.Service // 可选：nil 时走 audio.Emit 全局绑定
    SoundEvent  audio.Event    // 可选：默认按 Variant 推断（Primary→pulse, Danger→release, 其余→press）
    OnClick     func()         // 激活回调（Disabled/Busy 时不触发）
}

type IconButtonOptions struct {
    Key        string         // 可选稳定 key
    Icon       *ui.SVG        // 必填：24×24 SVG 图标
    Label      string         // 必填：无障碍名称
    Tooltip    string         // 可选
    Size       float32        // 默认 28 DIP
    IconSize   float32        // 默认 15 DIP
    Bordered   bool           // 显示边框与 Card 底
    Selected   bool           // 选中态（AccentInk + AccentTint）
    Disabled   bool           // 禁用态
    Tone       ui.Color       // 可选图标色，零值自动取 Muted / AccentInk
    Sound      *audio.Service
    SoundEvent audio.Event    // 默认 EventPress
    OnClick    func()
}

func Button(c *ui.Context, opts Options) ui.Element
func IconButton(c *ui.Context, opts IconButtonOptions) ui.Element
```

## 3. 最小可运行示例与受控约定

```go
// Fixture / 业务页面通用示例
saving := false
button.Button(c, button.Options{
    Key:     "save-btn",
    Label:   "保存修改",
    Variant: button.VariantPrimary,
    Busy:    saving,
    Sound:   soundSvc,
    OnClick: func() {
        saving = true
        // 调用方启动异步保存，失败时复位 saving = false 并展示错误提示
    },
})

button.IconButton(c, button.IconButtonOptions{
    Key:     "copy-btn",
    Icon:    icons.Copy,
    Label:   "复制代码",
    Tooltip: "复制代码",
    Sound:   soundSvc,
    OnClick: handleCopy,
})
```

- **受控所有权**：`Busy` / `Selected` / `Disabled` 全由调用方维护；点击失败时由调用方保留表单草稿并重置 `Busy`。

## 4. 状态矩阵、明暗 Token、动效、无障碍与音效

| 状态 | 视觉 Token 映射 | 交互与反馈 |
|---|---|---|
| `default` | `Primary`: `Accent`/`OnAccent`；`Secondary`: `Secondary`/`OnSecondary`；`Neutral`: `Card`/`Hairline`/`Text`；`Ghost`: 透明/`Text`；`Danger`: `Card`/`Danger` | 静态，零重绘 |
| `hover` | `AccentHover` / `SecondaryHover` / `Hover.Over(base)` | `motion.ColorFade`（120ms，`ReduceMotion` 直切） |
| `press` | `Press.Over(base)` + 微缩放 | `ReduceMotion` 时不缩放 |
| `focus` | MyGo 原生焦点环（`FocusRing` 对比度 ≥ 3:1） | Tab 可达，Enter/Space 激活 |
| `selected` | `AccentTint` + `AccentInk` + `Checked(true)` | 选中态即时绘制 |
| `disabled` | 降不透明度 + `Disabled(true)` | 屏蔽点击、悬停与音效 |
| `busy` | 置禁用并展示忙态指示 | 防止重复提交，不发声 |

- **音效**：仅在成功的用户主动点击/键盘激活时触发一次（`Primary`→`EventPulse`、`Danger`→`EventRelease`、其他→`EventPress`）；悬停、聚焦、禁用、忙态绝不发声。

## 5. 异步、生命周期、安全与性能边界

- 组件本身无内部 goroutine 或计时器；`Busy` 仅表达调用方传入的在途状态。
- 禁用态通过 MyGo `Disabled(true)` 阻断回调；动作失败不会自动重试或清空外部输入。
- 长文本标签单行省略（`SingleLine().Ellipsis("…")`），完整名称保留在 `AriaLabel`/`Tooltip`。

## 6. 使用页面、差异与来源许可

- **使用点**：全部 16 个业务组件的操作按钮（`approval`、`loading`、`streaming`、`taskrows`、`promptbar`、`recommendation`、`contextcards`、`sidebarnav`、`insight`、`finetune`、`selection`、`agentscreen`）及基础 Gallery。
- **参考与许可**：视觉参考 [Beautiful UI](https://www.beautifului.dev/)（MIT License）；MyGo 原生重新实现。

## 7. 测试与验证命令

```bash
go test ./internal/components/gallery/... -count=5
```

- 验收覆盖：基础 Gallery（`TestFoundationGalleryLightDarkAndNarrow`）覆盖全部变体在明/暗、常规/窄窗下的交互与渲染；截图见 `docs/references/beautifului/verification/foundation-{light,dark}-{normal,narrow}.png`。
