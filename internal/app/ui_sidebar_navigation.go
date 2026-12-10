package app

import (
	"runtime"

	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"
	"sable/internal/theme"
)

type appRoute struct {
	nav         string
	teamID      string
	groupID     string
	projectRoot string
}

func (a *App) currentRoute() appRoute {
	r := appRoute{nav: a.nav, teamID: a.teamUI.teamID, groupID: a.teamUI.groupOpen}
	if a.nav == "project" {
		r.projectRoot = a.projectDetailRoot
	}
	return r
}

func (a *App) openProject(root string) {
	a.frame.overlay = false
	if root == "" {
		return
	}
	a.projectOpenEpoch++
	a.settingsOpen = false
	if a.nav != "project" || a.projectDetailRoot != root {
		a.navigation.Push(a.currentRoute())
		a.projectPage.loaded = false
	}
	a.projectDetailRoot, a.nav = root, "project"
	if a.projectCollapsed == nil {
		a.projectCollapsed = make(map[string]bool)
	}
	a.projectCollapsed[root] = false
	a.invalidate()
}

func (a *App) navigate(nav string) {
	a.frame.overlay = false
	a.projectOpenEpoch++
	a.settingsOpen = false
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
	if nav == "memory" {
		a.loadMemoryOnEntry()
	}
	if nav == "review" {
		a.loadReviewOnEntry()
	}
}

func (a *App) applyRoute(r appRoute) {
	a.projectOpenEpoch++
	if r.nav == "project" {
		a.projectDetailRoot, a.nav = r.projectRoot, "project"
		return
	}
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
	if r.nav == "memory" {
		a.loadMemoryOnEntry()
	}
	if r.nav == "review" {
		a.loadReviewOnEntry()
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
	if a.nav == "chat" && a.workspacePromptTitle() == "" {
		return
	}
	top := topBar(c)
	if runtime.GOOS == "darwin" {
		top += topEdgePad
	}
	edge := ui.Box(c.Key("top-edge")).Absolute().Top(0).Left(0).Right(0).Height(top).DragWindow().
		Material(glass.ScrollEdge{Hard: true, Background: a.pal.Bg})
	edge.Opacity(edgeShown(c, edge, a.underTop || edge.Hovered()))
	if a.frame.narrow {
		b := a.iconButton(c.Key("open-narrow-navigation"), iconSidebar, theme.IconMenu, a.pal.Text, "打开导航").Absolute().Right(theme.Space3).Top(theme.Space1)
		if b.Clicked() {
			a.toggleSidebar()
		}
	}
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
		{iconVault, "vault", "文档库"},
		{iconMonitor, "computer", "电脑控制"},
		{iconTerminal, "terminal", "终端"},
		{iconChannels, "channels", "渠道"},
	}
}
