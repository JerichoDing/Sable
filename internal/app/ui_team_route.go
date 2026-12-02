package app

import (
	"github.com/egoist/mygo/ui"

	"sable/internal/chat"
	"sable/internal/team"
	"sable/internal/theme"
)

// teamRouteFrame is the UI-only counterpart to a browser history entry. Team
// pages used to keep a separate return pointer for each feature, which worked
// for one hop but made a chain such as chat -> Bot details -> capabilities
// ambiguous. Keep the product data in its existing owners and snapshot only
// navigation state here.
//
// The frame intentionally contains pointers to already-open Chats. It neither
// opens nor closes sessions, so restoring a route cannot revive a discarded
// session or duplicate a Run.
type teamRouteFrame struct {
	nav, teamID, capabilityBot, automationBot, groupOpen string
	tab                                                  int
	goalOpen, handoffOpen                                bool
	chat, secondary                                      *chat.Chat
	split                                                bool
	detailChat                                           *chat.Chat
	settingsOrigins                                      []*settingsRouteOrigin
	recordReturn                                         *teamRecordReturn
	runPage                                              *teamRunPage
	goalArchive, goalSource                              *teamGoalArchive

	capabilityReturnChat  *chat.Chat
	capabilityReturnFocus func()
	capabilitySaved       func(int64, team.Bot)
	capabilityTarget      team.Bot

	automationReturnChat  *chat.Chat
	automationReturnFocus func()
}

func (a *App) teamRouteSnapshot() teamRouteFrame {
	u := &a.teamUI
	var goalSource *teamGoalArchive
	if a.nav == "team" && u.goalOpen && u.goal.ID != "" && u.capabilityBot == "" && u.automationBot == "" && u.runPage == nil && u.goalArchive == nil {
		goalSource = &teamGoalArchive{team: u.teamID, group: u.groupOpen, actor: u.actor, selected: u.goal.ID, goal: u.goal, deliveries: u.goalDeliveries, loaded: true, returnFocus: "group-goal", backLabel: "返回群消息"}
	}
	return teamRouteFrame{
		nav: a.nav, teamID: u.teamID, tab: u.tab,
		capabilityBot: u.capabilityBot, automationBot: u.automationBot, groupOpen: u.groupOpen,
		goalOpen: u.goalOpen, handoffOpen: u.handoffOpen,
		chat: a.chat, secondary: a.chats[1], split: a.split,
		detailChat: u.detailChat, settingsOrigins: a.settingsOrigins.Parents(),
		recordReturn: u.recordReturn,
		runPage:      u.runPage, goalArchive: u.goalArchive, goalSource: goalSource,
		capabilityReturnChat: u.capabilityReturnChat, capabilityReturnFocus: u.capabilityReturnFocus,
		capabilitySaved: u.capabilitySaved, capabilityTarget: u.capabilityTarget,
		automationReturnChat: u.automationReturnChat, automationReturnFocus: u.automationReturnFocus,
	}
}

// pushTeamRoute must be called before changing route selectors. It deliberately
// does not snapshot drafts: those are already owned by their page maps and are
// therefore retained while the user visits a child page.
func (a *App) pushTeamRoute() {
	a.pushTeamRouteFrame(a.teamRouteSnapshot())
}

func (a *App) pushTeamRouteFrame(frame teamRouteFrame) {
	a.teamUI.routes.Push(frame)
}

func (a *App) restoreTeamRoute(frame teamRouteFrame) {
	u := &a.teamUI
	u.asyncFocus = nil
	if u.detailChat != nil && u.detailChat != frame.detailChat {
		u.detailChat.ClearDetailContent()
	}
	u.detailChat = frame.detailChat
	if u.detailChat != nil {
		a.mountTeamDetail(u.detailChat)
	}
	a.settingsOrigins.Restore(frame.settingsOrigins)
	a.nav, u.teamID, u.tab = frame.nav, frame.teamID, frame.tab
	u.capabilityBot, u.automationBot, u.groupOpen = frame.capabilityBot, frame.automationBot, frame.groupOpen
	u.goalOpen, u.handoffOpen = frame.goalOpen, frame.handoffOpen
	a.chat, a.chats[0], a.chats[1], a.split = frame.chat, frame.chat, frame.secondary, frame.split
	a.discardStaleDelegation()
	u.recordReturn = frame.recordReturn
	u.runPage, u.goalArchive = frame.runPage, frame.goalArchive
	goalChanged := u.goalArchive == nil && frame.goalSource != nil && frame.goalSource.selected != u.goal.ID
	if goalChanged {
		// A new goal must not replace the goal the user was inspecting.
		u.goalArchive = frame.goalSource
	}
	u.capabilityReturnChat, u.capabilityReturnFocus = frame.capabilityReturnChat, frame.capabilityReturnFocus
	u.capabilitySaved, u.capabilityTarget = frame.capabilitySaved, frame.capabilityTarget
	u.automationReturnChat, u.automationReturnFocus = frame.automationReturnChat, frame.automationReturnFocus
	if goalChanged {
		a.loadTeamGoalArchive(u.goalArchive, 0, nil)
	}
}

// popTeamRoute restores exactly one parent. False means the view was opened by
// a legacy caller without a navigation parent, where the caller retains its
// existing conservative fallback.
func (a *App) popTeamRoute() bool {
	u := &a.teamUI
	frame, ok := u.routes.DiscardTop()
	if !ok {
		return false
	}
	priorTeam, priorGroup := u.teamID, u.groupOpen
	a.restoreTeamRoute(frame)
	u.err = ""
	if priorTeam != u.teamID || priorGroup != u.groupOpen {
		// A route frame owns identity, not the response from a different group.
		// Reload the restored scope before displaying any of its records.
		u.groupPosts, u.groupUnresolved, u.handoffs, u.goalDeliveries = nil, nil, nil, nil
		u.groupFloor, u.groupHasOlder, u.groupOlderErr, u.groupAnchor = 0, false, "", ""
		u.groupUnresolvedOwner, u.groupRouteFocus = "", ""
		u.goal = team.Goal{}
		if priorTeam != u.teamID {
			u.bots, u.groups, u.actor, u.loaded = nil, nil, "", false
		}
		if priorTeam != u.teamID || u.groupOpen != "" {
			a.refreshTeamAfterRun()
		}
	}
	return true
}

// discardTeamRoute is for an asynchronous completion after the user has left
// its surface. Returning at that point would steal the current conversation;
// dropping the frame preserves the user's newer choice.
func (a *App) discardTeamRoute() {
	a.teamUI.routes.DiscardTop()
}

// clearTeamRouteHistory is deliberately narrower than resetTeamRoutes. Opening
// a group member's Run changes the visible conversation but must leave that
// group's composer and records available if the user returns through the
// existing group entry. An explicit Team navigation performs the full reset.
func (a *App) clearTeamRouteHistory() {
	if ch := a.teamUI.detailChat; ch != nil {
		ch.ClearDetailContent()
		a.teamUI.detailChat = nil
	}
	a.settingsOrigins.Clear()
	a.teamUI.routes.Clear()
	a.teamUI.recordReturn = nil
	a.teamUI.recordFocus = ""
	a.teamUI.asyncFocus = nil
	a.teamUI.runPage, a.teamUI.goalArchive = nil, nil
}

// A record inspection is a round trip, separate from selecting a conversation
// in the sidebar. Keep its full parent chain and bind it to that exact Chat.
type teamRecordReturn struct {
	view    *chat.Chat
	page    teamRouteFrame
	parents []teamRouteFrame
	focus   string
	label   string
}

func (a *App) teamRecordParentLabel() string {
	u := &a.teamUI
	switch {
	case u.runPage != nil:
		return "返回运行记录"
	case u.goalArchive != nil:
		return "返回历史目标"
	case u.automationBot != "":
		return "返回任务记录"
	case u.goalOpen:
		return "返回群目标"
	case u.handoffOpen:
		return "返回协作交接"
	}
	return "返回群消息"
}

func (a *App) showTeamRecordSession(view *chat.Chat, focus string) {
	if a.nav != "team" && !a.teamDetailVisible() {
		a.showExistingOrManagedSession(view)
		return
	}
	u := &a.teamUI
	label := a.teamRecordParentLabel()
	origin := &teamRecordReturn{view: view, page: a.teamRouteSnapshot(), parents: u.routes.Parents(), focus: focus, label: label}
	a.showExistingOrManagedSession(view)
	if a.nav == "chat" && (a.chat == view || a.split && a.chats[1] == view) {
		u.recordReturn = origin
	}
}

func (a *App) teamRecordReturnAction(view *chat.Chat) (string, func()) {
	origin := a.teamUI.recordReturn
	if origin == nil || origin.view != view || a.nav != "chat" || (a.chat != view && (!a.split || a.chats[1] != view)) {
		return "", nil
	}
	return origin.label, func() {
		if a.teamUI.recordReturn != origin {
			return // A callback from a previous render cannot replace a newer route.
		}
		// Restore presentation resources as well as the original split if the
		// inspected member belongs to another working directory.
		if origin.page.chat != nil {
			a.showExistingOrManagedSession(origin.page.chat)
			if a.projectRoot != origin.page.chat.ProjectRoot() {
				return
			}
		}
		a.restoreTeamRoute(origin.page)
		a.teamUI.routes.Restore(origin.parents)
		a.teamUI.recordFocus = origin.focus
		if a.sessionManager != nil {
			if a.split {
				a.sessionManager.Show(a.chat, a.chats[1])
			} else if a.chat != nil {
				a.sessionManager.Show(a.chat)
			}
		}
		a.invalidate()
	}
}

// Each page owns its offset beyond the lifetime of its rendered scroll node.
func (a *App) teamPageScroll(page string) *ui.ScrollState {
	u := &a.teamUI
	if u.pageScrolls == nil {
		u.pageScrolls = make(map[string]*ui.ScrollState)
	}
	key := u.teamID + "\x00" + u.groupOpen + "\x00" + u.capabilityBot + "\x00" + u.automationBot + "\x00" + page
	if u.pageScrolls[key] == nil {
		u.pageScrolls[key] = &ui.ScrollState{}
	}
	return u.pageScrolls[key]
}

func (a *App) teamRecordRefocus(key string, button ui.Element) {
	if a.teamUI.recordFocus == key && !a.teamUI.busy {
		button.Focus().ScrollIntoView()
		a.teamUI.recordFocus = ""
	}
}

// resetTeamRoutes is used only for an explicit top-level navigation action or
// when the user selects a conversation. Drafts remain in their page owners,
// but a later visit to Team starts at its overview instead of reviving an
// unrelated deep page with a stale parent.
func (a *App) resetTeamRoutes() {
	u := &a.teamUI
	a.suspendTeamForms()
	a.clearTeamRouteHistory()
	u.groupRouteFocus = ""
	u.capabilityBot, u.automationBot, u.groupOpen = "", "", ""
	u.goalOpen, u.handoffOpen = false, false
	u.capabilityReturnChat, u.capabilityReturnFocus, u.capabilitySaved = nil, nil, nil
	u.capabilityTarget = team.Bot{}
	u.automationReturnChat, u.automationReturnFocus = nil, nil
}

func (a *App) openTeamHub() {
	a.resetTeamRoutes()
	a.teamUI.tab = 0
	a.nav = "team"
}

// Shared subpage geometry: the header stays reachable while a long form or
// history scrolls. Actions retain kit hover/press, native focus and real busy
// disabling. Nested popovers consume Escape before this parent route does.
func (a *App) teamSubpage(c *ui.Context, key, label string, header, body func(), back func()) {
	top, inset := topBar(c)+theme.Space5, float32(pagePad)
	if a.teamDetailVisible() {
		top, inset = 0, theme.Space3
	}
	root := ui.Column(c.Key(key)).Label(label).Fill().MinHeight(0).
		Padding(top, 0, 0, 0).Gap(theme.Space3)
	root.Children(func() {
		ui.Column(c.Key("header")).FillWidth().PaddingX(inset).Gap(theme.Space2).Shrink(0).Children(header)
		scrollKey := key
		if a.teamUI.automationBot != "" && a.botAutomationPage().creating {
			scrollKey += "-editor"
		}
		ui.Scroll(c.Key("body")).Scrollbars(false).TrackScroll(a.teamPageScroll(scrollKey)).FillWidth().Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).FillWidth().Padding(0, inset, theme.Space5, inset).Gap(theme.Space3).Disabled(a.teamUI.busy).Children(body)
		})
	})
	if !a.teamUI.busy && root.OverlayShortcut(0, ui.KeyEscape) {
		back()
	}
}

// Identity gets its own row so long names cannot be squeezed between Back
// and Refresh in a narrow panel. Controls wrap independently above it.
func (a *App) teamSubpageHeader(c *ui.Context, bot team.Bot, title string, controls func()) {
	ui.Column(c).FillWidth().Gap(theme.Space2).Children(func() {
		ui.Row(c).FillWidth().Gap(theme.Space2).AlignItems(ui.Center).Wrap().Children(controls)
		ui.Row(c).FillWidth().Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
			a.teamContextAvatar(c, bot, a.teamUI.busy)
			name := bot.Name
			if name == "" {
				name = "Bot"
			}
			ui.Text(c, name+" · "+title).FontSize(theme.FontBody).TextColor(a.pal.Text).
				Grow(1).MinWidth(0).SingleLine().Ellipsis("…").Tooltip(name + " · " + title)
		})
	})
}

// Goal and Handoff are siblings. Only the first transition out of messages
// pushes a parent, so switching tabs never turns Back into a cycle.
func (a *App) selectGroupPage(page string) {
	u := &a.teamUI
	if u.busy {
		return
	}
	if page == "messages" {
		if u.goalOpen || u.handoffOpen {
			a.backFromGroupPage()
		}
		return
	}
	if !u.goalOpen && !u.handoffOpen {
		a.pushTeamRoute()
	}
	u.routes.Touch()
	u.goalOpen, u.handoffOpen = page == "goal", page == "handoff"
	u.groupRouteFocus = ""
}

func (a *App) backFromGroupPage() {
	u := &a.teamUI
	if u.busy {
		return
	}
	if u.goalOpen || u.handoffOpen {
		focus := "group-goal"
		if u.handoffOpen {
			focus = "group-handoffs"
		}
		// Legacy/reopened group contexts may have no child frame.
		if parent, ok := u.routes.Peek(); ok && parent.groupOpen == u.groupOpen && parent.teamID == u.teamID {
			a.popTeamRoute()
		}
		u.goalOpen, u.handoffOpen, u.err = false, false, ""
		u.groupRouteFocus = focus
		return
	}
	if !a.popTeamRoute() {
		u.groupOpen, u.err, u.tab = "", "", 1
	}
}

func (a *App) escapeGroupPage() {
	d := a.groupComposer()
	switch {
	case a.teamUI.goalOpen && d.goalCancel:
		d.goalCancel = false
		a.teamUI.groupRouteFocus = "goal-cancel"
	case a.teamUI.handoffOpen && d.handoffCancelID != "":
		a.teamUI.groupRouteFocus = "handoff-cancel-" + d.handoffCancelID
		d.handoffCancelID = ""
	default:
		a.backFromGroupPage()
	}
}

func (a *App) groupRouteRefocus(key string, button ui.Element) {
	if a.teamUI.groupRouteFocus == key && !a.teamUI.busy {
		button.Focus()
		a.teamUI.groupRouteFocus = ""
	}
}
