package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/chat"
	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/theme"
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
	tt.Frame() // agentView 内 a.pal = PaletteFor(c.Theme()) 已完成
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

// A queued job can be run after the same ID is visible under another owner.
// No native window, sidecar, goroutine scheduling or wall clock is needed.
type delegationResultClient struct {
	sidebarFixtureClient
	session, text string
	err           error
	requests      []protocol.GetDelegationResultsRequest
}

func (c *delegationResultClient) CreateSession(context.Context, protocol.SessionRequest) (protocol.SessionResponse, error) {
	return protocol.SessionResponse{SessionID: c.session}, nil
}

func (c *delegationResultClient) GetDelegationResults(_ context.Context, req protocol.GetDelegationResultsRequest) (protocol.GetDelegationResultsResponse, error) {
	c.requests = append(c.requests, req)
	return protocol.GetDelegationResultsResponse{FullText: c.text}, c.err
}

func TestDelegationFullBindsFetchAndPublicationToOwner(t *testing.T) {
	const id = "same-delegation"
	a := newDialogTestApp()
	old := &delegationResultClient{session: "same-session", text: "old text"}
	a.chat.AttachClient(nil, t.TempDir(), old)
	first := a.currentDelegationBoard()
	first.results.Toggle(id)
	stale := a.delegationFullJob(id)
	if stale == nil || a.delegationFullJob(id) != nil {
		t.Fatal("missing initial load or accepted duplicate")
	}

	// Even the same session ID in a replacement model must not inherit expansion,
	// loading/error state, or the result fetched on a different transport.
	fresh := &delegationResultClient{session: old.session, text: "new text"}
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
	if len(old.requests) != 1 || old.requests[0].ID != id || !old.requests[0].Full || len(fresh.requests) != 0 {
		t.Fatal("stale worker fetched from the wrong transport")
	}
	if s := second.results.Current(id); !s.Busy || s.Loaded || s.Err != "" {
		t.Fatal("late success changed new chat state")
	}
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
	client := &delegationResultClient{session: "A"}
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
	client.err = errors.New("old failure")
	old()
	b := a.currentDelegationBoard()
	if s := b.results.Current("d"); !s.Busy || s.Err != "" {
		t.Fatal("old failure won the ABA race")
	}
	client.err = errors.New("current failure")
	current()
	if s := a.delegationFullTextFor("d"); !strings.Contains(s, "current failure") || b.results.Current("d").Busy {
		t.Fatalf("current error was hidden: %q", s)
	}
	retry := a.delegationFullJob("d")
	if retry == nil || b.results.Current("d").Err != "" {
		t.Fatal("reopen did not retry and clear the old error")
	}
	client.err = nil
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
