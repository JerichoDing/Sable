package app

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"

	"sable/internal/chat"
	"sable/internal/team"
	"sable/internal/whale"
)

func groupConversationTestApp(t *testing.T) *App {
	a := groupTestApp(t)
	u := &a.teamUI
	var ids []string
	for _, b := range u.bots {
		ids = append(ids, b.ID)
	}
	u.groupDraft = team.Group{Team: u.teamID, ID: "messages", Name: "Message group", Admin: u.actor, Members: ids}
	u.groupMode = "create"
	a.saveTeamGroup()
	return a
}

func TestGroupDeliveryAvatarDoesNotInheritAnotherRun(t *testing.T) {
	a := groupConversationTestApp(t)
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	store, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	bot := a.teamUI.bots[0]
	binding, err := store.GroupContext(context.Background(), bot.Team, a.teamUI.actor, "messages", bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	run := team.Run{ID: "new-run", Team: bot.Team, Context: binding.ID, State: "interrupted"}
	view, err := a.sessionManager.OpenTeam(binding, a.teamUI.actor, run)
	if err != nil {
		t.Fatal(err)
	}
	views := map[groupRunKey]*chat.Chat{{bot.Team, binding.ID, run.ID}: view}
	delivery := team.GroupDelivery{Team: bot.Team, Context: binding.ID, Run: run.ID, State: "accepted", Outcome: "running"}
	if got := groupDeliveryAvatarState(delivery, views); got != whale.Waiting {
		t.Fatalf("interrupted run = %v", got)
	}
	if got := groupDeliveryLabel(delivery, views); got != "结果待确认" {
		t.Fatalf("interrupted label = %q", got)
	}
	delivery.Run, delivery.State = "old-run", "succeeded"
	if got := groupDeliveryAvatarState(delivery, views); got != whale.Idle {
		t.Fatalf("completed delivery inherited later run: %v", got)
	}
	if got := groupDeliveryLabel(delivery, views); got != "已完成" {
		t.Fatalf("old delivery inherited later label: %q", got)
	}
	delivery.State = "pending"
	if got := groupDeliveryAvatarState(delivery, nil); got != whale.Waiting {
		t.Fatalf("queued delivery = %v", got)
	}
}

func TestGroupActivityOpensUnresolvedMemberAndKeepsDraft(t *testing.T) {
	a := groupConversationTestApp(t)
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	a.projectChats = map[string]*chat.Chat{}
	u := &a.teamUI
	u.groupOpen = "messages"
	bot := u.bots[0]
	binding := team.Context{Team: u.teamID, Bot: bot.ID, ID: "context", Conversation: "messages", Kind: "group", SessionID: "group-session", ProjectRoot: a.projectRoot, Name: bot.Name}
	view, err := a.sessionManager.OpenTeam(binding, u.actor, team.Run{ID: "run", Team: u.teamID, Context: binding.ID, State: "interrupted"})
	if err != nil {
		t.Fatal(err)
	}
	active := binding
	active.Bot, active.ID, active.SessionID, active.Name = u.bots[1].ID, "active-context", "active-session", u.bots[1].Name
	activeView, err := a.sessionManager.OpenTeam(active, u.actor, team.Run{ID: "active-run", Team: u.teamID, Context: active.ID, State: "running"})
	if err != nil {
		t.Fatal(err)
	}
	other := binding
	other.ID, other.SessionID, other.Conversation = "other-context", "other-session", "another-group"
	if _, err := a.sessionManager.OpenTeam(other, u.actor, team.Run{ID: "other-run", Team: u.teamID, Context: other.ID, State: "interrupted"}); err != nil {
		t.Fatal(err)
	}
	a.groupComposer().text = "保留的草稿"
	tt := foundationTester(a, 320, 800, a.teamGroupConversation)
	tt.Frame()
	items := a.groupActivities()
	if len(items) != 2 || items[0].view != view || items[0].label != "结果待确认" {
		t.Fatalf("activity leaked between groups: %+v", items)
	}
	scheduleClick(t, tt, "查看群成员状态："+bot.Name+" · 结果待确认 · 另有 1 项")
	foundationInside(t, foundationRect(t, tt, "群成员活动"), 320, 800)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if u.groupActivityOpen || !tt.Focused("查看群成员状态："+bot.Name+" · 结果待确认 · 另有 1 项") {
		t.Fatal("Escape did not close the activity list and restore focus")
	}
	scheduleClick(t, tt, "查看群成员状态："+bot.Name+" · 结果待确认 · 另有 1 项")
	scheduleClick(t, tt, "打开群成员："+active.Name+" · "+items[1].label)
	if a.chat != activeView || a.groupComposer().text != "保留的草稿" {
		t.Fatal("activity list did not open the selected running member")
	}
	a.nav = "team"
	scheduleClick(t, tt, "查看群成员状态："+bot.Name+" · 结果待确认 · 另有 1 项")
	scheduleClick(t, tt, "打开群成员："+bot.Name+" · 结果待确认")
	if a.chat != view || a.groupComposer().text != "保留的草稿" {
		t.Fatal("activity did not open the correct context or lost the group draft")
	}
	if _, err := a.sessionManager.OpenTeam(binding, u.actor, team.Run{ID: "run", Team: u.teamID, Context: binding.ID, State: "cancelled"}); err != nil {
		t.Fatal(err)
	}
	a.chat = nil
	a.openGroupActivity(items[0])
	if a.chat != nil {
		t.Fatal("stale activity click opened a different member")
	}
}

func TestGroupActivityReopensPersistedUnresolvedRun(t *testing.T) {
	for _, staleOpen := range []bool{false, true} {
		for _, resolvedBeforeRead := range []bool{false, true} {
			for _, leftBeforeRead := range []bool{false, true} {
				a := groupConversationTestApp(t)
				a.sessionManager = chat.NewManager(nil, a.newChat, nil)
				t.Cleanup(a.sessionManager.Close)
				a.projectChats = map[string]*chat.Chat{}
				u := &a.teamUI
				u.groupOpen = "messages"
				a.nav = "team"
				store, err := a.teamRuntime.Repository(context.Background())
				if err != nil {
					t.Fatal(err)
				}
				binding, err := store.GroupContext(context.Background(), u.teamID, u.actor, u.groupOpen, u.actor)
				if err != nil {
					t.Fatal(err)
				}
				req := team.RunRequest{Team: u.teamID, Actor: u.actor, Context: binding.ID, ID: "persisted", Request: "persisted-request", Payload: []byte(`{"text":"test"}`)}
				if _, _, err := store.AcceptRun(context.Background(), req); err != nil {
					t.Fatal(err)
				}
				if err := store.RecordEvent(context.Background(), team.RunEvent{Team: u.teamID, Run: req.ID, Generation: 1, Sequence: 1, State: "interrupted"}); err != nil {
					t.Fatal(err)
				}
				if staleOpen {
					if _, err := a.sessionManager.OpenTeam(binding, u.actor, team.Run{}); err != nil {
						t.Fatal(err)
					}
				}
				a.refreshTeam()
				if len(u.groupPosts) != 0 || len(u.groupUnresolved) != 1 {
					t.Fatal("unresolved context depended on recent message rows")
				}
				a.groupComposer().text = "保留草稿"
				before := a.chat
				tt := foundationTester(a, 320, 800, a.teamGroupConversation)
				tt.Frame()
				var jobs []func()
				u.work = func(fn func()) { jobs = append(jobs, fn) }
				scheduleClick(t, tt, "查看群成员状态："+binding.Name+" · 结果待确认")
				if len(jobs) != 1 {
					t.Fatal("persisted activity did not schedule a read")
				}
				if resolvedBeforeRead {
					if err := store.RecordEvent(context.Background(), team.RunEvent{Team: u.teamID, Run: req.ID, Generation: 1, Sequence: 2, State: "cancelled"}); err != nil {
						t.Fatal(err)
					}
				}
				if leftBeforeRead {
					a.nav = "chat"
				}
				jobs[0]()
				if resolvedBeforeRead || leftBeforeRead {
					if a.chat != before {
						t.Fatal("stale warning changed the user's conversation")
					}
					if leftBeforeRead && a.nav != "chat" {
						t.Fatal("late result changed navigation after leaving the group")
					}
				} else if a.chat == nil || a.chat.SessionID() != binding.SessionID || !a.chat.AwaitingRunReconciliation() {
					t.Fatal("persisted warning did not open its unresolved context")
				}
				if a.groupComposer().text != "保留草稿" {
					t.Fatal("activity route lost the group draft")
				}
			}
		}
	}
}

func TestGroupActivityUsesNewerUnresolvedSnapshot(t *testing.T) {
	a := groupConversationTestApp(t)
	u := &a.teamUI
	u.groupOpen = "messages"
	bot := u.bots[0]
	delivery := team.GroupDelivery{Team: u.teamID, Bot: bot.ID, Context: "context", Run: "run", State: "accepted", Outcome: "interrupted"}
	u.groupPosts = []team.GroupPost{{Team: u.teamID, Group: u.groupOpen, Deliveries: []team.GroupDelivery{delivery}}}
	if got := a.groupActivities(); len(got) != 1 {
		t.Fatalf("message fallback should show unresolved run: %+v", got)
	}
	// The message page was read before the run was resolved. The subsequent
	// unresolved query found nothing and must override the older page.
	u.groupUnresolvedOwner = u.teamID + "\x00" + u.groupOpen
	if got := a.groupActivities(); len(got) != 0 {
		t.Fatalf("resolved run resurfaced from the older message page: %+v", got)
	}
}

func TestGroupActivityDisappearsRestoresComposerFocus(t *testing.T) {
	for _, focusRow := range []bool{false, true} {
		a := groupConversationTestApp(t)
		a.sessionManager = chat.NewManager(nil, a.newChat, nil)
		t.Cleanup(a.sessionManager.Close)
		u := &a.teamUI
		u.groupOpen = "messages"
		var bindings []team.Context
		for _, bot := range u.bots[:2] {
			binding := team.Context{Team: u.teamID, Bot: bot.ID, ID: bot.ID, Conversation: u.groupOpen, Kind: "group", SessionID: bot.ID, ProjectRoot: a.projectRoot, Name: bot.Name}
			if _, err := a.sessionManager.OpenTeam(binding, u.actor, team.Run{ID: "run", Team: u.teamID, Context: binding.ID, State: "interrupted"}); err != nil {
				t.Fatal(err)
			}
			bindings = append(bindings, binding)
		}
		tt := foundationTester(a, 500, 800, a.teamGroupConversation)
		items := a.groupActivities()
		scheduleClick(t, tt, "查看群成员状态："+items[0].name+" · 结果待确认 · 另有 1 项")
		if focusRow {
			tt.Key(0, ui.KeyTab)
		}
		tt.Frame()
		if !u.groupActivityHadFocus {
			t.Fatal("activity list did not receive keyboard focus")
		}
		for _, binding := range bindings {
			if _, err := a.sessionManager.OpenTeam(binding, u.actor, team.Run{ID: "run", Team: u.teamID, Context: binding.ID, State: "cancelled"}); err != nil {
				t.Fatal(err)
			}
		}
		tt.Frame()
		if u.groupActivityOpen || !tt.Focused("群消息输入") {
			t.Fatal("disappearing activity list did not restore composer focus")
		}
	}
}

func TestSingleGroupActivityDisappearsRestoresFocus(t *testing.T) {
	for _, switchGroup := range []bool{false, true} {
		a := groupConversationTestApp(t)
		a.sessionManager = chat.NewManager(nil, a.newChat, nil)
		t.Cleanup(a.sessionManager.Close)
		u := &a.teamUI
		u.groupOpen = "messages"
		bot := u.bots[0]
		binding := team.Context{Team: u.teamID, Bot: bot.ID, ID: bot.ID, Conversation: u.groupOpen, Kind: "group", SessionID: bot.ID, ProjectRoot: a.projectRoot, Name: bot.Name}
		if _, err := a.sessionManager.OpenTeam(binding, u.actor, team.Run{ID: "run", Team: u.teamID, Context: binding.ID, State: "interrupted"}); err != nil {
			t.Fatal(err)
		}
		tt := foundationTester(a, 500, 800, a.teamGroupConversation)
		tt.Frame()
		label := "查看群成员状态：" + bot.Name + " · 结果待确认"
		for i := 0; i < 16 && !tt.Focused(label); i++ {
			tt.Key(0, ui.KeyTab)
			tt.Frame()
		}
		if !tt.Focused(label) {
			t.Fatal("single activity could not receive keyboard focus")
		}
		if _, err := a.sessionManager.OpenTeam(binding, u.actor, team.Run{ID: "run", Team: u.teamID, Context: binding.ID, State: "cancelled"}); err != nil {
			t.Fatal(err)
		}
		u.busy = true
		tt.Frame()
		if !u.groupComposerRefocus {
			t.Fatal("focus restoration was lost while the group was busy")
		}
		if switchGroup {
			a.showTeamGroup("another-group")
		}
		u.busy = false
		tt.Frame()
		if switchGroup && u.groupComposerRefocus {
			t.Fatal("focus request leaked to another group")
		}
		if !switchGroup && !tt.Focused("群消息输入") {
			t.Fatal("single activity disappearance did not restore composer focus")
		}
	}
}

func TestGroupEntriesPreserveExistingSplit(t *testing.T) {
	a := groupConversationTestApp(t)
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	a.projectChats = map[string]*chat.Chat{}
	u := &a.teamUI
	bot := u.bots[0]
	a.openTeamBot(bot)
	primary := a.chat
	store, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	binding, err := store.GroupContext(context.Background(), bot.Team, u.actor, "messages", bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	secondary, err := a.sessionManager.OpenTeam(binding, u.actor, team.Run{ID: "run", Team: bot.Team, Context: binding.ID, State: "interrupted"})
	if err != nil {
		t.Fatal(err)
	}
	a.chat, a.chats[0], a.chats[1], a.split, a.nav = primary, primary, secondary, true, "team"
	u.groupOpen = "messages"
	items := a.groupActivities()
	if len(items) != 1 || !a.openGroupActivity(items[0]) || a.nav != "chat" || !a.split || a.chat != primary || a.chats[1] != secondary {
		t.Fatal("group activity changed the existing split")
	}
	a.nav = "team"
	a.openGroupDelivery(team.GroupDelivery{Team: bot.Team, Context: binding.ID}, "")
	if u.err != "" || a.nav != "chat" || !a.split || a.chat != primary || a.chats[1] != secondary {
		t.Fatalf("group delivery changed the existing split: %s", u.err)
	}
	a.nav = "team"
	var jobs []func()
	u.work = func(fn func()) { jobs = append(jobs, fn) }
	a.openGroupDelivery(team.GroupDelivery{Team: bot.Team, Context: binding.ID}, "")
	if len(jobs) != 1 {
		t.Fatal("delivery read was not scheduled")
	}
	a.nav = "chat"
	jobs[0]()
	if a.nav != "chat" || !a.split || a.chat != primary || a.chats[1] != secondary {
		t.Fatal("late delivery read changed the conversation")
	}
}

func TestGroupConversationActionsFitNarrowWindow(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := groupConversationTestApp(t)
		a.teamUI.groupOpen = "messages"
		tt := foundationTester(a, 320, 800, a.teamGroupConversation)
		tt.SetDark(dark)
		tt.Frame()
		keys := []string{"group-back", "group-goal", "group-handoffs", "group-refresh"}
		for i, key := range keys {
			r := foundationRect(t, tt, key)
			foundationInside(t, r, 320, 800)
			for _, prior := range keys[:i] {
				foundationSeparate(t, r, foundationRect(t, tt, prior))
			}
		}
		scheduleClick(t, tt, "group-handoffs")
		if !a.teamUI.handoffOpen {
			t.Fatal("wrapped handoff action was not clickable")
		}
	}
}

func TestGroupDeliveryStatusAndActionFitNarrowWindow(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := groupConversationTestApp(t)
		a.sessionManager = chat.NewManager(nil, a.newChat, nil)
		t.Cleanup(a.sessionManager.Close)
		u := &a.teamUI
		u.groupOpen = "messages"
		store, err := a.teamRuntime.Repository(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		binding, err := store.GroupContext(context.Background(), u.teamID, u.actor, "messages", u.actor)
		if err != nil {
			t.Fatal(err)
		}
		req := team.RunRequest{Team: u.teamID, Actor: u.actor, Context: binding.ID, ID: "run", Request: "request", Payload: []byte(`{"text":"test"}`)}
		if _, _, err := store.AcceptRun(context.Background(), req); err != nil {
			t.Fatal(err)
		}
		if err := store.RecordEvent(context.Background(), team.RunEvent{Team: u.teamID, Run: req.ID, Generation: 1, Sequence: 1, State: "interrupted"}); err != nil {
			t.Fatal(err)
		}
		u.groupPosts = []team.GroupPost{{ID: "post", Text: "任务", Deliveries: []team.GroupDelivery{{Team: u.teamID, ID: "delivery", Context: binding.ID, Bot: u.actor, Name: "负责处理长期任务的成员", State: "accepted", Outcome: "needs_attention", Run: req.ID}}}}
		tt := foundationTester(a, 320, 800, a.teamGroupConversation)
		tt.SetDark(dark)
		tt.Frame()
		status := foundationRect(t, tt, "负责处理长期任务的成员 · 需要处理")
		action := foundationRect(t, tt, "group-result-delivery")
		foundationInside(t, status, 320, 800)
		foundationInside(t, action, 320, 800)
		foundationSeparate(t, status, action)
		scheduleClick(t, tt, "group-result-delivery")
		if a.chat == nil || a.chat.SessionID() != binding.SessionID || !a.chat.AwaitingRunReconciliation() {
			t.Fatal("narrow delivery action did not open the matching context")
		}
	}
}

func TestTeamGroupMessageUIQueuesOnceKeepsDraftAndReloads(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := groupConversationTestApp(t)
		tt := foundationTester(a, 880, 580, a.teamView)
		tt.SetDark(dark)
		tt.Frame()
		selectTeamGroupAction(t, a, tt, "messages", "team-group-open-")
		if _, ok := tt.Find("开始团队协作"); !ok {
			t.Fatal("empty group did not show its collaboration state")
		}
		scheduleClick(t, tt, "群消息输入")
		tt.Type("@Research check evidence")
		var pending []func()
		a.teamUI.work = func(fn func()) { pending = append(pending, fn) }
		scheduleClick(t, tt, "group-send")
		scheduleClick(t, tt, "发送")
		if len(pending) != 1 || !a.teamUI.busy {
			t.Fatal("duplicate submit")
		}
		pending[0]()
		tt.Frame()
		if a.teamUI.err != "" || len(a.teamUI.groupPosts) != 1 || a.groupComposer().text != "" {
			t.Fatal(a.teamUI.err, a.teamUI.groupPosts)
		}
		if _, ok := tt.Find("开始团队协作"); ok {
			t.Fatal("empty state remained after a real group message was saved")
		}
		p := a.teamUI.groupPosts[0]
		if len(p.Deliveries) != 1 || p.Deliveries[0].Name != "Research" || p.Deliveries[0].State != "pending" {
			t.Fatal(p)
		}
		a.teamUI.work = func(fn func()) { fn() }
		scheduleClick(t, tt, "群消息输入")
		tt.Type("retained draft")
		scheduleClick(t, tt, "group-back")
		selectTeamGroupAction(t, a, tt, "messages", "team-group-open-")
		if a.groupComposer().text != "retained draft" || len(a.teamUI.groupPosts) != 1 {
			t.Fatal("navigation lost draft/history")
		}
		// Same stable key acknowledges the saved message without another target.
		s, _ := a.teamRuntime.Repository(context.Background())
		if _, err := s.PostGroup(context.Background(), p.Team, p.Actor, p.Group, p.ID, p.Text); err != nil {
			t.Fatal(err)
		}
		scheduleClick(t, tt, "group-refresh")
		if len(a.teamUI.groupPosts) != 1 {
			t.Fatal("duplicate retry")
		}
	}
}

// A group page can expose Goal and Handoff as child surfaces. Each close must
// unwind exactly one level; jumping straight to the team root loses the group
// composer and makes keyboard users reconstruct their context.
func TestGroupRouteStackReturnsOneLevelAtATime(t *testing.T) {
	a := groupConversationTestApp(t)
	a.teamUI.tab = 1
	tt := foundationTester(a, 880, 700, a.teamView)
	selectTeamGroupAction(t, a, tt, "messages", "team-group-open-")
	if a.teamUI.routes.Len() != 1 || a.teamUI.groupOpen != "messages" {
		t.Fatal("opening a group did not record its team-list parent")
	}
	scheduleClick(t, tt, "群消息输入")
	tt.Type("保留群草稿")
	scheduleClick(t, tt, "group-goal")
	if a.teamUI.routes.Len() != 2 || !a.teamUI.goalOpen || a.teamUI.handoffOpen {
		t.Fatal("goal did not become a child route")
	}
	scheduleClick(t, tt, "返回消息")
	if a.teamUI.routes.Len() != 1 || a.teamUI.goalOpen || a.teamUI.groupOpen != "messages" || a.groupComposer().text != "保留群草稿" {
		t.Fatal("closing goal did not restore the group conversation and draft")
	}
	scheduleClick(t, tt, "group-handoffs")
	if a.teamUI.routes.Len() != 2 || !a.teamUI.handoffOpen || a.teamUI.goalOpen {
		t.Fatal("handoff did not become a child route")
	}
	scheduleClick(t, tt, "返回消息")
	scheduleClick(t, tt, "group-back")
	if a.teamUI.routes.Len() != 0 || a.teamUI.groupOpen != "" || a.teamUI.tab != 1 {
		t.Fatal("group back did not restore the group-list parent")
	}
}

func TestGroupMentionTokenAcceptsCommaAndMultiwordNames(t *testing.T) {
	for _, tc := range []struct {
		text  string
		start int
		query string
		ok    bool
	}{
		{"👋，@Research Lead", 2, "Research Lead", true},
		{"A,@Research L", 2, "Research L", true},
		{"@Research\nLead", 0, "", false},
		{"mail@Research Lead", 0, "", false},
	} {
		start, query, ok := groupMentionToken(tc.text, len([]rune(tc.text)))
		if start != tc.start || query != tc.query || ok != tc.ok {
			t.Errorf("%q: got (%d, %q, %v)", tc.text, start, query, ok)
		}
	}
}

func TestGroupComposerMultilineAndMentionDoNotPostEarly(t *testing.T) {
	for _, enterNewline := range []bool{false, true} {
		a := groupConversationTestApp(t)
		a.displayPrefs.EnterInsertsNewline = enterNewline
		tt := foundationTester(a, 880, 580, a.teamView)
		tt.Frame()
		selectTeamGroupAction(t, a, tt, "messages", "team-group-open-")
		scheduleClick(t, tt, "群消息输入")
		tt.Type("@Res")
		tt.Frame()
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		if d := a.groupComposer(); d.text != "" || len(d.mentions) != 1 || d.mentions[0].Name != "Research" || len(a.teamUI.groupPosts) != 0 {
			t.Fatalf("mention commit delivered a post: %q", a.groupComposer().text)
		}
		tt.Type("first")
		if enterNewline {
			tt.Key(0, ui.KeyEnter)
		} else {
			tt.Key(ui.Shift, ui.KeyEnter)
		}
		tt.Type("second")
		tt.Frame()
		const want = "first\nsecond"
		if a.groupComposer().text != want || len(a.teamUI.groupPosts) != 0 {
			t.Fatalf("newline submitted/damaged draft: %q", a.groupComposer().text)
		}
		if enterNewline {
			tt.Key(ui.Cmd, ui.KeyEnter)
		} else {
			tt.Key(0, ui.KeyEnter)
		}
		tt.Frame()
		if len(a.teamUI.groupPosts) != 1 || a.teamUI.groupPosts[0].Text != "@Research "+want || a.groupComposer().hasMessage() {
			t.Fatalf("bad group delivery: posts=%+v draft=%q error=%q", a.teamUI.groupPosts, a.groupComposer().text, a.teamUI.err)
		}
		if ds := a.teamUI.groupPosts[0].Deliveries; len(ds) != 1 || ds[0].Name != "Research" {
			t.Fatalf("selected Research but queued %+v", ds)
		}
	}
}

func TestTeamGroupMessageUIRejectsUnknownMentionWithoutLosingText(t *testing.T) {
	a := groupConversationTestApp(t)
	tt := foundationTester(a, 880, 580, a.teamView)
	tt.Frame()
	selectTeamGroupAction(t, a, tt, "messages", "team-group-open-")
	scheduleClick(t, tt, "群消息输入")
	tt.Type("@Res")
	tt.Frame()
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	tt.Type("@not-a-member work")
	scheduleClick(t, tt, "group-send")
	if d := a.groupComposer(); a.teamUI.err == "" || d.text != "@not-a-member work" || len(d.mentions) != 1 || d.mentions[0].Name != "Research" || len(a.teamUI.groupPosts) != 0 {
		t.Fatal("invalid target persisted or draft discarded")
	}
	if _, ok := tt.Find("群消息错误"); !ok {
		t.Fatal("error hidden")
	}
}

func TestGroupComposerChangeRecipientsWithoutEditingBody(t *testing.T) {
	a := groupConversationTestApp(t)
	tt := foundationTester(a, 880, 580, a.teamView)
	selectTeamGroupAction(t, a, tt, "messages", "team-group-open-")
	scheduleClick(t, tt, "群消息输入")
	tt.Type("请复核")
	for _, name := range []string{"Research", "Writer"} {
		scheduleClick(t, tt, "点名群成员")
		scheduleClick(t, tt, "@"+name)
	}
	scheduleClick(t, tt, "移除 @Research")
	if a.groupComposer().text != "请复核" || !tt.Focused("群消息输入") {
		t.Fatalf("editing recipients changed the body or stole focus: %q", a.groupComposer().text)
	}
	tt.Key(ui.Ctrl, ui.KeyEnter)
	tt.Frame()
	posts := a.teamUI.groupPosts
	if len(posts) != 1 || posts[0].Text != "@Writer 请复核" || len(posts[0].Deliveries) != 1 || posts[0].Deliveries[0].Name != "Writer" {
		t.Fatalf("removed recipient was not excluded: %+v (err %q)", posts, a.teamUI.err)
	}
}

func TestGroupComposerSelectRemoveAndDeliverAll(t *testing.T) {
	a := groupConversationTestApp(t)
	tt := foundationTester(a, 880, 580, a.teamView)
	selectTeamGroupAction(t, a, tt, "messages", "team-group-open-")
	d := a.groupComposer()
	selectName := func(label string) {
		t.Helper()
		scheduleClick(t, tt, "点名群成员")
		scheduleClick(t, tt, label)
		tt.Frame()
	}
	selectName("@all · 全体群成员")
	selectName("@Research")
	selectName("@Research")
	if len(d.mentions) != 2 || d.text != "" || !tt.Focused("群消息输入") {
		t.Fatalf("selection duplicated or leaked to body: %+v", d)
	}
	scheduleClick(t, tt, "移除 @Research")
	if len(d.mentions) != 1 || d.mentions[0].Name != "all" || !tt.Focused("群消息输入") {
		t.Fatalf("remove button affected another recipient or lost focus: %+v", d)
	}
	selectName("@Writer")
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	if len(d.mentions) != 1 || d.mentions[0].Name != "all" {
		t.Fatalf("Backspace did not remove exactly the last token: %+v", d)
	}
	scheduleClick(t, tt, "group-back")
	selectTeamGroupAction(t, a, tt, "messages", "team-group-open-")
	scheduleClick(t, tt, "发送")
	posts := a.teamUI.groupPosts
	if len(posts) != 1 || posts[0].Text != "@all" || len(posts[0].Deliveries) != len(a.teamUI.bots) || d.hasMessage() {
		t.Fatalf("all-only post: %+v draft=%+v", posts, d)
	}
}
