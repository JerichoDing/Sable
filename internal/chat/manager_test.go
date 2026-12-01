package chat

import (
	"context"
	"fmt"
	"github.com/egoist/mygo/ui"
	"sync"
	"testing"
	"time"

	"sable/internal/protocol"
)

type configuredManagerClient struct{ *managerClient }

func (c *configuredManagerClient) HelloInfo() protocol.Hello {
	return protocol.Hello{ProtocolVersion: protocol.ProtocolVersion, Capabilities: []string{"session-runs", "session-archive", "native-rpc-v1"}}
}

func TestManagerConfiguresNativeBeforeCreatingAnySession(t *testing.T) {
	h := managerFixture(t)
	original := dial
	t.Cleanup(func() { dial = original })
	client := &configuredManagerClient{h.client}
	dial = func(context.Context) (Client, error) { return client, nil }
	entered, release := make(chan struct{}), make(chan struct{})
	h.manager.ConfigureClient = func(ctx context.Context, c Client) error {
		if c != client {
			return fmt.Errorf("wrong client")
		}
		close(entered)
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	ch := h.manager.Open(t.TempDir(), "configure-test", nil)
	h.manager.Connect()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("host configuration not called")
	}
	h.client.mu.Lock()
	creates := h.client.creates
	h.client.mu.Unlock()
	if creates != 0 {
		t.Fatal("SDK session created before host capabilities")
	}
	close(release)
	h.ready(t, ch)
	h.client.mu.Lock()
	creates = h.client.creates
	h.client.mu.Unlock()
	if creates != 1 {
		t.Fatalf("session count: %d", creates)
	}
}

func TestManagerConfigurationFailureClosesConnectionWithoutCreating(t *testing.T) {
	h := managerFixture(t)
	original := dial
	t.Cleanup(func() { dial = original })
	dial = func(context.Context) (Client, error) { return &configuredManagerClient{h.client}, nil }
	h.manager.ConfigureClient = func(context.Context, Client) error { return fmt.Errorf("native configuration failed") }
	ch := h.manager.Open(t.TempDir(), "configure-failure", nil)
	h.manager.Connect()
	h.until(t, func() bool { ch.mu.Lock(); defer ch.mu.Unlock(); return ch.connErr != "" })
	h.client.mu.Lock()
	defer h.client.mu.Unlock()
	if !h.client.closed || h.client.creates != 0 {
		t.Fatalf("failed configuration left client usable: closed=%v creates=%d", h.client.closed, h.client.creates)
	}
}

type managerClient struct {
	*fakeClient
	events         chan protocol.Event
	prompts        chan protocol.PromptRequest
	aborts         chan protocol.AbortRequest
	createGate     <-chan struct{}
	replay         bool
	replayExpected *int
	mu             sync.Mutex
	creates        int
	closeOnce      sync.Once
	closed         bool
}

func newManagerClient() *managerClient {
	return &managerClient{fakeClient: newFakeClient(), events: make(chan protocol.Event, 64),
		prompts: make(chan protocol.PromptRequest, 16), aborts: make(chan protocol.AbortRequest, 16)}
}
func (c *managerClient) CreateSession(_ context.Context, req protocol.SessionRequest) (protocol.SessionResponse, error) {
	if c.createGate != nil {
		<-c.createGate
	}
	c.mu.Lock()
	c.creates++
	c.mu.Unlock()
	if c.replay {
		c.events <- protocol.Event{Type: protocol.EventMessageEnd, SessionID: req.SessionID, Role: "assistant", Replay: true, Text: "restored"}
	}
	count := 0
	if c.replay {
		count = 1
	}
	if c.replayExpected != nil {
		count = *c.replayExpected
	}
	return protocol.SessionResponse{SessionID: req.SessionID, ResolvedModel: "test/model", ReplayEvents: &count}, nil
}
func (c *managerClient) MoveSession(context.Context, protocol.MoveSessionRequest) error { return nil }
func (c *managerClient) Events() <-chan protocol.Event                                  { return c.events }
func (c *managerClient) Prompt(_ context.Context, req protocol.PromptRequest) error {
	c.prompts <- req
	return nil
}
func (c *managerClient) Abort(_ context.Context, req protocol.AbortRequest) error {
	c.aborts <- req
	return nil
}
func (c *managerClient) Close() error {
	c.closeOnce.Do(func() { c.mu.Lock(); c.closed = true; c.mu.Unlock(); close(c.events) })
	return nil
}

type managerHarness struct {
	manager *Manager
	client  *managerClient
	ui      chan func()
}

func managerFixture(t *testing.T) *managerHarness {
	t.Helper()
	h := &managerHarness{client: newManagerClient(), ui: make(chan func(), 1024)}
	h.manager = NewManager(nil, nil, func(fn func()) { h.ui <- fn })
	t.Cleanup(h.manager.Close)
	return h
}
func (h *managerHarness) until(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	for !condition() {
		select {
		case fn := <-h.ui:
			fn()
		case <-deadline.C:
			t.Fatal("manager did not reach expected state")
		}
	}
}
func (h *managerHarness) ready(t *testing.T, ch *Chat) {
	h.until(t, func() bool { return ch.ready.closed })
}
func (h *managerHarness) prompt(t *testing.T) protocol.PromptRequest {
	t.Helper()
	select {
	case req := <-h.client.prompts:
		return req
	case <-time.After(5 * time.Second):
		t.Fatal("missing prompt")
	}
	return protocol.PromptRequest{}
}

func TestLivePreviewPreservesPersistedSessionName(t *testing.T) {
	h := managerFixture(t)
	root := t.TempDir()
	ch := h.manager.Open(root, "named", nil)
	ch.appendUser("Local preview", nil)
	h.manager.directory[root] = []sessionMeta{{id: "named", name: "Chosen name"}}
	h.manager.updateDirectory(root)
	if ch.currentTitle() != "Chosen name" || len(ch.sessions) != 1 || ch.sessions[0].firstMessage != "Local preview" {
		t.Fatalf("live preview replaced the persisted name: %+v", ch.sessions)
	}
}

func TestManagerRestorationRegistersBeforeEarlyReplay(t *testing.T) {
	h := managerFixture(t)
	h.client.replay = true
	ch := h.manager.Open(t.TempDir(), "history", nil)
	h.manager.UseClient(h.client)
	h.until(t, func() bool { return ch.ready.closed && len(ch.messages) == 1 })
	if ch.messages[0].text != "restored" {
		t.Fatalf("lost early replay: %+v", ch.messages)
	}
	ch.input = "draft"
	if h.manager.Open(ch.projectRoot, "history", nil) != ch {
		t.Fatal("restored twice")
	}
	h.client.mu.Lock()
	defer h.client.mu.Unlock()
	if h.client.creates != 1 {
		t.Fatalf("created %d agents", h.client.creates)
	}
}

func TestManagerSwitchPreservesBackgroundOutputDraftAndApprovals(t *testing.T) {
	h := managerFixture(t)
	a := h.manager.Open(t.TempDir(), "a", nil)
	b := h.manager.Open(t.TempDir(), "b", nil)
	h.manager.UseClient(h.client)
	h.ready(t, a)
	h.ready(t, b)
	a.input, b.input = "draft-a", "draft-b"
	a.pending = []attachment{{name: "keep.txt", content: "keep"}}
	a.SendPrompt("work-a")
	b.SendPrompt("work-b")
	reqs := map[string]protocol.PromptRequest{}
	for i := 0; i < 2; i++ {
		r := h.prompt(t)
		reqs[r.SessionID] = r
	}
	h.manager.Show(b)
	var selected *Chat
	h.manager.OnSelect = func(_, target *Chat) { selected = target; h.manager.Show(target) }
	b.openSession("b")
	if selected != b {
		t.Fatal("selection failed")
	}
	h.client.events <- protocol.Event{Type: protocol.EventMessageDelta, SessionID: "a", RunID: reqs["a"].RunID, Text: "background-output"}
	h.client.events <- protocol.Event{Type: protocol.EventPermissionRequest, SessionID: "a", RunID: reqs["a"].RunID, RequestID: "approval", ToolName: "write"}
	h.until(t, func() bool { return a.perm != nil })
	if a.streamingReply().text != "background-output" || b.streamingReply().text != "" {
		t.Fatal("background output lost or crossed sessions")
	}
	if a.input != "draft-a" || b.input != "draft-b" || len(a.pending) != 1 {
		t.Fatal("draft or attachment lost")
	}
	if h.manager.Open(a.projectRoot, "a", nil) != a || a.perm.id != "approval" {
		t.Fatal("switch discarded approval")
	}
	b.Close() // Closing a pane cannot end the shared connection or its task.
	h.client.mu.Lock()
	closed := h.client.closed
	h.client.mu.Unlock()
	if closed || !a.runActive || !b.runActive {
		t.Fatal("pane close stopped tasks")
	}
}

func TestManagerRunTerminalIsDeduplicatedAndOldEventsCannotMutateNextRun(t *testing.T) {
	h := managerFixture(t)
	ch := h.manager.Open(t.TempDir(), "s", nil)
	h.manager.UseClient(h.client)
	h.ready(t, ch)
	var completed []RunCompletion
	h.manager.OnRunFinished = func(result RunCompletion) { completed = append(completed, result) }
	ch.SendPrompt("one")
	first := h.prompt(t)
	h.client.events <- protocol.Event{Type: protocol.EventMessageEnd, SessionID: "s", RunID: first.RunID, Role: "assistant", Text: "done"}
	h.until(t, func() bool { return ch.streamingReply().done })
	if !ch.streaming() {
		t.Fatal("message end incorrectly made the run idle")
	}
	end := protocol.Event{Type: protocol.EventSessionEnd, SessionID: "s", RunID: first.RunID, Outcome: "succeeded"}
	h.client.events <- end
	h.client.events <- end
	h.until(t, func() bool { return len(completed) == 1 })
	ch.SendPrompt("two")
	second := h.prompt(t)
	h.client.events <- protocol.Event{Type: protocol.EventMessageDelta, SessionID: "s", RunID: first.RunID, Text: "stale"}
	h.client.events <- end
	h.client.events <- protocol.Event{Type: protocol.EventMessageDelta, SessionID: "s", RunID: second.RunID, Text: "fresh"}
	h.until(t, func() bool { return ch.streamingReply().text != "" })
	if ch.streamingReply().text != "fresh" || !ch.runActive || len(completed) != 1 {
		t.Fatal("stale event modified next run")
	}
}

func TestManagerStopBeforeCreationCompletesNeverSendsPrompt(t *testing.T) {
	h := managerFixture(t)
	gate := make(chan struct{})
	h.client.createGate = gate
	ch := h.manager.Open(t.TempDir(), "s", nil)
	h.manager.UseClient(h.client)
	ch.SendPrompt("cancel-before-ready")
	ch.stop()
	h.until(t, func() bool { return !ch.runActive })
	close(gate)
	h.ready(t, ch)
	if ch.lastOutcome != "cancelled" {
		t.Fatalf("outcome=%s", ch.lastOutcome)
	}
	select {
	case req := <-h.client.prompts:
		t.Fatalf("cancelled work sent: %+v", req)
	default:
	}
}

func TestManagerDisconnectRetainsOutputAndDoesNotRerun(t *testing.T) {
	h := managerFixture(t)
	ch := h.manager.Open(t.TempDir(), "s", nil)
	h.manager.UseClient(h.client)
	h.ready(t, ch)
	ch.SendPrompt("one")
	req := h.prompt(t)
	h.client.events <- protocol.Event{Type: protocol.EventMessageDelta, SessionID: "s", RunID: req.RunID, Text: "partial"}
	h.client.Close()
	h.until(t, func() bool { return h.manager.Client() == nil && !ch.runActive })
	if ch.lastOutcome != "interrupted" || ch.streamingReply().text == "" {
		t.Fatal("disconnect lost partial result")
	}
	next := newManagerClient()
	h.manager.UseClient(next)
	h.ready(t, ch)
	select {
	case <-next.prompts:
		t.Fatal("reconnect reran a task")
	default:
	}
}

func TestUIManagedSessionSwitchDuringRunAndNewConversation(t *testing.T) {
	h := managerFixture(t)
	root := t.TempDir()
	a, b := h.manager.Open(root, "a", nil), h.manager.Open(root, "b", nil)
	h.manager.UseClient(h.client)
	h.ready(t, a)
	h.ready(t, b)
	a.input, b.input = "draft-a", "draft-b"
	a.SendPrompt("task-a")
	b.SendPrompt("task-b")
	h.prompt(t)
	h.prompt(t)
	selected := a
	h.manager.OnSelect = func(_, target *Chat) { selected = target; h.manager.Show(target) }
	h.manager.Show(a)
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { selected.NavigationActions(c); selected.Navigation(c) })
	}, 360, 600)
	tt.Frame()
	if err := tt.Click("会话 task-b"); err != nil {
		t.Fatal(err)
	}
	if selected != b || !a.runActive || !b.runActive {
		t.Fatal("switch stopped a conversation")
	}
	if err := tt.Click("会话 task-a"); err != nil {
		t.Fatal(err)
	}
	if selected != a || a.input != "draft-a" || b.input != "draft-b" {
		t.Fatal("drafts did not survive switching")
	}
	if err := tt.Click("新会话"); err != nil {
		t.Fatal(err)
	}
	if selected == a || selected == b || !a.runActive || !b.runActive {
		t.Fatal("new conversation reused a running model")
	}
	h.ready(t, selected)
	tt.Frame()
	if got := selected.BackgroundTaskCount(); got != 2 {
		t.Fatalf("background tasks = %d, want both active runs", got)
	}
	selected.OpenBackgroundTasks()
	tt.Frame()
	if !selected.backgroundOpen {
		t.Fatal("background task directory did not open")
	}
}

func TestManagerWaitsForDelayedReplayBeforeAllowingPrompt(t *testing.T) {
	h := managerFixture(t)
	count := 2
	h.client.replayExpected = &count
	ch := h.manager.Open(t.TempDir(), "restored", nil)
	h.manager.UseClient(h.client)
	h.until(t, func() bool { return ch.ready.responded })
	ch.input = "next prompt"
	if ch.ready.closed || ch.canSend() {
		t.Fatal("response overtook replay and enabled input")
	}
	h.client.events <- protocol.Event{Type: protocol.EventMessageEnd, SessionID: "restored", Replay: true, Role: "user", Text: "old question"}
	h.until(t, func() bool { return len(ch.messages) == 1 })
	if ch.ready.closed {
		t.Fatal("partial replay enabled input")
	}
	h.client.events <- protocol.Event{Type: protocol.EventMessageEnd, SessionID: "restored", Replay: true, Role: "assistant", Text: "old answer"}
	h.ready(t, ch)
	if !ch.canSend() || len(ch.messages) != 2 || ch.messages[1].text != "old answer" {
		t.Fatal("complete replay did not enable input")
	}
	ch.send()
	req := h.prompt(t)
	if req.Text != "next prompt" {
		t.Fatal("prompt lost after replay")
	}
}

func TestManagerPromptCarriesOnlyExplicitSessionPurpose(t *testing.T) {
	h := managerFixture(t)
	a := h.manager.Open(t.TempDir(), "coding-expert", nil)
	b := h.manager.Open(t.TempDir(), "writer", nil)
	h.manager.UseClient(h.client)
	h.ready(t, a)
	h.ready(t, b)
	a.SetRolePurpose("research")
	a.SendPrompt("review this")
	req := h.prompt(t)
	if req.RolePurpose != "research" || req.Text != "review this" {
		t.Fatalf("purpose not carried independently: %+v", req)
	}
	b.SendPrompt("review this")
	if req := h.prompt(t); req.RolePurpose != "" {
		t.Fatal("purpose leaked or was inferred from identity")
	}
	h.manager.finishRun(a, protocol.Event{RunID: a.runID, Outcome: "succeeded"})
	a.SetRolePurpose("")
	a.SendPrompt("next")
	if req := h.prompt(t); req.RolePurpose != "" {
		t.Fatal("general retained old purpose")
	}
}
