package app

import (
	"github.com/egoist/mygo/ui"

	"sable/internal/assets"
	"sable/internal/business"
	"sable/internal/components"
	"sable/internal/theme"
)

type frameState struct {
	width           float32
	rail            bool
	dragging        bool
	overlay, narrow bool
	sidebarPriority bool
}

type frameLayout struct {
	sidebar      float32
	rail         bool
	inlinePanel  bool
	panelWidth   float32
	panelLimit   float32
	contentWidth float32
}

// sidebarLayoutVersion invalidates saved sidebar widths when the width budget
// changes: widths saved under an older, looser range reset to the new default.
const sidebarLayoutVersion = 2

// savedSidebarWidth returns the persisted width only if it was saved under the
// current layout version.
func savedSidebarWidth(width float32, version int) float32 {
	if version < sidebarLayoutVersion {
		return sidebarPreference(0)
	}
	return sidebarPreference(width)
}

func frameMetrics() business.FrameMetrics {
	return business.FrameMetrics{
		SidebarWidth: theme.SidebarWidth, SidebarMinWidth: theme.SidebarMinWidth, SidebarMaxWidth: theme.SidebarMaxWidth,
		SidebarRailWidth: theme.SidebarRailWidth, SidebarResizeWidth: theme.SidebarResizeWidth, ChatMinWidth: theme.ChatMinWidth,
		WorkspacePanelMinWidth: theme.WorkspacePanelMinWidth, BorderHairline: theme.BorderHairline,
	}
}

func sidebarPreference(width float32) float32 { return frameMetrics().SidebarPreference(width) }

func frameFromBudget(cfg business.FrameBudgetInput) frameLayout {
	b := business.ResolveFrameBudget(cfg)
	return frameLayout{sidebar: b.Sidebar, rail: b.Rail, inlinePanel: b.InlinePanel,
		panelWidth: b.PanelWidth, panelLimit: b.PanelLimit, contentWidth: b.ContentWidth}
}

func resolveFrame(width, preferred float32, rail bool, panel float32) frameLayout {
	return frameFromBudget(business.FrameBudgetInput{Metrics: frameMetrics(), Width: width, PreferredSidebar: preferred, Rail: rail, PanelWidth: panel})
}

// Only the shell touches chat/dock state; sizing and precedence are pure decisions.
func (a *App) resolveWindowFrame(width float32) frameLayout {
	cfg := business.FrameBudgetInput{Metrics: frameMetrics(), Width: width, PreferredSidebar: a.frame.width, Rail: a.frame.rail, SidebarPriority: a.frame.sidebarPriority}
	if a.nav == "chat" && !a.split && a.chat != nil && a.chat.PanelOpen() {
		a.chat.SetDetailWidthLimit(cfg.Metrics.PanelRoom(width))
		cfg.PanelWidth = a.chat.PanelWidth() + cfg.Metrics.BorderHairline
	}
	if d := a.currentDock(); a.nav == "chat" && d != nil && !d.full {
		cfg.PanelWidth, cfg.WorkspacePanel = d.width, true
	}
	a.frame.narrow = width <= theme.NavigationOverlayBreakpoint
	if a.frame.narrow {
		cfg.Rail = true
		cfg.Metrics.SidebarRailWidth = 0
	} else {
		a.frame.overlay = false
	}
	layout := frameFromBudget(cfg)
	if layout.panelWidth == 0 {
		a.frame.sidebarPriority = false
	}
	return layout
}

func (a *App) sidebarResize(c *ui.Context) {
	grip := ui.Box(c.Key("sidebar-resize")).Width(theme.SidebarResizeWidth).Shrink(0).FillHeight().
		Focusable().Label("调整侧栏宽度").Cursor(ui.CursorResizeEW)
	delta, _, held := grip.Dragged()
	if grip.Shortcut(0, ui.KeyLeft) {
		delta -= theme.Space2
	}
	if grip.Shortcut(0, ui.KeyRight) {
		delta += theme.Space2
	}
	if delta != 0 {
		a.frame.width = sidebarPreference(sidebarPreference(a.frame.width) + delta)
	}
	if (delta != 0 && !held) || (a.frame.dragging && !held) {
		a.saveFramePreference()
	}
	a.frame.dragging = held
	if grip.Hovered() || held || grip.FocusVisible() {
		col := a.pal.Accent
		if grip.FocusVisible() && !held {
			col = a.pal.FocusRing
		}
		grip.Draw(func(p *ui.Painter, r ui.Rect) {
			r.X += (r.W - 1) / 2
			r.W = 1
			p.Fill(r, col, 0)
		})
	}
}

// workspaceTools is used in compact rail mode and route tests to jump to any page
// via an AppKit popover (mygo-music popoverSurface).
func (a *App) workspaceTools(c *ui.Context) {
	var btn ui.Element
	if a.frameLayout.rail {
		// 与展开侧栏右上角的「工作区工具」同一图标，轨上不再另起一套图形。
		btn = a.sidebarAction(c, iconHome, "工作区工具")
	} else {
		btn = ui.ButtonBase(c.Key("workspace-brand")).Height(theme.ControlHeightPill).
			Label("工作区工具").Tooltip("工作区工具").Grow(1).MinWidth(0).PaddingX(theme.Space1).
			Radius(theme.RadiusInput).Gap(theme.Space2).AlignItems(ui.Center).Justify(ui.Start)
		listRowFeedback(c, btn, a.pal, a.workspaceMenu)
		btn.Children(func() {
			assets.Vortex(c.Key("sidebar-brand-vortex"), assets.VortexOptions{
				Size:  theme.IconNav,
				State: a.vortexState(),
			})
			ui.Text(c, "Sable").FontSize(theme.SidebarBrandFont).FontWeight(theme.WeightLabel).TextColor(a.pal.Text).SingleLine().Ellipsis("…").MinWidth(0)
		})
	}
	if btn.Clicked() {

		if a.frame.narrow && a.frameLayout.rail {
			a.frame.overlay = true
		} else {
			a.workspaceMenu = !a.workspaceMenu
		}
	}
	a.workspaceRoutePopover(c, btn)
}

// The rail and both title-bar layouts mount exactly the same menu on their own trigger.
func (a *App) workspaceRoutePopover(c *ui.Context, anchor ui.Element) {
	if anchor.Shortcut(0, ui.KeyDown) {
		a.workspaceMenu = true
	}
	anchor.Role(ui.RolePopUpButton).Expanded(a.workspaceMenu)
	ui.PopoverBase(c.Key("workspace-menu"), anchor, &a.workspaceMenu, func(panel ui.Element) {
		popoverSurface(c, panel).Width(theme.SidebarWidth).Role(ui.RoleMenu).FocusGroup(ui.Vertical)
		_, h := c.Size()
		ui.Scroll(c.Key("workspace-routes")).Scrollbars(false).FillWidth().MaxHeight(h - 2*theme.Space4).Gap(theme.StackDividerGap).Children(func() {
			a.workspaceRoutes(c)
		})
		if panel.OverlayShortcut(0, ui.KeyEscape) {
			a.workspaceMenu = false
		}
		// Selection or Escape may unmount the focused row. Outside presses are
		// handled later by PopoverBase and must keep their own destination.
		if !a.workspaceMenu && panel.FocusWithin() {
			anchor.Focus()
		}
	})
}

func coreWorkspaceRoutes() []routeItem {
	return []routeItem{
		{iconChat, "chat", "会话"}, {iconUsers, "team", "团队"}, {iconFiles, "files", "文件"},
		{iconPlan, "planning", "规划"}, {iconVault, "vault", "文档库"}, {iconMemory, "memory", "记忆"}, {iconReview, "review", "回顾"},
	}
}

func extendedWorkspaceRoutes() []routeItem {
	return []routeItem{
		{iconTerminal, "terminal", "终端"}, {iconMonitor, "computer", "电脑控制"},
		{iconAgent, "agent", "Agent"}, {iconChannels, "channels", "渠道"},
	}
}

func (a *App) workspaceRoutes(c *ui.Context) {
	section := func(title string, items []routeItem) {
		components.MenuSection(c, title)
		for _, item := range items {
			row := a.navItem(c, item.icon, item.id, item.label).Role(ui.RoleMenuItemRadio)
			if a.workspaceMenu && item.id == "chat" {
				row.AutoFocus()
			}
			if row.Clicked() {
				a.workspaceMenu = false
			}
		}
	}
	section("核心工作区", coreWorkspaceRoutes())
	components.MenuDivider(c)
	section("扩展工具台", extendedWorkspaceRoutes())
}

// The rail owns the restore action whenever it is visible. At narrow widths
// only the chat header is available to open the navigation drawer.
func (a *App) chatSidebarToggleLabel() string {
	if a.frame.narrow {
		return "展开侧栏"
	}
	if a.frameLayout.rail {
		return ""
	}
	return "收起侧栏"
}

// sidebarRail is the collapsed sidebar: a single 56-DIP column whose groups
// mirror the expanded sidebar top to bottom — workspace tools, search/new,
// the six primary routes (same icons, same selected tint as NavRow), Bot
// identities, sessions, then status/tasks/archive/settings. Every control is a
// 36-DIP square with RadiusControl so the column reads as one system.
func (a *App) sidebarRail(c *ui.Context) {
	components.IconButton(c, components.IconButtonOptions{
		Key: "rail-expand", Icon: iconSidebar, Label: "展开侧栏",
		Size: theme.SidebarRailRow, IconSize: theme.IconNav, Sound: a.clickAudioService(), OnClick: a.toggleSidebar,
	})
	// Short windows keep the restore button and account actions in reach.
	ui.Scroll(c.Key("rail-tools")).Scrollbars(false).FillWidth().MinHeight(0).Shrink(1).Children(func() {
		ui.Column(c).FillWidth().AlignItems(ui.Center).Gap(theme.Space1).Children(func() {
			a.workspaceTools(c)
			if a.chat != nil {
				a.chat.NavigationRailActions(c)
			}
			a.railDivider(c)
			for _, r := range coreWorkspaceRoutes() {
				r := r
				anchor := components.IconButton(c, components.IconButtonOptions{
					Key: "rail-nav-" + r.id, Icon: r.icon, Label: r.label,
					Size: theme.SidebarRailRow, IconSize: theme.IconNav,
					Selected: a.navSelected(r.id), Sound: a.clickAudioService(), SoundEvent: components.EventPage,
					OnClick: func() { a.navigate(r.id) },
				})
				if r.id == "planning" {
					a.planningQuickCapturePopover(c, anchor, "sidebar")
					a.planningQuickErrorAction(c, true)
				}
			}
		})
	})
	if len(a.teamUI.bots) > 0 {
		a.railDivider(c)
		a.teamIdentityRail(c)
	}
	a.railDivider(c)
	if a.chat != nil {
		ui.Box(c).FillWidth().Grow(1).MinHeight(theme.SidebarRailRow).Children(func() { a.chat.NavigationRail(c.Key("rail-sessions")) })
	} else {
		ui.Box(c).Grow(1)
	}
	a.statusRow(c)
}

func (a *App) railDivider(c *ui.Context) {
	ui.Box(c).Width(theme.SidebarRailRow-theme.Space2).Height(theme.BorderHairline).Shrink(0).
		Margin(theme.SpaceHalf, 0).Background(a.pal.Hairline)
}

func (a *App) saveFramePreference() {
	if a.settingsStore == nil {
		return
	}
	s, err := a.settingsStore.Load()
	if err != nil {
		a.appearanceError = "读取设置失败：" + err.Error()
		return
	}
	s.SidebarWidth, s.SidebarRail = sidebarPreference(a.frame.width), a.frame.rail
	s.SidebarLayout = sidebarLayoutVersion
	if err := a.settingsStore.Save(s); err != nil {
		a.appearanceError = "保存侧栏设置失败：" + err.Error()
	}
}

// At compact widths the full navigation floats over the content and is
// dismissed by selection, Escape, or clicking its backdrop.
func (a *App) navigationOverlay(c *ui.Context) {
	if !a.frame.narrow || !a.frame.overlay {
		return
	}
	beforeRoute, beforeView := a.currentRoute(), a.chat
	ui.DialogBase(c.Key("narrow-navigation"), &a.frame.overlay, func(back, panel ui.Element) {
		back.Background(a.pal.SettingsScrim).AlignItems(ui.Start)
		panel.Width(theme.SidebarWidth).FillHeight().Background(a.pal.Sidebar).Label("导航菜单")
		prior := a.frameLayout
		a.frameLayout.sidebar = theme.SidebarWidth
		a.frameLayout.rail = false
		a.sidebar(c)
		a.frameLayout = prior
	})
	if a.currentRoute() != beforeRoute || beforeView != a.chat || a.settingsOpen || a.projectCreate != nil {
		a.frame.overlay = false
	}
}
