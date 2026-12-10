package app

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	bizcomponents "sable/internal/business/components"
	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/team"
	"sable/internal/theme"
	"sable/internal/whale"
)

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
	if a.settingsOpen || a.nav != id {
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
func (a *App) sidebarDisclosure(c *ui.Context, key, title string, collapsed *bool, addLabel string, onAdd func(), extra ...func(*ui.Context) ui.Element) bool {
	p := a.pal
	surface := ui.Row(c.Key("sec-"+key)).FillWidth().AlignItems(ui.Center).Margin(theme.SidebarPad, theme.SpaceHalf, theme.Space1, theme.Space1).Shrink(0)
	surface.Children(func() {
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
		b.Children(func() {
			ui.Text(c, title).FontSize(theme.SidebarSectionFont).FontWeight(theme.WeightLabel).TextColor(p.Muted).Grow(1).SingleLine().Ellipsis("…")
			chev := ui.Icon(c.Key("chev"), icons.ChevronRight).Size(theme.IconXS, theme.IconXS).TextColor(p.Muted).Shrink(0)
			angle := float32(90)
			if *collapsed {
				angle = 0
			}
			chev.Rotate(angle)
		})
		var actions []ui.Element
		for _, render := range extra {
			actions = append(actions, render(c))
		}
		if onAdd != nil {
			plus := a.rowIconButton(c.Key("add"), icons.Plus, theme.CompactGlyph, theme.SidebarSectionHeight, addLabel)
			actions = append(actions, plus)
			if plus.Clicked() {
				onAdd()
			}
		}
		if !surface.Hovered() && !b.FocusVisible() && !a.sidebarDisplayOpen {
			for _, action := range actions {
				if !action.FocusVisible() {
					action.Opacity(0)
				}
			}
		}
		components.StyleActionRow(c, surface, false, b, actions...)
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
	hasSessions := a.chat != nil && a.chat.HasPinnedSessions()
	var pinnedProjects []struct {
		root  string
		state *projectSidebarState
	}
	for _, root := range a.projectRoots {
		state := a.ensureProjectSidebar(root)
		if state == nil || !state.loaded {
			continue
		}
		for _, binding := range state.contexts {
			if state.known[binding.ID] && state.pinned[binding.ID] && !state.archived[binding.ID] {
				pinnedProjects = append(pinnedProjects, struct {
					root  string
					state *projectSidebarState
				}{root, state})
				break
			}
		}
	}
	if len(pinnedBots) == 0 && len(pinnedGroups) == 0 && !hasSessions && len(pinnedProjects) == 0 {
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
	if hasSessions {
		var revealID string
		if strings.HasPrefix(a.sidebarReveal, "session:") {
			revealID = strings.TrimPrefix(a.sidebarReveal, "session:")
		}
		a.chat.SidebarPinnedSessions(c.Key("pinned-sessions"), revealID)
	}
	for _, item := range pinnedProjects {
		a.sidebarProjectBotRows(c.Key("pinned-project-"+item.root), item.root, item.state, true, nil)
	}
}

func (a *App) sidebarBotsSection(c *ui.Context) {
	if a.chat == nil && a.projectRoot == "" && len(a.teamUI.bots) == 0 {
		return
	}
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
		addFn = func() {
			a.navigate("team")
			a.bootstrapChiefTeam()
		}
	} else if u.actor != "" && !u.busy {
		addFn = func() {
			a.navigate("team")
			a.newTeamBot(false)
		}
	}
	if len(visible) == 0 && addFn == nil {
		return
	}
	header := ui.Row(c.Key("sec-bots")).FillWidth().AlignItems(ui.Center).Margin(theme.SidebarPad, theme.SpaceHalf, theme.Space1, theme.Space1)
	header.Children(func() {
		ui.Text(c, "团队 Bot").FontSize(theme.SidebarSectionFont).FontWeight(theme.WeightLabel).TextColor(a.pal.Muted).Grow(1)
		if addFn != nil {
			add := a.iconButton(c.Key("add"), icons.Plus, theme.CompactGlyph, a.pal.Muted, addLabel).Size(theme.SidebarSectionHeight, theme.SidebarSectionHeight).Radius(theme.RadiusSmall)
			if !header.Hovered() && !add.FocusVisible() {
				add.Opacity(0)
			}
			if add.Clicked() {
				addFn()
			}
		}
	})
	if len(visible) == 0 {
		hint := "暂无可见 Bot，创建 Bot"
		if addLabel == "初始化 Chief 团队" {
			hint = "一键创建 Chief 团队"
		}
		b := ui.ButtonBase(c.Key("bot-empty-action")).FillWidth().Height(theme.ControlHeightSearch).PaddingX(theme.SidebarNavPadX).Gap(theme.Space2).Radius(theme.RadiusInput).
			AlignItems(ui.Center).Justify(ui.Start).Label(hint)
		listRowFeedback(c, b, a.pal, false)
		b.Children(func() {
			ui.Icon(c, iconPlus).Size(theme.IconSmall, theme.IconSmall).TextColor(a.pal.AccentInk).Shrink(0)
			ui.Text(c, hint).FontSize(theme.SidebarSwitcherFont).TextColor(a.pal.Muted).SingleLine().Ellipsis("…")
		})
		if b.Clicked() {
			addFn()
		}
		return
	}
	signals := a.teamBotSignals()
	bySection := make(map[string][]team.Bot)
	knownSections := make(map[string]bool, len(u.sections))
	for _, sec := range u.sections {
		knownSections[sec.ID] = true
	}
	for _, b := range visible {
		section := b.SectionID
		if !knownSections[section] {
			section = ""
		}
		bySection[section] = append(bySection[section], b)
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
	a.sidebarBotItem(c, key, b, signals)
}

func (a *App) sidebarBotItem(c *ui.Context, key string, b team.Bot, signals map[teamBotKey]teamBotSignals) {
	p := a.pal
	teamID, botID := "", ""
	if a.chat != nil {
		teamID, botID = a.chat.TeamIdentity()
	}
	state, status := teamBotActivity(b, signals)
	selected := !a.settingsOpen && a.chat != nil && a.nav == "chat" && teamID == b.Team && botID == b.ID && a.chat.IsPersonalBotConversation()
	running := state == whale.Working || state == whale.Thinking || state == whale.Searching || state == whale.Sending
	row := ui.ButtonBase(c.Key(key)).Height(theme.ControlHeightNav).PaddingX(theme.Space2).Gap(theme.MenuItemGap).Radius(theme.RadiusInput).
		AlignItems(ui.Center).Justify(ui.Start).FocusRing(false).
		Label("Bot " + b.Name).Description(status).Tooltip(b.Name + " · " + status).Checked(selected).Disabled(a.teamUI.busy)
	row.FillWidth()
	if a.sidebarReveal == "bot:"+b.Team+":"+b.ID && !strings.HasPrefix(key, "pin-") {
		row.ScrollIntoView()
	}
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
		a.openTeamBot(b)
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
	selected := !a.settingsOpen && a.nav == "team" && u.groupOpen == g.ID && u.capabilityBot == "" && u.automationBot == ""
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
	if a.sidebarReveal == "group:"+g.Team+":"+g.ID && !strings.HasPrefix(key, "pin-") {
		row.ScrollIntoView()
	}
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
	section := "独立对话"
	if len(a.projectRoots) == 0 {
		section = "最近对话"
	}
	if !a.sidebarDisclosure(c, "conversations", section, &a.sessionsCollapsed, "", nil, a.sidebarSessionDisplayButton) {
		return
	}
	var revealID string
	if strings.HasPrefix(a.sidebarReveal, "session:") {
		revealID = strings.TrimPrefix(a.sidebarReveal, "session:")
	}
	if len(a.projectRoots) == 0 {
		a.chat.SidebarFilteredSessions(c.Key("workspace-sessions"), revealID, normalizeSidebarSessionStatus(a.sidebarSessionStatus))
	} else {
		filter := normalizeSidebarSessionStatus(a.sidebarSessionStatus)
		visible, pinned := a.sidebarProjectBotPresence("", filter)
		a.chat.SidebarProjectSessionsWithOther(c.Key("workspace-sessions"), "", revealID, filter, visible, pinned)
		a.sidebarGroupedProjectBotSessions(c, "")
	}
}

func (a *App) sidebarProjectsSection(c *ui.Context) {
	if a.chat == nil {
		return
	}
	if a.projectCollapsed == nil {
		a.projectCollapsed = make(map[string]bool)
		for _, root := range a.projectRoots {
			a.projectCollapsed[root] = true
		}
	}
	group := a.chat.ActiveSessionGroup()
	selection := a.chat.SessionID() + "\x00" + group
	if selection != a.projectSelectionKey {
		a.projectSelectionKey = selection
		if group != "" {
			a.projectCollapsed[group] = false
		}
	}
	header := ui.Row(c.Key("sec-projects")).FillWidth().AlignItems(ui.Center).Padding(theme.Space2, theme.Space1, theme.Space1, theme.Space1)
	header.Children(func() {
		ui.Text(c, "项目").FontSize(theme.SidebarSectionFont).FontWeight(theme.WeightLabel).TextColor(a.pal.Muted).Grow(1)
		add := a.iconButton(c.Key("project-add"), icons.Plus, theme.IconSmall, a.pal.Muted, "添加项目文件夹").
			Size(theme.SidebarSectionHeight, theme.SidebarSectionHeight).Disabled(a.workspacePicking)
		if !header.Hovered() && !add.FocusVisible() {
			add.Opacity(0)
		}
		if add.Clicked() {
			a.beginProjectCreate(nil)
		}
	})
	if len(a.projectRoots) == 0 {
		ui.Text(c, "暂无项目").FontSize(theme.FontCaption).TextColor(a.pal.Muted).PaddingX(theme.Space2)
	}
	var revealID string
	if strings.HasPrefix(a.sidebarReveal, "session:") {
		revealID = strings.TrimPrefix(a.sidebarReveal, "session:")
	}
	for _, root := range a.projectRoots {
		root := root
		name := a.projectName(root)
		if name == "." || name == string(filepath.Separator) {
			name = root
		}
		collapsed := a.projectCollapsed[root]
		surface := ui.Row(c.Key("project-" + root)).FillWidth().AlignItems(ui.Center)
		surface.Children(func() {
			chevron := icons.ChevronRight
			toggleLabel := "展开项目 " + root
			if !collapsed {
				chevron = icons.ChevronDown
				toggleLabel = "收起项目 " + root
			}
			selected := !a.settingsOpen && (root == group && a.nav == "chat" || a.nav == "project" && a.projectDetailRoot == root)
			row := ui.ButtonBase(c.Key("project-select")).Grow(1).Basis(0).MinWidth(0).Height(theme.ControlHeightPill).
				PaddingX(theme.Space2).Gap(theme.Space2).Radius(theme.RadiusInput).AlignItems(ui.Center).Justify(ui.Start).
				Label("项目 " + root).Tooltip(root).Checked(selected)
			row.Children(func() {
				ui.Icon(c, icons.Folder).Size(theme.IconSmall, theme.IconSmall).Shrink(0).TextColor(a.pal.Muted)
				ui.Text(c, name).Grow(1).MinWidth(0).FontSize(theme.FontSecondary).TextColor(a.pal.Text).SingleLine().Ellipsis("…")
			})
			if row.Clicked() {
				a.openProject(root)
			}
			toggle := ui.ButtonBase(c.Key("project-toggle")).Size(theme.ControlHeightPill, theme.ControlHeightPill).
				Shrink(0).Center().Role(ui.RoleDisclosure).Expanded(!collapsed).Label(toggleLabel)
			toggle.Children(func() { ui.Icon(c, chevron).Size(theme.IconXS, theme.IconXS).TextColor(a.pal.Muted) })
			if !surface.Hovered() && !row.FocusVisible() && !toggle.FocusVisible() {
				toggle.Opacity(0)
			}
			components.StyleActionRow(c, surface, selected, row, toggle)
			if toggle.Clicked() {
				a.projectCollapsed[root] = !collapsed
			}
		})
		if !collapsed {
			ui.Column(c.Key("project-sessions-"+root)).AlignSelf(ui.Stretch).MinWidth(0).Margin(0, 0, 0, theme.Space3).
				Padding(0, 0, 0, theme.Space2).BorderWidth(0, 0, 0, theme.BorderHairline).BorderColor(a.pal.Hairline).Children(func() {
				state := a.ensureProjectSidebar(root)
				filter := normalizeSidebarSessionStatus(a.sidebarSessionStatus)
				other := state != nil && (!state.loaded || state.err != "" || (filter == "archived" && (state.loading || state.statusErr != "")))
				visible, pinned := a.sidebarProjectBotPresence(root, filter)
				a.chat.SidebarProjectSessionsWithOther(c, root, revealID, filter, other || visible, pinned)
				a.sidebarProjectBotSessions(c, root)
			})
		}
	}
}

func isConversationRoute(id string) bool { return id == "chat" || id == "team" }

func (a *App) sidebarToolsSection(c *ui.Context) {
	// A page opened from the rail, menu or search should reveal its selected row.
	// Only do this on arrival so the user can fold the workbench on that page.
	previous := ui.Local(c.Root(), "sidebar-tools-route", func() string { return "" })
	if *previous != a.nav {
		*previous = a.nav
		if !isConversationRoute(a.nav) {
			a.toolsExpanded = true
		}
	}
	collapsed := !a.toolsExpanded
	a.sidebarDisclosure(c, "tools", "工作台", &collapsed, "", nil)
	a.toolsExpanded = !collapsed
	if collapsed {
		return
	}
	for _, rt := range coreWorkspaceRoutes() {
		if !isConversationRoute(rt.id) {
			a.navItem(c, rt.icon, rt.id, rt.label)
		}
	}
	for _, rt := range extendedWorkspaceRoutes() {
		a.navItem(c, rt.icon, rt.id, rt.label)
	}
}
