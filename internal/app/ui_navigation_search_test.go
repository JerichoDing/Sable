package app

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/chat"
	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/team"
	"mygo-pilot/internal/whale"
)

type attentionFixtureClient struct {
	*sidebarFixtureClient
	events   chan protocol.Event
	resolved chan struct{}
}

func (c *attentionFixtureClient) Events() <-chan protocol.Event { return c.events }
func (c *attentionFixtureClient) Close() error                  { close(c.events); return nil }
func (c *attentionFixtureClient) ResolvePermission(context.Context, protocol.ResolvePermissionRequest) error {
	c.resolved <- struct{}{}
	return nil
}

func TestBotActivityTracksPendingPermissionAcrossSurfaces(t *testing.T) {
	a := groupTestApp(t)
	jobs := make(chan func(), 16)
	a.sessionManager = chat.NewManager(nil, a.newChat, func(fn func()) { jobs <- fn })
	t.Cleanup(a.sessionManager.Close)
	a.projectChats = map[string]*chat.Chat{}
	bot, other := a.teamUI.bots[0], a.teamUI.bots[1]
	a.openTeamBot(bot)
	ch := a.chat
	client := &attentionFixtureClient{sidebarFixtureClient: &sidebarFixtureClient{}, events: make(chan protocol.Event, 1), resolved: make(chan struct{}, 1)}
	a.sessionManager.UseClient(client)
	(<-jobs)() // Initial connection attempt is delivered on the UI thread.
	bot.RunState, other.RunState = "running", "running"
	send := func(e protocol.Event) {
		e.SessionID = ch.SessionID()
		client.events <- e
		(<-jobs)()
	}
	send(protocol.Event{Type: protocol.EventMessageStart, Role: "assistant"})
	if state, label := teamBotActivity(bot, a.teamBotSignals()); state != whale.Thinking || label != "正在思考" {
		t.Fatalf("thinking phase not projected: %v %q", state, label)
	}
	send(protocol.Event{Type: protocol.EventToolStart, ToolCallID: "read", ToolName: "read_file"})
	if state, label := teamBotActivity(bot, a.teamBotSignals()); state != whale.Searching || label != "正在查找" {
		t.Fatalf("read phase not projected: %v %q", state, label)
	}
	a.teamUI.bots = []team.Bot{bot, other}
	search := a.navigationSearchItems(ch, bot.Name)
	if len(search) == 0 || search[0].State != whale.Searching || !strings.Contains(search[0].Subtitle, "正在查找") {
		t.Fatal("search result did not follow the live tool phase")
	}
	unresolved := bot
	unresolved.RunState = "needs_attention"
	if state, label := teamBotActivity(unresolved, a.teamBotSignals()); state != whale.Waiting || label != "结果待确认" {
		t.Fatalf("live activity hid an unresolved context: %v %q", state, label)
	}
	unresolved.RunContext = ch.TeamContextID()
	if state, label := teamBotActivity(unresolved, a.teamBotSignals()); state != whale.Searching || label != "正在查找" {
		t.Fatalf("stale status hid live activity in the same context: %v %q", state, label)
	}
	unresolved.RunContext = "another-context"
	if state, label := teamBotActivity(unresolved, a.teamBotSignals()); state != whale.Waiting || label != "结果待确认" {
		t.Fatalf("live activity hid another unresolved context: %v %q", state, label)
	}
	send(protocol.Event{Type: protocol.EventToolEnd, ToolCallID: "read"})
	send(protocol.Event{Type: protocol.EventToolStart, ToolCallID: "send", ToolName: "message_bot"})
	if state, label := teamBotActivity(bot, a.teamBotSignals()); state != whale.Sending || label != "正在协作" {
		t.Fatalf("coordination phase not projected: %v %q", state, label)
	}
	send(protocol.Event{Type: protocol.EventToolEnd, ToolCallID: "send"})
	send(protocol.Event{Type: protocol.EventMessageEnd, Role: "assistant", Text: "done"})
	client.events <- protocol.Event{Type: protocol.EventPermissionRequest, SessionID: ch.SessionID(), RequestID: "attention", ToolName: "write"}
	(<-jobs)()
	state, label := teamBotActivity(bot, a.teamBotSignals())
	if state != whale.Alert || label != "等待处理" {
		t.Fatalf("pending permission not reflected: %v %q", state, label)
	}
	if state, _ := teamBotActivity(other, a.teamBotSignals()); state != whale.Working {
		t.Fatal("permission leaked to a different Bot")
	}
	a.teamUI.bots = []team.Bot{bot, other}
	items := a.navigationSearchItems(ch, bot.Name)
	if len(items) == 0 || items[0].State != whale.Alert || !strings.Contains(items[0].Subtitle, "等待处理") {
		t.Fatalf("search did not reflect pending permission: %+v", items)
	}
	sidebar := foundationTester(a, 400, 500, a.teamSidebar)
	sidebar.Frame()
	if !sidebar.HasText("等待处理") {
		t.Fatal("expanded sidebar did not show pending status")
	}
	rail := foundationTester(a, 100, 500, a.teamIdentityRail)
	rail.Frame()
	if _, ok := rail.Find("Bot " + bot.Name + "，等待处理，Main"); !ok {
		t.Fatal("collapsed sidebar did not expose pending status")
	}
	tt := foundationTester(a, 800, 800, ch.View)
	scheduleClick(t, tt, "阻止")
	<-client.resolved
	if state, label := teamBotActivity(bot, a.teamBotSignals()); state != whale.Working || label != "运行中" {
		t.Fatalf("resolved permission left a stale alert: %v %q", state, label)
	}
}

func TestBotDirectoryOpensContextAwaitingPermission(t *testing.T) {
	a := groupConversationTestApp(t)
	jobs := make(chan func(), 16)
	a.sessionManager = chat.NewManager(nil, a.newChat, func(fn func()) { jobs <- fn })
	t.Cleanup(a.sessionManager.Close)
	a.projectChats = map[string]*chat.Chat{}
	bot := a.teamUI.bots[0]
	a.openTeamBot(bot)
	direct := a.chat
	store, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	binding, err := store.GroupContext(context.Background(), bot.Team, a.teamUI.actor, "messages", bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	group, err := a.sessionManager.OpenTeam(binding, a.teamUI.actor, team.Run{})
	if err != nil {
		t.Fatal(err)
	}
	client := &attentionFixtureClient{sidebarFixtureClient: &sidebarFixtureClient{}, events: make(chan protocol.Event, 1), resolved: make(chan struct{}, 1)}
	a.sessionManager.UseClient(client)
	(<-jobs)()
	(<-jobs)()
	client.events <- protocol.Event{Type: protocol.EventPermissionRequest, SessionID: group.SessionID(), RequestID: "group-prompt", ToolName: "write"}
	(<-jobs)()
	a.teamUI.bots = []team.Bot{bot}
	sidebar := foundationTester(a, 400, 500, a.teamSidebar)
	scheduleClick(t, sidebar, "Bot "+bot.Name)
	if a.chat != group {
		t.Fatal("sidebar opened the direct chat instead of the waiting group context")
	}
	a.showManagedSession(nil, direct)
	rail := foundationTester(a, 100, 500, a.teamIdentityRail)
	scheduleClick(t, rail, "Bot "+bot.Name+"，等待处理，Main")
	if a.chat != group {
		t.Fatal("identity rail opened a different context")
	}
	a.showManagedSession(nil, direct)
	a.nav = "team"
	a.teamUI.tab = 0
	directory := foundationTester(a, 1000, 900, a.teamView)
	scheduleClick(t, directory, "team-chat-"+bot.ID)
	if a.chat != group {
		t.Fatal("team directory opened the direct chat instead of the waiting group context")
	}
	a.showManagedSession(nil, direct)
	items := a.navigationSearchItems(direct, bot.Name)
	if len(items) == 0 {
		t.Fatal("Bot search result missing")
	}
	items[0].Run()
	if a.chat != group {
		t.Fatal("search opened a different context")
	}
	tt := foundationTester(a, 800, 800, group.View)
	scheduleClick(t, tt, "阻止")
	<-client.resolved
	a.showManagedSession(nil, direct)
	items[0].Run() // A previously rendered result must recheck the live state.
	if a.chat != direct {
		t.Fatal("stale search result reopened an already resolved context")
	}
	a.nav = "team"
	scheduleClick(t, directory, "team-chat-"+bot.ID)
	if a.chat != direct {
		t.Fatal("team directory reopened an already resolved context")
	}
}

func TestBotDirectoryShowsInterruptedContextBeforeRosterRefresh(t *testing.T) {
	a := groupConversationTestApp(t)
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	a.projectChats = map[string]*chat.Chat{}
	bot := a.teamUI.bots[0]
	a.openTeamBot(bot)
	direct := a.chat
	store, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	binding, err := store.GroupContext(context.Background(), bot.Team, a.teamUI.actor, "messages", bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	run := team.Run{ID: "interrupted-run", Team: binding.Team, Context: binding.ID, State: "interrupted"}
	if err := a.sessionManager.TrackGroupRun(binding, run, nil); err != nil {
		t.Fatal(err)
	}
	bot.RunState = "running" // Simulate the roster before its asynchronous refresh.
	a.teamUI.bots = []team.Bot{bot}
	items := a.navigationSearchItems(direct, bot.Name)
	if len(items) == 0 || items[0].State != whale.Waiting || !strings.Contains(items[0].Subtitle, "结果待确认") {
		t.Fatalf("interrupted context was hidden by stale roster state: %+v", items)
	}
	items[0].Run()
	if a.chat == direct || a.chat.SessionID() != binding.SessionID {
		t.Fatal("Bot result did not open the interrupted context")
	}
	run.State = "succeeded"
	if err := a.sessionManager.TrackGroupRun(binding, run, nil); err != nil {
		t.Fatal(err)
	}
	a.showManagedSession(nil, direct)
	items[0].Run()
	if a.chat != direct {
		t.Fatal("resolved context remained the target of an old search result")
	}
}

func TestBotDirectoryOpensPersistedUnresolvedGroupContext(t *testing.T) {
	a := groupConversationTestApp(t)
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	a.projectChats = map[string]*chat.Chat{}
	bot := a.teamUI.bots[0]
	store, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	binding, err := store.GroupContext(context.Background(), bot.Team, a.teamUI.actor, "messages", bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	req := team.RunRequest{Team: bot.Team, Actor: a.teamUI.actor, Context: binding.ID, ID: "unresolved", Request: "unresolved-request", Payload: []byte(`{"text":"hello"}`)}
	if _, _, err := store.AcceptRun(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordEvent(context.Background(), team.RunEvent{Team: bot.Team, Run: req.ID, Generation: 1, Sequence: 1, State: "interrupted"}); err != nil {
		t.Fatal(err)
	}
	a.refreshTeam()
	items := a.navigationSearchItems(nil, bot.Name)
	if len(items) == 0 || !strings.Contains(items[0].Subtitle, "结果待确认") {
		t.Fatalf("persisted warning missing: %+v", items)
	}
	items[0].Run()
	if a.teamUI.err != "" || a.chat == nil || a.chat.SessionID() != binding.SessionID || !a.chat.AwaitingRunReconciliation() {
		t.Fatalf("warning did not open its unresolved group context: %q", a.teamUI.err)
	}
}

func TestBotDirectoryRechecksPersistedWarningBeforeOpening(t *testing.T) {
	a := groupConversationTestApp(t)
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	a.projectChats = map[string]*chat.Chat{}
	bot := a.teamUI.bots[0]
	store, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	binding, err := store.GroupContext(context.Background(), bot.Team, a.teamUI.actor, "messages", bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	req := team.RunRequest{Team: bot.Team, Actor: a.teamUI.actor, Context: binding.ID, ID: "unresolved", Request: "unresolved-request", Payload: []byte(`{"text":"hello"}`)}
	if _, _, err := store.AcceptRun(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordEvent(context.Background(), team.RunEvent{Team: bot.Team, Run: req.ID, Generation: 1, Sequence: 1, State: "interrupted"}); err != nil {
		t.Fatal(err)
	}
	a.refreshTeam()
	items := a.navigationSearchItems(nil, bot.Name)
	if len(items) == 0 {
		t.Fatal("Bot search result missing")
	}
	var jobs []func()
	a.teamUI.work = func(fn func()) { jobs = append(jobs, fn) }
	items[0].Run()
	if len(jobs) != 1 {
		t.Fatal("warning did not schedule a context lookup")
	}
	if err := store.RecordEvent(context.Background(), team.RunEvent{Team: bot.Team, Run: req.ID, Generation: 1, Sequence: 2, State: "cancelled"}); err != nil {
		t.Fatal(err)
	}
	jobs[0]()
	if len(jobs) != 2 {
		t.Fatal("resolved warning did not fall back to the direct conversation")
	}
	jobs[1]()
	if a.teamUI.err != "" || a.chat == nil || a.chat.SessionID() == binding.SessionID || a.chat.AwaitingRunReconciliation() {
		t.Fatalf("stale warning reopened the resolved group context: %q", a.teamUI.err)
	}
}

func TestBotDirectoryLateLookupKeepsSelectedConversation(t *testing.T) {
	for _, persisted := range []bool{false, true} {
		a := groupConversationTestApp(t)
		a.sessionManager = chat.NewManager(nil, a.newChat, nil)
		t.Cleanup(a.sessionManager.Close)
		a.projectChats = map[string]*chat.Chat{}
		bot, other := a.teamUI.bots[0], a.teamUI.bots[1]
		a.openTeamBot(bot)
		first := a.chat
		a.openTeamBot(other)
		second := a.chat
		a.showManagedSession(nil, first)
		if persisted {
			store, err := a.teamRuntime.Repository(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			binding, err := store.GroupContext(context.Background(), bot.Team, a.teamUI.actor, "messages", bot.ID)
			if err != nil {
				t.Fatal(err)
			}
			req := team.RunRequest{Team: bot.Team, Actor: a.teamUI.actor, Context: binding.ID, ID: "unresolved", Request: "unresolved-request", Payload: []byte(`{"text":"hello"}`)}
			if _, _, err := store.AcceptRun(context.Background(), req); err != nil {
				t.Fatal(err)
			}
			if err := store.RecordEvent(context.Background(), team.RunEvent{Team: bot.Team, Run: req.ID, Generation: 1, Sequence: 1, State: "interrupted"}); err != nil {
				t.Fatal(err)
			}
			a.refreshTeam()
		}
		var jobs []func()
		a.teamUI.work = func(fn func()) { jobs = append(jobs, fn) }
		a.openTeamBotFromDirectory(bot)
		if len(jobs) != 1 {
			t.Fatal("directory lookup was not scheduled")
		}
		a.showManagedSession(nil, second)
		jobs[0]()
		if a.nav != "chat" || a.chat != second {
			t.Fatalf("late directory lookup changed the selected conversation, persisted=%v", persisted)
		}
	}
}

func TestNavigationSearchBotUsesRosterRunState(t *testing.T) {
	a := &App{}
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	a.teamUI.loaded = true
	a.teamUI.bots = []team.Bot{
		{Team: "t", ID: "a", Name: "Working", RunState: "running"},
		{Team: "t", ID: "b", Name: "Pending", RunState: "needs_attention"},
		{Team: "t", ID: "c", Name: "Failed", RunState: "failed"},
	}
	items := a.navigationSearchItems(a.newChat(), "")
	for i, want := range []struct {
		state whale.State
		text  string
	}{{whale.Working, "Bot · 运行中"}, {whale.Waiting, "Bot · 结果待确认"}, {whale.Alert, "Bot · 上次运行失败"}} {
		if items[i].State != want.state || items[i].Subtitle != want.text || items[i].Look == nil {
			t.Fatalf("search Bot %d: %+v", i, items[i])
		}
	}
	a.teamUI.bots[0].RunState = "succeeded"
	updated := a.navigationSearchItems(a.newChat(), "Working")
	if len(updated) != 1 || updated[0].State != whale.Idle || updated[0].Subtitle != "Bot · 已完成" {
		t.Fatalf("search did not reflect refreshed run state: %+v", updated)
	}
}

func TestNavigationSearchKeepsRosterVisibleWhileBusy(t *testing.T) {
	a := groupConversationTestApp(t)
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	ch := a.newChat()
	before := a.navigationSearchItems(ch, "Research")
	if len(before) != 1 || before[0].Disabled {
		t.Fatal("available Bot missing")
	}
	a.teamUI.busy = true
	during := a.navigationSearchItems(ch, "Research")
	if len(during) != 1 || during[0].ID != before[0].ID || !during[0].Disabled || !strings.Contains(during[0].Subtitle, "团队处理中") {
		t.Fatalf("busy refresh removed or misrepresented the Bot: %+v", during)
	}
	groups := a.navigationSearchItems(ch, "Message group")
	if len(groups) != 1 || !groups[0].Disabled {
		t.Fatalf("busy refresh removed or enabled the group: %+v", groups)
	}
	a.teamUI.busy = false
	after := a.navigationSearchItems(ch, "Research")
	if len(after) != 1 || after[0].Disabled || after[0].ID != before[0].ID {
		t.Fatal("Bot did not become available again")
	}
}

func TestNavigationSearchRoutesRealBotAndGroup(t *testing.T) {
	t.Run("bot", func(t *testing.T) {
		a := groupConversationTestApp(t)
		a.sessionManager = chat.NewManager(nil, a.newChat, nil)
		t.Cleanup(a.sessionManager.Close)
		a.projectChats = map[string]*chat.Chat{}
		ch := a.newChat()
		a.chat = ch
		tt := foundationTester(a, 800, 800, func(c *ui.Context) {
			ui.Column(c).Fill().Children(func() { ch.NavigationActions(c); ch.Navigation(c) })
		})
		scheduleClick(t, tt, "搜索会话")
		tt.Type("Research")
		tt.Frame()
		scheduleClick(t, tt, "搜索结果 Research")
		teamID, botID := a.chat.TeamIdentity()
		if teamID != a.teamUI.teamID || botID == "" || !a.chat.IsTeam() {
			t.Fatal("search did not open the selected Bot's context")
		}
		for _, b := range a.teamUI.bots {
			if b.ID == botID && b.Name != "Research" {
				t.Fatal("opened the wrong Bot")
			}
		}
	})
	t.Run("group draft", func(t *testing.T) {
		a := groupConversationTestApp(t)
		a.sessionManager = chat.NewManager(nil, a.newChat, nil)
		t.Cleanup(a.sessionManager.Close)
		a.projectChats = map[string]*chat.Chat{}
		a.teamUI.groupOpen = "messages"
		a.groupComposer().text = "保留的群草稿"
		a.teamUI.groupOpen = ""
		ch := a.newChat()
		a.chat = ch
		tt := foundationTester(a, 800, 800, func(c *ui.Context) {
			ui.Column(c).Fill().Children(func() { ch.NavigationActions(c); ch.Navigation(c) })
		})
		scheduleClick(t, tt, "搜索会话")
		tt.Type("Message group")
		tt.Frame()
		scheduleClick(t, tt, "搜索结果 Message group")
		if a.nav != "team" || a.teamUI.groupOpen != "messages" || a.groupComposer().text != "保留的群草稿" {
			t.Fatal("group route did not preserve its draft")
		}
	})
}

func TestNavigationSearchCreateBotOpensDraftWithoutSaving(t *testing.T) {
	a := groupConversationTestApp(t)
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	ch := a.newChat()
	a.chat = ch
	before := len(a.teamUI.bots)
	tt := foundationTester(a, 800, 800, func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { ch.NavigationActions(c); ch.Navigation(c) })
	})
	scheduleClick(t, tt, "搜索会话")
	tt.Type("创建 Bot")
	tt.Frame()
	scheduleClick(t, tt, "搜索结果 创建 Bot")
	if a.nav != "team" || a.teamUI.mode != "create" || len(a.teamUI.bots) != before {
		t.Fatal("create command persisted or did not open a draft")
	}
	store, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	bots, err := store.Bots(context.Background(), a.teamUI.teamID)
	if err != nil || len(bots) != before {
		t.Fatal("create command wrote a Bot before save")
	}
	for _, item := range a.navigationSearchItems(ch, "创建 Bot") {
		if item.ID == "command:bot" {
			t.Fatal("new Bot command can overwrite an unsaved form")
		}
	}
}

func TestNavigationSearchCreateGroupOpensDraftWithoutSaving(t *testing.T) {
	a := groupTestApp(t)
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	ch := a.newChat()
	a.chat = ch
	before := len(a.teamUI.groups)
	tt := foundationTester(a, 800, 800, func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { ch.NavigationActions(c); ch.Navigation(c) })
	})
	scheduleClick(t, tt, "搜索会话")
	tt.Type("创建群聊")
	tt.Frame()
	scheduleClick(t, tt, "搜索结果 创建群聊")
	if a.nav != "team" || a.teamUI.groupMode != "create" || a.teamUI.groupDraft.Admin != a.teamUI.actor || len(a.teamUI.groups) != before {
		t.Fatal("create group did not open the expected unsaved draft")
	}
	store, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	groups, err := store.Groups(context.Background(), a.teamUI.teamID, a.teamUI.actor)
	if err != nil || len(groups) != before {
		t.Fatal("create group command wrote before save")
	}
}
