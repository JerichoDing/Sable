# Typography（Text / Icon / Badge / Chip）

## 1. 目的、适用场景与边界

提供绑定 `internal/theme` 字阶与 AA 对比色阶的文本、图标、状态徽标（`Badge`）与交互标签胶囊（`Chip`）。**严格禁止以 `Faint` 作为正文或可读说明文字**。

- **适用**：标题/正文/次级元信息/等宽数值、状态或数量计数徽标、附件或筛选标签 Chip。
- **不适用**：长篇 Markdown 富文本渲染（请用 `ui/markdown` 或 `streaming`）。
- **依赖与边界**：仅依赖 `internal/theme`、`internal/icons`、`internal/components/motion`、`internal/components/audio` 与 MyGo `ui`。

## 2. 文件路径与公开 Go API

- 源码：`internal/components/typography/typography.go`
- 包路径：`mygo-pilot/internal/components/typography`

```go
type Role int
const (
    RoleBody Role = iota
    RoleSecondary
    RoleCaption
    RoleTitle
    RoleSection
    RoleDisplay
    RoleHeading
    RoleMono
)

type Tone int
const (
    ToneDefault Tone = iota
    ToneMuted
    ToneAccent
    ToneSecondary
    ToneSuccess
    ToneWarning
    ToneDanger
    ToneOnAccent
    ToneOnSecondary
)

type BadgeVariant int
const (
    BadgeNeutral BadgeVariant = iota
    BadgeAccent
    BadgeSecondary
    BadgeSuccess
    BadgeWarning
    BadgeDanger
)

type BadgeOptions struct {
    Key     string
    Text    string
    Variant BadgeVariant
    Icon    *ui.SVG
    Tooltip string
    Pill    bool // true=RadiusPill, false=RadiusChip
}

type StatusTagOptions struct {
    Key     string
    Label   string
    Variant BadgeVariant
    Pulse   bool // true 时圆点带 1.1s 呼吸脉冲（尊重 ReduceMotion）
    Tooltip string
}

type AvatarItem struct {
    Label   string
    Variant BadgeVariant
}

type AvatarStackOptions struct {
    Key     string
    Items   []AvatarItem
    Summary string
    Sound   *audio.Service
    OnClick func()
}

type ChipOptions struct {
    Key       string
    Label     string
    Count     string
    Variant   BadgeVariant
    Icon      *ui.SVG
    Selected  bool
    Disabled  bool
    Removable bool
    Sound     *audio.Service
    OnClick   func()
    OnRemove  func()
}

func Ink(p theme.Palette, tone Tone) ui.Color
func Text(c *ui.Context, value string, role Role, tone Tone) ui.Element
func Icon(c *ui.Context, svg *ui.SVG, size float32, tone Tone) ui.Element
func Badge(c *ui.Context, opts BadgeOptions) ui.Element
func StatusTag(c *ui.Context, opts StatusTagOptions) ui.Element
func Kbd(c *ui.Context, keys ...string) ui.Element
func AvatarStack(c *ui.Context, opts AvatarStackOptions) ui.Element
func SectionHeader(c *ui.Context, index, title, subtitle string) ui.Element
func EntityChip(c *ui.Context, opts EntityChipOptions) ui.Element
func ValuePill(c *ui.Context, text string, variant BadgeVariant) ui.Element
func Chip(c *ui.Context, opts ChipOptions) ui.Element
```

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
