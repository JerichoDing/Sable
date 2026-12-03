# Sidebar Nav（业务组件 #11）

## 1. 目的、适用场景与边界

实现 Beautiful UI 的 **Sidebar Nav**：支持工作区切换器、折叠/展开侧栏、搜索触发器、可折叠分组导航、平滑悬停背景过渡（尊重 `ReduceMotion`）、非颜色强调选中条，以及常规宽栏（`224 DIP`）与窄窗图标轨（`56 DIP`）双布局；同时导出单行原语 `NavRow` 供具备复杂业务分区的宿主侧栏直接复用。

- **适用**：应用主侧栏导航、窄窗图标轨、独立多分组侧栏。
- **不适用**：页内次级标签页切换（请用 `selection.Tabs` / `selection.Segmented`）。
- **基础组件依赖与边界**：仅依赖 `internal/components/{button,motion,typography,audio}`、`internal/icons` 与 `internal/theme`；路由历史栈与工作区切换逻辑留在 `internal/app`。

宿主的展开侧栏将置顶与 Bot 放在同一滚动区，其内容高度上限为主导航与底栏之间空间的 `theme.SidebarBotsMaxPercent`（40%）。最近对话、群聊与工作台在下方独立滚动。选中搜索结果时，宿主展开目标分区并将对应行滚入视口，之后用户可继续手动滚动。

## 2. 文件路径与公开 Go API

- 源码：`internal/business/components/sidebarnav/sidebarnav.go`
- 包路径：`sable/internal/business/components/sidebarnav`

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
    Width         float32 // <=0 默认 theme.SidebarWidth (224)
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
// 生产接线示例（internal/app/ui_sidebar_sections.go navItem）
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

- **状态矩阵**：`default` / `hover`（`motion.ColorFade` 120ms 过渡至 `Hover`）/ `press`（`Press`）/ `focus`（`FocusRing(false)` 配合清晰的 `FocusVisible` `FocusRing` 边框替代）/ `selected`（即时 `AccentTint.Over(Sidebar)` + `AccentInk` 文字图标 + `NavRow` 左缘 `Accent` 胶囊条 + `Checked(true)`）/ `disabled`（0.45 不透明度，禁点击与音效）/ `collapsed-rail`（56-DIP 图标轨，所有按钮保留 `Label` 与 `Tooltip`）。
- **音效**：点击导航项 `EventPage`，切换工作区/折叠/搜索/底栏 `EventPress` / `EventRelease`。

## 5. 异步、生命周期、安全与性能边界

- 不持有会话或团队存储；`CollapsedSections` 与 `Scroll` 由调用方持有，切换窗口宽窄或深浅主题不丢失滚动位置与分组展开态。

## 6. 使用页面、数据映射、差异与来源许可

- **生产使用点**：`internal/app/ui_sidebar.go`（核心路由行直接调用 `sidebarnav.NavRow`，保留 macOS 红绿灯旁工作区切换器、侧栏搜索、Bot/群聊运行态与私密锁标及底部账号弹层）。
- **参考与许可**：[Beautiful UI `#sidebar-nav`](https://www.beautifului.dev/#sidebar-nav)（MIT License）；截图见 `docs/references/beautifului/screenshots/sidebar-nav-{light,dark}.png`。

## 7. 主侧栏的导航反馈

主窗口由 `internal/app/ui_sidebar.go` 组合侧栏。展开时可从会话标题栏收起侧栏。收起后的展开按钮位于图标轨顶部，在 macOS 窗口按钮下沿留出 6 DIP。窄窗隐藏图标轨时由会话标题栏打开导航抽屉。各页面也可用 `⌘B` 切换。布局切换保留已选会话与各分区的折叠状态。侧栏输入框给出当前目录的建议，`⌘K` 打开全局搜索。

宽侧栏先放「会话」和「团队」，下接置顶、团队 Bot、最近对话和群聊。文件、规划、文档库、记忆、回顾随扩展工具收在底部「工作台」。顶部「工作区工具」菜单可直接跳到任一页面。进入工作台页面时，该分区展开并标出当前页，用户仍可手动收起。窄栏保留核心路由图标和同一菜单。

| 输入与状态 | 用户可观察到的结果 |
| --- | --- |
| 点击分区标题 | 切换本分区，读屏通过 `Expanded` 读取开合状态。 |
| 在「最近对话」收起时点击其新建按钮 | 打开普通会话并展开「最近对话」，选中行可通过 `Checked` 识别。 |
| 点击侧栏建议，或用方向键选中后按 Enter | 使用所选会话、Bot 或群聊的既有打开路径，同时展开该建议所属的分区。Bot 有待处理请求时仍优先打开需要处理的上下文。 |
| 搜索命中的 Bot 或群聊正处于团队操作中 | 结果显示「团队处理中」，读屏报告禁用。方向键跳过它，点击保留查询和搜索历史。操作结束后可在同一列表内选择。 |

**本机对照依据。** Orca 1.4.277 的渲染资源 `out/renderer/assets/App-CuNND8Me.js` 包含 `sidebar-toggle` 按钮、带快捷键的提示和 `sidebar.revealCurrent.label` 动作。`out/shared/sidebar-list/sidebar-reveal-target.js` 的 `resolveSidebarRevealTarget` 按当前视图、所属 Bot 和前台会话定位目标，对隐藏或归档目标返回原因。`out/shared/bots/bot-sidebar-tree.js` 的 `buildBotSidebarTree` 在分页时仍保留当前活动条目。`out/shared/sidebar-bots-height.js` 给上方 Bot 区和下方项目列表分别留出最小高度。Sable 采用单一滚动列表，将对话和身份入口排在工作区工具之前。以上路径均位于安装包的 `Contents/Resources/app.asar.unpacked/`。Sable 将定位反馈用于侧栏搜索和新建会话。

## 8. 测试与验证命令

```bash
go test ./internal/app -run 'TestSidebarConversationTargetsReachableAtWindowMinimum|TestSidebarSearchReveals|TestMusicSidebarGeometryAndRoutes|TestUIFrameSidebarResizeAndPersistence|TestCollapsedSidebarReturnToChatRestoresExpandControl|TestBotDirectoryOpensContextAwaitingPermission' -count=5
```
