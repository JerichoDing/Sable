package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"sable/internal/chat"
	"sable/internal/protocol"
	"sable/internal/team"
	"sable/internal/theme"
)

func TestProjectSidebarPreviewFollowsLayoutAndGrouping(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := groupTestApp(t)
		root := a.projectRoot
		a.projectRoots = []string{root}
		binding := team.Context{ID: "context", Team: a.teamUI.teamID, Name: "Research", ProjectTitle: "项目计划"}
		state := &projectSidebarState{teamID: a.teamUI.teamID, actor: a.teamUI.actor, loaded: true,
			contexts: []team.Context{binding}, known: map[string]bool{"context": true}, previews: map[string]string{"context": "最近一条回复"}}
		a.projectSidebar = map[string]*projectSidebarState{root: state}
		tt := ui.NewTester(func(c *ui.Context) { ui.Column(c).Fill().Children(func() { a.sidebarProjectBotSessions(c, root) }) }, 320, 580)
		tt.SetDark(dark)
		tt.Frame()
		compact := foundationRect(t, tt, "项目侧栏 Bot 会话 context")
		if _, ok := tt.Find("项目会话摘要 context 最近一条回复"); ok {
			t.Fatal("compact layout displayed a preview")
		}
		a.sidebarSessionPreview = true
		tt.Frame()
		preview := foundationRect(t, tt, "项目侧栏 Bot 会话 context")
		if preview.H != theme.SessionRowHeight || preview.H <= compact.H {
			t.Fatal("preview layout did not grow the row")
		}
		if _, ok := tt.Find("项目会话摘要 context 最近一条回复"); !ok {
			t.Fatal("latest project response missing")
		}
		state.previews["context"] = ""
		tt.Frame()
		if _, ok := tt.Find("项目会话摘要 context 暂无消息"); !ok {
			t.Fatal("empty project session has no empty preview")
		}
	}
}

func TestProjectDetailsPreviewWithCompactSidebar(t *testing.T) {
	a := groupTestApp(t)
	root := a.projectRoot
	a.projectRoots = []string{root}
	a.openProject(root)
	tt := ui.NewTester(a.view, 1000, 850)
	tt.Frame()
	binding := team.Context{ID: "context", Team: a.teamUI.teamID, Name: "Research", ProjectRoot: root, ProjectTitle: "项目计划"}
	a.projectSidebar[root] = &projectSidebarState{teamID: a.teamUI.teamID, actor: a.teamUI.actor, loaded: true, previewLoaded: true,
		contexts: []team.Context{binding}, known: map[string]bool{"context": true}, previews: map[string]string{"context": "最近一条回复"}}
	tt.Frame()
	if _, ok := tt.Find("项目详情会话摘要 context 最近一条回复"); !ok {
		t.Fatal("project details omitted the latest message in compact mode")
	}
	if _, ok := tt.Find("项目会话摘要 context 最近一条回复"); ok {
		t.Fatal("project details changed the compact sidebar layout")
	}
}

func TestProjectDetailsUsesLiveSessionTitle(t *testing.T) {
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
	a.openProject(root)
	tt := ui.NewTester(a.view, 1000, 850)
	tt.Frame()
	binding.ProjectTitle = "旧标题"
	a.projectSidebar[root] = &projectSidebarState{teamID: a.teamUI.teamID, actor: a.teamUI.actor, loaded: true, previewLoaded: true,
		contexts: []team.Context{binding}, known: map[string]bool{"context": true}, previews: map[string]string{"context": "最近回复"}}
	tt.Frame()
	row, ok := tt.Access("项目 Bot 会话 context")
	if !ok || row.Description != "实时标题 · Research" {
		t.Fatalf("project page did not use the live title: %+v", row)
	}
	if !tt.HasText("实时标题") {
		t.Fatal("live title was not rendered")
	}
}

func TestProjectDetailsLoadsMissingPreview(t *testing.T) {
	a := groupTestApp(t)
	root := a.projectRoot
	state := &projectSidebarState{teamID: a.teamUI.teamID, actor: a.teamUI.actor, loaded: true}
	a.projectSidebar = map[string]*projectSidebarState{root: state}
	var jobs []func()
	a.teamUI.work = func(fn func()) { jobs = append(jobs, fn) }
	a.nav, a.projectDetailRoot = "project", root
	if next := a.ensureProjectSidebar(root); next == state || !next.loading || len(jobs) != 1 {
		t.Fatal("project details did not request a missing preview")
	}
	jobs[0]()
	if next := a.projectSidebar[root]; next.loading || !next.previewLoaded {
		t.Fatal("project details preview read did not complete")
	}
}

func TestProjectPreviewInvalidatesInFlightReadOutsideProject(t *testing.T) {
	a := groupTestApp(t)
	root := a.projectRoot
	a.nav = "project"
	state := &projectSidebarState{teamID: a.teamUI.teamID, actor: a.teamUI.actor, loaded: true,
		contexts: []team.Context{{ID: "context", SessionID: "session"}}}
	a.projectSidebar = map[string]*projectSidebarState{root: state}
	var jobs []func()
	a.teamUI.work = func(fn func()) { jobs = append(jobs, fn) }
	a.refreshProjectSidebar(root)
	current := a.projectSidebar[root]
	a.nav = "chat"
	a.refreshProjectPreviewOnEvent(protocol.Event{Type: protocol.EventMessageEnd, SessionID: "session", Role: "assistant"})
	jobs[0]()
	if current.previewLoaded {
		t.Fatal("older preview read masked a later message")
	}
	a.nav = "project"
	if next := a.ensureProjectSidebar(root); next == current || !next.loading || len(jobs) != 2 {
		t.Fatal("returning to project did not reload the stale preview")
	}
}

func TestProjectPreviewRefreshFencesOlderReads(t *testing.T) {
	a := groupTestApp(t)
	a.sidebarSessionPreview = true
	root := a.projectRoot
	old := &projectSidebarState{teamID: a.teamUI.teamID, actor: a.teamUI.actor, loaded: true, loading: true,
		contexts: []team.Context{{ID: "context", SessionID: "session"}}, previews: map[string]string{"context": "旧回复"}}
	a.projectSidebar = map[string]*projectSidebarState{root: old}
	var jobs []func()
	a.teamUI.work = func(fn func()) { jobs = append(jobs, fn) }
	a.refreshProjectPreviewOnEvent(protocol.Event{Type: protocol.EventMessageEnd, SessionID: "other", Role: "assistant"})
	if len(jobs) != 0 {
		t.Fatal("unrelated session refreshed the project")
	}
	a.refreshProjectPreviewOnEvent(protocol.Event{Type: protocol.EventMessageEnd, SessionID: "session", Role: "user"})
	current := a.projectSidebar[root]
	if current == old || !current.loading || current.previews["context"] != "旧回复" || len(jobs) != 1 {
		t.Fatal("new message did not retain the previous preview while refreshing")
	}
}

func TestProjectPreviewRefreshOnSessionChangeFencesLoadingState(t *testing.T) {
	a := groupTestApp(t)
	root := a.projectRoot
	old := &projectSidebarState{teamID: a.teamUI.teamID, actor: a.teamUI.actor, loading: true,
		previews: map[string]string{"context": "原摘要"}}
	a.projectSidebar = map[string]*projectSidebarState{root: old}
	var jobs []func()
	a.teamUI.work = func(fn func()) { jobs = append(jobs, fn) }
	a.refreshProjectPreviewForRoot(root)
	if len(jobs) != 0 || a.projectSidebar[root] != old {
		t.Fatal("compact layout unexpectedly loaded previews")
	}
	a.sidebarSessionPreview = true
	a.refreshProjectPreviewForRoot(root)
	next := a.projectSidebar[root]
	if next == old || !next.loading || next.previews["context"] != "原摘要" || len(jobs) != 1 {
		t.Fatal("session change did not replace an in-flight read while retaining the preview")
	}
	jobs[0]()
	if a.projectSidebar[root] != next || next.loading {
		t.Fatal("latest preview read did not settle")
	}
}
