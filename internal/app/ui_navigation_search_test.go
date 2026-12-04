package app

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"sable/internal/chat"
	"sable/internal/protocol"
	"sable/internal/team"
	"sable/internal/whale"
)

type manySearchSessionsClient struct{ *attentionFixtureClient }

func TestSidebarSearchShowsEmptyStateAndUpdatesResults(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := newDialogTestApp()
		tt := ui.NewTester(a.view, 880, 680)
		tt.SetDark(dark)
		tt.Frame()
		scheduleClick(t, tt, "搜索会话")
		tt.Type("no-matching-item")
		tt.Frame()
		if !tt.HasText("没有匹配的结果") {
			t.Fatal("search has no empty state")
		}
		if _, ok := tt.Find("查看全部结果 “no-matching-item”"); !ok {
			t.Fatal("empty state removed the full search action")
		}
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type("打开设置")
		tt.Frame()
		if tt.HasText("没有匹配的结果") {
			t.Fatal("empty state remained after a result matched")
		}
		if _, ok := tt.Find("打开设置"); !ok {
			t.Fatal("matching action did not appear")
		}
	}
}

func TestBotSearchMatchesVisibleFieldsOnly(t *testing.T) {
	a := groupTestApp(t)
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	bot := &a.teamUI.bots[1]
	bot.Instructions = "unlisted-instruction-keyword"
	botID := "bot:" + bot.Team + ":" + bot.ID
	for name, search := range map[string]func(string) []chat.NavigationSearchItem{
		"sidebar": a.sidebarSuggestions,
		"palette": func(query string) []chat.NavigationSearchItem { return a.navigationSearchItems(a.chat, query) },
	} {
		for _, item := range search("unlisted-instruction-keyword") {
			if item.ID == botID {
				t.Fatalf("%s matched an invisible Bot instruction", name)
			}
		}
		found := false
		for _, item := range search(bot.Name) {
			found = found || item.ID == botID
		}
		if !found {
			t.Fatalf("%s did not match the visible Bot name", name)
		}
	}
}

func TestSearchMarksHiddenBotsAndArchivedGroups(t *testing.T) {
	a := groupConversationTestApp(t)
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	bot := &a.teamUI.bots[1]
	group := &a.teamUI.groups[0]
	bot.Hidden, group.Hidden = true, true
	for name, search := range map[string]func(string) []chat.NavigationSearchItem{
		"sidebar": a.sidebarSuggestions,
		"palette": func(query string) []chat.NavigationSearchItem { return a.navigationSearchItems(a.chat, query) },
	} {
		for _, tc := range []struct{ query, id, state string }{
			{bot.Name, "bot:" + bot.Team + ":" + bot.ID, "已隐藏"},
			{group.Name, "group:" + group.Team + ":" + group.ID, "已归档"},
			{"已隐藏", "bot:" + bot.Team + ":" + bot.ID, "已隐藏"},
			{"已归档", "group:" + group.Team + ":" + group.ID, "已归档"},
		} {
			found := false
			for _, item := range search(tc.query) {
				if item.ID == tc.id {
					found = strings.HasPrefix(item.Subtitle, tc.state) && !item.Disabled
				}
			}
			if !found {
				t.Fatalf("%s did not expose %s for %q", name, tc.state, tc.query)
			}
		}
	}
}

func TestSidebarSuggestionsKeepBotAndFileWhenManyProjectSessionsMatch(t *testing.T) {
	a := groupTestApp(t)
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	root, bot := a.projectRoot, a.teamUI.bots[1]
	a.projectRoots = []string{root}
	state := &projectSidebarState{teamID: bot.Team, actor: a.teamUI.actor, loaded: true}
	for i := 0; i < 12; i++ {
		state.contexts = append(state.contexts, team.Context{ID: fmt.Sprintf("context-%02d", i), Team: bot.Team, Bot: bot.ID, Name: bot.Name, ProjectRoot: root, ProjectConversation: true, ProjectTitle: fmt.Sprintf("%s %02d", bot.Name, i)})
	}
	a.projectSidebar = map[string]*projectSidebarState{root: state}
	a.fileSearch.query, a.fileSearch.scope = bot.Name, root
	a.fileSearch.matches = []searchFile{{root: root, relative: bot.Name + ".md"}}
	items := a.sidebarSuggestions(bot.Name)
	var sessions int
	var foundBot, foundFile bool
	for _, item := range items {
		switch {
		case strings.HasPrefix(item.ID, "project-session:"):
			sessions++
		case item.ID == "bot:"+bot.Team+":"+bot.ID:
			foundBot = true
		case strings.HasPrefix(item.ID, "file:"):
			foundFile = true
		}
	}
	if sessions != 6 || !foundBot || !foundFile || len(items) > 10 {
		t.Fatalf("suggestions lost a result type: sessions=%d bot=%v file=%v total=%d", sessions, foundBot, foundFile, len(items))
	}
	full := 0
	for _, item := range a.navigationSearchItems(a.chat, bot.Name) {
		if strings.HasPrefix(item.ID, "project-session:") {
			full++
		}
	}
	if full != 12 {
		t.Fatalf("full search returned %d of 12 sessions", full)
	}
}

func (c *manySearchSessionsClient) ListSessions(_ context.Context, _ protocol.ListSessionsRequest) (protocol.ListSessionsResponse, error) {
	result := protocol.ListSessionsResponse{}
	for i := 0; i < 12; i++ {
		result.Sessions = append(result.Sessions, protocol.SessionInfo{ID: fmt.Sprintf("session-%02d", i), Name: fmt.Sprintf("话题 %02d", i), Archived: i == 11})
	}
	return result, nil
}

func TestBotQuickSearchDoesNotTruncateConversationMatches(t *testing.T) {
	a := groupTestApp(t)
	jobs := make(chan func(), 128)
	a.sessionManager = chat.NewManager(nil, func() *chat.Chat {
		ch := a.newChat()
		ch.OnSessionStarted = nil
		return ch
	}, func(fn func()) { jobs <- fn })
	t.Cleanup(a.sessionManager.Close)
	a.sessionManager.OnSelect = a.showManagedSession
	a.projectChats = map[string]*chat.Chat{}
	a.sessionManager.Open(a.projectRoot, "session-00", nil)
	a.openTeamBot(a.teamUI.bots[1])
	bot := a.chat
	base := &attentionFixtureClient{sidebarFixtureClient: &sidebarFixtureClient{}, events: make(chan protocol.Event, 1), resolved: make(chan struct{}, 1)}
	a.sessionManager.UseClient(&manySearchSessionsClient{base})
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	for {
		matches := 0
		for _, item := range a.navigationSearchItems(bot, "话题") {
			if strings.HasPrefix(item.ID, "session:") {
				matches++
			}
		}
		if matches == 12 {
			break
		}
		select {
		case job := <-jobs:
			job()
		case <-deadline.C:
			t.Fatalf("quick search returned %d of 12 matching sessions", matches)
		}
	}
	if suggestions := a.sidebarSuggestions("话题"); len(suggestions) > 6 {
		t.Fatal("sidebar suggestions lost their compact limit")
	}
	tt := ui.NewTester(a.view, 880, 680)
	tt.Frame()
	bot.OpenNavigationSearch("话题")
	tt.Frame()
	if !tt.Focused("会话搜索词") {
		t.Fatal("quick search did not focus its search field")
	}
	for i := 0; i < 11; i++ {
		tt.Key(0, ui.KeyDown)
		tt.Frame()
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.chat.SessionID() != "session-11" {
		t.Fatalf("keyboard did not open the last archived result: %s", a.chat.SessionID())
	}
}

func TestBotQuickSearchFindsOrdinaryAndArchivedSessions(t *testing.T) {
	a := groupTestApp(t)
	jobs := make(chan func(), 128)
	a.sessionManager = chat.NewManager(nil, func() *chat.Chat {
		ch := a.newChat()
		ch.OnSessionStarted = nil
		return ch
	}, func(fn func()) { jobs <- fn })
	t.Cleanup(a.sessionManager.Close)
	a.sessionManager.OnSelect = a.showManagedSession
	a.projectChats = map[string]*chat.Chat{}
	normal := a.sessionManager.Open(a.projectRoot, "code", nil)
	a.openTeamBot(a.teamUI.bots[1])
	bot := a.chat
	if bot == nil || !bot.IsTeam() {
		t.Fatal("Bot session was not opened")
	}
	client := &attentionFixtureClient{sidebarFixtureClient: &sidebarFixtureClient{}, events: make(chan protocol.Event, 1), resolved: make(chan struct{}, 1)}
	a.sessionManager.UseClient(client)
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	find := func(query string) chat.NavigationSearchItem {
		for {
			for _, item := range a.navigationSearchItems(bot, query) {
				if item.Title == query && strings.HasPrefix(item.ID, "session:") {
					return item
				}
			}
			select {
			case job := <-jobs:
				job()
			case <-deadline.C:
				t.Fatalf("ordinary session %q missing from Bot search", query)
			}
		}
	}
	active := find("代码审查")
	archived := find("已完成的讨论")
	if !archived.Archived || !strings.Contains(archived.Subtitle, "已归档") {
		t.Fatal("archived search result did not expose its status")
	}
	a.sidebarSessionStatus = "archived"
	bot.OpenNavigationSearch("代码审查")
	tt := ui.NewTester(a.view, 880, 680)
	tt.Frame()
	if err := tt.Click("搜索结果 " + active.Title); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.chat != normal || a.sidebarSessionStatus != "all" {
		t.Fatal("opening the active search result did not reveal the ordinary conversation")
	}
	a.showManagedSession(normal, bot)
	a.sidebarSessionStatus = "active"
	bot.OpenNavigationSearch("已完成的讨论")
	tt.Frame()
	if err := tt.Click("搜索结果 " + archived.Title); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.chat.SessionID() != "archived" || a.sidebarSessionStatus != "all" {
		t.Fatal("opening the archived search result did not reveal the conversation")
	}
}

func TestQuickSearchNewSessionRevealsArchivedFilter(t *testing.T) {
	a := groupTestApp(t)
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	a.sessionManager.OnSelect = a.showManagedSession
	old := a.sessionManager.Open(a.projectRoot, "existing", nil)
	a.chat, a.chats[0] = old, old
	a.sidebarSessionStatus, a.sessionsCollapsed = "archived", true
	for _, item := range a.navigationSearchItems(old, "新会话") {
		if item.ID == "command:new" {
			item.Run()
			if a.chat == old || a.sidebarSessionStatus != "all" || a.sessionsCollapsed || a.chat.ActiveSessionGroup() != "" {
				t.Fatal("quick search did not reveal the new independent session")
			}
			return
		}
	}
	t.Fatal("new conversation command missing")
}

func TestSidebarBotShortcutKeepsProjectAndDirectDraftsSeparate(t *testing.T) {
	a := groupTestApp(t)
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	a.sessionManager.OnSelect = a.showManagedSession
	a.projectChats = map[string]*chat.Chat{}
	bot, root := a.teamUI.bots[1], a.projectRoot
	store, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetProjectBots(context.Background(), bot.Team, a.teamUI.actor, root, nil, []string{bot.ID}); err != nil {
		t.Fatal(err)
	}
	binding, err := store.CreateProjectContext(context.Background(), bot.Team, a.teamUI.actor, root, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	project, err := a.sessionManager.OpenTeam(binding, a.teamUI.actor, team.Run{})
	if err != nil {
		t.Fatal(err)
	}
	project.SetProjectViewer(bot.Team, a.teamUI.actor)
	a.showManagedSession(nil, project)
	tt := ui.NewTester(a.view, 1000, 800)
	tt.Frame()
	if err := tt.Click("消息输入"); err != nil {
		t.Fatal(err)
	}
	tt.Type("项目草稿")
	tt.Frame()
	if row, ok := tt.Access("Bot " + bot.Name); !ok || row.Checked {
		t.Fatal("project session selected the Bot's personal shortcut")
	}
	if err := tt.Click("Bot " + bot.Name); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	direct := a.chat
	if direct == project || direct.IsProjectConversation() || direct.TeamContextID() == binding.ID {
		t.Fatal("Bot shortcut reused the project context")
	}
	if err := tt.Click("消息输入"); err != nil {
		t.Fatal(err)
	}
	tt.Type("个人草稿")
	a.showManagedSession(direct, project)
	tt.Frame()
	if field, ok := tt.Access("消息输入"); !ok || field.Value != "项目草稿" {
		t.Fatal("switching to the personal Bot lost the project draft")
	}
	if err := tt.Click("Bot " + bot.Name); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.chat != direct {
		t.Fatal("Bot shortcut did not return to the existing direct session")
	}
	if field, ok := tt.Access("消息输入"); !ok || field.Value != "个人草稿" {
		t.Fatal("returning to the Bot lost its personal draft")
	}
}

func TestBotShortcutDoesNotSelectAutomationConversation(t *testing.T) {
	a := groupTestApp(t)
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	a.sessionManager.OnSelect = a.showManagedSession
	a.projectChats = map[string]*chat.Chat{}
	bot := a.teamUI.bots[1]
	store, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	binding, err := store.DirectContext(context.Background(), bot.Team, bot.ID, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	binding.ID, binding.SessionID, binding.AutomationTask = "scheduled-context", "scheduled-session", "scheduled-task"
	automation, err := a.sessionManager.OpenTeam(binding, bot.ID, team.Run{})
	if err != nil {
		t.Fatal(err)
	}
	a.showManagedSession(nil, automation)
	primary := foundationTester(a, 400, 500, func(c *ui.Context) { a.sidebarBotRow(c, "bot-test", bot, a.teamBotSignals()) })
	primary.Frame()
	if row, ok := primary.Access("Bot " + bot.Name); !ok || row.Checked {
		t.Fatal("automation conversation selected the personal Bot shortcut")
	}
	rail := foundationTester(a, 100, 500, a.teamIdentityRail)
	rail.Frame()
	if row, ok := rail.Access("Bot " + bot.Name + "，尚未运行"); !ok || row.Checked {
		t.Fatal("automation conversation selected the personal Bot rail shortcut")
	}
	scheduleClick(t, primary, "Bot "+bot.Name)
	if a.chat == automation || !a.chat.IsPersonalBotConversation() {
		t.Fatal("Bot shortcut did not open the personal conversation")
	}
}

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
	binding := team.Context{Kind: "direct", SessionID: ch.SessionID(), ID: ch.TeamContextID(), Team: bot.Team, ProjectRoot: ch.ProjectRoot(), Bot: bot.ID}
	if err := a.sessionManager.TrackQueuedRun(binding, team.Run{ID: "active-run", Context: binding.ID, Team: binding.Team, State: "running"}, nil); err != nil {
		t.Fatal(err)
	}
	bot.RunState, other.RunState = "running", "running"
	send := func(e protocol.Event) {
		e.SessionID, e.RunID = ch.SessionID(), "active-run"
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
	send(protocol.Event{Type: protocol.EventPermissionRequest, RequestID: "attention", ToolName: "write"})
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
	a.sessionManager.TrackQueuedRun(binding, team.Run{ID: "group-active-run", Team: binding.Team, Context: binding.ID, State: "running"}, nil)
	client.events <- protocol.Event{Type: protocol.EventPermissionRequest, SessionID: group.SessionID(), RunID: "group-active-run", RequestID: "group-prompt", ToolName: "write"}
	(<-jobs)()
	a.teamUI.bots = []team.Bot{bot}
	sidebar := foundationTester(a, 400, 500, a.teamSidebar)
	scheduleClick(t, sidebar, "Bot "+bot.Name)
	if a.chat != direct {
		t.Fatal("sidebar did not open the Bot's direct conversation")
	}
	a.showManagedSession(nil, group)
	primary := foundationTester(a, 400, 500, func(c *ui.Context) { a.sidebarBotRow(c, "bot-test", bot, a.teamBotSignals()) })
	primary.Frame()
	if row, ok := primary.Access("Bot " + bot.Name); !ok || row.Checked {
		t.Fatal("Bot shortcut was selected while a group conversation was open")
	}
	scheduleClick(t, primary, "Bot "+bot.Name)
	if a.chat != direct {
		t.Fatal("Bot shortcut did not open the direct conversation")
	}
	a.showManagedSession(nil, group)
	rail := foundationTester(a, 100, 500, a.teamIdentityRail)
	rail.Frame()
	if row, ok := rail.Access("Bot " + bot.Name + "，等待处理，Main"); !ok || row.Checked {
		t.Fatal("identity rail selected the direct shortcut for a group conversation")
	}
	scheduleClick(t, rail, "Bot "+bot.Name+"，等待处理，Main")
	if a.chat != direct {
		t.Fatal("identity rail did not open the Bot's direct conversation")
	}
	a.showManagedSession(nil, direct)
	a.nav = "team"
	a.teamUI.tab = 0
	directory := foundationTester(a, 1000, 900, a.teamView)
	selectTeamBotAction(t, a, directory, bot.ID, "team-chat-")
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
	selectTeamBotAction(t, a, directory, bot.ID, "team-chat-")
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
