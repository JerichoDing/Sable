package app

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"
	"sable/internal/chat"
	"sable/internal/team"
)

func TestProjectSearchDoesNotOpenAfterIdentityChanges(t *testing.T) {
	a := groupTestApp(t)
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	store, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	bot := a.teamUI.bots[1]
	if err := store.SetProjectBots(context.Background(), bot.Team, a.teamUI.actor, a.projectRoot, nil, []string{bot.ID}); err != nil {
		t.Fatal(err)
	}
	binding, err := store.CreateProjectContext(context.Background(), bot.Team, a.teamUI.actor, a.projectRoot, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	old := a.chat
	var jobs []func()
	a.teamUI.work = func(fn func()) { jobs = append(jobs, fn) }
	a.openSidebarProjectContext(binding, a.projectRoot, a.teamUI.actor, false, false)
	if len(jobs) != 1 {
		t.Fatal("search result did not begin opening")
	}
	a.teamUI.actor = "another-actor"
	jobs[0]()
	if a.chat != old || a.nav != "chat" {
		t.Fatal("late search result crossed team identity")
	}
}

func TestProjectOpenIgnoresAnotherActorsCachedState(t *testing.T) {
	a := groupTestApp(t)
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	store, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	bot := a.teamUI.bots[1]
	if err := store.SetProjectBots(context.Background(), bot.Team, a.teamUI.actor, a.projectRoot, nil, []string{bot.ID}); err != nil {
		t.Fatal(err)
	}
	binding, err := store.CreateProjectContext(context.Background(), bot.Team, a.teamUI.actor, a.projectRoot, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	a.projectSidebar = map[string]*projectSidebarState{a.projectRoot: {teamID: bot.Team, actor: "different-actor", loaded: true,
		contexts: []team.Context{binding}, known: map[string]bool{binding.ID: true}, archived: map[string]bool{binding.ID: true},
		groups: map[string]string{binding.ID: ""}, names: map[string]string{binding.ID: "另一个身份的缓存"}}}
	a.teamUI.work = func(fn func()) { fn() }
	a.openSidebarProjectContext(binding, a.projectRoot, a.teamUI.actor, false, false)
	if a.chat.TeamContextID() != binding.ID || a.chat.ActiveSessionGroup() != a.projectRoot || a.chat.CurrentTitle() == "另一个身份的缓存" || a.chat.ProjectArchived() {
		t.Fatal("project opening reused another actor's cached state")
	}
}

func TestProjectSearchUsesLiveSessionTitle(t *testing.T) {
	a := groupTestApp(t)
	root := a.projectRoot
	a.projectRoots = []string{root}
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	binding := team.Context{ID: "context", SessionID: "session", Team: a.teamUI.teamID, Bot: "bot", Name: "Research", ProjectRoot: root, ProjectConversation: true, ProjectTitle: "实时标题"}
	view, err := a.sessionManager.OpenTeam(binding, binding.Bot, team.Run{})
	if err != nil {
		t.Fatal(err)
	}
	view.SetTeamMainActor(binding.Team, a.teamUI.actor)
	view.SetProjectViewer(binding.Team, a.teamUI.actor)
	binding.ProjectTitle = "旧标题"
	a.projectSidebar = map[string]*projectSidebarState{root: {teamID: a.teamUI.teamID, actor: a.teamUI.actor, loaded: true,
		contexts: []team.Context{binding}, known: map[string]bool{"context": true}}}
	for name, items := range map[string][]chat.NavigationSearchItem{
		"sidebar": a.sidebarSuggestions("实时标题"),
		"palette": a.navigationSearchItems(a.chat, "实时标题"),
	} {
		found := false
		for _, item := range items {
			if item.ID == "project-session:"+binding.Team+":"+binding.ID && item.Title == "实时标题" {
				found = true
			}
		}
		if !found {
			t.Fatalf("%s did not find the live title: %+v", name, items)
		}
	}
}

func TestProjectSearchDoesNotUseAnotherActorsLiveTitle(t *testing.T) {
	a := groupTestApp(t)
	root := a.projectRoot
	a.projectRoots = []string{root}
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	binding := team.Context{ID: "context", SessionID: "session", Team: a.teamUI.teamID, Bot: "bot", Name: "Research", ProjectRoot: root, ProjectConversation: true, ProjectTitle: "另一个身份的实时标题"}
	view, err := a.sessionManager.OpenTeam(binding, binding.Bot, team.Run{})
	if err != nil {
		t.Fatal(err)
	}
	view.SetTeamMainActor(binding.Team, "previous-actor")
	view.SetProjectViewer(binding.Team, "previous-actor")
	view.SetTeamMainActor(binding.Team, a.teamUI.actor)
	binding.ProjectTitle = "当前身份的标题"
	state := &projectSidebarState{teamID: a.teamUI.teamID, actor: a.teamUI.actor, loaded: true,
		contexts: []team.Context{binding}, known: map[string]bool{"context": true}}
	a.projectSidebar = map[string]*projectSidebarState{root: state}
	if title := a.projectContextTitle(binding, state); title != "当前身份的标题" {
		t.Fatalf("used another actor's live title: %q", title)
	}
	for _, item := range a.sidebarSuggestions("另一个身份的实时标题") {
		if item.ID == "project-session:"+binding.Team+":"+binding.ID {
			t.Fatal("search exposed another actor's live title")
		}
	}
}

func TestProjectArchiveResultDoesNotChangeAnotherActorState(t *testing.T) {
	a := groupTestApp(t)
	root := a.projectRoot
	binding := team.Context{ID: "context", Team: a.teamUI.teamID, ProjectRoot: root}
	state := &projectSidebarState{teamID: binding.Team, actor: a.teamUI.actor, loaded: true,
		contexts: []team.Context{binding}, known: map[string]bool{"context": true}, archived: map[string]bool{"context": false}}
	a.projectSidebar = map[string]*projectSidebarState{root: state}
	a.projectArchiveChanged(binding, "previous-actor", true)
	if state.archived[binding.ID] || !state.known[binding.ID] || a.projectSidebar[root] != state {
		t.Fatal("another actor's archive result changed the current state")
	}
	a.projectArchiveChanged(binding, a.teamUI.actor, true)
	if !state.archived[binding.ID] {
		t.Fatal("current actor's archive result was ignored")
	}
}

func TestProjectReopenAssignsAuthorizedViewerAndKeepsDraft(t *testing.T) {
	a := groupTestApp(t)
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	store, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	bot, root := a.teamUI.bots[1], a.projectRoot
	if err := store.SetProjectBots(context.Background(), bot.Team, a.teamUI.actor, root, nil, []string{bot.ID}); err != nil {
		t.Fatal(err)
	}
	binding, err := store.CreateProjectContext(context.Background(), bot.Team, a.teamUI.actor, root, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	view, err := a.sessionManager.OpenTeam(binding, binding.Bot, team.Run{})
	if err != nil {
		t.Fatal(err)
	}
	view.SetProjectViewer(binding.Team, "previous-actor")
	tt := ui.NewTester(view.ViewCompact, 700, 700)
	if err := tt.Click("消息输入"); err != nil {
		t.Fatal(err)
	}
	tt.Type("保留的会话草稿")
	a.projectSidebar = map[string]*projectSidebarState{root: {teamID: binding.Team, actor: a.teamUI.actor, loaded: true, contexts: []team.Context{binding}}}
	a.openSidebarProjectContext(binding, root, a.teamUI.actor, false, false)
	if a.chat != view || !view.MatchesProjectContext(binding.Team, a.teamUI.actor, binding.ID) {
		t.Fatal("authorized reopening did not assign the current viewer")
	}
	tt.Frame()
	if field, ok := tt.Access("消息输入"); !ok || field.Value != "保留的会话草稿" {
		t.Fatalf("reopening lost the session draft: %+v", field)
	}
}

func TestProjectCreationDoesNotOpenAfterActorChanges(t *testing.T) {
	a := groupTestApp(t)
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	root, bot := a.projectRoot, a.teamUI.bots[1]
	store, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetProjectBots(context.Background(), bot.Team, a.teamUI.actor, root, nil, []string{bot.ID}); err != nil {
		t.Fatal(err)
	}
	a.openProject(root)
	tt := ui.NewTester(a.view, 1000, 850)
	tt.Frame()
	var jobs []func()
	a.teamUI.work = func(fn func()) { jobs = append(jobs, fn) }
	old := a.chat
	a.openProjectContext(team.Context{Bot: bot.ID}, true)
	if len(jobs) != 1 {
		t.Fatal("project context creation did not start")
	}
	a.teamUI.actor = "another-actor"
	newState := &projectSidebarState{teamID: bot.Team, actor: a.teamUI.actor, loaded: true}
	a.projectSidebar[root] = newState
	jobs[0]()
	if a.chat != old || a.nav != "project" || a.projectSidebar[root] != newState {
		t.Fatal("late project creation navigated or changed state across actors")
	}
}

func TestProjectSidebarLatestSelectionWinsWhileReadsPending(t *testing.T) {
	for _, newerFinishesFirst := range []bool{false, true} {
		a := groupTestApp(t)
		a.sessionManager = chat.NewManager(nil, a.newChat, nil)
		t.Cleanup(a.sessionManager.Close)
		root, actor := a.projectRoot, a.teamUI.actor
		s, err := a.teamRuntime.Repository(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		bot := a.teamUI.bots[1]
		if err := s.SetProjectBots(context.Background(), bot.Team, actor, root, nil, []string{bot.ID}); err != nil {
			t.Fatal(err)
		}
		first, err := s.CreateProjectContext(context.Background(), bot.Team, actor, root, bot.ID)
		if err != nil {
			t.Fatal(err)
		}
		second, err := s.CreateProjectContext(context.Background(), bot.Team, actor, root, bot.ID)
		if err != nil {
			t.Fatal(err)
		}
		state := &projectSidebarState{teamID: bot.Team, actor: actor, loaded: true, contexts: []team.Context{first, second}, known: map[string]bool{first.ID: true, second.ID: true}}
		a.projectSidebar = map[string]*projectSidebarState{root: state}
		var jobs []func()
		a.teamUI.work = func(job func()) { jobs = append(jobs, job) }
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Fill().Children(func() { a.sidebarProjectBotRows(c, root, state, false, nil) })
		}, 400, 600)
		tt.Frame()
		if err := tt.Click("项目侧栏 Bot 会话 " + first.ID); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if err := tt.Click("项目侧栏 Bot 会话 " + second.ID); err != nil {
			t.Fatal(err)
		}
		if len(jobs) != 2 {
			t.Fatalf("expected two reads, got %d", len(jobs))
		}
		if newerFinishesFirst {
			jobs[1]()
			jobs[0]()
		} else {
			jobs[0]()
			jobs[1]()
		}
		if a.chat.TeamContextID() != second.ID {
			t.Fatalf("latest selection did not win (newer first=%v): %q", newerFinishesFirst, a.chat.TeamContextID())
		}
	}
}

func TestProjectPendingOpenDoesNotOverrideReselectedCurrentSession(t *testing.T) {
	a := groupTestApp(t)
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	root, actor, bot := a.projectRoot, a.teamUI.actor, a.teamUI.bots[1]
	s, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetProjectBots(context.Background(), bot.Team, actor, root, nil, []string{bot.ID}); err != nil {
		t.Fatal(err)
	}
	binding, err := s.CreateProjectContext(context.Background(), bot.Team, actor, root, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	current := a.sessionManager.Open(root, "current", nil)
	a.chat, a.chats[0] = current, current
	var jobs []func()
	a.teamUI.work = func(job func()) { jobs = append(jobs, job) }
	a.openSidebarProjectContext(binding, root, actor, false, false)
	a.showExistingOrManagedSession(current)
	jobs[0]()
	if a.chat != current {
		t.Fatal("pending open replaced the reselected conversation")
	}
}

func TestCreatedProjectSessionSurvivesNewerSelection(t *testing.T) {
	a := groupTestApp(t)
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	root, actor, bot := a.projectRoot, a.teamUI.actor, a.teamUI.bots[1]
	s, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetProjectBots(context.Background(), bot.Team, actor, root, nil, []string{bot.ID}); err != nil {
		t.Fatal(err)
	}
	existing, err := s.CreateProjectContext(context.Background(), bot.Team, actor, root, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	a.openProject(root)
	a.ensureProjectPage(root)
	var jobs []func()
	a.teamUI.work = func(job func()) { jobs = append(jobs, job) }
	a.openProjectContext(team.Context{Bot: bot.ID}, true)
	a.openSidebarProjectContext(existing, root, actor, false, false)
	if len(jobs) != 2 {
		t.Fatalf("expected two pending requests, got %d", len(jobs))
	}
	jobs[0]()
	jobs[1]()
	if a.chat.TeamContextID() != existing.ID {
		t.Fatal("created session superseded the newer selection")
	}
	contexts, err := s.ProjectContexts(context.Background(), bot.Team, actor, root)
	if err != nil || len(contexts) != 2 {
		t.Fatalf("created session was lost: %+v %v", contexts, err)
	}
	if a.projectPage.loading {
		t.Fatal("superseded creation left project busy")
	}
}
