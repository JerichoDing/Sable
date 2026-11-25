package app

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"sable/internal/chat"
	"sable/internal/orchestration/collab"
	"sable/internal/protocol"
	"sable/internal/theme"
)

// TestDelegationBoard 看板渲染：空态 → 三态行（PP-06 Task 6）。
func TestDelegationBoard(t *testing.T) {
	a := newDialogTestApp()
	a.nav = "agent"
	tt := ui.NewTester(a.view, theme.WindowWidth, theme.WindowHeight)
	tt.Frame()
	if !tt.HasText("协作子 Agent") {
		t.Fatal("看板区缺失")
	}
	if !tt.HasText("无委派") {
		t.Fatal("空态文案缺失")
	}

	// 注入三态（直接走 chat 缓存注入面——fake client 无事件流）。
	a.chat.SetDelegationsForTesting([]protocol.DelegationInfo{
		{ID: "d1", ParentID: "p", Status: "running", Task: "调研依赖", Title: "调研 A", Role: "explore"},
		{ID: "d2", ParentID: "p", Status: "completed", Task: "写方案", Title: "方案 B", ResultPreview: "结论预览文本"},
		{ID: "d3", ParentID: "p", Status: "failed", Task: "跑基准", Title: "基准 C", Error: "401"},
	})
	tt.Frame()
	for _, want := range []string{"运行中", "已完成", "失败", "调研 A", "方案 B", "401"} {
		if !tt.HasText(want) {
			t.Fatalf("看板缺 %q", want)
		}
	}
	// running 行有停止按钮；completed 行有全文按钮。
	if _, ok := tt.Find("delegation-stop-d1"); !ok {
		t.Fatal("running 行缺停止按钮")
	}
	if _, ok := tt.Find("delegation-full-d2"); !ok {
		t.Fatal("completed 行缺全文按钮")
	}
	// 终态行没有停止按钮。
	if _, ok := tt.Find("delegation-stop-d2"); ok {
		t.Fatal("completed 行不应有停止按钮")
	}
}

// TestDelegationStatusColorMap 状态色点映射（矩阵）。
func TestDelegationStatusColorMap(t *testing.T) {
	a := newDialogTestApp()
	a.nav = "agent"
	tt := ui.NewTester(a.view, theme.WindowWidth, theme.WindowHeight)
	tt.Frame()
	if a.delegationStatusColor("running") != a.pal.Accent {
		t.Fatal("running 应 Accent")
	}
	for _, status := range []string{"failed", "stopped", "interrupted"} {
		if a.delegationStatusColor(status) != a.pal.Danger {
			t.Fatalf("%s 应 Danger", status)
		}
	}
	if a.delegationStatusColor("completed") != a.pal.Success {
		t.Fatal("completed 应 Success")
	}
	if a.delegationStatusColor("pending") != a.pal.Muted {
		t.Fatal("pending 应 Muted")
	}
}

type delegationSessionClient struct {
	sidebarFixtureClient
	session string
}

func (c *delegationSessionClient) CreateSession(context.Context, protocol.SessionRequest) (protocol.SessionResponse, error) {
	return protocol.SessionResponse{SessionID: c.session}, nil
}

func seedCollabDelegation(t *testing.T, a *App, id, fullText string) {
	t.Helper()
	if a.collabDBPath == "" {
		a.collabDBPath = filepath.Join(t.TempDir(), "collab.db")
		t.Cleanup(func() { a.closeOrchestrationServices() })
	}
	coord, _ := a.collabHost()
	if coord == nil || a.collabStore == nil {
		t.Fatal("collab host unavailable")
	}
	now := time.Now()
	scope, err := a.collabStore.EnsureActiveScope(context.Background(), "parent", now, time.Hour)
	if err != nil {
		t.Fatalf("ensure scope failed: %v", err)
	}
	nowMs := now.UnixMilli()
	rec := collab.Delegation{
		ID:              id,
		ParentSessionID: "parent",
		ChildSessionID:  "child-" + id,
		ScopeID:         scope.ScopeID,
		Role:            "explore",
		Task:            "task",
		Status:          collab.StatusCompleted,
		ResultText:      fullText,
		ResultPreview:   fullText,
		CreatedAt:       nowMs,
		UpdatedAt:       nowMs,
	}
	if err := a.collabStore.SaveDelegation(context.Background(), rec); err != nil {
		t.Fatalf("seed delegation failed: %v", err)
	}
}

func TestDelegationFullBindsFetchAndPublicationToOwner(t *testing.T) {
	const id = "same-delegation"
	a := newDialogTestApp()
	seedCollabDelegation(t, a, id, "old text")
	old := &delegationSessionClient{session: "same-session"}
	a.chat.AttachClient(nil, t.TempDir(), old)
	first := a.currentDelegationBoard()
	first.results.Toggle(id)
	stale := a.delegationFullJob(id)
	if stale == nil || a.delegationFullJob(id) != nil {
		t.Fatal("missing initial load or accepted duplicate")
	}

	// Replacement model must not inherit expansion, loading/error state, or previous board results.
	fresh := &delegationSessionClient{session: old.session}
	a.chat = chat.New("")
	a.chat.AttachClient(nil, first.owner.project, fresh)
	second := a.currentDelegationBoard()
	if second == first || second.results.IsExpanded(id) || second.results.Current(id).Busy {
		t.Fatal("new chat inherited expansion/loading")
	}
	current := a.delegationFullJob(id)
	if current == nil {
		t.Fatal("old in-flight request suppressed the new chat's read")
	}
	stale()
	if s := second.results.Current(id); !s.Busy || s.Loaded || s.Err != "" {
		t.Fatal("late success changed new chat state")
	}
	seedCollabDelegation(t, a, id, "new text")
	current()
	if got := a.delegationFullTextFor(id); got != "new text" || a.delegationFullJob(id) != nil {
		t.Fatalf("current success not cached: %q", got)
	}

	other := &App{chat: a.chat, projectRoot: a.projectRoot}
	other.currentDelegationBoard().results.Toggle(id)
	if other.delegationFullTextFor(id) == "new text" || second.results.IsExpanded(id) {
		t.Fatal("two App instances share a board")
	}
}

func TestDelegationFullManagedSelectionABABetweenFrames(t *testing.T) {
	root := t.TempDir()
	a := &App{projectRoot: root, sessionManager: chat.NewManager(nil, nil, nil)}
	t.Cleanup(a.sessionManager.Close)
	seedCollabDelegation(t, a, "d", "")
	first := a.sessionManager.Open(root, "first", nil)
	second := a.sessionManager.Open(root, "second", nil)
	a.showManagedSession(nil, first)
	stale := a.delegationFullJob("d")
	a.showManagedSession(nil, second)
	a.showManagedSession(nil, first)
	current := a.delegationFullJob("d")
	if stale == nil || current == nil {
		t.Fatal("returning to the same chat inherited a pending read from before the switch")
	}
	stale()
	if got := a.delegationFullTextFor("d"); got != "（加载中…）" {
		t.Fatalf("stale completion replaced the current pending read: %q", got)
	}
	current()
	if got := a.delegationFullTextFor("d"); got != "（无输出）" {
		t.Fatalf("current completion was discarded: %q", got)
	}
}

func TestDelegationFullSessionABAAndRetry(t *testing.T) {
	a := newDialogTestApp()
	a.collabDBPath = filepath.Join(t.TempDir(), "collab.db")
	t.Cleanup(func() { a.closeOrchestrationServices() })
	client := &delegationSessionClient{session: "A"}
	a.chat.AttachClient(nil, t.TempDir(), client)
	old := a.delegationFullJob("d")
	a.chat.SetDelegationsForTesting([]protocol.DelegationInfo{{ID: "d", Status: "running"}})
	client.session = "B"
	a.chat.NewSession()
	if rows := a.chat.Delegations(); len(rows) != 0 {
		t.Fatal("new session inherited the previous session's delegation stop action", rows)
	}
	// A/B/A may all happen before the view or an RPC callback runs.
	client.session = "A"
	a.chat.NewSession()
	current := a.delegationFullJob("d")
	if old == nil || current == nil {
		t.Fatal("session ABA did not start a new generation")
	}
	// Missing record triggers not-found error.
	old()
	b := a.currentDelegationBoard()
	if s := b.results.Current("d"); !s.Busy || s.Err != "" {
		t.Fatal("old failure won the ABA race")
	}
	current()
	if s := a.delegationFullTextFor("d"); !strings.Contains(s, "加载失败") || b.results.Current("d").Busy {
		t.Fatalf("current error was hidden: %q", s)
	}
	retry := a.delegationFullJob("d")
	if retry == nil || b.results.Current("d").Err != "" {
		t.Fatal("reopen did not retry and clear the old error")
	}
	seedCollabDelegation(t, a, "d", "")
	retry()
	if got := a.delegationFullTextFor("d"); got != "（无输出）" || a.delegationFullJob("d") != nil {
		t.Fatalf("successful empty result not cached: %q", got)
	}

	// A project switch on the same chat and session also invalidates its ID space.
	a.projectRoot = "different project"
	if got := a.delegationFullTextFor("d"); got == "（无输出）" {
		t.Fatal("old project result survived a workspace switch")
	}
}
