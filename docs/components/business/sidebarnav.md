# Sidebar Nav（业务组件 #11）

## 1. 目的、适用场景与边界

实现 Beautiful UI 的 **Sidebar Nav**：支持工作区切换器、折叠/展开侧栏、搜索触发器、可折叠分组导航、平滑悬停背景过渡（尊重 `ReduceMotion`）、非颜色强调选中条，以及常规宽栏（`232 DIP`）与窄窗图标轨（`56 DIP`）双布局；同时导出单行原语 `NavRow` 供具备复杂业务分区的宿主侧栏直接复用。

- **适用**：应用主侧栏导航、窄窗图标轨、独立多分组侧栏。
- **不适用**：页内次级标签页切换（请用 `selection.Tabs` / `selection.Segmented`）。
- **基础组件依赖与边界**：仅依赖 `internal/components/{button,motion,typography,audio}`、`internal/icons` 与 `internal/theme`；路由历史栈与工作区切换逻辑留在 `internal/app`。

## 2. 文件路径与公开 Go API

- 源码：`internal/business/components/sidebarnav/sidebarnav.go`
- 包路径：`mygo-pilot/internal/business/components/sidebarnav`

```go
type NavItem struct {
    ID       string
    Label    string
    Subtitle string
    Badge    string
    Icon     *ui.SVG
    Running  bool // 显示 Accent 运行状态点
    Private  bool // 显示私密锁图标
    Disabled bool
}

type Section struct {
    ID       string
    Title    string
    Items    []NavItem
    Action   string // 可选分区头部动作（如 "新建"）
    ActionID string
}

type Model struct {
    Key           string
    WorkspaceName string
    WorkspaceHint string
    ActiveID      string
    Collapsed     bool    // true 切换至 56-DIP 图标轨
    Width         float32 // <=0 默认 theme.SidebarWidth (232)
    TopInset      float32 // 顶部标题栏 / macOS 红绿灯安全区
    SearchLabel   string
    Sections      []Section
    PrimaryAction string
    FooterLabel   string
}

type Props struct {
    Model             Model
    CollapsedSections map[string]bool // 受控分组折叠表
    Scroll            *ui.ScrollState
    Sound             *audio.Service
    OnSwitchWorkspace func()
    OnToggleCollapse  func()
    OnSearch          func()
    OnPrimaryAction   func()
    OnSectionAction   func(actionID string)
    OnSelect          func(item NavItem)
    OnFooterClick     func()
}

type RowOptions struct {
    Key           string
    Icon          *ui.SVG
    Label         string
    Selected      bool
    SelectedLabel string // 可选非颜色选中条的无障碍标签
    Disabled      bool
    Sound         *audio.Service
    OnClick       func()
}

func NavRow(c *ui.Context, opts RowOptions) ui.Element
func View(c *ui.Context, props Props) ui.Element
```

## 3. 最小可运行示例

```go
// 生产接线示例（internal/app/ui_sidebar.go navItem）
sidebarnav.NavRow(c, sidebarnav.RowOptions{
    Key:           "nav-" + id,
    Icon:          icon,
    Label:         label,
    Selected:      selected,
    SelectedLabel: "nav-selected-" + id,
    Sound:         a.clickAudioService(),
    OnClick:       func() { a.navigate(id) },
})

// 完整双模式（Full / Rail）示例见 internal/business/components/gallery/gallery.go。
```

## 4. 状态矩阵、明暗 Token、动效、无障碍与音效

- **状态矩阵**：`default` / `hover`（`motion.ColorFade` 120ms 过渡至 `Hover`）/ `press`（`Press`）/ `focus`（`FocusRing(false)` 配合清晰的 `FocusVisible` `FocusRing` 边框替代）/ `selected`（即时 `AccentTint.Over(Sidebar)` + `AccentInk` 文字图标 + 右侧 3×14 `Accent` 胶囊条 + `Checked(true)`）/ `disabled`（0.45 不透明度，禁点击与音效）/ `collapsed-rail`（56-DIP 图标轨，所有按钮保留 `Label` 与 `Tooltip`）。
- **音效**：点击导航项 `EventPage`，切换工作区/折叠/搜索/底栏 `EventPress` / `EventRelease`。

## 5. 异步、生命周期、安全与性能边界

- 不持有会话或团队存储；`CollapsedSections` 与 `Scroll` 由调用方持有，切换窗口宽窄或深浅主题不丢失滚动位置与分组展开态。

## 6. 使用页面、数据映射、差异与来源许可

- **生产使用点**：`internal/app/ui_sidebar.go`（核心路由行直接调用 `sidebarnav.NavRow`，保留 macOS 红绿灯旁工作区切换器、侧栏搜索、Bot/群聊运行态与私密锁标及底部账号弹层）。
- **参考与许可**：[Beautiful UI `#sidebar-nav`](https://www.beautifului.dev/#sidebar-nav)（MIT License）；截图见 `docs/references/beautifului/screenshots/sidebar-nav-{light,dark}.png`。

## 7. 测试与验证命令

```bash
go test ./internal/business/components/gallery/... ./internal/app -run "TestMusicSidebar|TestUIChrome" -count=5
```
