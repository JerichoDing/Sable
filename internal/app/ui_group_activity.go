package app

import (
	"context"
	"fmt"
	"slices"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/chat"
	"mygo-pilot/internal/team"
	"mygo-pilot/internal/theme"
	"mygo-pilot/internal/whale"
)

type groupActivity struct {
	view     *chat.Chat
	bot      string
	run      string
	key      string
	look     whale.Look
	delivery *team.GroupDelivery
	name     string
	label    string
	state    whale.State
	priority int
}

// Restrict activity to the current group. A prompt or uncertain result takes
// precedence over a running member; unresolved persisted runs survive restart.
func (a *App) groupActivities() []groupActivity {
	u := &a.teamUI
	var items []groupActivity
	openContexts := make(map[string]*chat.Chat)
	for view := range a.rangeOpenChats {
		if view == nil || view.TeamGroupID() == "" || view.TeamGroupID() != u.groupOpen {
			continue
		}
		teamID, botID := view.TeamIdentity()
		if teamID != u.teamID {
			continue
		}
		openContexts[view.TeamContextID()] = view
		item := groupActivity{view: view, bot: botID, run: view.TeamRunID(), key: view.TeamContextID() + "\x00" + view.TeamRunID(), look: view.AvatarLook(), name: "Bot"}
		for _, bot := range u.bots {
			if bot.ID == botID && bot.Team == teamID {
				item.name = bot.Name
				break
			}
		}
		switch {
		case view.AwaitingUser():
			item.state, item.label, item.priority = whale.Alert, "等待处理", 0
		case view.AwaitingRunReconciliation():
			item.state, item.label, item.priority = whale.Waiting, "结果待确认", 1
		default:
			state, live := view.LiveAvatarActivity()
			if !live {
				continue
			}
			item.state, item.priority = state, 2
			item.label = map[whale.State]string{whale.Thinking: "正在思考", whale.Searching: "正在查找", whale.Working: "运行中", whale.Sending: "正在协作", whale.Waiting: "等待运行"}[state]
			if item.label == "" {
				item.label = "运行中"
			}
		}
		items = append(items, item)
	}
	seen := make(map[string]bool)
	addUnresolved := func(d team.GroupDelivery) {
		state := d.State
		if state == "accepted" && d.Outcome != "" {
			state = d.Outcome
		}
		if d.Team != u.teamID || d.Context == "" || d.Run == "" || (state != "interrupted" && state != "needs_attention") {
			return
		}
		if view := openContexts[d.Context]; view != nil {
			_, live := view.LiveAvatarActivity()
			// A loaded run or current activity supersedes the persisted snapshot.
			// An older, idle view must not hide a newer unresolved run.
			if view.TeamRunID() == d.Run || view.AwaitingUser() || view.AwaitingRunReconciliation() || live {
				return
			}
		}
		key := d.Context + "\x00" + d.Run
		if seen[key] {
			return
		}
		seen[key] = true
		item := groupActivity{bot: d.Bot, run: d.Run, key: key, name: d.Name, label: "结果待确认", state: whale.Waiting, priority: 1, delivery: &d}
		for _, bot := range u.bots {
			if bot.Team == d.Team && bot.ID == d.Bot {
				item.name, item.look = bot.Name, teamLook(bot)
				break
			}
		}
		if item.name == "" {
			item.name = "Bot"
		}
		items = append(items, item)
	}
	if u.groupUnresolvedOwner == u.teamID+"\x00"+u.groupOpen {
		for _, d := range u.groupUnresolved {
			addUnresolved(d)
		}
	} else {
		// A completed unresolved-run query is newer than the message page.
		// Fall back to messages only until that query is available.
		for _, post := range u.groupPosts {
			if post.Team != u.teamID || post.Group != u.groupOpen {
				continue
			}
			for _, d := range post.Deliveries {
				addUnresolved(d)
			}
		}
	}
	slices.SortFunc(items, func(a, b groupActivity) int {
		if a.priority != b.priority {
			return a.priority - b.priority
		}
		if a.bot < b.bot {
			return -1
		}
		if a.bot > b.bot {
			return 1
		}
		if a.key < b.key {
			return -1
		}
		if a.key > b.key {
			return 1
		}
		return 0
	})
	return items
}

// States: clear default, hover and press feedback, native focus; busy disables
// navigation while the Bot's animation continues unless Reduce Motion is set.
func (a *App) groupActivityDock(c *ui.Context) {
	u := &a.teamUI
	owner := u.teamID + "\x00" + u.groupOpen
	if u.groupActivityOwner != owner {
		u.groupActivityOpen, u.groupActivityOwner = false, owner
		u.groupActivityHadFocus, u.groupComposerRefocus = false, false
	}
	items := a.groupActivities()
	if len(items) == 0 {
		if u.recordFocus == "group-activity" {
			u.groupComposerRefocus, u.recordFocus = true, ""
		}
		if u.groupActivityHadFocus {
			u.groupComposerRefocus = true
		}
		u.groupActivityOpen = false
		u.groupActivityHadFocus = false
		return
	}
	item := items[0]
	label := item.name + " · " + item.label
	if len(items) > 1 {
		label += fmt.Sprintf(" · 另有 %d 项", len(items)-1)
	}
	button := ui.ButtonBase(c.Key("group-activity")).FillWidth().MinHeight(theme.ControlHeightPill).
		PaddingX(theme.Space3).Gap(theme.Space2).Radius(theme.RadiusPill).AlignItems(ui.Center).
		Label("查看群成员状态：" + label).Tooltip(label).Disabled(u.busy || a.sessionManager == nil).
		Expanded(u.groupActivityOpen)
	a.teamRecordRefocus("group-activity", button)
	u.groupActivityHadFocus = button.Focused()
	listRowFeedback(c, button, a.pal, u.groupActivityOpen)
	button.Children(func() {
		whale.View(c, whale.Options{Look: item.look, State: item.state, Motion: a.botMotion, Size: theme.BotAvatarSize, Live: true, Pet: !u.busy && a.sessionManager != nil, ID: a.teamUI.teamID + "\x00" + item.bot})
		ui.Text(c, label).FontSize(theme.FontSecondary).TextColor(a.pal.Text).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
	})
	if button.Clicked() {
		if u.groupActivityOpen {
			u.groupActivityOpen = false
		} else if len(items) > 1 {
			u.groupActivityOpen = true
		} else {
			a.openGroupActivity(item)
		}
	}
	ui.PopoverBase(c.Key("group-activity-list"), button, &u.groupActivityOpen, func(panel ui.Element) {
		u.groupActivityHadFocus = u.groupActivityHadFocus || panel.FocusWithin()
		width, height := c.Size()
		popoverSurface(c, panel, -theme.Space1).Width(min(theme.SidebarSearchWidth, width-theme.Space4*2)).MaxHeight(height - theme.Space4*2).
			Padding(theme.Space2).Label("群成员活动")
		ui.Scroll(c.Key("group-activity-scroll")).FillWidth().MaxHeight(height - theme.Space5*3).Children(func() {
			ui.Column(c).FillWidth().Gap(theme.Space1).Children(func() {
				for _, activity := range items {
					rowLabel := activity.name + " · " + activity.label
					row := ui.ButtonBase(c.Key("group-activity-" + activity.key)).FillWidth().
						MinHeight(theme.ControlHeightPill).PaddingX(theme.Space2).Gap(theme.Space2).
						Radius(theme.RadiusInput).AlignItems(ui.Center).Label("打开群成员：" + rowLabel).
						Disabled(u.busy || a.sessionManager == nil)
					listRowFeedback(c, row, a.pal, false)
					row.Children(func() {
						whale.View(c, whale.Options{Look: activity.look, State: activity.state, Motion: a.botMotion, Size: theme.BotAvatarSize, Live: true, Pet: !u.busy && a.sessionManager != nil, ID: u.teamID + "\x00" + activity.bot})
						ui.Text(c, rowLabel).FontSize(theme.FontSecondary).TextColor(a.pal.Text).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
					})
					if row.Clicked() && a.openGroupActivity(activity) {
						u.groupActivityOpen = false
					}
				}
			})
		})
		if panel.OverlayShortcut(0, ui.KeyEscape) {
			u.groupActivityOpen = false
			button.Focus()
		}
	})
}

// A late click must never switch from the displayed member to another one.
func (a *App) openGroupActivity(selected groupActivity) bool {
	if a.teamUI.busy || a.sessionManager == nil {
		return false
	}
	for _, current := range a.groupActivities() {
		if current.key == selected.key && current.bot == selected.bot {
			if current.view != nil {
				a.showTeamRecordSession(current.view, "group-activity")
			} else if current.delivery != nil {
				a.openPersistedGroupActivity(*current.delivery)
			} else {
				return false
			}
			return true
		}
	}
	return false
}

func (a *App) openPersistedGroupActivity(d team.GroupDelivery) {
	origin := a.teamNavigationOrigin()
	actor, group := a.teamUI.actor, a.teamUI.groupOpen
	var binding team.Context
	var run team.Run
	a.teamReadJob(d.Team, func(ctx context.Context, s *team.Store) error {
		var err error
		binding, err = s.ContextBinding(ctx, d.Team, actor, d.Context)
		if err == nil {
			run, err = s.LatestContextRun(ctx, d.Team, actor, d.Context)
		}
		return err
	}, func() {
		if !origin.current(a) || a.nav != "team" || a.teamUI.teamID != d.Team || a.teamUI.groupOpen != group || a.teamUI.capabilityBot != "" || a.teamUI.automationBot != "" || binding.Kind != "group" || binding.Conversation != group || binding.Bot != d.Bot || run.ID != d.Run || (run.State != "interrupted" && run.State != "needs_attention") {
			return
		}
		view, err := a.sessionManager.OpenTeam(binding, actor, run)
		if err != nil {
			a.teamUI.err = err.Error()
			return
		}
		view.SetTeamMainActor(d.Team, actor)
		a.showTeamRecordSession(view, "group-activity")
	})
}
