package chat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"sable/internal/memory"
	"sable/internal/protocol"
	"sable/internal/team"
	"sable/internal/theme"
	"sable/internal/whale"
)

func TestTeamAppearanceUpdatePreservesDraftAndOtherIdentity(t *testing.T) {
	h, _, _, _, one, two := teamManagerFixture(t)
	one.AvatarShape, one.AvatarColor = "star", "green"
	a, err := h.manager.OpenTeam(one, "main", team.Run{})
	if err != nil {
		t.Fatal(err)
	}
	b, err := h.manager.OpenTeam(two, "worker", team.Run{})
	if err != nil {
		t.Fatal(err)
	}
	h.ready(t, a)
	h.ready(t, b)
	a.input = "preserved draft"
	other := b.AvatarLook()
	updated := team.Bot{Team: one.Team, ID: one.Bot, Name: "Renamed", Role: "main", Revision: one.BotRevision + 1, AvatarShape: "heart", AvatarColor: "cyan"}
	a.UpdateTeamBot(updated)
	b.UpdateTeamBot(updated)
	if a.input != "preserved draft" || a.AvatarLook() != (whale.Look{Shape: "heart", Color: "cyan"}) || b.AvatarLook() != other || a.SessionID() != one.SessionID {
		t.Fatal("appearance update changed draft or identity")
	}
	one.AvatarShape, one.AvatarColor = updated.AvatarShape, updated.AvatarColor
	same, err := h.manager.OpenTeam(one, "main", team.Run{})
	if err != nil || same != a || same.input != "preserved draft" || same.AvatarLook() != a.AvatarLook() {
		t.Fatal("reopen lost appearance/draft", err)
	}
}

type scopedManagerClient struct {
	quiescence     chan protocol.QuiesceRunRequest
	failQuiescence atomic.Bool
	*managerClient
	requests       chan protocol.SessionRequest
	memoryWrites   chan protocol.WriteMemoryRequest
	memoryListHook func(context.Context, protocol.ListMemoryRequest) (protocol.ListMemoryResponse, error)
	createHook     func(context.Context, protocol.SessionRequest) (protocol.SessionResponse, error)
	sideHook       func(context.Context, protocol.SideQuestionRequest) (protocol.SideQuestionResponse, error)
}

func (c *scopedManagerClient) QuiesceRun(_ context.Context, q protocol.QuiesceRunRequest) (protocol.QuiesceRunResponse, error) {
	c.quiescence <- q
	if c.failQuiescence.Load() {
		return protocol.QuiesceRunResponse{}, errors.New("close failure fixture")
	}
	return protocol.QuiesceRunResponse{RunStatusResponse: protocol.RunStatusResponse{SessionID: q.SessionID, RunID: q.RunID, State: "accepted"}, Quiesced: true}, nil
}
func (c *scopedManagerClient) RunStatus(_ context.Context, q protocol.RunStatusRequest) (protocol.RunStatusResponse, error) {
	return protocol.RunStatusResponse{SessionID: q.SessionID, RunID: q.RunID, State: "accepted"}, nil
}

func (c *scopedManagerClient) ListMemory(ctx context.Context, req protocol.ListMemoryRequest) (protocol.ListMemoryResponse, error) {
	if c.memoryListHook != nil {
		return c.memoryListHook(ctx, req)
	}
	return protocol.ListMemoryResponse{}, nil
}
func (c *scopedManagerClient) ReadMemory(context.Context, protocol.ReadMemoryRequest) (protocol.ReadMemoryResponse, error) {
	return protocol.ReadMemoryResponse{}, errors.New("missing")
}
func (c *scopedManagerClient) WriteMemory(_ context.Context, r protocol.WriteMemoryRequest) (protocol.WriteMemoryResponse, error) {
	c.memoryWrites <- r
	if r.Rev != "" {
		return protocol.WriteMemoryResponse{}, memory.ErrRevConflict
	}
	return protocol.WriteMemoryResponse{Rev: "saved-revision", Chars: len(r.Content)}, nil
}
func (c *scopedManagerClient) ArchiveMemory(context.Context, protocol.ArchiveMemoryRequest) error {
	return nil
}

func (c *scopedManagerClient) CreateSession(ctx context.Context, r protocol.SessionRequest) (protocol.SessionResponse, error) {
	c.requests <- r
	if c.createHook != nil {
		return c.createHook(ctx, r)
	}
	return c.managerClient.CreateSession(ctx, r)
}

func TestTeamHistoryReloadFailureCanRetryWithoutLosingDraft(t *testing.T) {
	h, _, _, c, one, _ := teamManagerFixture(t)
	var fail atomic.Bool
	c.createHook = func(_ context.Context, r protocol.SessionRequest) (protocol.SessionResponse, error) {
		if fail.Load() {
			return protocol.SessionResponse{}, errors.New("offline read")
		}
		count := 0
		if !r.ReuseLive {
			c.events <- protocol.Event{Type: protocol.EventMessageEnd, SessionID: r.SessionID, Role: "user", Replay: true, Text: "durable history"}
			count = 1
		}
		return protocol.SessionResponse{SessionID: r.SessionID, ReplayEvents: &count}, nil
	}
	a, err := h.manager.OpenTeam(one, "main", team.Run{})
	if err != nil {
		t.Fatal(err)
	}
	h.ready(t, a)
	a.input = "kept draft"
	fail.Store(true)
	a.reloadTeam()
	h.until(t, func() bool { return !a.preparing })
	if a.history.only || a.input != "kept draft" {
		t.Fatal("failed refresh made Bot permanently read-only")
	}
	fail.Store(false)
	a.reloadTeam()
	h.ready(t, a)
	if len(a.messages) != 1 || a.messages[0].text != "durable history" || a.input != "kept draft" {
		t.Fatal("history replacement lost draft or replay")
	}
	a.reloadTeam()
	h.ready(t, a)
	if len(a.messages) != 1 {
		t.Fatal("history refresh duplicated transcript")
	}
}

func teamManagerFixture(t *testing.T) (*managerHarness, *team.Service, *team.Store, *scopedManagerClient, team.Context, team.Context) {
	t.Helper()
	h := managerFixture(t)
	ctx := context.Background()
	service := team.NewService(filepath.Join(t.TempDir(), "team.db"))
	t.Cleanup(func() { h.manager.Close(); service.Close() })
	c := &scopedManagerClient{managerClient: h.client, requests: make(chan protocol.SessionRequest, 32), memoryWrites: make(chan protocol.WriteMemoryRequest, 8), quiescence: make(chan protocol.QuiesceRunRequest, 8)}
	host, err := service.Attach(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	s, _, _ := service.Snapshot()
	if err := s.Bootstrap(ctx, "t", "Team", "main", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if err := s.AddBot(ctx, "t", "main", "worker", "Research"); err != nil {
		t.Fatal(err)
	}
	a, err := s.DirectContext(ctx, "t", "main", "main")
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.DirectContext(ctx, "t", "worker", "worker")
	if err != nil {
		t.Fatal(err)
	}
	h.manager.TeamConnection = func(client Client) (*team.Store, *team.Host, error) { return service.ForRuntime(client) }
	h.manager.useClient(c, host)
	return h, service, s, c, a, b
}

func TestTeamPrivateModelOptionsReachHost(t *testing.T) {
	h, _, store, client, binding, _ := teamManagerFixture(t)
	client.createHook = func(_ context.Context, req protocol.SessionRequest) (protocol.SessionResponse, error) {
		if !req.DirectModelControls || req.GroupConversation || req.Scope.ContextID != binding.ID {
			return protocol.SessionResponse{}, errors.New("incorrect Host capability scope")
		}
		return protocol.SessionResponse{SessionID: req.SessionID, ResolvedModel: "fixture/owned", ModelControls: &protocol.ModelControls{ThinkingLevel: "low", ThinkingLevels: []string{"low", "high"}, ServiceTiers: []string{"default", "priority"}}}, nil
	}
	ch, err := h.manager.OpenTeam(binding, "main", team.Run{})
	if err != nil {
		t.Fatal(err)
	}
	h.ready(t, ch)
	tt := ui.NewTester(ch.View, 880, 580)
	clickModel(t, tt, "模型 owned")
	if _, ok := tt.Find("搜索模型"); !ok {
		t.Fatal("private chat did not offer session model selection")
	}
	clickModel(t, tt, "思考强度 高")
	clickModel(t, tt, "服务速度 优先（用量较高）")
	tt.Key(0, ui.KeyEscape)
	ch.SendPrompt("private turn")
	r := h.prompt(t)
	if r.SessionID != binding.SessionID || r.ServiceTier != "priority" || r.ThinkingLevel != "high" {
		t.Fatalf("Host prompt = %+v", r)
	}
	run, err := store.Run(context.Background(), binding.Team, r.RunID)
	if err != nil {
		t.Fatal(err)
	}
	var saved team.Prompt
	if err := json.Unmarshal([]byte(run.Payload), &saved); err != nil || saved.ServiceTier != "priority" || saved.ThinkingLevel != "high" {
		t.Fatalf("Host snapshot = %+v (%v)", saved, err)
	}
	client.events <- protocol.Event{Type: protocol.EventSessionEnd, SessionID: r.SessionID, RunID: r.RunID, Outcome: "succeeded"}
	h.until(t, func() bool { return !ch.streaming() })
}

func TestTeamManagerIndependentRunsDraftsAndStop(t *testing.T) {
	h, _, s, c, one, two := teamManagerFixture(t)
	a, err := h.manager.OpenTeam(one, "main", team.Run{})
	if err != nil {
		t.Fatal(err)
	}
	b, err := h.manager.OpenTeam(two, "worker", team.Run{})
	if err != nil {
		t.Fatal(err)
	}
	h.ready(t, a)
	h.ready(t, b)
	for i := 0; i < 2; i++ {
		r := <-c.requests
		if r.Scope == nil || r.BotConfig == nil || r.Scope.ContextID == "" {
			t.Fatalf("unscoped prepare: %+v", r)
		}
	}
	if len(a.sessions) != 0 || len(b.sessions) != 0 {
		t.Fatal("Bot leaked into ordinary directory")
	}
	a.SendPrompt("Main task")
	b.SendPrompt("Member task")
	first, second := h.prompt(t), h.prompt(t)
	requests := map[string]protocol.PromptRequest{first.SessionID: first, second.SessionID: second}
	ar, br := requests[a.sessionID], requests[b.sessionID]
	if ar.RunID == "" || br.RunID == "" || ar.RunID == br.RunID {
		t.Fatal("run identity shared")
	}
	a.input, b.input = "Main draft", "Member draft"
	if same, err := h.manager.OpenTeam(one, "main", team.Run{ID: ar.RunID, State: "running"}); err != nil || same != a || same.input != "Main draft" {
		t.Fatal("switch discarded model", err)
	}
	h.manager.Show(b)
	a.stop()
	select {
	case abort := <-c.aborts:
		if abort.SessionID != a.sessionID || abort.RunID != ar.RunID {
			t.Fatal(abort)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Host cancel not delivered")
	}
	c.events <- protocol.Event{Type: protocol.EventSessionEnd, SessionID: a.sessionID, RunID: ar.RunID, Outcome: "cancelled"}
	c.events <- protocol.Event{Type: protocol.EventMessageEnd, SessionID: b.sessionID, RunID: br.RunID, Role: "assistant", Text: "Member finished"}
	c.events <- protocol.Event{Type: protocol.EventSessionEnd, SessionID: b.sessionID, RunID: br.RunID, Outcome: "succeeded"}
	h.until(t, func() bool { return !a.streaming() && !b.streaming() })
	r, err := s.Run(context.Background(), "t", ar.RunID)
	if err != nil || r.State != "cancelled" {
		t.Fatal(r, err)
	}
	r, err = s.Run(context.Background(), "t", br.RunID)
	if err != nil || r.State != "succeeded" {
		t.Fatal(r, err)
	}
	if a.input != "Main draft" || b.input != "Member draft" || b.messages[len(b.messages)-1].text != "Member finished" {
		t.Fatal("cross-Bot data loss")
	}
	a.team.resumeOf = ar.RunID
	a.SendPrompt("Continue with a new task")
	resumed := h.prompt(t)
	r, err = s.Run(context.Background(), "t", resumed.RunID)
	if err != nil || r.ResumeOf != ar.RunID || r.Context != one.ID {
		t.Fatalf("resume lost source: %+v %v", r, err)
	}
}

func TestTeamManagerUncertainRunBlocksReplayAndRejectedDraftSurvives(t *testing.T) {
	h, service, s, c, one, _ := teamManagerFixture(t)
	a, err := h.manager.OpenTeam(one, "main", team.Run{})
	if err != nil {
		t.Fatal(err)
	}
	h.ready(t, a)
	a.input = "@bo preserve this input"
	a.completeTypedMention('@', a.mentionOptions("bot")[0], 3)
	a.pending = []attachment{{name: "old.txt", content: "original"}}
	_, host, _ := service.Snapshot()
	if err := host.Disconnect(); err != nil {
		t.Fatal(err)
	}
	a.send()
	// While the rejected submission is in flight, the user starts a new draft.
	a.input, a.pending = "new draft", []attachment{{name: "new.txt", content: "later"}}
	h.until(t, func() bool { return !a.runActive && a.team.err != "" })
	if a.input != "@bot preserve this input\nnew draft" || a.draftDocument().Text().AttributesAt(0).Attachment == nil || len(a.messages) != 0 || len(a.pending) != 2 ||
		a.pending[0].content != "original" || a.pending[1].content != "later" {
		t.Fatal("rejected submission lost either draft or its attachments, or persisted them as history")
	}
	select {
	case req := <-c.prompts:
		t.Fatalf("closed Host reached prompt %+v", req)
	default:
	}
	// A prior process's unresolved run is loaded from SQLite, not inferred from
	// whether the current chat shows a streaming placeholder.
	req := team.RunRequest{Team: "t", Actor: "main", ID: "unknown-run", Context: one.ID, Request: "request", Payload: []byte(`{"text":"prior work"}`)}
	if _, _, err := s.AcceptRun(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if err := s.RecoverInterrupted(context.Background(), "t"); err != nil {
		t.Fatal(err)
	}
	r, _ := s.LatestContextRun(context.Background(), "t", "main", one.ID)
	a.applyTeamRun(r)
	if a.canSend() {
		t.Fatal("uncertain run allowed new send")
	}
	a.SendPrompt("must not run")
	if len(a.messages) != 0 {
		t.Fatal("unresolved Run accepted optimistic message")
	}
}

func TestTeamUIResumeRequiresExplicitNewText(t *testing.T) {
	h, _, s, c, one, _ := teamManagerFixture(t)
	a, err := h.manager.OpenTeam(one, "main", team.Run{})
	if err != nil {
		t.Fatal(err)
	}
	h.ready(t, a)
	a.SendPrompt("first task")
	req := h.prompt(t)
	c.events <- protocol.Event{Type: protocol.EventSessionEnd, SessionID: a.sessionID, RunID: req.RunID, Outcome: "cancelled"}
	h.until(t, func() bool { return !a.runActive })
	tt := ui.NewTester(a.ViewCompact, 960, 780)
	tt.Frame()
	if err := tt.Click("恢复 Bot 任务"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.team.resumeOf != req.RunID || a.input != "" {
		t.Fatal("resume replayed the previous input")
	}
	select {
	case p := <-c.prompts:
		t.Fatalf("resume dispatched without new input %+v", p)
	default:
	}
	if err := tt.Click("消息输入"); err != nil {
		t.Fatal(err)
	}
	tt.Type("next task")
	if err := tt.Click("发送"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	newReq := h.prompt(t)
	r, err := s.Run(context.Background(), "t", newReq.RunID)
	if err != nil || r.ResumeOf != req.RunID || newReq.Text != "next task" {
		t.Fatalf("resume: %+v %+v %v", newReq, r, err)
	}
}

func TestTeamUIMemoryPreservesDraftAndConflict(t *testing.T) {
	h, _, _, client, one, two := teamManagerFixture(t)
	a, err := h.manager.OpenTeam(one, "main", team.Run{})
	if err != nil {
		t.Fatal(err)
	}
	b, err := h.manager.OpenTeam(two, "worker", team.Run{})
	if err != nil {
		t.Fatal(err)
	}
	h.ready(t, a)
	h.ready(t, b)
	tt := ui.NewTester(a.ViewCompact, 880, 580)
	click := func(label string) {
		t.Helper()
		tt.Frame()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click("打开 Bot 记忆")
	h.until(t, func() bool { return !a.team.memory.busy })
	click("新建项目记忆")
	click("Bot 记忆文件名")
	tt.Type("topic.md")
	click("Bot 记忆正文")
	tt.Type("keep this draft")
	click("关闭 Bot 记忆")
	if a.team.memory.open || a.team.memory.content != "keep this draft" || b.team.memory.content != "" {
		t.Fatal("draft leaked or lost")
	}
	click("打开 Bot 记忆")
	click("保存 Bot 记忆")
	h.until(t, func() bool { return !a.team.memory.busy })
	req := <-client.memoryWrites
	if req.Context == nil || req.Context.Scope.BotID != one.Bot || req.Context.Scope.ContextID != one.ID || !req.CreateOnly || req.Content != "keep this draft" {
		t.Fatal(req)
	}
	if a.team.memory.dirty() {
		t.Fatal("saved draft still dirty")
	}
	click("Bot 记忆正文")
	tt.Type(" changed")
	draft := a.team.memory.content
	a.team.memory.notice = ""
	a.TeamMemoryChanged(protocol.Event{MemoryContext: &protocol.MemoryContext{ProjectRoot: two.ProjectRoot, Scope: protocol.SessionScope{TeamID: two.Team, BotID: two.Bot, ContextID: two.ID}}, ResourceScope: "project", ResourceName: "topic.md"})
	if a.team.memory.notice != "" {
		t.Fatal("foreign memory event reached editor")
	}
	a.TeamMemoryChanged(protocol.Event{MemoryContext: &protocol.MemoryContext{ProjectRoot: one.ProjectRoot, Scope: protocol.SessionScope{TeamID: one.Team, BotID: one.Bot, ContextID: one.ID}}, ResourceScope: "project", ResourceName: "topic.md"})
	if a.team.memory.notice == "" || a.team.memory.content != draft {
		t.Fatal("own memory event lost draft or notice")
	}
	click("保存 Bot 记忆")
	h.until(t, func() bool { return !a.team.memory.busy })
	req = <-client.memoryWrites
	if req.Rev != "saved-revision" || req.CreateOnly || a.team.memory.err == "" || a.team.memory.content != draft {
		t.Fatal("conflict lost draft or revision")
	}
	click("返回 Bot 记忆列表")
	if !a.team.memory.editing || !a.team.memory.discard {
		t.Fatal("silently discarded dirty draft")
	}
	click("继续编辑 Bot 记忆")
	if !a.team.memory.editing || a.team.memory.content != draft {
		t.Fatal("draft lost on cancel")
	}
	click("返回 Bot 记忆列表")
	click("放弃 Bot 记忆草稿")
	h.until(t, func() bool { return !a.team.memory.busy })
	if a.team.memory.editing {
		t.Fatal("discard did not return to list")
	}
}

func TestTeamMemoryInitialReadFailureAndRetry(t *testing.T) {
	h, _, _, client, binding, _ := teamManagerFixture(t)
	ch, err := h.manager.OpenTeam(binding, "main", team.Run{})
	if err != nil {
		t.Fatal(err)
	}
	h.ready(t, ch)
	entered, release := make(chan struct{}), make(chan struct{})
	client.memoryListHook = func(context.Context, protocol.ListMemoryRequest) (protocol.ListMemoryResponse, error) {
		close(entered)
		<-release
		return protocol.ListMemoryResponse{}, errors.New("offline read")
	}
	tt := ui.NewTester(ch.ViewCompact, 880, 580)
	tt.Frame()
	if err := tt.Click("打开 Bot 记忆"); err != nil {
		t.Fatal(err)
	}
	<-entered
	tt.Frame()
	if !tt.HasText("正在读取记忆…") || tt.HasText("暂无记忆") {
		t.Fatal("pending memory read appeared empty")
	}
	close(release)
	h.until(t, func() bool { return !ch.team.memory.busy })
	tt.Frame()
	if !tt.HasText("无法读取记忆，请刷新重试。") || tt.HasText("暂无记忆") {
		t.Fatal("failed memory read appeared empty")
	}
	if err := tt.Click("新建项目记忆"); err != nil {
		t.Fatal(err)
	}
	if ch.team.memory.editing {
		t.Fatal("creation was available before the list loaded")
	}
	client.memoryListHook = nil
	if err := tt.Click("刷新 Bot 记忆"); err != nil {
		t.Fatal(err)
	}
	h.until(t, func() bool { return !ch.team.memory.busy })
	tt.Frame()
	if !tt.HasText("暂无记忆") || !ch.team.memory.loaded {
		t.Fatal("successful retry did not show the empty list")
	}
}

func TestTeamMemoryActionsFitNarrowWindow(t *testing.T) {
	for _, dark := range []bool{false, true} {
		ch := selectorFixture()
		ch.team = &teamConversation{binding: team.Context{Team: "team", Bot: "bot", Kind: "direct", Name: "Bot"}}
		ch.team.memory.open, ch.team.memory.loaded = true, true
		tt := ui.NewTester(ch.ViewCompact, 320, 580)
		tt.SetDark(dark)
		tt.Frame()
		tt.Advance(theme.MotionSlow * 2)
		tt.Frame()
		var rects []ui.Rect
		for _, label := range []string{"新建画像记忆", "新建项目记忆", "刷新 Bot 记忆", "关闭 Bot 记忆"} {
			r := auditInside(t, tt, label, 320, 580)
			for _, prior := range rects {
				if r.X < prior.X+prior.W && prior.X < r.X+r.W && r.Y < prior.Y+prior.H && prior.Y < r.Y+r.H {
					t.Fatalf("memory actions overlap: %+v %+v", r, prior)
				}
			}
			rects = append(rects, r)
		}
		if rects[2].Y < rects[0].Y+rects[0].H {
			t.Fatal("narrow refresh action did not wrap below the creation actions")
		}
		if err := tt.Click("新建项目记忆"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !ch.team.memory.editing {
			t.Fatal("narrow memory creation did not open the editor")
		}
		if err := tt.Click("Bot 记忆文件名"); err != nil {
			t.Fatal(err)
		}
		tt.Type("topic.md")
		tt.Frame()
		if err := tt.Click("返回 Bot 记忆列表"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		for _, label := range []string{"放弃 Bot 记忆草稿", "继续编辑 Bot 记忆", "保存 Bot 记忆", "关闭 Bot 记忆"} {
			auditInside(t, tt, label, 320, 580)
		}
		if !ch.team.memory.discard {
			t.Fatal("dirty narrow editor did not ask before discarding")
		}
	}
}

func TestTeamMemoryShowsRunningBotMotion(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		ch := selectorFixture()
		ch.team = &teamConversation{binding: team.Context{Team: "team", Bot: "bot", Kind: "direct", Name: "Bot"}, run: team.Run{ID: "run", State: "running"}}
		ch.team.memory.open, ch.team.memory.loaded, ch.team.memory.busy = true, true, true
		tt := ui.NewTester(ch.ViewCompact, 500, 700)
		tt.SetPreferences(ui.Preferences{ReduceMotion: reduced})
		tt.Move(490, 690)
		tt.Frame()
		tt.Advance(theme.MotionSlow * 2)
		tt.Frame()
		if _, ok := tt.Find("记忆所属 Bot 形象"); !ok {
			t.Fatal("memory dialog did not show the owning Bot")
		}
		before := append([]byte(nil), tt.Image().Pix...)
		tt.Advance(theme.WhaleBob.Duration / 3)
		tt.Frame()
		if changed := !bytes.Equal(before, tt.Image().Pix); changed == reduced {
			t.Fatalf("memory Bot changed=%v, reduced=%v", changed, reduced)
		}
	}
}

func (c *scopedManagerClient) SideQuestion(ctx context.Context, r protocol.SideQuestionRequest) (protocol.SideQuestionResponse, error) {
	if c.sideHook != nil {
		return c.sideHook(ctx, r)
	}
	return protocol.SideQuestionResponse{SessionID: r.SessionID, QuestionID: r.QuestionID, State: "done", Answer: "侧边回答"}, nil
}
