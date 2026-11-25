// mygo-music sidebar: sourceSwitcher beside traffic lights, NSSearchField
// combobox, scrollable navigation with collapsible sections, and accountRow/menu.
package app

import (
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/assets"
	bizcomponents "mygo-pilot/internal/business/components"
	"mygo-pilot/internal/chat"
	"mygo-pilot/internal/components"
	"mygo-pilot/internal/icons"
	"mygo-pilot/internal/services/settings"
	"mygo-pilot/internal/team"
	"mygo-pilot/internal/theme"
	"mygo-pilot/internal/whale"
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

type appRoute struct {
	nav     string
	teamID  string
	groupID string
}

func (a *App) currentRoute() appRoute {
	return appRoute{nav: a.nav, teamID: a.teamUI.teamID, groupID: a.teamUI.groupOpen}
}

func (a *App) navigate(nav string) {
	cur := a.currentRoute()
	next := appRoute{nav: nav, teamID: a.teamUI.teamID}
	if nav == "team" {
		next.groupID = a.teamUI.groupOpen
	}
	if cur != next {
		a.navigation.Push(cur)
	}
	if nav == "team" {
		a.openTeamHub()
	} else if nav == "chat" {
		a.showOrdinaryChat()
	} else {
		a.nav = nav
	}
	if nav == "computer" {
		a.refreshComputer()
	}
}

func (a *App) applyRoute(r appRoute) {
	if r.teamID != "" && r.teamID != a.teamUI.teamID {
		a.teamReadJob(r.teamID, nil, nil)
	}
	if r.nav == "team" {
		if r.groupID != "" {
			a.showTeamGroup(r.groupID)
			a.refreshTeamAfterRun()
		} else {
			a.openTeamHub()
		}
		return
	}
	if r.nav == "chat" {
		a.nav = "chat"
		return
	}
	a.nav = r.nav
	if r.nav == "computer" {
		a.refreshComputer()
	}
}

func (a *App) back() {
	if a.settingsOpen {
		a.settingsOpen = false
		return
	}
	if prev, ok := a.navigation.Back(a.currentRoute()); ok {
		a.applyRoute(prev)
	}
}

func (a *App) goForward() {
	if next, ok := a.navigation.Forward(a.currentRoute()); ok {
		a.applyRoute(next)
	}
}

// pageTop floats a macOS 26 hard glass.ScrollEdge strip over non-chat pages and
// holds the Back/Forward buttons when there is navigation history (mygo-music).
func (a *App) pageTop(c *ui.Context) {
	if a.nav == "chat" {
		return
	}
	top := topBar(c)
	if runtime.GOOS == "darwin" {
		top += topEdgePad
	}
	edge := ui.Box(c.Key("top-edge")).Absolute().Top(0).Left(0).Right(0).Height(top).DragWindow().
		Material(glass.ScrollEdge{Hard: true, Background: a.pal.Bg})
	edge.Opacity(edgeShown(c, edge, a.underTop || edge.Hovered()))
	if a.navigation.Len() > 0 || a.navigation.CanForward() {
		ui.Row(c.Key("top-history")).Absolute().Top(0).Left(theme.Space5).Height(topBar(c)).AlignItems(ui.Center).Gap(theme.SpaceHalf).Children(func() {
			back := a.iconButton(c.Key("route-back"), iconBack, theme.IconNav, a.pal.Muted, "后退").Disabled(a.navigation.Len() == 0)
			if a.navigation.Len() == 0 {
				back.Opacity(0.35)
			}
			if back.Clicked() {
				a.back()
			}
			if a.navigation.CanForward() && a.iconButton(c.Key("route-forward"), iconForward, theme.IconNav, a.pal.Muted, "前进").Clicked() {
				a.goForward()
			}
		})
	}
}

// sidebar renders the mygo-music 232-DIP left navigation column (or compact rail
// when the window is narrow).
func (a *App) sidebar(c *ui.Context) {
	if a.chat != nil {
		a.chat.OnNavigate = func() { a.nav = "chat" }
	}
	if !a.teamUI.loaded && !a.teamUI.busy && a.teamUI.err == "" && a.teamRuntime != nil {
		a.refreshTeam()
	}
	top := theme.SidebarPad
	if c.TitleBar().Left > 0 {
		top = topBar(c) + theme.Space1
	}
	if a.frameLayout.rail {
		ui.Column(c).Fill().Padding(top, theme.Space2, theme.Space3, theme.Space2).
			AlignItems(ui.Center).Gap(theme.Space1).DragWindow().Children(func() {
			a.sidebarRail(c)
		})
		return
	}
	ui.Column(c).Fill().Padding(top, theme.SidebarPad, theme.SidebarPad, theme.SidebarPad).Gap(theme.Space1).DragWindow().Children(func() {
		a.sidebarTopBar(c)
		a.searchField(c)

		ui.Scroll(c.Key("nav")).TrackScroll(&a.navScroll).Grow(1).MinHeight(0).
			Margin(0, -theme.MenuPadding).Padding(0, theme.MenuPadding).Gap(theme.SpaceHalf).Children(func() {
			for _, rt := range coreWorkspaceRoutes() {
				a.navItem(c, rt.icon, rt.id, rt.label)
			}

			a.sidebarPinnedSection(c)
			a.sidebarBotsSection(c)
			a.sidebarGroupsSection(c)
			a.sidebarConversationsSection(c)
			a.sidebarToolsSection(c)
		})

		a.accountRow(c)
	})
	if a.chat != nil {
		a.chat.SidebarOverlays(c)
	}
}

func (a *App) workspaceDisplayName() string {
	base := filepath.Base(strings.TrimSpace(a.projectRoot))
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
	if left := c.TitleBar().Left; left > 0 {
		a.sourceSwitcher(c)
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
		b.Absolute().Top((topBar(c) - height) / 2).Left(left + theme.Space3).MaxWidth(max(72, sideW-left-44))
	} else {
		b.Margin(0, 0, 0, -7).MaxWidth(max(96, sideW-56))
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
		popoverSurface(c, panel, -theme.Space1).Margin(6, 0, 0, 0).MinWidth(200).MaxWidth(sideW + 64).Label("切换工作区或团队")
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
				name := filepath.Base(root)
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
			_ = a.switchWorkspace(strings.TrimPrefix(chosen, "ws:"))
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
		return func() {
			a.workspacePicking = false
			if err == nil && len(paths) > 0 {
				_ = a.switchWorkspace(paths[0])
			}
			a.invalidate()
		}
	})
}

const searchHistoryLimit = 12

func (a *App) rememberSearch(q string) {
	if !a.searchHistory.Remember(q, searchHistoryLimit) {
		return
	}
	a.saveSearchHistory()
}

func (a *App) clearSearchHistory() {
	if len(a.searchHistory) == 0 {
		return
	}
	a.searchHistory = nil
	a.saveSearchHistory()
}

// Persist snapshots in order. Edits during a write are coalesced on the UI
// thread, so an older search cannot reappear on disk after "clear".
func (a *App) saveSearchHistory() {
	t, ok := a.searchSave.Start("search-history")
	if !ok {
		return
	}
	snapshot := slices.Clone(a.searchHistory)
	a.launchWorkspaceIO(func() func() {
		err := a.persistSettings(func(s *settings.Settings) { s.SearchHistory = snapshot })
		return func() {
			if !a.searchSave.Finish(t) {
				return
			}
			if !slices.Equal(a.searchHistory, snapshot) {
				a.saveSearchHistory()
			} else if err != nil {
				a.appearanceError = err.Error()
				a.invalidate()
			}
		}
	})
}

// searchField is the Beautiful UI inset search combobox atop the sidebar:
// 32 DIP tall, radius 9, 2.5px AccentTint focus halo, clear button, Kbd hint,
// Recent Searches when empty, and live Bot/Group/Session/Route suggestions while typing.
func (a *App) searchField(c *ui.Context) {
	p := a.pal
	focused := c.Focused(a.sidebarSearchBox)
	field := ui.Row(c.Key("sidebar-search-field")).Height(theme.ControlHeightSearch).Radius(theme.SidebarSearchFieldRadius).
		PaddingX(theme.SidebarNavPadX).Gap(theme.SidebarSwitcherInset).AlignItems(ui.Center).Margin(0, 0, theme.SidebarNavPadX, 0)
	if focused {
		field.Background(p.Card).Shadow(0, 0, 0, 2.5, p.AccentTint).Border(theme.BorderHairline, p.FocusRing)
	} else if field.Hovered() {
		field.Background(p.Field).Border(theme.BorderHairline, p.LineStrong)
	} else {
		field.Background(p.Field).Border(theme.BorderHairline, p.Hairline)
	}
	sideW := a.frameLayout.sidebar
	if sideW <= 0 {
		sideW = sidebarWidth
	}
	field.Children(func() {
		clearable := a.sidebarQuery != ""
		ui.Icon(c, iconSearch).Size(theme.IconSmall, theme.IconSmall).TextColor(p.Muted).Shrink(0)
		cb := ui.ComboboxBase(c.Key("sidebar-search"), &a.sidebarQuery)
		in := cb.Input.Bind(&a.sidebarSearchBox).Grow(1).MinWidth(0).
			Placeholder("搜索会话、Bot、群聊…").FontSize(theme.FontSecondary).Label("搜索会话")
		protectIMEEscape(in)
		if clearable {
			x := ui.ButtonBase(c.Key("clear-sidebar-search")).Size(theme.IdentityBadgeHeight, theme.IdentityBadgeHeight).Center().Shrink(0).
				Radius(theme.RadiusPill).KeepFocus().FocusRing(false).Label("清除搜索").Tooltip("清除搜索")
			fill := p.Faint
			if x.Hovered() || x.Pressed() || x.FocusVisible() {
				fill = p.Muted
			}
			if x.FocusVisible() {
				x.Border(theme.BorderHairline, p.FocusRing)
			}
			x.Children(func() {
				ui.Box(c).Size(theme.IconSmall, theme.IconSmall).Radius(theme.RadiusPill).Center().Background(fill).Children(func() {
					ui.Icon(c, iconClose).Size(theme.Space2, theme.Space2).TextColor(p.Bg)
				})
			})
			if x.Clicked() {
				cb.SetOpen(false)
				a.sidebarQuery = ""
			}
		} else if !focused {
			components.Kbd(c, "⌘F")
		}
		q := strings.TrimSpace(a.sidebarQuery)
		if q == "" && len(a.searchHistory) == 0 {
			cb.SetOpen(false)
		}
		var matches []chat.NavigationSearchItem
		if q != "" {
			matches = a.sidebarSuggestions(q)
		}
		cb.Popup(func(panel ui.Element) {
			panel.AttachTo(field, ui.AnchorBottomStart, ui.AnchorTopStart).
				Margin(6, 0, 0, 0).MaxWidth(sideW + 80)
			popoverSurface(c, panel, -theme.Space1)
			if w := field.Bounds().W; w > 0 {
				panel.MinWidth(w)
			}
			header := func(label string) {
				ui.Text(c, label).FontSize(theme.SidebarChipFont).FontWeight(theme.WeightLabel).TextColor(p.Muted).SingleLine().Padding(theme.Space1, theme.Space2, theme.SpaceHalf, theme.Space2)
			}
			option := func(key, label, sub string, weight int) {
				row := cb.Item(key).Height(theme.ControlHeightRow).PaddingX(theme.Space2).Gap(theme.Space1 + theme.SpaceHalf).Radius(theme.RadiusSmall).AlignItems(ui.Center).Label(label)
				if row.Highlighted() {
					row.Background(p.Press)
				}
				row.Children(func() {
					ui.Text(c, label).FontSize(theme.FontSecondary).FontWeight(weight).TextColor(p.Text).SingleLine().Shrink(1).MinWidth(0).Ellipsis("…")
					if sub != "" {
						ui.Text(c, sub).FontSize(theme.SidebarSectionFont).TextColor(p.Muted).SingleLine().Shrink(1).MinWidth(0).Ellipsis("…")
					}
				})
			}
			if q == "" {
				panel.Label("最近搜索")
				header("最近搜索")
				for _, h := range a.searchHistory {
					option("history:"+h, h, "", theme.WeightRegular)
				}
				ui.Box(c).Height(theme.BorderHairline).Margin(theme.Space1, theme.Space2).Background(p.PopoverEdge)
				option("clear", "清除最近搜索", "", theme.WeightRegular)
				return
			}
			panel.Label("搜索建议")
			option("deep:"+q, fmt.Sprintf("搜索全部消息 “%s”", q), "全文检索", theme.WeightMedium)
			if len(matches) > 0 {
				ui.Box(c).Height(theme.BorderHairline).Margin(theme.Space1, theme.Space2).Background(p.PopoverEdge)
				section := ""
				for _, item := range matches {
					if item.Section != "" && item.Section != section {
						section = item.Section
						header(section)
					}
					option("match:"+item.ID, item.Title, item.Subtitle, theme.WeightRegular)
				}
			}
		})
		if key, ok := cb.Chosen(); ok {
			cb.SetOpen(false)
			switch {
			case key == "clear":
				a.clearSearchHistory()
			case strings.HasPrefix(key, "history:"):
				h := strings.TrimPrefix(key, "history:")
				a.sidebarQuery = h
				a.rememberSearch(h)
				if a.chat != nil {
					a.chat.OpenNavigationSearch(h)
				}
			case strings.HasPrefix(key, "deep:"):
				a.rememberSearch(q)
				a.sidebarQuery = ""
				if a.chat != nil {
					a.chat.OpenNavigationSearch(q)
				}
			case strings.HasPrefix(key, "match:"):
				targetID := strings.TrimPrefix(key, "match:")
				a.rememberSearch(q)
				a.sidebarQuery = ""
				for _, item := range matches {
					if item.ID == targetID && item.Run != nil {
						item.Run()
						break
					}
				}
			}
		} else if in.Submitted() && q != "" {
			cb.SetOpen(false)
			a.rememberSearch(q)
			if len(matches) > 0 && matches[0].Run != nil {
				a.sidebarQuery = ""
				matches[0].Run()
			} else if a.chat != nil {
				a.sidebarQuery = ""
				a.chat.OpenNavigationSearch(q)
			}
		}
	})
}

// navItem delegates to Beautiful UI's Sidebar Nav row (smooth hover highlight,
// accent active bar, keyboard focus indicator, and click sound).
func (a *App) navItem(c *ui.Context, icon *ui.SVG, id, label string) ui.Element {
	selected := a.navSelected(id)
	return bizcomponents.SidebarNavRow(c, bizcomponents.SidebarNavRowOptions{
		Key:           "nav-" + id,
		Icon:          icon,
		Label:         label,
		Selected:      selected,
		SelectedLabel: "nav-selected-" + id,
		Sound:         a.clickAudioService(),
		OnClick:       func() { a.navigate(id) },
	})
}

// navSelected is shared by the expanded NavRow and the rail icon buttons so both
// layouts always highlight the same route.
func (a *App) navSelected(id string) bool {
	if a.nav != id {
		return false
	}
	if id == "chat" && a.chat != nil && a.chat.IsTeam() {
		return false
	}
	if id == "team" && a.teamUI.groupOpen != "" {
		return false
	}
	return true
}

// sidebarDisclosure draws a collapsible section header with chevron and optional + action button.
func (a *App) sidebarDisclosure(c *ui.Context, key, title string, collapsed *bool, addLabel string, onAdd func()) bool {
	p := a.pal
	ui.Row(c.Key("sec-"+key)).FillWidth().AlignItems(ui.Center).Margin(theme.SidebarPad, theme.SpaceHalf, theme.Space1, theme.Space1).Shrink(0).Children(func() {
		b := ui.ButtonBase(c.Key("toggle")).Grow(1).Height(theme.SidebarSectionHeight).PaddingX(theme.Space1).Gap(theme.MenuPadding).Radius(theme.RadiusSmall).
			AlignItems(ui.Center).Justify(ui.Start).Role(ui.RoleDisclosure).Label("分区 " + title)
		if b.Clicked() {
			*collapsed = !*collapsed
			if *collapsed {
				components.EmitAudio(a.clickAudioService(), components.EventRelease)
			} else {
				components.EmitAudio(a.clickAudioService(), components.EventPress)
			}
		}
		b.Expanded(!*collapsed)
		dbg := ui.Transparent
		if b.Pressed() {
			dbg = p.Press
		} else if b.Hovered() || b.FocusVisible() {
			dbg = p.Hover
		}
		b.Background(components.ColorFade(c, b, "disc-bg", dbg))
		b.Children(func() {
			ui.Text(c, title).FontSize(theme.SidebarSectionFont).FontWeight(theme.WeightLabel).TextColor(p.Muted).Grow(1).SingleLine().Ellipsis("…")
			chev := ui.Icon(c.Key("chev"), icons.ChevronRight).Size(theme.IconXS, theme.IconXS).TextColor(p.Muted).Shrink(0)
			angle := float32(90)
			if *collapsed {
				angle = 0
			}
			chev.Rotate(components.Rotation(c, chev, "disc-chev", angle))
		})
		if onAdd != nil {
			plus := a.iconButton(c.Key("add"), icons.Plus, theme.CompactGlyph, p.Muted, addLabel).Size(theme.SidebarSectionHeight, theme.SidebarSectionHeight).Radius(theme.RadiusSmall)
			if plus.Clicked() {
				onAdd()
			}
		}
	})
	return !*collapsed
}

func (a *App) sidebarPinnedSection(c *ui.Context) {
	u := &a.teamUI
	var pinnedBots []team.Bot
	for _, b := range u.bots {
		if b.Pinned && !b.Hidden {
			pinnedBots = append(pinnedBots, b)
		}
	}
	var pinnedGroups []team.Group
	for _, g := range u.groups {
		if g.Pinned && !g.Hidden && g.Team == u.teamID {
			pinnedGroups = append(pinnedGroups, g)
		}
	}
	if len(pinnedBots) == 0 && len(pinnedGroups) == 0 {
		return
	}
	if !a.sidebarDisclosure(c, "pinned", "置顶", &a.pinnedCollapsed, "", nil) {
		return
	}
	signals := a.teamBotSignals()
	for _, b := range pinnedBots {
		a.sidebarBotRow(c, "pin-bot-"+b.ID, b, signals)
	}
	for _, g := range pinnedGroups {
		a.sidebarGroupRow(c, "pin-grp-"+g.ID, g)
	}
}

func (a *App) sidebarBotsSection(c *ui.Context) {
	u := &a.teamUI
	var visible []team.Bot
	for _, b := range u.bots {
		if !b.Hidden {
			visible = append(visible, b)
		}
	}
	addLabel := "创建 Bot"
	var addFn func()
	if u.loaded && !u.busy && u.err == "" && len(u.teams) == 0 && a.teamRuntime != nil {
		addLabel = "初始化 Chief 团队"
		addFn = a.bootstrapChiefTeam
	} else if u.actor != "" && !u.busy {
		addFn = func() {
			a.navigate("team")
			a.newTeamBot(false)
		}
	}
	if len(visible) == 0 && addFn == nil {
		return
	}
	if !a.sidebarDisclosure(c, "bots", "团队 Bot", &a.botsCollapsed, addLabel, addFn) {
		return
	}
	if len(visible) == 0 {
		b := ui.ButtonBase(c.Key("bootstrap-chief-hint")).FillWidth().Height(theme.ControlHeightSearch).PaddingX(theme.SidebarNavPadX).Gap(theme.Space2).Radius(theme.RadiusInput).
			AlignItems(ui.Center).Justify(ui.Start).Label("一键创建 Chief 团队")
		listRowFeedback(c, b, a.pal, false)
		b.Children(func() {
			ui.Icon(c, iconPlus).Size(theme.IconSmall, theme.IconSmall).TextColor(a.pal.AccentInk).Shrink(0)
			ui.Text(c, "一键创建 Chief 团队").FontSize(theme.SidebarSwitcherFont).TextColor(a.pal.Muted).SingleLine().Ellipsis("…")
		})
		if b.Clicked() {
			a.bootstrapChiefTeam()
		}
		return
	}
	signals := a.teamBotSignals()
	bySection := make(map[string][]team.Bot)
	for _, b := range visible {
		bySection[b.SectionID] = append(bySection[b.SectionID], b)
	}
	for _, b := range bySection[""] {
		a.sidebarBotRow(c, "bot-"+b.ID, b, signals)
	}
	for _, sec := range u.sections {
		items := bySection[sec.ID]
		if len(items) == 0 {
			continue
		}
		ui.Text(c, sec.Name).FontSize(theme.SidebarChipFont).FontWeight(theme.WeightLabel).TextColor(a.pal.Muted).Padding(6, 10, 2, 10).SingleLine()
		for _, b := range items {
			a.sidebarBotRow(c, "sec-bot-"+b.ID, b, signals)
		}
	}
}

func (a *App) sidebarBotRow(c *ui.Context, key string, b team.Bot, signals map[teamBotKey]teamBotSignals) {
	p := a.pal
	teamID, botID := "", ""
	if a.chat != nil {
		teamID, botID = a.chat.TeamIdentity()
	}
	state, status := teamBotActivity(b, signals)
	selected := a.chat != nil && a.nav == "chat" && teamID == b.Team && botID == b.ID && a.chat.TeamGroupID() == ""
	running := state == whale.Working || state == whale.Thinking || state == whale.Searching || state == whale.Sending
	row := ui.ButtonBase(c.Key(key)).FillWidth().Height(theme.ControlHeightNav).PaddingX(theme.Space2).Gap(theme.MenuItemGap).Radius(theme.RadiusInput).
		AlignItems(ui.Center).Justify(ui.Start).FocusRing(false).
		Label("Bot " + b.Name).Description(status).Tooltip(b.Name + " · " + status).Checked(selected).Disabled(a.teamUI.busy)
	if selected {
		row.Background(p.Press)
	} else {
		rbg := ui.Transparent
		if !a.teamUI.busy && row.Pressed() {
			rbg = p.Press
		} else if !a.teamUI.busy && (row.Hovered() || row.FocusVisible()) {
			rbg = p.Hover
		}
		row.Background(components.ColorFade(c, row, "bot-bg", rbg))
	}
	if row.FocusVisible() {
		row.Border(theme.BorderHairline, p.FocusRing)
	}
	row.Children(func() {
		ui.Box(c).Size(theme.SidebarBotAvatar, theme.SidebarBotAvatar).Shrink(0).Children(func() {
			whale.View(c, whale.Options{
				Look: teamLook(b), Size: theme.SidebarBotAvatar, State: state, Motion: a.botMotion,
				Live: true, Pet: !a.teamUI.busy, ID: b.Team + "\x00" + b.ID,
			})
		})
		weight := theme.WeightRegular
		if selected {
			weight = theme.WeightMedium
		}
		ui.Text(c, b.Name).FontSize(theme.FontSecondary).FontWeight(weight).TextColor(p.Text).
			Grow(1).Shrink(1).MinWidth(0).SingleLine().Ellipsis("…")
		if b.Private {
			ui.Icon(c, icons.Lock).Size(theme.IconXS, theme.IconXS).TextColor(p.Muted).Shrink(0)
		}
		if state == whale.Alert {
			ui.Text(c, status).FontSize(theme.FontCaption).TextColor(p.Danger).Shrink(0)
		} else if running {
			equalizerBars(c, true, p.Accent)
		} else if b.Role == "main" {
			ui.Text(c, "Main").FontSize(theme.SidebarRoleFont).FontWeight(theme.WeightLabel).TextColor(p.Muted).Shrink(0)
		}
	})
	botCopy := b
	row.ContextMenu(func(m *ui.Menu) {
		pinLabel := "置顶 Bot"
		if botCopy.Pinned {
			pinLabel = "取消置顶"
		}
		if m.Item(pinLabel).Disabled(a.teamUI.busy || a.teamUI.actor == "").Chosen() {
			a.toggleBotPin(botCopy)
		}
		if m.Item("Bot 详情…").Disabled(a.teamUI.busy).Chosen() {
			a.navigate("team")
			a.editTeamBot(botCopy)
		}
		if m.Item("隐藏 Bot").Disabled(a.teamUI.busy || a.teamUI.actor == "" || botCopy.Role == "main").Chosen() {
			a.toggleBotHidden(botCopy)
		}
	})
	if row.Clicked() {
		a.openTeamBotFromDirectory(b)
	}
}

func (a *App) sidebarGroupsSection(c *ui.Context) {
	u := &a.teamUI
	var groups []team.Group
	for _, g := range u.groups {
		if g.Team == u.teamID && !g.Hidden {
			groups = append(groups, g)
		}
	}
	var addFn func()
	if u.actor != "" && len(u.bots) >= 2 && !u.busy {
		addFn = a.newTeamGroup
	}
	if len(groups) == 0 && addFn == nil {
		return
	}
	if !a.sidebarDisclosure(c, "groups", "群聊", &a.groupsCollapsed, "创建群聊", addFn) {
		return
	}
	for _, g := range groups {
		a.sidebarGroupRow(c, "grp-"+g.ID, g)
	}
}

func (a *App) sidebarGroupRow(c *ui.Context, key string, g team.Group) {
	u := &a.teamUI
	p := a.pal
	selected := a.nav == "team" && u.groupOpen == g.ID && u.capabilityBot == "" && u.automationBot == ""
	if a.nav == "chat" && a.chat != nil {
		teamID, _ := a.chat.TeamIdentity()
		selected = teamID == g.Team && a.chat.TeamGroupID() == g.ID
	}
	subtitle := fmt.Sprintf("%d 位成员", len(g.Members))
	if g.ID == u.groupOpen {
		if activity := a.groupActivities(); len(activity) > 0 {
			subtitle += " · " + activity[0].label
		}
	}
	row := ui.ButtonBase(c.Key(key)).FillWidth().Height(theme.ControlHeightNav).PaddingX(theme.Space2).Gap(theme.MenuItemGap).Radius(theme.RadiusInput).
		AlignItems(ui.Center).Justify(ui.Start).FocusRing(false).
		Label("群聊 " + g.Name).Description(subtitle).Tooltip(g.Name + " · " + subtitle).Checked(selected).Disabled(u.busy)
	if selected {
		row.Background(p.Press)
	} else {
		rbg := ui.Transparent
		if !a.teamUI.busy && row.Pressed() {
			rbg = p.Press
		} else if !a.teamUI.busy && (row.Hovered() || row.FocusVisible()) {
			rbg = p.Hover
		}
		row.Background(components.ColorFade(c, row, "bot-bg", rbg))
	}
	if row.FocusVisible() {
		row.Border(theme.BorderHairline, p.FocusRing)
	}
	row.Children(func() {
		a.teamSidebarGroupAvatar(c, g)
		weight := theme.WeightRegular
		if selected {
			weight = theme.WeightMedium
		}
		ui.Text(c, g.Name).FontSize(theme.FontSecondary).FontWeight(weight).TextColor(p.Text).
			Grow(1).Shrink(1).MinWidth(0).SingleLine().Ellipsis("…")
		ui.Text(c, subtitle).FontSize(theme.SidebarChipFont).TextColor(p.Muted).Shrink(0)
	})
	grpCopy := g
	row.ContextMenu(func(m *ui.Menu) {
		pinLabel := "置顶群聊"
		if grpCopy.Pinned {
			pinLabel = "取消置顶"
		}
		if m.Item(pinLabel).Disabled(u.busy || u.actor == "").Chosen() {
			a.toggleGroupPin(grpCopy)
		}
		if m.Item("配置群聊…").Disabled(u.busy).Chosen() {
			a.navigate("team")
			u.groupDraft = grpCopy
			u.groupDraft.Members = slices.Clone(grpCopy.Members)
			u.groupMode, u.tab, u.groupOpen, u.err = "edit", 1, "", ""
		}
	})
	if row.Clicked() {
		a.openTeamGroup(g)
	}
}

func (a *App) sidebarConversationsSection(c *ui.Context) {
	if a.chat == nil {
		return
	}
	newLabel := "新会话"
	if a.chat.IsTeam() {
		newLabel = "新普通会话"
	}
	if !a.sidebarDisclosure(c, "conversations", "最近对话", &a.sessionsCollapsed, newLabel, func() {
		a.chat.NewSession()
		a.nav = "chat"
	}) {
		return
	}
	a.chat.SidebarSessions(c.Key("workspace-sessions"))
}

type routeItem struct {
	icon      *ui.SVG
	id, label string
}

func (a *App) allRouteItems() []routeItem {
	return []routeItem{
		{iconChat, "chat", "会话"},
		{iconFiles, "files", "文件"},
		{iconUsers, "team", "团队"},
		{iconAgent, "agent", "Agent"},
		{iconMemory, "memory", "记忆"},
		{iconReview, "review", "回顾"},
		{iconPlan, "planning", "规划"},
		{iconMonitor, "computer", "电脑控制"},
		{iconGlobe, "browser", "浏览器"},
		{iconTerminal, "terminal", "终端"},
		{iconChannels, "channels", "渠道"},
	}
}

func (a *App) sidebarToolsSection(c *ui.Context) {
	collapsed := !a.toolsExpanded
	a.sidebarDisclosure(c, "tools", "工作台", &collapsed, "", nil)
	a.toolsExpanded = !collapsed
	if collapsed {
		return
	}
	for _, rt := range extendedWorkspaceRoutes() {
		a.navItem(c, rt.icon, rt.id, rt.label)
	}
}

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
