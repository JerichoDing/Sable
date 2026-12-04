package app

import (
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"sable/internal/chat"
	"sable/internal/icons"
	"sable/internal/paneresize"
	"sable/internal/services/settings"
	"sable/internal/term"
	"sable/internal/theme"
)

// A workspace belongs to its originating Chat, not the currently selected
// project. Hidden panes retain their PTYs and file tabs until explicitly closed.
type conversationDock struct {
	tabs                 []*conversationDockTab
	active, next         int
	open, full           bool
	returnToDetails      bool
	returnDetailFocus    string
	width                float32
	shell                string
	shells               []workspaceShell
	splitTab             *conversationDockTab
	splitPercent         float32
	resize               paneresize.Drag
	detailBrowserTab     *conversationDockTab
	detailBrowserRefocus bool
}
type conversationDockTab struct {
	id                int
	kind, title, root string
	tree              *fileNode
	preview           *previewData
	md                markdown.Options
	terminal          dockTerminal
	browser           *dockBrowserPage
	side              *chat.SidePanel
	usage             *chat.UsagePanel
	closed            bool
}
type dockTerminal interface {
	ViewPane(*ui.Context)
	SetFont(string, int)
	Close()
}

func (a *App) currentDock() *conversationDock {
	if a.dockOwner == nil || (a.dockOwner != a.chat && (!a.split || a.dockOwner != a.chats[1])) {
		if d := a.conversationDocks[a.chat]; d != nil && d.open {
			a.dockOwner = a.chat
		} else {
			return nil
		}
	}
	d := a.conversationDocks[a.dockOwner]
	if d == nil || !d.open || len(d.tabs) == 0 {
		return nil
	}
	return d
}

func (a *App) openConversationDock(ch *chat.Chat, kind string) {
	if kind == "detail-browser" {
		a.openDetailBrowser(ch)
		return
	}
	newSide := kind == "detail-side"
	fromDetails := kind == "detail-usage" || kind == "detail-files" || kind == "detail-terminal" || newSide
	returnFocus := kind
	if kind == "detail-usage" {
		kind = "usage"
	} else if kind == "detail-files" {
		kind = "files"
	} else if kind == "detail-terminal" {
		kind = "terminal"
	} else if kind == "detail-side" {
		kind = "side"
	}
	if kind != "files" && kind != "terminal" && kind != "start" && kind != "browser" && kind != "vault" && kind != "side" && kind != "usage" {
		return
	}
	if kind == "usage" && !ch.CanUsage() {
		return
	}
	if kind == "side" && !ch.CanSideQuestions() {
		return
	}
	if a.conversationDocks == nil {
		a.conversationDocks = make(map[*chat.Chat]*conversationDock)
	}
	d := a.conversationDocks[ch]
	if d == nil {
		d = &conversationDock{width: workspaceWidthPreference(a.workspaceWidth), shell: "默认 Shell", shells: workspaceShells()}
		a.conversationDocks[ch] = d
	}
	if len(d.shells) == 0 {
		d.shells = workspaceShells()
	}
	if d.shell == "" {
		d.shell = d.shells[0].name
	}
	a.dockOwner = ch
	root := ch.ProjectRoot()
	if root == "" {
		root = a.projectRoot
	}
	ch.ClosePanel()
	d.open = true
	d.returnToDetails = fromDetails
	d.returnDetailFocus = returnFocus
	// Reopening the file tree restores its expansion state, not a duplicate tab.
	if kind == "files" || kind == "vault" || kind == "start" || kind == "usage" || (fromDetails && kind == "browser") {
		for i, tab := range d.tabs {
			if tab.kind == kind && tab.root == root {
				// Choosing a tool from a start tab consumes that placeholder,
				// including when the requested tool is already open.
				if d.active != i && d.tabs[d.active].kind == "start" {
					start := d.active
					d.closeTab(start)
					if start < i {
						i--
					}
				}
				d.active = i
				a.invalidate()
				return
			}
		}
	}
	d.next++
	tab := &conversationDockTab{id: d.next, kind: kind, root: root}
	if kind == "start" {
		tab.title = "开始"
	} else if kind == "files" {
		tab.title = "文件"
		tab.tree = &fileNode{path: root, name: filepath.Base(root), dir: true}
		a.loadFileChildren(tab.tree)
	} else if kind == "usage" {
		tab.title = "用量与能力"
		tab.usage = ch.NewUsagePanel()
	} else if kind == "side" {
		tab.title = "侧边问答"
		if newSide {
			tab.side = ch.NewSidePanelForNewChat()
		} else {
			tab.side = ch.NewSidePanel()
		}
	} else if kind == "browser" {
		tab.title = "浏览器"
		a.startDockBrowser(tab, a.browserScopeForChat(ch))
	} else if kind == "vault" {
		tab.title = "文档库"
		a.ensureVaultLoaded()
	} else {
		choice := d.shells[0]
		for _, candidate := range d.shells {
			if candidate.name == d.shell {
				choice = candidate
				break
			}
		}
		tab.title = filepath.Base(os.Getenv("SHELL"))
		if choice.path != "" {
			tab.title = choice.name
		}
		if tab.title == "." || tab.title == "" {
			tab.title = "终端"
		}
		for _, existing := range d.tabs {
			if existing.title == tab.title {
				tab.title += " " + strconv.Itoa(d.next)
				break
			}
		}
		a.launchWorkspaceIO(func() func() {
			var terminal dockTerminal
			if a.dockTerminalFactory != nil {
				terminal = a.dockTerminalFactory(root)
			} else {
				var command []string
				if choice.path != "" {
					command = []string{choice.path}
				}
				terminal = term.NewPageCommand(root, command)
			}
			return func() {
				if tab.closed {
					terminal.Close()
					return
				}
				tab.terminal = terminal
				a.invalidate()
			}
		})
	}
	if len(d.tabs) > 0 && d.tabs[d.active].kind == "start" {
		d.tabs[d.active] = tab
	} else {
		d.tabs = append(d.tabs, tab)
		d.active = len(d.tabs) - 1
	}
	a.invalidate()
}
func (a *App) openDockPreview(d *conversationDock, path string) {
	for i, tab := range d.tabs {
		if tab.preview != nil && tab.preview.path == path {
			d.active = i
			return
		}
	}
	d.next++
	d.tabs = append(d.tabs, &conversationDockTab{id: d.next, kind: "preview", title: filepath.Base(path), preview: a.beginFilePreview(path)})
	d.active = len(d.tabs) - 1
}
func (d *conversationDock) closeTab(index int) {
	if index < 0 || index >= len(d.tabs) {
		return
	}
	tab := d.tabs[index]
	if d.detailBrowserTab == tab {
		d.detailBrowserTab = nil
	}
	if d.splitTab == tab {
		d.splitTab = nil
	}
	tab.closed = true
	if tab.usage != nil {
		tab.usage.Close()
	}
	if tab.side != nil {
		tab.side.Close()
	}
	if tab.browser != nil {
		tab.browser.close()
	}
	if tab.terminal != nil {
		tab.terminal.Close()
	}
	d.tabs = append(d.tabs[:index], d.tabs[index+1:]...)
	if d.active > index {
		d.active--
	}
	d.active = max(0, min(d.active, len(d.tabs)-1))
	if len(d.tabs) == 0 {
		d.open, d.full = false, false
	}
}
func (d *conversationDock) close() {
	for len(d.tabs) > 0 {
		d.closeTab(len(d.tabs) - 1)
	}
}
func (a *App) closeConversationDock(ch *chat.Chat) {
	if ch.DetailBrowserVisible() {
		ch.BackFromDetailBrowser()
	}
	if d := a.conversationDocks[ch]; d != nil {
		d.close()
		delete(a.conversationDocks, ch)
	}
	if a.dockOwner == ch {
		a.dockOwner = nil
	}
}
func (a *App) closeConversationDocks() {
	for _, d := range a.conversationDocks {
		d.close()
	}
	a.conversationDocks = nil
	a.dockOwner = nil
}

// Reveal once per selection or viewport change. Leaving the tab strip alone
// between those events lets the user scroll back to other tabs.
func revealWorkspaceTab(strip, group ui.Element, tab *conversationDockTab) {
	type selection struct {
		tab   *conversationDockTab
		width float32
		title string
	}
	current := selection{tab, strip.Bounds().W, tab.title}
	last := ui.Local(strip, "revealed-tab", func() selection { return selection{} })
	if *last != current {
		group.ScrollIntoView()
		*last = current
	}
}

func workspaceTabLabelWidth(strip ui.Element) float32 {
	if w := strip.Bounds().W; w > 0 {
		// Reserve the sibling close button even when the title is a long URL.
		return max(0, min(theme.WorkspaceTabMaxWidth, w-theme.IconSmall-theme.IconButtonPad))
	}
	return theme.WorkspaceTabMaxWidth
}

// State matrix: tabs use shared list feedback for selected/hover/press and the
// native focus ring; close is a sibling action. A hidden dock keeps all tabs.
func (a *App) conversationDockView(c *ui.Context, d *conversationDock) {
	// Refresh before building the tab strip so navigation titles update in the
	// same frame as the native page, including hidden tabs.
	for _, tab := range d.tabs {
		if tab.side != nil {
			tab.title = tab.side.Title()
		}
		if tab.browser != nil {
			tab.browser.refresh(tab)
		}
	}
	root := ui.Column(c.Key("conversation-workspace")).Fill().Label("会话工作面板").Background(a.pal.Bg)
	root.
		BorderWidth(0, 0, 0, theme.ChatGlassBorder).BorderColor(a.pal.Hairline).Children(func() {
		ui.Box(c).Height(topBar(c)).Shrink(0)
		closeIndex := -1
		ui.Row(c).FillWidth().Shrink(0).Height(theme.DetailToolbarHeight).PaddingX(theme.Space2).Gap(theme.Space1).AlignItems(ui.Center).Children(func() {
			strip := ui.ScrollHorizontal(c.Key("workspace-tabs")).Scrollbars(false).Role(ui.RoleTabList).Label("工作面板标签列表").Grow(1).MinWidth(0).Height(theme.ControlHeightPill)
			strip.Children(func() {
				for i, tab := range d.tabs {
					group := ui.Row(c.Key("workspace-tab-" + strconv.Itoa(tab.id))).Shrink(0).AlignItems(ui.Center).Radius(theme.RadiusInput)
					if d.active == i {
						group.Background(a.pal.Press)
						revealWorkspaceTab(strip, group, tab)
					}
					group.Children(func() {
						b := ui.ButtonBase(c.Key("select")).Height(theme.ControlHeightRow).PaddingX(theme.Space2).Radius(theme.RadiusInput).Role(ui.RoleTab).Label("面板标签 " + tab.title).Checked(d.active == i)
						if tab.browser != nil {
							b.MaxWidth(workspaceTabLabelWidth(strip)).MinWidth(0).Tooltip(tab.title)
						}
						listRowFeedback(c, b, a.pal, false)
						b.Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
							icon := icons.Folder
							if tab.kind == "terminal" {
								icon = icons.Terminal
							}
							if tab.kind == "start" {
								icon = icons.Plus
							}
							if tab.kind == "preview" {
								icon = icons.Memory
							}
							if tab.kind == "browser" {
								icon = icons.Globe
							}
							if tab.kind == "vault" {
								icon = icons.FileText
							}
							if tab.kind == "usage" {
								icon = icons.Memory
							}
							if tab.kind == "side" {
								icon = icons.BotFace
							}
							ui.Icon(c, icon).Size(theme.IconNav, theme.IconNav).TextColor(a.pal.Muted)
							ui.Text(c, tab.title).FontSize(theme.FontBody).TextColor(a.pal.Text).SingleLine().MinWidth(0).Ellipsis("…")
						})
						if b.Clicked() {
							d.active = i
						}
						if a.iconButton(c.Key("close"), icons.Close, theme.IconSmall, a.pal.Muted, "关闭面板标签 "+tab.title).Clicked() {
							closeIndex = i
						}
					})
				}
			})
			if a.iconButton(c.Key("new"), icons.Plus, theme.IconSmall, a.pal.Text, "新建面板标签").Clicked() {
				a.openConversationDock(a.dockOwner, "start")
			}
			splitLabel := "分栏工作面板"
			if d.splitTab != nil {
				splitLabel = "合并工作面板"
			}
			if a.iconButton(c.Key("split"), icons.Sidebar, theme.IconSmall, a.pal.Text, splitLabel).Disabled(d.splitTab == nil && (len(d.tabs) < 2 || d.tabs[d.active].kind == "start")).Clicked() {
				if d.splitTab != nil {
					d.splitTab = nil
				} else {
					d.splitTab = d.tabs[d.active]
					d.active = (d.active + 1) % len(d.tabs)
					d.splitPercent = theme.WorkspaceSplitPercent
				}
			}

			fullLabel := "展开工作面板"
			if d.full {
				fullLabel = "还原工作面板"
			}
			if a.iconButton(c.Key("expand"), icons.Expand, theme.IconSmall, a.pal.Text, fullLabel).Clicked() {
				d.full = !d.full
			}
			hideLabel := "收起工作面板"
			if d.returnToDetails {
				hideLabel = "返回 Bot 详情"
				if d.returnDetailFocus == "detail-files" || d.returnDetailFocus == "detail-terminal" {
					hideLabel = "返回会话详情"
				}
			}
			if a.iconButton(c.Key("hide"), icons.ChevronRight, theme.IconSmall, a.pal.Text, hideLabel).Clicked() {
				a.hideConversationDock(d)
			}
		})
		if closeIndex >= 0 {
			d.closeTab(closeIndex)
			if !d.open {
				a.hideConversationDock(d)
			}
		}
		if len(d.tabs) == 0 {
			return
		}
		tab := d.tabs[d.active]
		// Keep narrow panes usable without forgetting the pinned split tab.
		available := a.frameLayout.panelWidth
		if d.full || !a.frameLayout.inlinePanel {
			available = a.frameLayout.contentWidth
		}
		if !d.full && !a.frameLayout.inlinePanel {
			w, _ := c.Size()
			available = min(workspaceWidthPreference(d.width), w-2*theme.Space6)
		}
		if d.splitTab != nil && d.splitTab != tab && available >= 2*theme.WorkspacePanelMinWidth+theme.Space1+theme.ChatGlassBorder {
			ui.SplitPercent(c.Key("workspace-split"), &d.splitPercent,
				func() { a.conversationDockContent(c, d, d.splitTab) },
				func() { a.conversationDockContent(c, d, tab) }).
				SplitGap(theme.Space1).
				SplitLimits(ui.SplitLimits{FirstMin: theme.WorkspacePanelMinWidth, SecondMin: theme.WorkspacePanelMinWidth}).
				FillWidth().Grow(1).MinHeight(0)
		} else {
			a.conversationDockContent(c, d, tab)
		}
		if !d.full && a.frameLayout.inlinePanel {
			a.conversationDockResize(c, d)
		}
	})
	// Nested selects and popovers consume Escape first. Never steal Escape
	// from the chat composer while an inline workspace is merely visible.
	if root.FocusWithin() && root.OverlayShortcut(0, ui.KeyEscape) {
		a.hideConversationDock(d)
	}
}

func (a *App) hideConversationDock(d *conversationDock) {
	d.open, d.full, d.resize.Held = false, false, false
	if a.dockOwner != nil {
		if d.returnToDetails {
			a.dockOwner.RestoreDetails()
			a.dockOwner.RefocusDetailEntry(d.returnDetailFocus)
		} else {
			a.dockOwner.FocusComposer()
		}
	}
	d.returnToDetails = false
	d.returnDetailFocus = ""
}

func workspaceWidthPreference(width float32) float32 {
	if math.IsNaN(float64(width)) || math.IsInf(float64(width), 0) || width <= 0 {
		return theme.WorkspacePanelWidth
	}
	return max(theme.WorkspacePanelMinWidth, width)
}

func (a *App) saveWorkspaceWidth(d *conversationDock) {
	if err := a.persistSettings(func(s *settings.Settings) { s.WorkspacePanelWidth = d.width }); err != nil {
		if a.dockOwner != nil {
			a.dockOwner.SetStatusError(err)
		}
		return
	}
	a.workspaceWidth = d.width
}

func (a *App) conversationDockContent(c *ui.Context, d *conversationDock, tab *conversationDockTab) {
	ui.Column(c.Key("workspace-content-" + strconv.Itoa(tab.id))).FillWidth().Grow(1).MinHeight(0).Children(func() {
		switch tab.kind {
		case "usage":
			if tab.usage != nil {
				tab.usage.View(c)
			}
		case "side":
			if tab.side != nil {
				tab.side.View(c)
			}
		case "browser":
			a.conversationBrowserView(c, tab)
		case "vault":
			a.conversationVaultView(c)
		case "start":
			a.conversationDockStart(c)
		case "files":
			a.conversationFileTree(c, d, tab)
		case "preview":
			a.filePreviewFor(c, tab.preview, &tab.md)
		case "terminal":
			if tab.terminal == nil {
				ui.Text(c, "正在启动终端…").FontSize(theme.FontBody).TextColor(a.pal.Muted)
				return
			}
			tab.terminal.SetFont(a.terminalFontFamily, a.terminalFontSize)
			tab.terminal.ViewPane(c)
		}
	})
}

// The grip stays inside the pane so its hit target isn't clipped by its parent.
// Default transparent, hover/drag divider, native focus, Left/Right keyboard.
func (a *App) conversationDockResize(c *ui.Context, d *conversationDock) {
	grip := ui.Box(c.Key("workspace-resize")).Absolute().Left(0).Top(topBar(c)).Bottom(0).
		Width(theme.DetailResizeWidth).Focusable().Role(ui.RoleSplitter).
		Label("调整工作面板宽度").Cursor(ui.CursorResizeEW)
	setWidth := func(width float32) { d.width = max(theme.WorkspacePanelMinWidth, min(width, a.frameLayout.panelLimit)) }
	commit := func() { a.saveWorkspaceWidth(d) }
	grip.Bind(&d.resize.Handle).HandleInput(func(ev ui.InputEvent) bool {
		return d.resize.Input(ev, d.resize.Handle.Bounds(c), a.frameLayout.panelWidth, setWidth, commit)
	})
	delta := float32(0)
	if grip.Shortcut(0, ui.KeyLeft) {
		delta -= theme.Space2
	}
	if grip.Shortcut(0, ui.KeyRight) {
		delta += theme.Space2
	}
	if delta != 0 {
		// Clamp to this frame's available chat + pane budget. Resizing the
		// window itself never changes the stored per-conversation preference.
		setWidth(a.frameLayout.panelWidth - delta)
		commit()
	}
	if grip.Hovered() || d.resize.Held {
		grip.Draw(func(p *ui.Painter, r ui.Rect) {
			r.W = theme.SpaceHalf
			p.Fill(r, a.pal.Hairline, 0)
		})
	}
}
func (a *App) conversationFileTree(c *ui.Context, d *conversationDock, tab *conversationDockTab) {
	ui.Row(c).FillWidth().Height(theme.ControlHeightPill).Shrink(0).PaddingX(theme.Space3).Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
		ui.Text(c, tab.root).FontSize(theme.FontCaption).TextColor(a.pal.Muted).SingleLine().Ellipsis("…").Grow(1).MinWidth(0).Tooltip(tab.root)
		if a.iconButton(c.Key("refresh"), icons.Refresh, theme.IconSmall, a.pal.Text, "刷新文件树").Disabled(tab.tree.loading).Clicked() {
			a.collapseFileNode(tab.tree)
			a.loadFileChildren(tab.tree)
		}
		if a.iconButton(c, icons.Folder, theme.IconSmall, a.pal.Text, "在访达打开面板目录").Clicked() {
			c.Services().OpenURL(localDirectoryURL(tab.root))
		}
	})
	ui.Scroll(c.Key("workspace-file-tree")).Scrollbars(false).FillWidth().Grow(1).MinHeight(0).Padding(theme.Space2).Children(func() {
		if tab.tree.loading {
			ui.Text(c, "正在读取…").FontSize(theme.FontBody).TextColor(a.pal.Muted)
			return
		}
		if tab.tree.loadErr != nil {
			ui.Text(c, "读取失败："+tab.tree.loadErr.Error()).Label("工作面板目录错误").FontSize(theme.FontBody).TextColor(a.pal.Danger).Wrap()
			return
		}
		if len(tab.tree.children) == 0 {
			ui.Text(c, "此目录为空").FontSize(theme.FontBody).TextColor(a.pal.Muted).Wrap()
			return
		}
		for i := range tab.tree.children {
			a.fileTreeRow(c, &tab.tree.children[i], 0, "", func(path string) { a.openDockPreview(d, path) }, nil)
		}
	})
}

// The plus action opens a real start tab, matching the reference workspace.
// Neutral cards use shared feedback, press and native focus; no disabled tools.
func (a *App) conversationDockStart(c *ui.Context) {
	w, _ := c.Size()
	pad := theme.Space5
	if w < theme.NarrowViewportWidth {
		pad = theme.Space3
	}
	ui.Scroll(c.Key("workspace-start-scroll")).Scrollbars(false).Fill().Children(func() {
		ui.Column(c).FillWidth().Padding(pad).Gap(theme.Space3).Children(func() {
			if a.dockOwner != nil && a.dockOwner.CanSideQuestions() {
				if a.settingsAction(c, "dock-new-side", "侧边问答", settingsNeutral, false).Label("新建侧边问答标签").FillWidth().Clicked() {
					a.openConversationDock(a.dockOwner, "side")
				}
			}
			if d := a.currentDock(); d != nil {
				shells := d.shells
				names := make([]string, len(shells))
				for i, shell := range shells {
					names[i] = shell.name
				}
				a.settingsSelect(c.Key("workspace-shell"), "新终端 Shell", &d.shell, names, 0, theme.SettingsSegmentHeight, false)
			}
			for _, item := range []struct {
				kind, title, subtitle string
				icon                  *ui.SVG
			}{
				{"browser", "浏览器", "浏览网页，与当前会话共享标签", icons.Globe},
				{"vault", "文档库", "查看与编辑当前活跃 Obsidian 文档库", icons.FileText},
				{"files", "工作区文件", "浏览会话工作区的文件", icons.Folder},
				{"terminal", "新建终端", "在会话工作区运行命令", icons.Terminal},
			} {
				b := ui.ButtonBase(c.Key(item.kind)).FillWidth().Padding(theme.Space4).Gap(theme.Space3).AlignItems(ui.Center).Radius(theme.RadiusCard).Border(theme.ChatGlassBorder, a.pal.Hairline).Label(item.title)
				listRowFeedback(c, b, a.pal, false)
				b.Children(func() {
					ui.Icon(c, item.icon).Size(theme.IconNav, theme.IconNav).TextColor(a.pal.Muted).Shrink(0)
					ui.Column(c).Grow(1).MinWidth(0).Gap(theme.Space1).Children(func() {
						ui.Text(c, item.title).FontSize(theme.FontTitle).TextColor(a.pal.Text).Wrap()
						ui.Text(c, item.subtitle).FontSize(theme.FontSecondary).TextColor(a.pal.Muted).Wrap()
					})
				})
				if b.Clicked() {
					a.openConversationDock(a.dockOwner, item.kind)
				}
			}
		})
	})
}

type workspaceShell struct{ name, path string }

func workspaceShells() []workspaceShell {
	choices := []workspaceShell{{name: "默认 Shell"}}
	names := []string{"zsh", "bash", "sh", "fish"}
	if runtime.GOOS == "windows" {
		names = []string{"pwsh", "powershell", "cmd"}
	}
	for _, name := range names {
		if path, err := exec.LookPath(name); err == nil {
			choices = append(choices, workspaceShell{name: name, path: path})
		}
	}
	return choices
}
