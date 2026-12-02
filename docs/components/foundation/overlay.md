# Overlay（Popover / DropdownButton / Menu / Dialog / Modal / ConfirmDialog / TooltipBox）

## 1. 目的、适用场景与边界

提供锚定浮层（`Popover`）、带过滤圆点与旋转箭头的下拉触发器（`DropdownButton`）、菜单分区与单选/多选菜单项（`MenuSection` / `MenuDivider` / `MenuItem` / `MenuChoiceItem`）、基础弹窗（`Dialog`）、带 `.primitive-card-bar` 顶栏与 `.primitive-card-footer` 底栏的结构化模态窗（`Modal`）、二次确认弹窗（`ConfirmDialog`）以及深色浮动提示盒（`TooltipBox`）。

- **适用**：上下文菜单、状态/信号过滤下拉菜单、结构化检视弹窗、危险操作二次确认弹窗、图表数据点深色提示卡。
- **不适用**：主页面全屏路由切换（应由应用路由状态控制）。
- **依赖与边界**：仅依赖 `internal/theme`、`internal/components/{audio,button,motion,surface,typography}` 与 MyGo `ui`；关闭语义的具体业务后果由调用方 `OnClose` / `OnCancel` 处理。

## 2. 文件路径与公开 Go API

- 源码：`internal/components/overlay/overlay.go`
- 包路径：`sable/internal/components/overlay`

```go
func StylePopoverPanel(c *ui.Context, panel ui.Element) ui.Element
func Popover(c *ui.Context, anchor ui.Element, open *bool, opts PopoverOptions, body func(panel ui.Element))
func DropdownButton(c *ui.Context, open *bool, opts DropdownButtonOptions, menuBody func(panel ui.Element)) ui.Element
func MenuSection(c *ui.Context, title string) ui.Element
func MenuDivider(c *ui.Context) ui.Element
func MenuItem(c *ui.Context, opts MenuItemOptions) ui.Element
func MenuChoiceItem(c *ui.Context, key, label string, selected, multi bool, dotColor ui.Color, sound *audio.Service, onClick func()) ui.Element
func Dialog(c *ui.Context, open *bool, opts DialogOptions, body func())
func Modal(c *ui.Context, open *bool, opts ModalOptions, body func())
func ModalActions(c *ui.Context, opts ModalActionsOptions)
func ConfirmDialog(c *ui.Context, open *bool, opts ConfirmDialogOptions)
func TooltipBox(c *ui.Context, title, detail string) ui.Element
```

## 3. 最小可运行示例

```go
// Fixture / 浮层与图表提示示例
overlay.Popover(c, anchorBtn, &menuOpen, overlay.PopoverOptions{
    Key: "actions-pop", Width: 200, Label: "操作菜单",
}, func(panel ui.Element) {
    overlay.MenuItem(c, overlay.MenuItemOptions{
        Key: "m-copy", Label: "复制", Shortcut: "⌘C", Sound: soundSvc, OnClick: onCopy,
    })
    overlay.MenuItem(c, overlay.MenuItemOptions{
        Key: "m-del", Label: "删除", Danger: true, Sound: soundSvc, OnClick: onDelete,
    })
})

overlay.TooltipBox(c, "周三", "18.4k tokens")
```

## 4. 状态矩阵、明暗 Token、动效、无障碍与音效

- `Popover` / `Dialog`：背景 `PopoverFill` / `Card`，边框 `PopoverEdge`，遮罩 `SettingsScrim`，打开时直接呈现完成态。
- `StylePopoverPanel` 使用共享阴影与描边。弹出时立即到达原生锚点，可通过宽高、边距和 `AttachTo` 调整布局。
- `MenuSection` 是不参与焦点移动的标题；`MenuDivider` 是装饰。`DropdownButton` 的原生纵向焦点组支持方向键、Home/End，跳过禁用项；Enter/Space 激活动作。菜单内的 Escape 回到原触发器，外部点击不抢回焦点。快捷键用 `Kbd` 显示，仅是提示，不自动注册全局快捷键。
- `MenuItem`：覆盖 `default` / `hover` / `press` / `focus`（`FocusVisible` 显示 `FocusRing` 描边）/ `selected` / `danger`（`Danger` 文本）/ `disabled`。
- `ModalActions` 将保存、编辑、关闭放在居中弹窗右上角，使用带可访问名称与提示的图标按钮；按传入回调显示相应操作。状态涵盖默认、悬停、按下、键盘焦点与禁用；保存中禁用相关操作，调用方保留业务错误与草稿。
- `Modal` 的 `OnSave`、`SaveDisabled` 和 `OnEdit` 通过同一动作栏渲染；`OnClose` 在点击关闭、Escape 或遮罩关闭时调用一次。
- `TooltipBox`：深色高对比表面 `TooltipBg` + `TooltipText` + `TooltipMuted` + `TooltipBorder`（AA 对比度已测）。
- **音效**：普通 `MenuItem` 触发 `EventPress`，`Danger` 项触发 `EventRelease`；`TooltipBox` 不发声。

## 5. 异步、生命周期、安全与性能边界

- `open` 指针由调用方持有；IME 组合态由内部输入框通过 `input.ProtectIMEEscape` 先行拦截，避免误关弹窗。
- `Dialog` 尺寸自动按当前视口 `c.Size()` 夹紧，窄窗不溢出。

## 6. 使用页面、差异与来源许可

- **工作区工具**：展开侧栏、折叠轨使用同一菜单。核心工作区含会话、团队、文件、规划、记忆、回顾；扩展工具台含终端、浏览器、电脑控制、Agent、渠道。方向键只移动焦点，激活路由才发 `EventPage`；选中或 Escape 都把焦点还给对应入口，点击外部则不抢焦点。
- **会话工具**：执行偏好（计划、效率、思考）、视图与上下文（并排、分叉、压缩）和有真实目录时的工作台目录（打开工作台、媒体）；短窗可滚动，原可用性条件不变。
- **其他使用点**：账户、设置、模型选择、引用候选、添加附件、会话/消息操作；自定义编辑器及原生 select 保留原来的键盘处理、锚点和 IME。
- **参考与许可**：Beautiful UI（MIT License）；MyGo 原生实现。

## 7. 测试与验证命令

```bash
go test ./internal/components/gallery ./internal/app ./internal/chat -run "TestDropdown|TestStylePopoverPanel|TestSidebarWorkspaceMenu|TestDSChromeTools|TestModelSelectorComposing|TestComposerAddMenu" -count=5
```
