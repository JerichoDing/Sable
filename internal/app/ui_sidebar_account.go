package app

import (
	"fmt"
	"runtime"

	"github.com/egoist/mygo/ui"
	"sable/internal/assets"
	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/theme"
)

func (a *App) openSettingsTo(tab string) {
	if tab != "" {
		a.settingsTab = tab
	} else if a.settingsTab == "" {
		a.settingsTab = "general"
	}
	a.settingsQuery = ""
	a.settingsOpen = true
}

// accountRow sits at the foot of the sidebar (mygo-music ui_account.go):
// shows the Agent connection avatar & active workspace with an upward AppKit
// popover menu (Background Tasks, Archived Conversations, Channels, Settings…),
// plus a 1-click trailing Settings gear button.
func (a *App) accountRow(c *ui.Context) {
	p := a.pal
	a.muStatus.RLock()
	state := a.sidecarState
	a.muStatus.RUnlock()

	dotColor := p.Muted
	switch state {
	case statusOnline:
		dotColor = p.Success
	case statusFailed:
		dotColor = p.Danger
	case statusConnecting:
		dotColor = p.Warning
	}
	statusText := statusLabel(state)
	taskCount := 0
	if a.chat != nil {
		taskCount = a.chat.BackgroundTaskCount()
	}

	ui.Row(c.Key("account-footer")).FillWidth().Shrink(0).Gap(theme.Space1).AlignItems(ui.Center).
		Padding(theme.Space1, 0, 0, 0).Draw(func(pt *ui.Painter, r ui.Rect) {
		const dash, gap = float32(4), float32(4)
		for x := r.X; x < r.X+r.W; x += dash + gap {
			w := min(dash, r.X+r.W-x)
			pt.Fill(ui.Rect{X: x, Y: r.Y, W: w, H: theme.BorderHairline}, p.Hairline, 0)
		}
	}).Children(func() {
		b := ui.ButtonBase(c.Key("account")).Grow(1).MinWidth(0).Height(theme.ControlHeightAccount).
			PaddingX(theme.Space2).Gap(theme.SidebarNavPadX).Radius(theme.RadiusControl).AlignItems(ui.Center).Justify(ui.Start).
			FocusRing(false).Role(ui.RolePopUpButton).Label("Agent 状态").Tooltip(statusText).Description(statusText).Expanded(a.accountOpen)
		abg := ui.Transparent
		if b.Pressed() || a.accountOpen {
			abg = p.Press
			b.Border(theme.BorderHairline, p.LineSoft)
		} else if b.Hovered() || b.FocusVisible() {
			abg = p.Field
			b.Border(theme.BorderHairline, p.LineSoft)
		}
		b.Background(components.ColorFade(c, b, "account-bg", abg))
		if b.FocusVisible() {
			b.Border(theme.BorderHairline, p.FocusRing)
		}
		b.Children(func() {
			ui.Box(c).Size(theme.SidebarSectionHeight, theme.SidebarSectionHeight).Center().Shrink(0).Children(func() {
				assets.Vortex(c.Key("account-vortex"), assets.VortexOptions{
					Size:       theme.VortexAccountSize,
					State:      a.vortexState(),
					PulseEpoch: a.brandPulseEpoch,
				})
				ui.Box(c).Absolute().Right(0).Bottom(0).Size(theme.Space2, theme.Space2).Radius(theme.RadiusPill).
					Background(dotColor).Border(1.5, p.Sidebar)
			})
			title := statusText
			if state == statusOnline {
				title = "Sable · 已就绪"
			}
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(theme.StackDividerGap).Children(func() {
				ui.Text(c, title).FontSize(theme.FontSecondary).FontWeight(theme.WeightLabel).TextColor(p.Text).SingleLine().Ellipsis("…")
			})
			if taskCount > 0 {
				badge := fmt.Sprint(taskCount)
				if taskCount > 99 {
					badge = "99+"
				}
				ui.Box(c).MinWidth(18).Height(16).PaddingX(5).Radius(theme.RadiusPill).Background(p.Accent).Center().Shrink(0).Children(func() {
					ui.Text(c, badge).FontSize(theme.SidebarRoleFont).FontWeight(theme.WeightLabel).TextColor(p.OnAccent).SingleLine()
				})
			}
			ui.Icon(c, icons.UpDown).Size(theme.CompactGlyph, theme.CompactGlyph).TextColor(p.Muted).Shrink(0)
		})
		if b.Clicked() {
			a.triggerDockClickPulse()
			a.accountOpen = !a.accountOpen
		}
		a.accountMenu(c, b, state, taskCount)

		gear := a.iconButton(c.Key("open-settings"), iconSettings, theme.IconBody, p.Muted, "打开设置")
		if gear.Clicked() {
			a.openSettingsTo("")
		}
	})
}

func (a *App) accountMenu(c *ui.Context, row ui.Element, state connState, taskCount int) {
	ui.PopoverBase(c.Key("account-menu"), row, &a.accountOpen, func(panel ui.Element) {
		panel.AttachTo(row, ui.AnchorTopStart, ui.AnchorBottomStart).Margin(0, 0, theme.Space1+theme.SpaceHalf, 0).
			Role(ui.RoleMenu).FocusGroup(ui.Vertical).Label("账户与工具菜单")
		popoverSurface(c, panel, theme.Space1)
		if w := row.Bounds().W; w > 0 {
			panel.MinWidth(max(w+theme.ControlHeightPill, theme.SidebarMinWidth))
		} else {
			panel.MinWidth(theme.SidebarMinWidth)
		}
		shortcut := "Ctrl+,"
		if runtime.GOOS == "darwin" {
			shortcut = "⌘,"
		}
		if state == statusFailed && a.chat != nil {
			if a.menuItem(c, "menu-retry", icons.Refresh, "重新连接 Agent", "").AutoFocus().Clicked() {
				a.accountOpen = false
				a.chat.RetryConnect()
			}
		}
		if a.chat != nil {
			taskBadge := ""
			if taskCount > 0 {
				taskBadge = fmt.Sprintf("%d 项", taskCount)
			}
			if components.MenuItem(c, components.MenuItemOptions{
				Key: "menu-tasks", Icon: iconTaskList, Label: "查看后台任务", Badge: taskBadge, Sound: a.clickAudioService(),
			}).Clicked() {
				a.accountOpen = false
				a.chat.OpenBackgroundTasks()
			}
			if a.menuItem(c, "menu-archived", iconArchive, "已归档", "").Clicked() {
				a.accountOpen = false
				a.chat.OpenArchivedSessions()
			}
		}
		if a.menuItem(c, "menu-channels", iconChannels, "模型与渠道", "").Clicked() {
			a.accountOpen = false
			a.navigate("channels")
		}
		components.MenuDivider(c)
		if a.menuItem(c, "menu-settings", iconSettings, "设置…", shortcut).Clicked() {
			a.accountOpen = false
			a.openSettingsTo("")
		}
		if panel.OverlayShortcut(0, ui.KeyEscape) {
			a.accountOpen = false
		}
		if !a.accountOpen && panel.FocusWithin() {
			row.Focus()
		}
	})
}

// Rail controls used when the window is narrower than the full sidebar budget.
func (a *App) statusRow(c *ui.Context) {
	ui.Column(c).FillWidth().Shrink(0).Gap(theme.Space1).AlignItems(ui.Center).Children(func() {
		a.railDivider(c)
		a.sidebarStatusActions(c)
		a.sidebarUtilityActions(c)
	})
}

func (a *App) sidebarStatusActions(c *ui.Context) {
	a.statusButton(c)
	if a.chat == nil {
		return
	}
	count := a.chat.BackgroundTaskCount()
	tip := fmt.Sprintf("后台任务 · %d 项", count)
	b := a.sidebarControl(c, "查看后台任务").Tooltip(tip).Description(tip)
	b.Children(func() { ui.Icon(c, iconTaskList).Size(theme.IconNav, theme.IconNav).TextColor(a.pal.Muted) })
	if count > 0 {
		b.Children(func() {
			badge := fmt.Sprint(count)
			if count > 99 {
				badge = "99+"
			}
			ui.Box(c).Absolute().Right(0).Top(0).MinWidth(theme.IconSmall).PaddingX(theme.SpaceHalf).Radius(theme.RadiusPill).Background(a.pal.Accent).Center().Children(func() {
				ui.Text(c, badge).FontSize(theme.SidebarChipFont).TextColor(a.pal.OnAccent).SingleLine()
			})
		})
	}
	if b.Clicked() {
		a.chat.OpenBackgroundTasks()
	}
}

func (a *App) sidebarUtilityActions(c *ui.Context) {
	if a.chat != nil {
		if a.sidebarAction(c, iconArchive, "已归档").Clicked() {
			a.chat.OpenArchivedSessions()
		}
	}
	if a.sidebarAction(c, iconSettings, "打开设置").Clicked() {
		a.openSettingsTo("")
	}
}

func (a *App) sidebarControl(c *ui.Context, label string) ui.Element {
	b := ui.ButtonBase(c.Key(label)).Size(theme.SidebarRailRow, theme.SidebarRailRow).Shrink(0).
		Radius(theme.RadiusControl).Label(label).Tooltip(label).Center()
	listRowFeedback(c, b, a.pal, false)
	return b
}

func (a *App) sidebarAction(c *ui.Context, icon *ui.SVG, label string) ui.Element {
	b := a.sidebarControl(c, label)
	b.Children(func() { ui.Icon(c, icon).Size(theme.IconNav, theme.IconNav).TextColor(a.pal.Muted) })
	return b
}

func (a *App) statusButton(c *ui.Context) {
	p := a.pal
	a.muStatus.RLock()
	state := a.sidecarState
	a.muStatus.RUnlock()
	dotColor := p.Muted
	switch state {
	case statusConnecting:
		dotColor = p.Warning
	case statusOnline:
		dotColor = p.Success
	case statusFailed:
		dotColor = p.Danger
	}
	tip := statusLabel(state)
	b := a.sidebarControl(c, "Agent 状态").Tooltip(tip).Description(tip)
	b.Children(func() {
		ui.Box(c).Size(theme.IconNav+theme.Space1, theme.IconNav+theme.Space1).Center().Children(func() {
			assets.Vortex(c.Key("rail-status-vortex"), assets.VortexOptions{
				Size:       theme.IconNav,
				State:      a.vortexState(),
				PulseEpoch: a.brandPulseEpoch,
			})
			ui.Box(c).Absolute().Right(0).Bottom(0).Size(theme.PulseDotSize, theme.PulseDotSize).Radius(theme.RadiusPill).
				Background(dotColor).Border(1.2, p.Sidebar)
		})
	})
	if b.Clicked() {
		a.triggerDockClickPulse()
		if state == statusFailed && a.chat != nil {
			a.chat.RetryConnect()
		} else {
			a.navigate("channels")
		}
	}
}
