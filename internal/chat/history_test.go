package chat

import (
	"context"
	"errors"
	"github.com/egoist/mygo/ui"
	"sable/internal/protocol"
	"sable/internal/theme"
	"strings"
	"sync"
	"testing"
	"time"
)

type historyTestClient struct {
	failRestore bool
	*managerClient
	lock        sync.Mutex
	archived    bool
	archiveErr  error
	archiveGate <-chan struct{}
	pinned      bool
	pinErr      error
	pinGate     <-chan struct{}
	name        string
	renameErr   error
	renameGate  <-chan struct{}
	promptErr   error
	readErr     error
	reads       []protocol.ReadSessionRequest
	searches    []protocol.SearchSessionsRequest
}

func (c *historyTestClient) Prompt(ctx context.Context, r protocol.PromptRequest) error {
	c.lock.Lock()
	err := c.promptErr
	c.lock.Unlock()
	if err != nil {
		return err
	}
	if err := c.managerClient.Prompt(ctx, r); err != nil {
		return err
	}
	return nil
}

func (c *historyTestClient) CreateSession(ctx context.Context, r protocol.SessionRequest) (protocol.SessionResponse, error) {
	if c.failRestore {
		return protocol.SessionResponse{}, errors.New("model unavailable")
	}
	return c.managerClient.CreateSession(ctx, r)
}

func (c *historyTestClient) SetSessionArchived(_ context.Context, r protocol.SetSessionArchivedRequest) error {
	if c.archiveGate != nil {
		<-c.archiveGate
	}
	c.lock.Lock()
	defer c.lock.Unlock()
	if c.archiveErr != nil {
		return c.archiveErr
	}
	c.archived = r.Archived
	if r.Archived {
		c.pinned = false
	}
	return nil
}
func (c *historyTestClient) SetSessionPinned(_ context.Context, r protocol.SetSessionPinnedRequest) error {
	if c.pinGate != nil {
		<-c.pinGate
	}
	c.lock.Lock()
	defer c.lock.Unlock()
	if c.pinErr != nil {
		return c.pinErr
	}
	if c.archived && r.Pinned {
		return errors.New("archived session cannot be pinned")
	}
	c.pinned = r.Pinned
	return nil
}
func (c *historyTestClient) RenameSession(_ context.Context, r protocol.RenameSessionRequest) error {
	if c.renameGate != nil {
		<-c.renameGate
	}
	c.lock.Lock()
	defer c.lock.Unlock()
	if c.renameErr != nil {
		return c.renameErr
	}
	c.name = r.Name
	return nil
}
func (c *historyTestClient) ListSessions(_ context.Context, r protocol.ListSessionsRequest) (protocol.ListSessionsResponse, error) {
	c.lock.Lock()
	defer c.lock.Unlock()
	return protocol.ListSessionsResponse{Sessions: []protocol.SessionInfo{{ID: "stored", Cwd: r.ProjectRoot, Name: c.name, FirstMessage: "history", Archived: c.archived, Pinned: c.pinned}}}, nil
}
func (c *historyTestClient) SearchSessions(_ context.Context, r protocol.SearchSessionsRequest) (protocol.SearchSessionsResponse, error) {
	c.lock.Lock()
	defer c.lock.Unlock()
	c.searches = append(c.searches, r)
	return protocol.SearchSessionsResponse{Sessions: []protocol.SessionInfo{{ID: "stored", Cwd: r.ProjectRoots[0], Name: c.name, FirstMessage: "history", Archived: c.archived}}, Total: 1, NextOffset: -1}, nil
}
func (c *historyTestClient) ReadSession(_ context.Context, r protocol.ReadSessionRequest) (protocol.ReadSessionResponse, error) {
	c.lock.Lock()
	defer c.lock.Unlock()
	c.reads = append(c.reads, r)
	if c.readErr != nil {
		return protocol.ReadSessionResponse{}, c.readErr
	}
	text, next := "first", 1
	if r.Offset == 1 {
		text, next = "second", -1
	}
	return protocol.ReadSessionResponse{Events: []protocol.Event{{Type: protocol.EventMessageEnd, SessionID: r.SessionID, Role: "user", Text: text, Replay: true}, {Type: protocol.EventMessageEnd, SessionID: r.SessionID, Role: "assistant", Text: "answer " + text, Replay: true}}, NextOffset: next, Revision: "v1", Total: 4}, nil
}

func TestHistoryReloadAndPageFailurePreserveTranscript(t *testing.T) {
	h, client := historyFixture(t)
	ch := h.manager.Inspect(t.TempDir(), "stored")
	h.until(t, func() bool { return !ch.history.loading })
	tt := ui.NewTester(func(c *ui.Context) { ch.View(c) }, 1100, 800)
	tt.Frame()
	client.lock.Lock()
	client.readErr = errors.New("temporary failure")
	client.lock.Unlock()
	if err := tt.Click("重新加载历史记录"); err != nil {
		t.Fatal(err)
	}
	h.until(t, func() bool { return !ch.history.loading })
	if len(ch.messages) != 2 || ch.messages[0].text != "first" || ch.history.next != 1 || ch.history.err == "" {
		t.Fatal("failed reload discarded the existing transcript or cursor")
	}
	client.lock.Lock()
	client.readErr = nil
	client.lock.Unlock()
	tt.Frame()
	if err := tt.Click("重新加载历史记录"); err != nil {
		t.Fatal(err)
	}
	h.until(t, func() bool { return !ch.history.loading })
	if len(ch.messages) != 2 || ch.history.err != "" {
		t.Fatal("successful reload did not replace the transcript")
	}
	client.lock.Lock()
	client.readErr = errors.New("page failure")
	client.lock.Unlock()
	tt.Frame()
	if err := tt.Click("加载后续历史记录"); err != nil {
		t.Fatal(err)
	}
	h.until(t, func() bool { return !ch.history.loading })
	if !ch.history.errMore || len(ch.messages) != 2 || ch.history.next != 1 {
		t.Fatal("failed page discarded the transcript or its offset")
	}
	client.lock.Lock()
	client.readErr = nil
	client.lock.Unlock()
	tt.Frame()
	if err := tt.Click("重试加载后续历史记录"); err != nil {
		t.Fatal(err)
	}
	h.until(t, func() bool { return !ch.history.loading })
	if len(ch.messages) != 4 || ch.messages[2].text != "second" || ch.history.err != "" {
		t.Fatal("page retry did not append the missing records")
	}
	client.lock.Lock()
	last := client.reads[len(client.reads)-1]
	client.lock.Unlock()
	if last.Offset != 1 || last.Revision != "v1" {
		t.Fatalf("retry requested the wrong page: %+v", last)
	}
}

func historyFixture(t *testing.T) (*managerHarness, *historyTestClient) {
	h := managerFixture(t)
	c := &historyTestClient{managerClient: h.client}
	h.manager.UseClient(c)
	return h, c
}

func TestHistoryReadDoesNotStartAgentAndContinueReplaysOnce(t *testing.T) {
	h, c := historyFixture(t)
	ch := h.manager.Inspect(t.TempDir(), "stored")
	h.until(t, func() bool { return !ch.history.loading })
	if len(ch.messages) != 2 || ch.messages[0].text != "first" || c.creates != 0 || ch.canSend() {
		t.Fatal("history initialized an agent or lost text")
	}
	ch.SendPrompt("must not run")
	select {
	case <-c.prompts:
		t.Fatal("read-only view submitted a prompt")
	default:
	}
	h.manager.readHistory(ch, false)
	h.until(t, func() bool { return !ch.history.loading })
	if len(ch.messages) != 4 || ch.messages[2].text != "second" || ch.history.next != -1 {
		t.Fatal("history pagination lost boundaries")
	}
	c.replay = true
	h.manager.continueHistory(ch)
	h.ready(t, ch)
	h.until(t, func() bool { return !ch.history.resuming })
	if ch.history.only || len(ch.messages) != 1 || ch.messages[0].text != "restored" || c.creates != 1 {
		t.Fatal("resume did not replace preview with authoritative replay")
	}
}

func TestArchiveRunningSessionHidesWithoutCancellingOrDiscardingDraft(t *testing.T) {
	h, c := historyFixture(t)
	root := t.TempDir()
	ch := h.manager.Open(root, "stored", nil)
	h.ready(t, ch)
	ch.SendPrompt("running")
	req := h.prompt(t)
	ch.input = "retained"
	h.manager.archiveSession(ch, root, "stored", true, nil)
	h.until(t, func() bool { return !h.manager.archiving["stored"] })
	if !ch.runActive || ch.input != "retained" || len(ch.sessions) != 0 || len(h.manager.backgroundRows()) != 1 {
		t.Fatal("archive did more than hide")
	}
	if h.manager.Inspect(root, "stored") != ch {
		t.Fatal("archive opening lost live model")
	}
	c.events <- protocol.Event{Type: protocol.EventSessionEnd, SessionID: "stored", RunID: req.RunID, Outcome: "succeeded"}
	h.until(t, func() bool { return !ch.runActive })
	c.lock.Lock()
	archived := c.archived
	c.lock.Unlock()
	if !archived {
		t.Fatal("completion unarchived session")
	}
	select {
	case <-c.aborts:
		t.Fatal("archive aborted run")
	default:
	}
	ch.OpenArchivedSessions()
	// The cached row can still have the live prompt's title while the stored
	// directory entry ("history") is being loaded into the dialog.
	h.until(t, func() bool {
		_, loading := ch.archivedSessionRows()
		return !loading
	})
	tt := ui.NewTester(ch.Navigation, 560, 580)
	tt.Frame()
	if err := tt.Click("恢复会话 history"); err != nil {
		t.Fatal(err)
	}
	h.until(t, func() bool { return !h.manager.archiving["stored"] })
	if len(ch.sessions) != 1 || len(ch.archivedSessions) != 0 {
		t.Fatal("explicit restore did not show session")
	}
}

func TestSendingArchivedSessionRestoresOnlyAfterAcceptedPrompt(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "accepted", true: "failed"}[fail], func(t *testing.T) {
			h, c := historyFixture(t)
			root := t.TempDir()
			ch := h.manager.Open(root, "stored", nil)
			h.ready(t, ch)
			h.manager.archiveSession(ch, root, "stored", true, nil)
			h.until(t, func() bool { return !h.manager.archiving["stored"] && ch.archived })
			if fail {
				c.lock.Lock()
				c.promptErr = errors.New("prompt rejected")
				c.lock.Unlock()
			}
			ch.input = "继续讨论"
			ch.send()
			if fail {
				h.until(t, func() bool { return !ch.runActive })
			} else {
				h.prompt(t)
				h.until(t, func() bool { return !ch.archived && !h.manager.archiving["stored"] })
			}
			c.lock.Lock()
			archived := c.archived
			c.lock.Unlock()
			if archived != fail {
				t.Fatalf("archived = %v after prompt failure = %v", archived, fail)
			}
		})
	}
}

type delayedAutoRestoreClient struct {
	*historyTestClient
	gate chan struct{}
}

func (c *delayedAutoRestoreClient) Prompt(ctx context.Context, req protocol.PromptRequest) error {
	if err := c.managerClient.Prompt(ctx, req); err != nil {
		return err
	}
	<-c.gate
	c.lock.Lock()
	c.archived = false // The real sidecar restores on prompt acceptance.
	c.lock.Unlock()
	return nil
}

func TestLatePromptDoesNotUndoNewArchiveChoice(t *testing.T) {
	h := managerFixture(t)
	c := &delayedAutoRestoreClient{historyTestClient: &historyTestClient{managerClient: h.client}, gate: make(chan struct{})}
	h.manager.UseClient(c)
	root := t.TempDir()
	ch := h.manager.Open(root, "stored", nil)
	h.ready(t, ch)
	ch.input = "继续讨论"
	ch.send()
	h.prompt(t)
	h.manager.archiveSession(ch, root, "stored", true, nil)
	if !h.manager.archiving["stored"] || h.manager.promptAcceptance["stored"] == nil {
		t.Fatal("archive did not wait for prompt acceptance")
	}
	close(c.gate)
	h.until(t, func() bool { return !h.manager.archiving["stored"] && ch.archived })
	h.until(t, func() bool { return h.manager.refreshing[root] == 0 })
	c.lock.Lock()
	archived := c.archived
	c.lock.Unlock()
	if !ch.archived || !archived {
		t.Fatal("late prompt overrode the newer archive choice")
	}
}

type delayedArchiveClient struct {
	*historyTestClient
	started chan struct{}
	gate    chan struct{}
}

func (c *delayedArchiveClient) SetSessionArchived(ctx context.Context, req protocol.SetSessionArchivedRequest) error {
	if req.Archived {
		close(c.started)
		<-c.gate
	}
	return c.historyTestClient.SetSessionArchived(ctx, req)
}

func (c *delayedArchiveClient) Prompt(ctx context.Context, req protocol.PromptRequest) error {
	c.lock.Lock()
	c.archived = false
	c.lock.Unlock()
	return c.managerClient.Prompt(ctx, req)
}

func TestLaterPromptWaitsForEarlierArchive(t *testing.T) {
	h := managerFixture(t)
	c := &delayedArchiveClient{historyTestClient: &historyTestClient{managerClient: h.client}, started: make(chan struct{}), gate: make(chan struct{})}
	h.manager.UseClient(c)
	root := t.TempDir()
	ch := h.manager.Open(root, "stored", nil)
	h.ready(t, ch)
	h.manager.archiveSession(ch, root, "stored", true, nil)
	<-c.started
	ch.input = "归档后继续"
	ch.send()
	if !ch.runActive || h.manager.archiveAcceptance["stored"] == nil {
		t.Fatal("later message did not wait for the archive")
	}
	close(c.gate)
	h.until(t, func() bool { return !h.manager.archiving["stored"] })
	req := h.prompt(t)
	if req.Text != "归档后继续" {
		t.Fatalf("lost queued prompt: %+v", req)
	}
	h.until(t, func() bool { return !h.manager.archiving["stored"] && h.manager.refreshing[root] == 0 && !ch.archived })
	c.lock.Lock()
	archived := c.archived
	c.lock.Unlock()
	if archived {
		t.Fatal("later accepted message did not restore the session")
	}
}

func TestUIHistoryReadMoreContinueAndProjectFilter(t *testing.T) {
	h, c := historyFixture(t)
	root := t.TempDir()
	h.manager.ProjectRoots = func() []string { return []string{root, "/other"} }
	ch := h.manager.Inspect(root, "stored")
	h.until(t, func() bool { return !ch.history.loading })
	tt := ui.NewTester(func(ctx *ui.Context) { ch.View(ctx); ch.NavigationSearch(ctx) }, 1100, 800)
	tt.Frame()
	if err := tt.Click("加载后续历史记录"); err != nil {
		t.Fatal(err)
	}
	h.until(t, func() bool { return !ch.history.loading })
	tt.Frame()
	if len(ch.messages) != 4 {
		t.Fatal("load button did not append history")
	}
	ch.navigationSearchOpen = true
	ch.searchHistory(false)
	h.until(t, func() bool { return !ch.historySearch.loading })
	tt.Frame()
	if err := tt.Click("历史项目范围"); err != nil {
		t.Fatal(err)
	}
	h.until(t, func() bool { return !ch.historySearch.loading })
	tt.Frame()
	c.lock.Lock()
	last := c.searches[len(c.searches)-1]
	c.lock.Unlock()
	if len(last.ProjectRoots) != 2 {
		t.Fatal("all-project scope not applied")
	}
	if err := tt.Click("历史筛选 已归档"); err != nil {
		t.Fatal(err)
	}
	h.until(t, func() bool { return !ch.historySearch.loading })
	tt.Frame()
	c.lock.Lock()
	last = c.searches[len(c.searches)-1]
	c.lock.Unlock()
	if last.Archive != "archived" {
		t.Fatal("archive filter not applied")
	}
	ch.navigationSearchOpen = false
	tt.Frame()
	if err := tt.Click("继续此会话"); err != nil {
		t.Fatal(err)
	}
	h.ready(t, ch)
	if ch.history.only || c.creates != 1 {
		t.Fatal("continue did not create session")
	}
}

func TestSessionPreviewBoundsUnicodeAndWhitespace(t *testing.T) {
	got := sessionPreview("  hello\n\t" + strings.Repeat("界", 500))
	if len([]rune(got)) != 201 || !strings.HasPrefix(got, "hello ") || !strings.HasSuffix(got, "…") {
		t.Fatalf("unbounded preview: %d", len([]rune(got)))
	}
}

func TestHistoryFailedContinueRetainsReadOnlyTranscript(t *testing.T) {
	h, c := historyFixture(t)
	ch := h.manager.Inspect(t.TempDir(), "stored")
	h.until(t, func() bool { return !ch.history.loading })
	c.failRestore = true
	h.manager.continueHistory(ch)
	h.ready(t, ch)
	if !ch.history.only || len(ch.messages) != 2 || ch.messages[0].text != "first" || ch.history.err == "" {
		t.Fatal("failed resume discarded readable history")
	}
	ch.resend()
	if len(ch.messages) != 2 {
		t.Fatal("read-only resend mutated history")
	}
}

func TestInspectArchivedHistoryDoesNotCreateActivePlaceholder(t *testing.T) {
	h, c := historyFixture(t)
	c.archived = true
	ch := h.manager.Inspect(t.TempDir(), "stored")
	if len(ch.sessions) != 0 {
		t.Fatal("opening history synthesized an active row")
	}
	h.until(t, func() bool { return !ch.history.loading && len(h.manager.directory[ch.projectRoot]) > 0 })
	if len(ch.sessions) != 0 || ch.currentTitle() != "history" {
		t.Fatal("archived history appeared in active list or lost its title")
	}
}

type queuedHistorySearch struct {
	*historyTestClient
	requests  chan protocol.SearchSessionsRequest
	cancelled chan string
	releases  map[string]chan struct{}
}

type pagedHistorySearch struct {
	*historyTestClient
	mu        sync.Mutex
	offsets   []int
	failNext  bool
	failFirst bool
}

func (c *pagedHistorySearch) SearchSessions(_ context.Context, req protocol.SearchSessionsRequest) (protocol.SearchSessionsResponse, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.offsets = append(c.offsets, req.Offset)
	if req.Offset == 0 {
		if c.failFirst {
			c.failFirst = false
			return protocol.SearchSessionsResponse{}, errors.New("搜索暂不可用")
		}
		return protocol.SearchSessionsResponse{Sessions: []protocol.SessionInfo{
			{ID: "one", Name: "第一条", Cwd: req.ProjectRoots[0]},
			{ID: "two", Name: "第二条", Cwd: req.ProjectRoots[0]},
		}, Total: 3, NextOffset: 2}, nil
	}
	if c.failNext {
		c.failNext = false
		return protocol.SearchSessionsResponse{}, errors.New("下一页暂不可用")
	}
	return protocol.SearchSessionsResponse{Sessions: []protocol.SessionInfo{{ID: "three", Name: "第三条", Cwd: req.ProjectRoots[0]}}, Total: 3, NextOffset: -1}, nil
}

func TestHistorySearchFirstPageFailureDoesNotRetainOldResults(t *testing.T) {
	h, base := historyFixture(t)
	client := &pagedHistorySearch{historyTestClient: base, failFirst: true}
	h.manager.UseClient(client)
	ch := New("")
	ch.manager, ch.projectRoot, ch.navigationSearchOpen = h.manager, t.TempDir(), true
	ch.historySearch.rows = []sessionMeta{{id: "stale", name: "旧条目", projectRoot: ch.projectRoot}}
	ch.searchHistory(false)
	h.until(t, func() bool { return !ch.historySearch.loading })
	tt := ui.NewTester(func(c *ui.Context) { ch.pal = theme.PaletteFor(c.Theme()); ch.NavigationSearch(c) }, 800, 700)
	tt.Frame()
	if _, ok := tt.Find("会话 旧条目"); ok || ch.historySearch.err == "" || ch.historySearch.errMore {
		t.Fatal("failed first page retained stale results or wrong retry mode")
	}
	if err := tt.Click("重试历史搜索"); err != nil {
		t.Fatal(err)
	}
	h.until(t, func() bool { return !ch.historySearch.loading })
	tt.Frame()
	if _, ok := tt.Find("会话 第一条"); !ok || ch.historySearch.err != "" {
		t.Fatal("retry did not restore the first page")
	}
}

func TestHistorySearchPaginationFailurePreservesResultsAndRetriesPage(t *testing.T) {
	h, base := historyFixture(t)
	client := &pagedHistorySearch{historyTestClient: base, failNext: true}
	h.manager.UseClient(client)
	root := t.TempDir()
	ch := New("")
	ch.manager, ch.projectRoot, ch.navigationSearchOpen, ch.input = h.manager, root, true, "保留草稿"
	ch.searchHistory(false)
	h.until(t, func() bool { return !ch.historySearch.loading })
	tt := ui.NewTester(func(c *ui.Context) { ch.pal = theme.PaletteFor(c.Theme()); ch.NavigationSearch(c) }, 800, 700)
	tt.Frame()
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	selected := ch.historySearch.cursorKey
	if selected == "" || ch.historySearch.cursor != 1 {
		t.Fatal("second result was not selected")
	}
	if err := tt.Click("加载更多历史会话"); err != nil {
		t.Fatal(err)
	}
	h.until(t, func() bool { return !ch.historySearch.loading })
	tt.Frame()
	if ch.historySearch.err == "" || !ch.historySearch.errMore || ch.historySearch.cursorKey != selected {
		t.Fatal("page error lost its context or selected result")
	}
	if _, ok := tt.Find("会话 第二条"); !ok {
		t.Fatal("page error hid an already loaded result")
	}
	if err := tt.Click("重试加载更多历史会话"); err != nil {
		t.Fatal(err)
	}
	h.until(t, func() bool { return !ch.historySearch.loading })
	tt.Frame()
	if ch.historySearch.err != "" || len(ch.historySearch.rows) != 3 || ch.historySearch.cursorKey != selected {
		t.Fatal("retry did not append results while preserving selection")
	}
	client.mu.Lock()
	offsets := append([]int(nil), client.offsets...)
	client.mu.Unlock()
	if len(offsets) != 3 || offsets[0] != 0 || offsets[1] != 2 || offsets[2] != 2 {
		t.Fatalf("wrong page retry: %v", offsets)
	}
	if ch.input != "保留草稿" {
		t.Fatal("pagination changed the conversation draft")
	}
}

func TestHistorySearchPageErrorFitsCompactDialog(t *testing.T) {
	for _, dark := range []bool{false, true} {
		h, _ := historyFixture(t)
		ch := New("")
		ch.manager, ch.projectRoot, ch.navigationSearchOpen = h.manager, t.TempDir(), true
		ch.historySearch.rows = []sessionMeta{{id: "one", name: "第一条", projectRoot: ch.projectRoot}, {id: "two", name: "第二条", projectRoot: ch.projectRoot}}
		ch.historySearch.next, ch.historySearch.err, ch.historySearch.errMore = 2, "请检查连接", true
		tt := ui.NewTester(func(c *ui.Context) { ch.pal = theme.PaletteFor(c.Theme()); ch.NavigationSearch(c) }, 420, 580)
		tt.SetDark(dark)
		tt.Frame()
		for _, label := range []string{"会话搜索词", "重试加载更多历史会话", "会话 第一条", "会话 第二条"} {
			auditInside(t, tt, label, 420, 580)
		}
	}
}

func TestHistorySearchLatePageCannotContaminateNewQuery(t *testing.T) {
	h, base := historyFixture(t)
	client := &queuedHistorySearch{historyTestClient: base, requests: make(chan protocol.SearchSessionsRequest, 3), cancelled: make(chan string, 3), releases: map[string]chan struct{}{
		"": make(chan struct{}), "new": make(chan struct{}),
	}}
	h.manager.UseClient(client)
	ch := New("")
	ch.manager, ch.projectRoot, ch.navigationSearchOpen = h.manager, t.TempDir(), true
	ch.historySearch.rows = []sessionMeta{{id: "old", name: "旧结果", projectRoot: ch.projectRoot}}
	ch.historySearch.next = 2
	ch.searchHistory(true)
	if req := <-client.requests; req.Query != "" || req.Offset != 2 {
		t.Fatalf("wrong page request: %+v", req)
	}
	tt := ui.NewTester(func(c *ui.Context) { ch.pal = theme.PaletteFor(c.Theme()); ch.NavigationSearch(c) }, 800, 700)
	tt.Frame()
	tt.Type("new")
	tt.Advance(historySearchDebounce)
	if query := <-client.cancelled; query != "" {
		t.Fatalf("cancelled query = %q", query)
	}
	if req := <-client.requests; req.Query != "new" || req.Offset != 0 {
		t.Fatalf("wrong replacement request: %+v", req)
	}
	close(client.releases["new"])
	h.until(t, func() bool { return !ch.historySearch.loading })
	close(client.releases[""])
	select {
	case fn := <-h.ui:
		fn()
	case <-time.After(5 * time.Second):
		t.Fatal("cancelled page did not return")
	}
	if len(ch.historySearch.rows) != 1 || ch.historySearch.rows[0].id != "new" {
		t.Fatalf("old page contaminated new query: %+v", ch.historySearch.rows)
	}
}

func (c *queuedHistorySearch) SearchSessions(ctx context.Context, req protocol.SearchSessionsRequest) (protocol.SearchSessionsResponse, error) {
	c.requests <- req
	select {
	case <-ctx.Done():
		c.cancelled <- req.Query
		<-c.releases[req.Query] // Simulate a backend that returns after cancellation.
	case <-c.releases[req.Query]:
	}
	return protocol.SearchSessionsResponse{Sessions: []protocol.SessionInfo{{ID: req.Query, Name: req.Query, Cwd: req.ProjectRoots[0]}}, Total: 1, NextOffset: -1}, nil
}

func TestHistorySearchUpdatesWhileTypingAndIgnoresLateResults(t *testing.T) {
	h, base := historyFixture(t)
	client := &queuedHistorySearch{historyTestClient: base, requests: make(chan protocol.SearchSessionsRequest, 3), cancelled: make(chan string, 3), releases: map[string]chan struct{}{
		"": make(chan struct{}), "new": make(chan struct{}),
	}}
	h.manager.UseClient(client)
	ch := New("")
	ch.manager, ch.projectRoot, ch.navigationSearchOpen = h.manager, t.TempDir(), true
	ch.searchHistory(false)
	if req := <-client.requests; req.Query != "" {
		t.Fatalf("initial query = %q", req.Query)
	}
	tt := ui.NewTester(func(c *ui.Context) {
		ch.pal = theme.PaletteFor(c.Theme())
		ch.NavigationSearch(c)
	}, 800, 700)
	tt.Frame()
	tt.Type("new")
	tt.Frame()
	if len(ch.historySearch.rows) != 0 || !ch.historySearch.pending {
		t.Fatal("old results remained selectable during typing")
	}
	if query := <-client.cancelled; query != "" {
		t.Fatalf("cancelled query = %q", query)
	}
	tt.Advance(historySearchDebounce - time.Millisecond)
	select {
	case req := <-client.requests:
		t.Fatalf("searched before debounce: %q", req.Query)
	default:
	}
	tt.Advance(time.Millisecond)
	if req := <-client.requests; req.Query != "new" {
		t.Fatalf("query = %q", req.Query)
	}
	close(client.releases["new"])
	h.until(t, func() bool { return !ch.historySearch.loading })
	if len(ch.historySearch.rows) != 1 || ch.historySearch.rows[0].id != "new" {
		t.Fatal("new results missing")
	}
	close(client.releases[""])
	// Only the delayed old search can enqueue another dispatch here.
	select {
	case fn := <-h.ui:
		fn()
	case <-time.After(5 * time.Second):
		t.Fatal("old search did not return")
	}
	if len(ch.historySearch.rows) != 1 || ch.historySearch.rows[0].id != "new" {
		t.Fatal("old results replaced the new query")
	}
}

func TestHistorySearchKeyboardOpensHighlightedSession(t *testing.T) {
	h, _ := historyFixture(t)
	root := t.TempDir()
	ch := New("")
	ch.manager, ch.projectRoot, ch.navigationSearchOpen, ch.input = h.manager, root, true, "保留草稿"
	one, two := New(""), New("")
	one.projectRoot, one.sessionID = root, "one"
	two.projectRoot, two.sessionID = root, "two"
	h.manager.views["one"], h.manager.views["two"] = one, two
	var opened *Chat
	h.manager.OnSelect = func(_ *Chat, target *Chat) { opened = target }
	ch.historySearch.rows = []sessionMeta{{id: "one", name: "第一条", projectRoot: root}, {id: "two", name: "第二条", projectRoot: root}}
	tt := ui.NewTester(func(c *ui.Context) {
		ch.pal = theme.PaletteFor(c.Theme())
		ch.NavigationSearch(c)
	}, 800, 700)
	tt.Frame()
	if !tt.Focused("会话搜索词") {
		t.Fatal("search field was not focused")
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if ch.historySearch.cursor != 1 || !tt.Focused("会话搜索词") {
		t.Fatal("down arrow did not retain focus and highlight second result")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if opened != two || ch.navigationSearchOpen || ch.input != "保留草稿" {
		t.Fatal("keyboard selection lost route or draft")
	}
}

func TestHistorySearchEnterCannotOpenStaleResult(t *testing.T) {
	h, _ := historyFixture(t)
	ch := New("")
	ch.manager, ch.projectRoot, ch.navigationSearchOpen = h.manager, t.TempDir(), true
	ch.historySearch.rows = []sessionMeta{{id: "old", name: "旧结果", projectRoot: ch.projectRoot}}
	opened := false
	h.manager.OnSelect = func(_, _ *Chat) { opened = true }
	tt := ui.NewTester(func(c *ui.Context) {
		ch.pal = theme.PaletteFor(c.Theme())
		ch.NavigationSearch(c)
	}, 800, 700)
	tt.Frame()
	tt.Type("new")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if opened || !ch.navigationSearchOpen {
		t.Fatal("Enter selected a result from the previous query")
	}
}

func TestHistorySearchWaitsForIMECommit(t *testing.T) {
	h, _ := historyFixture(t)
	ch := New("")
	ch.manager, ch.projectRoot, ch.navigationSearchOpen = h.manager, t.TempDir(), true
	tt := ui.NewTester(func(c *ui.Context) {
		ch.pal = theme.PaletteFor(c.Theme())
		ch.NavigationSearch(c)
	}, 800, 700)
	tt.Frame()
	tt.Compose("中", 1)
	tt.Frame()
	if ch.navigationQuery != "" || ch.historySearch.pending {
		t.Fatal("composing text triggered a search")
	}
	tt.Type("中")
	tt.Frame()
	if ch.navigationQuery != "中" || !ch.historySearch.pending {
		t.Fatal("committed IME text did not schedule a search")
	}
}

func TestHistorySearchClearCancelsQueryAndIgnoresLateResponse(t *testing.T) {
	h, base := historyFixture(t)
	client := &queuedHistorySearch{historyTestClient: base, requests: make(chan protocol.SearchSessionsRequest, 3), cancelled: make(chan string, 3), releases: map[string]chan struct{}{
		"": make(chan struct{}), "new": make(chan struct{}),
	}}
	h.manager.UseClient(client)
	ch := New("")
	ch.manager, ch.projectRoot, ch.navigationSearchOpen = h.manager, t.TempDir(), true
	tt := ui.NewTester(func(c *ui.Context) { ch.pal = theme.PaletteFor(c.Theme()); ch.NavigationSearch(c) }, 800, 700)
	tt.Frame()
	tt.Type("new")
	tt.Advance(historySearchDebounce)
	if req := <-client.requests; req.Query != "new" {
		t.Fatalf("query = %q", req.Query)
	}
	if err := tt.Click("清除搜索"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ch.navigationQuery != "" || !tt.Focused("会话搜索词") {
		t.Fatal("clear did not preserve the empty input focus")
	}
	if query := <-client.cancelled; query != "new" {
		t.Fatalf("cancelled query = %q", query)
	}
	if req := <-client.requests; req.Query != "" {
		t.Fatalf("clearing searched for %q", req.Query)
	}
	close(client.releases[""])
	h.until(t, func() bool { return !ch.historySearch.loading })
	close(client.releases["new"])
	select {
	case fn := <-h.ui:
		fn()
	case <-time.After(5 * time.Second):
		t.Fatal("cancelled search did not return")
	}
	if ch.historySearch.query != "" || len(ch.historySearch.rows) != 1 || ch.historySearch.rows[0].id != "" {
		t.Fatal("cancelled search replaced the cleared results")
	}
}

func TestArchiveSurvivesMissingLiveDirectoryEntry(t *testing.T) {
	h := managerFixture(t)
	client := &unlistedArchiveClient{&historyTestClient{managerClient: h.client}}
	h.manager.UseClient(client)
	root := t.TempDir()
	ch := h.manager.Open(root, "not-yet-persisted", nil)
	h.ready(t, ch)
	ch.input = "草稿"
	h.manager.archiveSession(ch, root, ch.sessionID, true, nil)
	h.until(t, func() bool { return !h.manager.archiving[ch.sessionID] })
	// The SDK directory lists "stored", but has not written this live chat yet.
	h.until(t, func() bool {
		return len(h.manager.directory[root]) == 1 && h.manager.directory[root][0].id == "stored"
	})
	if len(ch.archivedSessions) != 1 || ch.archivedSessions[0].id != ch.sessionID ||
		len(ch.sessions) != 1 || ch.sessions[0].id != "stored" || ch.input != "草稿" {
		t.Fatalf("active=%+v archived=%+v draft=%q", ch.sessions, ch.archivedSessions, ch.input)
	}
}

type unlistedArchiveClient struct{ *historyTestClient }

func (*unlistedArchiveClient) ListSessions(_ context.Context, r protocol.ListSessionsRequest) (protocol.ListSessionsResponse, error) {
	return protocol.ListSessionsResponse{Sessions: []protocol.SessionInfo{{ID: "stored", Cwd: r.ProjectRoot}}}, nil
}
