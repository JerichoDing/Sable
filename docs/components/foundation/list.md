# List（ListRow / Disclosure / ScrollArea）

## 1. 目的、适用场景与边界

提供稳定 Key 列表行、受控折叠区（`Disclosure`）以及自带诚实空态的滚动容器（`ScrollArea`）。

- **适用**：导航行、分组列表、可展开详情区、带最大高度限制的滚动视图。
- **不适用**：上万行需要虚拟化的会话流或历史搜索列表（此类场景使用 MyGo 原生 `ui.List`）。
- **依赖与边界**：仅依赖 `internal/theme`、`internal/icons`、`internal/components/motion`、`internal/components/audio` 与 MyGo `ui`。

## 2. 文件路径与公开 Go API

- 源码：`internal/components/list/list.go`
- 包路径：`mygo-pilot/internal/components/list`

```go
type RowOptions struct {
    Key       string
    Title     string
    Subtitle  string
    AriaLabel string
    Tooltip   string
    Icon      *ui.SVG
    Selected  bool
    Disabled  bool
    Compact   bool
    Indent    float32
    Leading   func()
    Trailing  func()
    Sound     *audio.Service
    OnClick   func()
}

type DisclosureOptions struct {
    Key       string
    Title     string
    Meta      string
    AriaLabel string
    Leading   func()
    Trailing  func()
    Disabled  bool
    Sound     *audio.Service
    OnToggle  func(expanded bool)
}

type ScrollOptions struct {
    Key        string
    Label      string
    MaxHeight  float32
    Empty      bool
    EmptyTitle string
    EmptyHint  string
    EmptyIcon  *ui.SVG
}

func ListRow(c *ui.Context, opts RowOptions) ui.Element
func Disclosure(c *ui.Context, expanded *bool, opts DisclosureOptions, body func()) ui.Element
func ScrollArea(c *ui.Context, state *ui.ScrollState, opts ScrollOptions, content func()) ui.Element
```

## 3. 最小可运行示例

```go
// Fixture / 列表与折叠示例
open := true
list.Disclosure(c, &open, list.DisclosureOptions{
    Key:   "sec-files",
    Title: "最近修改",
    Meta:  "3 项",
    Sound: soundSvc,
}, func() {
    list.ListRow(c, list.RowOptions{
        Key: "f-1", Title: "tokens.go", Subtitle: "internal/theme",
        Icon: icons.File, Selected: true, OnClick: openFile,
    })
})
```

## 4. 状态矩阵、明暗 Token、动效、无障碍与音效

- `ListRow`：覆盖 `default` / `hover`（`ColorFade`）/ `press` / `focus` / `selected`（即时 `AccentTint` + `AccentInk` + 非颜色选中指示条 + `Checked(true)`）/ `disabled`。长标题单行省略，完整标题在 `Tooltip` 与 `AriaLabel`。
- `Disclosure`：设置 `RoleDisclosure` 与 `Expanded(*expanded)`，展开/收起切换箭头图标；展开触发 `EventPress`，收起触发 `EventRelease`。
- `ScrollArea`：`Empty: true` 时渲染居中空态占位，不伪造列表项。

## 5. 异步、生命周期、安全与性能边界

- 稳定 `Key`（通常绑定业务对象 ID）确保列表重排或异步插入时不会串行焦点或折叠态。
- 无内部异步请求或后台 goroutine。

## 6. 使用页面、差异与来源许可

- **使用点**：基础 Gallery 与上层折叠/列表业务组件参考实现。
- **参考与许可**：Beautiful UI（MIT License）；MyGo 原生实现。

## 7. 测试与验证命令

```bash
go test ./internal/components/gallery/... -count=5
```
