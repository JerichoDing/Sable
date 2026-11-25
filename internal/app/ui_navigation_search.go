package app

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/business"
	"mygo-pilot/internal/chat"
	"mygo-pilot/internal/icons"
)

// Search uses only the loaded team roster and existing routes. The callbacks
// retain no UI element, and never create a Bot/group until its form is saved.
func (a *App) navigationSearchItems(ch *chat.Chat, query string) []chat.NavigationSearchItem {
	index := business.SearchCoordinator[chat.NavigationSearchItem]{Index: business.NewDirectoryIndex(query)}
	a.addNavigationItems(ch, &index)
	return index.Results(0)
}

// sidebarSuggestions keeps recent sessions first, then the loaded identities,
// commands and pages. The history palette supplies its own paginated sessions.
func (a *App) sidebarSuggestions(query string) []chat.NavigationSearchItem {
	var sessions []chat.NavigationSearchItem
	if a.chat != nil {
		sessions = a.chat.SidebarSessionMatches(query)
	}
	const maxSuggestions = 10
	if len(sessions) >= maxSuggestions {
		return sessions[:maxSuggestions]
	}
	index := business.SearchCoordinator[chat.NavigationSearchItem]{Index: business.NewDirectoryIndex(query)}
	a.addNavigationItems(a.chat, &index)
	for _, route := range a.allRouteItems() {
		index.Add("页面", route.label, chat.NavigationSearchItem{ID: "nav:" + route.id, Section: "页面", Title: route.label, Icon: route.icon, Run: func() { a.navigate(route.id) }})
	}
	return append(sessions, index.Results(maxSuggestions-len(sessions))...)
}

func (a *App) addNavigationItems(ch *chat.Chat, index *business.SearchCoordinator[chat.NavigationSearchItem]) {
	u := &a.teamUI
	if !u.loaded && !u.busy && u.err == "" && a.teamRuntime != nil {
		a.refreshTeam()
	}
	if a.sessionManager != nil {
		signals := a.teamBotSignals()
		for _, b := range u.bots {
			role := "Bot"
			if b.Role == "main" {
				role = "Main Bot"
			}
			index.AddLazy("Bot", b.Name, func() chat.NavigationSearchItem {
				look := teamLook(b)
				state, status := teamBotActivity(b, signals)
				if u.busy {
					status += " · 团队处理中"
				}
				return chat.NavigationSearchItem{ID: "bot:" + b.Team + ":" + b.ID, AvatarID: b.Team + "\x00" + b.ID, Section: "Bot", Title: b.Name, Subtitle: role + " · " + status, Look: &look, State: state, Disabled: u.busy, Run: func() { a.openTeamBotFromDirectory(b) }}
			}, role, b.Instructions)
		}
	}
	for _, g := range u.groups {
		index.AddLazy("群聊", g.Name, func() chat.NavigationSearchItem {
			subtitle := fmt.Sprintf("%d 位成员", len(g.Members))
			if u.busy {
				subtitle += " · 团队处理中"
			}
			return chat.NavigationSearchItem{ID: "group:" + g.Team + ":" + g.ID, Section: "群聊", Title: g.Name, Subtitle: subtitle, Icon: icons.Users, Disabled: u.busy, Run: func() { a.openTeamGroup(g) }}
		}, "群聊")
	}
	add := func(id, title string, icon *ui.SVG, run func()) {
		index.Add("操作", title, chat.NavigationSearchItem{ID: "command:" + id, Section: "操作", Title: title, Icon: icon, Run: run})
	}
	if ch != nil {
		add("new", "新会话", icons.Plus, func() {
			ch.NewSession()
			if ch.OnNavigate != nil {
				ch.OnNavigate()
			}
		})
	}
	if !u.busy && u.mode == "" && u.groupMode == "" && u.actor != "" {
		add("bot", "创建 Bot", icons.Plus, func() {
			if !a.teamUI.busy && a.teamUI.mode == "" && a.teamUI.groupMode == "" {
				a.teamUI.groupOpen = ""
				a.newTeamBot(false)
				a.nav = "team"
			}
		})
		if len(u.bots) >= 2 {
			add("group", "创建群聊", icons.Users, func() { a.newTeamGroup() })
		}
	}
	add("settings", "打开设置", icons.Gear, func() {
		if a.settingsTab == "" {
			a.settingsTab = "general"
		}
		a.settingsOpen = true
	})
}
