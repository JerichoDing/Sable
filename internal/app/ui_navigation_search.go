package app

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"sable/internal/business"
	"sable/internal/chat"
	"sable/internal/icons"
)

// Search uses only the loaded team roster and existing routes. The callbacks
// retain no UI element, and never create a Bot/group until its form is saved.
func (a *App) navigationSearchItems(ch *chat.Chat, query string) []chat.NavigationSearchItem {
	if strings.TrimSpace(query) == "" {
		a.resetFileSearch()
	}
	index := business.SearchCoordinator[chat.NavigationSearchItem]{Index: business.NewDirectoryIndex(query)}
	for _, root := range a.projectRoots {
		name := a.projectName(root)
		index.Add("项目", name, chat.NavigationSearchItem{ID: "project:" + root, Section: "项目", Title: name, Subtitle: root, Icon: icons.Folder, Run: func() { a.openProject(root) }}, root)
	}
	a.addProjectSessionSearchItems(&index)
	a.addNavigationItems(ch, &index)
	items := index.Results(0)
	if ch != nil && ch.IsTeam() {
		items = append(items, ch.SidebarSessionMatches(query)...)
	}
	return append(items, a.searchFileItems(query)...)
}

// sidebarSuggestions keeps recent sessions first, then the loaded identities,
// commands and pages. The history palette supplies its own paginated sessions.
func (a *App) sidebarSuggestions(query string) []chat.NavigationSearchItem {
	var sessions []chat.NavigationSearchItem
	if a.chat != nil {
		sessions = a.chat.SidebarSessionMatches(query)
		sessions = sessions[:min(len(sessions), 6)]
	}
	projectIndex := business.SearchCoordinator[chat.NavigationSearchItem]{Index: business.NewDirectoryIndex(query)}
	a.addProjectSessionSearchItems(&projectIndex)
	sessions = append(sessions, projectIndex.Results(0)...)
	sessions = sessions[:min(len(sessions), 6)]
	const maxSuggestions = 10
	index := business.SearchCoordinator[chat.NavigationSearchItem]{Index: business.NewDirectoryIndex(query)}
	a.addNavigationItems(a.chat, &index)
	for _, route := range a.allRouteItems() {
		index.Add("页面", route.label, chat.NavigationSearchItem{ID: "nav:" + route.id, Section: "页面", Title: route.label, Icon: route.icon, Run: func() { a.navigate(route.id) }})
	}
	routes := index.Results(0)
	files := a.searchFileItems(query)
	// Keep matching identities reachable even when many conversations and
	// files match the same name; the full search retains all results.
	fileLimit := min(3, maxSuggestions-len(sessions)-min(2, len(routes)))
	var leading []chat.NavigationSearchItem
	var suggestions, more []chat.NavigationSearchItem
	for _, f := range files {
		if strings.HasPrefix(f.ID, "file:") && strings.EqualFold(f.Title, strings.TrimSpace(query)) {
			leading = append(leading, f)
		} else if strings.HasPrefix(f.ID, "more-files:") {
			more = append(more, f)
		} else {
			suggestions = append(suggestions, f)
		}
	}
	results := append(leading[:min(len(leading), fileLimit)], sessions...)
	results = append(results, suggestions[:min(len(suggestions), max(0, fileLimit-len(leading)))]...)
	results = append(results, more...)
	results = append(results, routes...)
	return results[:min(maxSuggestions, len(results))]
}

func (a *App) addProjectSessionSearchItems(index *business.SearchCoordinator[chat.NavigationSearchItem]) {
	if a.sessionManager == nil || a.teamRuntime == nil {
		return
	}
	for _, root := range a.projectRoots {
		root := root
		state := a.ensureProjectSidebar(root)
		if state == nil || !state.loaded {
			continue
		}
		for _, binding := range state.contexts {
			binding := binding
			title := a.projectContextTitle(binding, state)
			known, archived := state.known[binding.ID], state.archived[binding.ID]
			group := projectSessionGroup(root, state, binding.ID)
			if group == "" {
				group = "独立对话"
			}
			subtitle := binding.Name + " · " + group
			if known && archived {
				subtitle = "已归档 · " + subtitle
			} else if !known {
				subtitle = "归档状态未知 · " + subtitle
			}
			index.Add("对话", title, chat.NavigationSearchItem{
				ID: "project-session:" + binding.Team + ":" + binding.ID, Section: "对话", Title: title,
				Subtitle: subtitle, Icon: icons.Folder, SessionID: binding.SessionID,
				Archived: known && archived, Pinned: known && state.pinned[binding.ID], Disabled: a.teamUI.busy,
				Run: func() { a.openSidebarProjectContext(binding, root, state.actor, archived, known) },
			}, binding.Name, group)
		}
	}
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
			visibility := ""
			if b.Hidden {
				visibility = "已隐藏"
			}
			index.AddLazy("Bot", b.Name, func() chat.NavigationSearchItem {
				look := teamLook(b)
				state, status := teamBotActivity(b, signals)
				if u.busy {
					status += " · 团队处理中"
				}
				subtitle := role + " · " + status
				if visibility != "" {
					subtitle = visibility + " · " + subtitle
				}
				return chat.NavigationSearchItem{ID: "bot:" + b.Team + ":" + b.ID, AvatarID: b.Team + "\x00" + b.ID, Section: "Bot", Title: b.Name, Subtitle: subtitle, Look: &look, State: state, Disabled: u.busy, Run: func() { a.openTeamBotFromDirectory(b) }}
			}, role, visibility)
		}
	}
	for _, g := range u.groups {
		visibility := ""
		if g.Hidden {
			visibility = "已归档"
		}
		index.AddLazy("群聊", g.Name, func() chat.NavigationSearchItem {
			subtitle := fmt.Sprintf("%d 位成员", len(g.Members))
			if visibility != "" {
				subtitle = visibility + " · " + subtitle
			}
			if u.busy {
				subtitle += " · 团队处理中"
			}
			return chat.NavigationSearchItem{ID: "group:" + g.Team + ":" + g.ID, Section: "群聊", Title: g.Name, Subtitle: subtitle, Icon: icons.Users, Disabled: u.busy, Run: func() { a.openTeamGroup(g) }}
		}, "群聊", visibility)
	}
	add := func(id, title string, icon *ui.SVG, run func()) {
		index.Add("操作", title, chat.NavigationSearchItem{ID: "command:" + id, Section: "操作", Title: title, Icon: icon, Run: run})
	}
	if ch != nil {
		add("new", "新会话", icons.Plus, func() {
			a.newIndependentSession()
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
