// mygo-music sidebar: sourceSwitcher beside traffic lights, NSSearchField
// combobox, scrollable navigation with collapsible sections, and accountRow/menu.
package app

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	bizcomponents "sable/internal/business/components"
	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/theme"
)

const sidebarWidth = theme.SidebarWidth

// topBarHeight is the minimum height of the strip along the top of the window (mygo-music).
const topBarHeight = 40

// topEdgePad is the extra breathing room below the traffic lights on macOS (mygo-music).
const topEdgePad = 6

func topBar(c *ui.Context) float32 {
	if runtime.GOOS != "darwin" {
		return topBarHeight + topEdgePad
	}
	return max(c.TitleBar().Height, topBarHeight)
}

// sidebar renders the mygo-music 232-DIP left navigation column (or compact rail
// when the window is narrow).
func (a *App) sidebar(c *ui.Context) {
	if a.chat != nil {
		a.chat.OnNavigate = func() { a.nav, a.settingsOpen = "chat", false }
		a.chat.SidebarActive = func() bool { return a.nav == "chat" && !a.settingsOpen }
	}
	if !a.teamUI.loaded && !a.teamUI.busy && a.teamUI.err == "" && a.teamRuntime != nil {
		a.refreshTeam()
	}
	top := theme.SidebarPad
	if c.TitleBar().Left > 0 {
		top = topBar(c) + theme.Space1
	}
	if a.frameLayout.rail {
		if bar := c.TitleBar(); bar.Left > 0 && bar.Bottom > 0 {
			top = bar.Bottom + topEdgePad
		}
		ui.Column(c).Fill().Padding(top, theme.Space2, theme.Space3, theme.Space2).
			AlignItems(ui.Center).Gap(theme.Space1).DragWindow().Children(func() {
			a.sidebarRail(c)
		})
		return
	}
	ui.Column(c).Fill().Padding(top, theme.SidebarPad, theme.SidebarPad, theme.SidebarPad).Gap(theme.SpaceHalf).DragWindow().Children(func() {
		a.sidebarTopBar(c)
		bizcomponents.SidebarNavRow(c, bizcomponents.SidebarNavRowOptions{
			Key: "sidebar-new-session", Icon: icons.Plus, Label: "新建会话", Disabled: a.workspacePicking,
			Sound: a.clickAudioService(), OnClick: a.newIndependentSession,
		})
		a.planningQuickErrorAction(c, false)
		bizcomponents.SidebarNavRow(c, bizcomponents.SidebarNavRowOptions{Key: "sidebar-automations", Icon: icons.Clock, Label: "自动化", Selected: a.settingsOpen && a.settingsTab == "schedules", Sound: a.clickAudioService(), OnClick: func() { a.openSettingsTo("schedules") }})
		bizcomponents.SidebarNavRow(c, bizcomponents.SidebarNavRowOptions{
			Key: "sidebar-connectors", Icon: icons.Plug, Label: "连接器",
			Selected: a.settingsOpen && a.settingsTab == "connectors", Sound: a.clickAudioService(),
			OnClick: func() { a.openSettingsTo("connectors") },
		})
		a.searchField(c)
		a.sidebarMore(c)
		ui.Column(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
			ui.Scroll(c.Key("bot-list")).Scrollbars(false).FillWidth().MaxHeightPercent(theme.SidebarBotsMaxPercent).
				Gap(theme.SpaceHalf).Children(func() {
				a.sidebarPinnedSection(c)
				a.sidebarBotsSection(c)
			})
			ui.Scroll(c.Key("nav")).Scrollbars(false).TrackScroll(&a.navScroll).FillWidth().Grow(1).MinHeight(0).
				Gap(theme.SpaceHalf).Children(func() {
				a.sidebarConversationsSection(c)
				a.sidebarProjectsSection(c)
				a.sidebarGroupsSection(c)
				a.sidebarToolsSection(c)
			})
		})

		a.sidebarReveal = ""
		a.accountRow(c)
	})
	if a.chat != nil {
		a.chat.SidebarOverlays(c)
	}
}

func (a *App) sidebarMore(c *ui.Context) {
	anchor := bizcomponents.SidebarNavRow(c, bizcomponents.SidebarNavRowOptions{
		Key: "sidebar-more", Icon: icons.Dots, Label: "更多", Sound: a.clickAudioService(),
		OnClick: func() { a.sidebarMoreOpen = !a.sidebarMoreOpen },
	}).Role(ui.RolePopUpButton).Expanded(a.sidebarMoreOpen)
	components.Popover(c, anchor, &a.sidebarMoreOpen, components.PopoverOptions{Key: "sidebar-more-menu", Width: theme.SidebarWidth, Label: "更多页面"}, func(panel ui.Element) {
		panel.AttachTo(anchor, ui.AnchorBottomStart, ui.AnchorTopStart).Role(ui.RoleMenu).FocusGroup(ui.Vertical)
		for _, item := range []routeItem{{iconUsers, "team", "团队"}, {iconPlan, "planning", "规划"}, {iconMemory, "memory", "记忆"}} {
			item := item
			row := components.MenuItem(c, components.MenuItemOptions{Key: "more-" + item.id, Icon: item.icon, Label: item.label, OnClick: func() {
				a.sidebarMoreOpen = false
				a.navigate(item.id)
			}})
			if item.id == "team" {
				row.AutoFocus()
			}
		}
	})
}

func (a *App) workspaceDisplayName() string {
	if a.projectRoot == "" {
		return "未选文件夹"
	}
	base := a.projectName(strings.TrimSpace(a.projectRoot))
	if base == "" || base == "." || base == string(filepath.Separator) {
		base = "Sable"
	}
	for _, t := range a.teamUI.teams {
		if t.ID == a.teamUI.teamID && strings.TrimSpace(t.Name) != "" {
			return base + " · " + t.Name
		}
	}
	return base
}

// sidebarTopBar places mygo-music's sourceSwitcher beside the window buttons and
// a quick route-menu button ("工作区工具") on the trailing side.
func (a *App) sidebarTopBar(c *ui.Context) {
	planning := func() {
		button := a.iconButton(c.Key("sidebar-planning"), iconPlan, theme.IconSmall, a.pal.Muted, "规划").
			Size(theme.ControlHeightSegmented, theme.ControlHeightSegmented).Checked(a.navSelected("planning"))
		if button.Clicked() {
			a.navigate("planning")
		}
		a.planningQuickCapturePopover(c, button, "sidebar")
	}
	if left := c.TitleBar().Left; left > 0 {
		a.sourceSwitcher(c)
		ui.Box(c.Key("planning-top")).Absolute().Top((topBar(c) - theme.ControlHeightSegmented) / 2).Right(theme.Space2 + theme.ControlHeightSegmented).Children(planning)
		tools := a.iconButton(c.Key("workspace-tools-top"), iconHome, theme.IconSmall, a.pal.Muted, "工作区工具").
			Size(theme.ControlHeightSegmented, theme.ControlHeightSegmented).Absolute().Top((topBar(c) - theme.ControlHeightSegmented) / 2).Right(10)
		if tools.Clicked() {
			a.workspaceMenu = !a.workspaceMenu
		}
		a.workspaceRoutePopover(c, tools)
		return
	}
	ui.Row(c).FillWidth().Shrink(0).AlignItems(ui.Center).Margin(0, 0, theme.SpaceHalf, 0).Children(func() {
		a.sourceSwitcher(c)
		ui.Spacer(c)
		planning()
		tools := a.iconButton(c.Key("workspace-tools-top"), iconHome, theme.IconSmall, a.pal.Muted, "工作区工具").Size(theme.ControlHeightSegmented, theme.ControlHeightSegmented)
		if tools.Clicked() {
			a.workspaceMenu = !a.workspaceMenu
		}
		a.workspaceRoutePopover(c, tools)
	})
}

// sourceSwitcher sits beside the macOS window buttons (or atop the sidebar elsewhere)
// and switches workspaces or teams in an AppKit popover (mygo-music).
func (a *App) sourceSwitcher(c *ui.Context) {
	p := a.pal
	const height = theme.SidebarSwitcherHeight
	chosen := "ws:" + a.projectRoot
	sel := ui.SelectBase(c.Key("source-switcher"), &chosen)
	sideW := a.frameLayout.sidebar
	if sideW <= 0 {
		sideW = sidebarWidth
	}
	b := sel.Trigger.Height(height).PaddingX(theme.SidebarSwitcherInset).Gap(theme.Space1).Radius(theme.MenuItemRadius).AlignItems(ui.Center).
		FocusRing(false).Label("切换工作区")
	if left := c.TitleBar().Left; left > 0 {
		b.Absolute().Top((topBar(c) - height) / 2).Left(left + theme.Space3).MaxWidth(max(theme.ControlHeightSegmented, sideW-left-theme.Space3-2*theme.ControlHeightSegmented-theme.Space4))
	} else {
		b.Margin(0, 0, 0, -7).MaxWidth(max(72, sideW-56-theme.ControlHeightSegmented))
	}
	color := p.Muted
	bg := ui.Transparent
	if b.Pressed() || sel.Open() {
		bg = p.Press
		color = p.Text
	} else if b.Hovered() || b.FocusVisible() {
		bg = p.Hover
		color = p.Text
	}
	b.Background(components.ColorFade(c, b, "src-bg", bg))
	if b.FocusVisible() {
		b.Border(theme.BorderHairline, p.FocusRing)
	}
	b.Children(func() {
		ui.Text(c, a.workspaceDisplayName()).FontSize(theme.SidebarSwitcherFont).FontWeight(theme.WeightLabel).TextColor(color).SingleLine().Shrink(1).MinWidth(0).Ellipsis("…")
		ui.Icon(c, icons.UpDown).Size(theme.SidebarSwitcherChevron, theme.SidebarSwitcherChevron).TextColor(p.Muted).Shrink(0)
	})
	sel.Popup(func(panel ui.Element) {
		popoverSurface(c, panel).Margin(6, 0, 0, 0).MinWidth(200).MaxWidth(sideW + 64).Label("切换工作区或团队")
		option := func(val, label string, active bool) {
			item := sel.Item(val).Label(label).Height(theme.ControlHeightMenuItem).PaddingX(theme.Space2).Gap(theme.Space2).Radius(theme.MenuItemRadius).AlignItems(ui.Center)
			if item.Highlighted() {
				item.Background(p.Press)
			}
			item.Children(func() {
				check := ui.Icon(c, iconCheck).Size(theme.IconSmall, theme.IconSmall).TextColor(p.AccentInk).Shrink(0)
				if !active {
					check.Opacity(0)
				}
				ui.Text(c, label).FontSize(theme.FontSecondary).TextColor(p.Text).SingleLine().Shrink(1).MinWidth(0).Ellipsis("…")
			})
		}
		roots := a.projectRoots
		if len(roots) == 0 && a.projectRoot != "" {
			roots = []string{a.projectRoot}
		}
		if len(roots) > 0 {
			components.MenuSection(c, "项目工作区")
			for _, root := range roots {
				name := a.projectName(root)
				if name == "" || name == "." {
					name = root
				}
				option("ws:"+root, name, root == a.projectRoot)
			}
		}
		option("action:pick-ws", "选择工作区文件夹…", false)
		if len(a.teamUI.teams) > 0 {
			components.MenuDivider(c)
			components.MenuSection(c, "团队")
			for _, t := range a.teamUI.teams {
				option("team:"+t.ID, t.Name, t.ID == a.teamUI.teamID)
			}
		} else if a.teamRuntime != nil && a.teamUI.loaded && !a.teamUI.busy && a.teamUI.err == "" {
			components.MenuDivider(c)
			option("action:bootstrap-chief", "一键初始化 Chief 团队", false)
		}
	})
	if b.Changed() {
		switch {
		case chosen == "action:pick-ws":
			a.chooseWorkspaceDirectoryAndSwitch()
		case chosen == "action:bootstrap-chief":
			a.bootstrapChiefTeam()
		case strings.HasPrefix(chosen, "ws:"):
			if err := a.switchWorkspace(strings.TrimPrefix(chosen, "ws:")); err != nil {
				a.showActionError(fmt.Errorf("切换项目文件夹失败：%w", err))
			}
		case strings.HasPrefix(chosen, "team:"):
			tid := strings.TrimPrefix(chosen, "team:")
			if !a.teamUI.busy && tid != a.teamUI.teamID {
				a.openTeamHub()
				a.teamReadJob(tid, nil, func() { a.teamUI.selected = "" })
			}
		}
	}
}

func (a *App) chooseWorkspaceDirectoryAndSwitch() {
	if a.workspacePicking {
		return
	}
	a.workspacePicking = true
	pick := a.workspacePicker
	if pick == nil {
		pick = mygo.Dialog.Open
	}
	opts := a.workspaceDialogOptions()
	a.launchWorkspaceIO(func() func() {
		paths, err := pick(opts)
		var selected string
		if err == nil && len(paths) > 0 {
			selected = paths[0]
			_, err = projectDirectory(selected)
			if err == nil && protectedProjectDirectory(selected) {
				err = errors.New(protectedProjectMessage)
			}
		}
		return func() {
			a.workspacePicking = false
			if err != nil {
				a.showActionError(fmt.Errorf("选择项目文件夹失败：%w", err))
			} else if selected != "" {
				route := a.nav
				resumePage := a.workspacePromptTitle() != "" && route != "chat"
				if err := a.switchWorkspace(selected); err != nil {
					a.showActionError(fmt.Errorf("切换项目文件夹失败：%w", err))
				} else if resumePage {
					a.navigate(route)
				}
			}
			a.invalidate()
		}
	})
}
