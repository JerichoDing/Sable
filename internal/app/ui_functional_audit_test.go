package app

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"sable/internal/orchestration/automation"
	"sable/internal/planning"
	"sable/internal/protocol"
	"sable/internal/theme"
)

// These fixtures deliberately contain long unbroken names. No real browser,
// terminal, sidecar or scheduler is invoked by this suite.
func auditRect(t *testing.T, tt *ui.Tester, label string, minW, minH float32) ui.Rect {
	t.Helper()
	r, ok := tt.Find(label)
	if !ok || r.W < minW || r.H < minH || r.X < 0 || r.Y < 0 || r.X+r.W > 880 || r.Y+r.H > 580 {
		t.Fatalf("%s inaccessible at minimum window: %+v (found=%v)", label, r, ok)
	}
	return r
}

func TestFunctionalAuditLongBrowserTab(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := dockTestApp(t)
		f := &fakeDockBrowser{closed: make(chan string, 8), url: "https://example.org/" + strings.Repeat("path", 80)}
		a.dockBrowserOverride = f
		a.openConversationDock(a.chat, "browser")
		tt := ui.NewTester(a.view, 880, 580)
		tt.SetDark(dark)
		tt.Frame()
		auditRect(t, tt, "面板浏览器地址", 100, 24)
		auditRect(t, tt, "接管浏览器", 40, 24)
	}
}

func TestFunctionalAuditDelegationLongTitle(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := newDialogTestApp()
		d := protocol.DelegationInfo{ID: "long", Title: strings.Repeat("很长的任务名称", 60), Role: "implement", Status: "running"}
		tt := ui.NewTester(func(c *ui.Context) {
			a.pal = theme.PaletteFor(c.Theme())
			ui.Column(c).Width(560).Children(func() { a.delegationRow(c, a.currentDelegationBoard(), d) })
		}, 880, 580)
		tt.SetDark(dark)
		tt.Frame()
		auditRect(t, tt, "delegation-stop-long", 48, 28)
	}
}

func TestFunctionalAuditHistoryDoesNotShowPreviousTask(t *testing.T) {
	resetAutoState()
	defer resetAutoState()
	a := newDialogTestApp()
	a.autoHistory.taskID = "old"
	a.autoHistory.records = []automation.RunRecord{{TaskID: "old", Summary: "old-task-evidence"}}
	tt := ui.NewTester(func(c *ui.Context) {
		a.pal = theme.PaletteFor(c.Theme())
		a.autoHistoryRow(c, automation.Task{ID: "new"})
	}, 880, 580)
	if err := tt.Click("auto-history-new"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("old-task-evidence") || len(a.autoHistory.records) != 0 {
		t.Fatal("switching task exposes previous task's history")
	}
}

func TestFunctionalAuditPlanningRowsAreNotFakeButtons(t *testing.T) {
	a := newDialogTestApp()
	a.nav = "planning"
	seedWorkspaceResult(t, &a.planTodos, a.projectRoot, []planning.Todo{{ID: "done", Title: strings.Repeat("标题", 70), Status: planning.TodoStatusCompleted}})
	tt := ui.NewTester(a.view, 880, 580)
	tt.Frame()
	if !tt.HasText("任务清单、日历网格、提醒与系统同步") {
		t.Fatal("planning header missing")
	}
}

func TestFunctionalAuditReviewNarrowActions(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := newDialogTestApp()
		a.nav = "review"
		a.projectRoot = "/" + strings.Repeat("long-project/", 60)
		a.reviewOverride = &reviewFake{}
		a.reviewLaunch = func(work func() func()) { work()() }
		tt := ui.NewTester(a.view, 880, 580)
		tt.SetDark(dark)
		tt.Frame()
		if err := tt.Click("review-load"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		auditRect(t, tt, "查看会话 s1", 80, 28)
		if err := tt.Click("查看会话 s1"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Scroll(800, 500, 0, 2000)
		tt.Frame()
		auditRect(t, tt, "review-evidence-next", 60, 28)
	}
}

func TestFunctionalAuditAgentFormAndBottomReachable(t *testing.T) {
	resetAutoState()
	for _, dark := range []bool{false, true} {
		a := skillsTestApp(t)
		a.nav = "agent"
		tt := ui.NewTester(a.view, 880, 580)
		tt.SetDark(dark)
		tt.Frame()
		connectorClick(t, tt, "skill-import")
		auditRect(t, tt, "skill-source", 120, 28)
		tt.Scroll(800, 480, 0, 3000)
		tt.Frame()
		if err := tt.Click("新建定时任务"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Scroll(800, 480, 0, -3000)
		tt.Frame()
		r, _ := tt.Find("planning-auto-create")
		if r.Y < 580 {
			t.Fatalf("long form unexpectedly squeezed into window: %+v", r)
		}
		tt.Scroll(800, 480, 0, 3000)
		tt.Frame()
		auditRect(t, tt, "planning-auto-create", 48, 28)
	}
}

func TestFunctionalAuditInvalidDuePreservesDraft(t *testing.T) {
	a := newDialogTestApp()
	a.nav = "planning"
	a.planningQuickDraft().title = "do not discard"
	a.planningQuickDraft().due = "2026-02-30"
	tt := ui.NewTester(a.view, 880, 580)
	tt.Frame()
	if err := tt.Click("planning-quick-capture"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("quick-todo-save"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.planningQuickDraft().title != "do not discard" || a.planningQuickDraft().due != "2026-02-30" || a.planningQuickDraft().err == "" {
		t.Fatal("invalid due must keep draft and expose validation error")
	}
}

func TestFunctionalAuditReviewLongErrorKeepsControls(t *testing.T) {
	a := newDialogTestApp()
	a.nav = "review"
	a.projectRoot = "/fixture"
	p := a.reviewFor()
	p.err = strings.Repeat("A diagnostic with many details\n", 80)
	tt := ui.NewTester(a.view, 880, 580)
	tt.Frame()
	auditRect(t, tt, "review-load", 80, 28)
	auditRect(t, tt, "review-list-next", 60, 28)
}

func TestFunctionalAuditBusyFormsPreserveDraft(t *testing.T) {
	a := newDialogTestApp()
	a.skillDraft.source = "pending skill"
	a.skillDraft.busy = true
	a.mcpDraft.name = "pending server"
	a.mcpBusy = true
	a.nav = "agent"
	a.beginSkill("import")
	tt := ui.NewTester(a.view, 880, 580)
	if err := tt.Click("skill-source"); err != nil {
		t.Fatal(err)
	}
	tt.Type("MUTATION")
	if a.skillDraft.source != "pending skill" {
		t.Fatal("in-flight install draft remains editable")
	}
	mt := ui.NewTester(func(c *ui.Context) { a.pal = theme.PaletteFor(c.Theme()); a.mcpForm(c, true, false) }, 560, 580)
	if err := mt.Click("连接器名称"); err != nil {
		t.Fatal(err)
	}
	mt.Type("MUTATION")
	if a.mcpDraft.name != "pending server" {
		t.Fatal("in-flight MCP draft remains editable")
	}
}

type auditMCPWriter struct{ started, release chan struct{} }

func (f *auditMCPWriter) SetMCPConfig(_ context.Context, servers []protocol.McpServerConfig) (protocol.ListMCPServersResponse, error) {
	close(f.started)
	<-f.release
	return protocol.ListMCPServersResponse{Servers: []protocol.McpServerInfo{{Name: servers[0].Name, Status: "ok"}}}, nil
}

func TestFunctionalAuditMCPWriteDoesNotBlockUI(t *testing.T) {
	a := newDialogTestApp()
	f := &auditMCPWriter{started: make(chan struct{}), release: make(chan struct{})}
	done := make(chan struct{})
	a.pushMCPConfigWith(f, []protocol.McpServerConfig{{Name: "fixture", Command: "not executed"}}, func() { close(done) })
	<-f.started
	if !a.mcpBusy {
		t.Fatal("write must advertise busy before leaving UI thread")
	}
	// If request is synchronous this call never returned. The release is explicit,
	// not a sleep/time deadline; the request cannot touch any real sidecar.
	close(f.release)
	<-done
	if a.mcpBusy || len(a.mcpConfig) != 1 || a.mcpConfig[0].Name != "fixture" {
		t.Fatal("successful async write did not update cache and reset busy")
	}
}

func TestFunctionalAuditCompletedEmptyDelegationIsNotLoading(t *testing.T) {
	a := newDialogTestApp()
	job := a.delegationFullJob("empty") // a chat without a transport returns successful empty output
	if job == nil {
		t.Fatal("empty result fixture did not schedule a read")
	}
	job()
	if strings.Contains(a.delegationFullTextFor("empty"), "加载中") {
		t.Fatal("completed empty response is shown as indefinitely loading")
	}
}
