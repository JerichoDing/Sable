package collab

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"sable/internal/pi"
	"sable/internal/protocol"
)

type fakeRuntime struct {
	mu             sync.Mutex
	seq            int
	started        []ChildStartRequest
	continued      []ChildContinueRequest
	stopped        []string
	resolved       map[string]map[string]string
	models         []ModelOption
	startedCh      chan ChildStartRequest
	startErr       error
}

func newFakeRuntime() *fakeRuntime {
	return &fakeRuntime{
		resolved:  map[string]map[string]string{},
		startedCh: make(chan ChildStartRequest, 256),
		models: []ModelOption{
			{ID: "claude-sonnet", Name: "Claude Sonnet", ThinkingLevels: []string{"off", "medium", "high"}, ContextWindow: 200000},
		},
	}
}

func (f *fakeRuntime) StartChild(_ context.Context, req ChildStartRequest) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.startErr != nil {
		return "", f.startErr
	}
	f.seq++
	f.started = append(f.started, req)
	select {
	case f.startedCh <- req:
	default:
	}
	return fmt.Sprintf("child-sess-%d", f.seq), nil
}

func (f *fakeRuntime) ContinueChild(_ context.Context, req ChildContinueRequest) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.continued = append(f.continued, req)
	return nil
}

func (f *fakeRuntime) StopChild(_ context.Context, childSessionID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopped = append(f.stopped, childSessionID)
	return nil
}

func (f *fakeRuntime) ResolveQuestion(_ context.Context, childSessionID, questionID string, answers map[string]string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.resolved[childSessionID+":"+questionID] = answers
	return nil
}

func (f *fakeRuntime) ListModels(_ context.Context) ([]ModelOption, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]ModelOption{}, f.models...), nil
}

func openTestCoord(t *testing.T, opts Options) (*Store, *fakeRuntime, *Coordinator) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "collab.db")
	st, err := Open(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("Open collab store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	rt := newFakeRuntime()
	coord := NewCoordinator(st, rt, opts)
	t.Cleanup(coord.Close)
	return st, rt, coord
}

func TestFairWaterlineBudgeting(t *testing.T) {
	// Short item (100) keeps 100%; two long items (10000, 20000) split remaining 11900 fairly (5950, 5950).
	got := AllocateFairWaterline([]int{100, 10000, 20000}, DefaultPreviewBudget)
	if got[0] != 100 || got[1] != 5950 || got[2] != 5950 {
		t.Fatalf("unexpected waterline allocation: %v", got)
	}

	// Verify full mode caps at 50K chars.
	huge := Delegation{ID: "dlg_1", Status: StatusCompleted, ResultText: strings.Repeat("a", 60_000)}
	full := FormatFullResult(huge)
	if !full.Truncated || full.AllocatedChars != MaxFullResultChars || full.TotalChars != 60_000 {
		t.Fatalf("unexpected FormatFullResult: truncated=%v alloc=%d total=%d", full.Truncated, full.AllocatedChars, full.TotalChars)
	}
}

func TestConcurrencyPool50AndFIFOPromotion(t *testing.T) {
	ctx := context.Background()
	_, rt, coord := openTestCoord(t, Options{})

	// Spawn 50 in batch 1 + 5 in batch 2 = 55 total.
	batch1 := make([]StartItem, 50)
	for i := range batch1 {
		batch1[i] = StartItem{Task: fmt.Sprintf("task-%d", i), Role: "explore"}
	}
	list1, err := coord.StartBatch(ctx, StartBatchRequest{
		ParentSessionID: "parent-1",
		ProjectRoot:     "/tmp/proj",
		Items:           batch1,
	})
	if err != nil {
		t.Fatalf("StartBatch(50): %v", err)
	}
	if len(list1) != 50 {
		t.Fatalf("got %d, want 50", len(list1))
	}

	// 51..55 must stay pending until slots free up.
	batch2 := make([]StartItem, 5)
	for i := range batch2 {
		batch2[i] = StartItem{Task: fmt.Sprintf("queued-%d", i), Role: "implement"}
	}
	list2, err := coord.StartBatch(ctx, StartBatchRequest{
		ParentSessionID: "parent-1",
		ProjectRoot:     "/tmp/proj",
		Items:           batch2,
	})
	if err != nil {
		t.Fatalf("StartBatch(5): %v", err)
	}
	for i, d := range list2 {
		if d.Status != StatusPending {
			t.Fatalf("queued[%d] status=%s, want pending", i, d.Status)
		}
		// implement role must NOT be readOnly.
		if d.Grant.ReadOnly || !d.Grant.AllowAskUser {
			t.Fatalf("implement role grant unexpected: %+v", d.Grant)
		}
	}

	// Batch > 50 must fail validation.
	tooBig := make([]StartItem, 51)
	for i := range tooBig {
		tooBig[i] = StartItem{Task: "x"}
	}
	if _, err := coord.StartBatch(ctx, StartBatchRequest{ParentSessionID: "parent-1", Items: tooBig}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected ErrInvalid for batch>50, got %v", err)
	}

	// Drain initial 50 start events from channel.
	for i := 0; i < 50; i++ {
		<-rt.startedCh
	}

	// Completing first 2 children must automatically promote queued-0 and queued-1.
	if err := coord.CompleteChild(ctx, list1[0].ChildSessionID, StatusCompleted, "ok-0", ""); err != nil {
		t.Fatalf("CompleteChild 0: %v", err)
	}
	if err := coord.CompleteChild(ctx, list1[1].ChildSessionID, StatusCompleted, "ok-1", ""); err != nil {
		t.Fatalf("CompleteChild 1: %v", err)
	}

	promoted := map[string]bool{}
	for i := 0; i < 2; i++ {
		select {
		case req := <-rt.startedCh:
			promoted[req.DelegationID] = true
		case <-time.After(1 * time.Second):
			t.Fatal("timed out waiting for FIFO pending promotion")
		}
	}
	if !promoted[list2[0].ID] || !promoted[list2[1].ID] {
		t.Fatalf("expected FIFO promotion of %s and %s, got %v", list2[0].ID, list2[1].ID, promoted)
	}
}

func TestScopeBudgetTurnsAnd2HourExpiry(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)
	_, _, coord := openTestCoord(t, Options{
		MaxScopeTurns:    3,
		MaxScopeDuration: 2 * time.Hour,
		Now:              func() time.Time { return now },
	})

	for i := 0; i < 3; i++ {
		if _, err := coord.Start(ctx, StartRequest{
			ParentSessionID: "p-turns",
			Item:            StartItem{Task: fmt.Sprintf("t%d", i)},
		}); err != nil {
			t.Fatalf("Start %d: %v", i, err)
		}
	}
	// 4th turn exceeds budget.
	if _, err := coord.Start(ctx, StartRequest{
		ParentSessionID: "p-turns",
		Item:            StartItem{Task: "over-limit"},
	}); !errors.Is(err, ErrScopeBudgetExceeded) {
		t.Fatalf("expected ErrScopeBudgetExceeded on turn limit, got %v", err)
	}

	// Test 2h duration expiry on separate parent.
	if _, err := coord.Start(ctx, StartRequest{
		ParentSessionID: "p-time",
		Item:            StartItem{Task: "first"},
	}); err != nil {
		t.Fatalf("Start p-time: %v", err)
	}
	now = now.Add(2 * time.Hour)
	if _, err := coord.Start(ctx, StartRequest{
		ParentSessionID: "p-time",
		Item:            StartItem{Task: "after-2h"},
	}); !errors.Is(err, ErrScopeBudgetExceeded) {
		t.Fatalf("expected ErrScopeBudgetExceeded after 2h, got %v", err)
	}
}

func TestToolCallIDIdempotency(t *testing.T) {
	ctx := context.Background()
	_, rt, coord := openTestCoord(t, Options{})

	first, err := coord.Start(ctx, StartRequest{
		ParentSessionID: "p1",
		ToolCallID:      "tc-abc-123",
		Item:            StartItem{Task: "analyze repo"},
	})
	if err != nil {
		t.Fatalf("first Start: %v", err)
	}
	second, err := coord.Start(ctx, StartRequest{
		ParentSessionID: "p1",
		ToolCallID:      "tc-abc-123",
		Item:            StartItem{Task: "analyze repo"},
	})
	if err != nil {
		t.Fatalf("second Start: %v", err)
	}
	if first.ID != second.ID {
		t.Fatalf("idempotency mismatch: %s vs %s", first.ID, second.ID)
	}
	rt.mu.Lock()
	startedCount := len(rt.started)
	rt.mu.Unlock()
	if startedCount != 1 {
		t.Fatalf("expected 1 child started, got %d", startedCount)
	}
}

func TestZeroPollingBlockerWakeupAndParentAnswer(t *testing.T) {
	ctx := context.Background()
	_, rt, coord := openTestCoord(t, Options{})

	d, err := coord.Start(ctx, StartRequest{
		ParentSessionID: "p1",
		ProjectRoot:     "/tmp/proj",
		Item:            StartItem{Task: "implement feature", Role: "implement"},
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}

	waitDone := make(chan WaitResult, 1)
	go func() {
		res, err := coord.Wait(ctx, WaitRequest{ParentSessionID: "p1", IDs: []string{d.ID}, TimeoutSeconds: 10})
		if err != nil {
			t.Errorf("Wait error: %v", err)
			return
		}
		waitDone <- res
	}()

	time.Sleep(15 * time.Millisecond)
	qs := []protocol.Question{{
		Question: "Use SQLite or JSON?",
		Options:  []protocol.QuestionOption{{Label: "SQLite"}, {Label: "JSON"}},
	}}
	if err := coord.ReportBlocker(ctx, d.ChildSessionID, "q-1", qs); err != nil {
		t.Fatalf("ReportBlocker: %v", err)
	}

	select {
	case res := <-waitDone:
		if res.Status != "blocked" || len(res.Blocked) != 1 || res.Blocked[0].QuestionID != "q-1" {
			t.Fatalf("unexpected blocked WaitResult: %+v", res)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("Wait did not wake immediately on ReportBlocker")
	}

	// Parent answers the blocker question.
	updated, err := coord.AnswerQuestion(ctx, AnswerQuestionRequest{
		ParentSessionID: "p1",
		DelegationID:    d.ID,
		QuestionID:      "q-1",
		Answers:         map[string]string{"Use SQLite or JSON?": "SQLite"},
	})
	if err != nil {
		t.Fatalf("AnswerQuestion: %v", err)
	}
	if updated.Status != StatusRunning || updated.Blocker != nil {
		t.Fatalf("expected running after answer, got %+v", updated)
	}
	rt.mu.Lock()
	ans := rt.resolved[d.ChildSessionID+":q-1"]
	rt.mu.Unlock()
	if ans["Use SQLite or JSON?"] != "SQLite" {
		t.Fatalf("runtime ResolveQuestion not called with answer: %+v", ans)
	}

	// Now wait for final completion.
	go func() {
		time.Sleep(15 * time.Millisecond)
		_ = coord.CompleteChild(ctx, d.ChildSessionID, StatusCompleted, "Feature implemented cleanly.", "")
	}()
	finalRes, err := coord.Wait(ctx, WaitRequest{ParentSessionID: "p1", IDs: []string{d.ID}, TimeoutSeconds: 10})
	if err != nil || finalRes.Status != "completed" || len(finalRes.Results) != 1 {
		t.Fatalf("final Wait failed: res=%+v err=%v", finalRes, err)
	}
}

func TestBoundaryConvergenceAndReceipts(t *testing.T) {
	ctx := context.Background()
	var waitingTrue, waitingFalse atomic.Int32
	_, _, coord := openTestCoord(t, Options{
		OnWaitingChanged: func(_ string, waiting bool, _ int) {
			if waiting {
				waitingTrue.Add(1)
			} else {
				waitingFalse.Add(1)
			}
		},
	})

	d1, _ := coord.Start(ctx, StartRequest{ParentSessionID: "p1", Item: StartItem{Task: "job 1"}})
	d2, _ := coord.Start(ctx, StartRequest{ParentSessionID: "p1", Item: StartItem{Task: "job 2"}})

	if !coord.HasPending("p1") {
		t.Fatal("HasPending should be true while children active")
	}
	if err := coord.AssertSettled(ctx, "p1"); !errors.Is(err, ErrNotSettled) {
		t.Fatalf("expected ErrNotSettled, got %v", err)
	}

	go func() {
		time.Sleep(20 * time.Millisecond)
		_ = coord.CompleteChild(ctx, d1.ChildSessionID, StatusCompleted, "result one", "")
		time.Sleep(10 * time.Millisecond)
		_ = coord.CompleteChild(ctx, d2.ChildSessionID, StatusCompleted, "result two", "")
	}()

	b1, err := coord.Boundary(ctx, "p1", BoundaryRequest{TimeoutSeconds: 5})
	if err != nil {
		t.Fatalf("Boundary 1: %v", err)
	}
	if b1.Settled || !b1.Continue || b1.Status != "converged" || len(b1.Receipts) != 2 || len(b1.Results) != 2 {
		t.Fatalf("unexpected Boundary 1 result: %+v", b1)
	}
	if waitingTrue.Load() == 0 || waitingFalse.Load() == 0 {
		t.Fatalf("expected OnWaitingChanged true & false, got true=%d false=%d", waitingTrue.Load(), waitingFalse.Load())
	}

	// Second boundary pass with persisted receipts must settle immediately.
	b2, err := coord.Boundary(ctx, "p1", BoundaryRequest{Receipts: b1.Receipts, TimeoutSeconds: 5})
	if err != nil {
		t.Fatalf("Boundary 2: %v", err)
	}
	if !b2.Settled || b2.Continue || b2.Status != "settled" {
		t.Fatalf("expected settled on second boundary call, got %+v", b2)
	}
	if coord.HasPending("p1") {
		t.Fatal("HasPending should be false after convergence")
	}
	if err := coord.AssertSettled(ctx, "p1"); err != nil {
		t.Fatalf("AssertSettled failed: %v", err)
	}
}

func TestCrossRestartRecoveryAndContinueWithThinkingLevel(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "collab-restart.db")

	st1, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open 1: %v", err)
	}
	rt1 := newFakeRuntime()
	c1 := NewCoordinator(st1, rt1, Options{})
	d, err := c1.Start(ctx, StartRequest{
		ParentSessionID: "p1",
		ProjectRoot:     "/tmp/proj",
		Item:            StartItem{Task: "long refactor", Role: "implement", ThinkingLevel: "medium"},
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	// Queue a next_turn thinking level update before crash.
	res, err := c1.SetThinkingLevel(ctx, "p1", d.ID, "high")
	if err != nil || res.EffectiveTiming != "next_turn" {
		t.Fatalf("SetThinkingLevel: %+v err=%v", res, err)
	}
	c1.Close()
	_ = st1.Close()

	// Reopen store simulating process restart.
	st2, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open 2: %v", err)
	}
	defer st2.Close()
	rt2 := newFakeRuntime()
	c2 := NewCoordinator(st2, rt2, Options{})
	defer c2.Close()

	reconciled, err := c2.Recover(ctx)
	if err != nil || reconciled != 1 {
		t.Fatalf("Recover: count=%d err=%v", reconciled, err)
	}
	afterRestart, err := st2.GetDelegation(ctx, d.ID)
	if err != nil || afterRestart.Status != StatusInterrupted || afterRestart.ChildSessionID != d.ChildSessionID {
		t.Fatalf("unexpected afterRestart state: %+v err=%v", afterRestart, err)
	}

	// Continue interrupted delegation across restart; queued thinking level "high" takes effect.
	resumed, err := c2.Continue(ctx, ContinueRequest{
		ParentSessionID: "p1",
		DelegationID:    d.ID,
		Message:         "Please finish step 2",
	})
	if err != nil {
		t.Fatalf("Continue after restart: %v", err)
	}
	if resumed.Status != StatusRunning || resumed.ThinkingLevel != "high" || resumed.TurnCount != 2 {
		t.Fatalf("unexpected resumed delegation: %+v", resumed)
	}
	rt2.mu.Lock()
	contCount := len(rt2.continued)
	contThinking := ""
	if contCount > 0 {
		contThinking = rt2.continued[0].ThinkingLevel
	}
	rt2.mu.Unlock()
	if contCount != 1 || contThinking != "high" {
		t.Fatalf("expected ContinueChild with thinkingLevel=high, count=%d level=%q", contCount, contThinking)
	}
}

func TestEvictCompletedRespectsDrainedAndRetentionCap(t *testing.T) {
	ctx := context.Background()
	st, _, coord := openTestCoord(t, Options{MaxRetained: 3})

	ids := make([]string, 5)
	for i := 0; i < 5; i++ {
		d, err := coord.Start(ctx, StartRequest{ParentSessionID: "p1", Item: StartItem{Task: fmt.Sprintf("task-%d", i)}})
		if err != nil {
			t.Fatalf("Start %d: %v", i, err)
		}
		ids[i] = d.ID
		_ = coord.CompleteChild(ctx, d.ChildSessionID, StatusCompleted, "done", "")
	}
	// None drained yet -> eviction must keep all 5.
	list, _ := st.ListByParent(ctx, "p1", "")
	if len(list) != 5 {
		t.Fatalf("undrained records should not be evicted, got %d", len(list))
	}

	// Mark all 5 drained, then complete a 6th -> should evict down to MaxRetained=3.
	_ = st.MarkDrained(ctx, ids, time.Now())
	d6, _ := coord.Start(ctx, StartRequest{ParentSessionID: "p1", Item: StartItem{Task: "task-5"}})
	_ = coord.CompleteChild(ctx, d6.ChildSessionID, StatusCompleted, "done", "")

	list, _ = st.ListByParent(ctx, "p1", "")
	if len(list) != 3 {
		t.Fatalf("expected eviction down to 3, got %d", len(list))
	}
}

func TestNativeHostSecurityAndActions(t *testing.T) {
	ctx := context.Background()
	_, _, coord := openTestCoord(t, Options{})
	host := NewNativeHost(coord)

	// Compile-time check that host.Handle matches pi.NativeHandler.
	var handler pi.NativeHandler = host.Handle

	// 1. Team Bot session (Scope != nil) MUST be rejected!
	botScope := pi.NativeScope{
		SessionID:   "bot-sess-1",
		ProjectRoot: "/tmp/proj",
		Scope:       &protocol.SessionScope{TeamID: "t1", BotID: "b1", ContextID: "c1"},
	}
	if _, err := handler(ctx, botScope, protocol.NativeCall{
		Capability: "collab",
		Action:     "delegate_agent",
		Args:       map[string]any{"task": "sneak delegation"},
	}); !errors.Is(err, ErrTeamBotForbidden) {
		t.Fatalf("expected ErrTeamBotForbidden for team bot, got %v", err)
	}

	// 2. Child delegation session MUST be rejected from recursive spawning.
	childScope := pi.NativeScope{
		SessionID:   "child-1",
		ProjectRoot: "/tmp/proj",
		TriggeredBy: "delegation",
	}
	if _, err := handler(ctx, childScope, protocol.NativeCall{
		Capability: "collab",
		Action:     "delegate_agent",
		Args:       map[string]any{"task": "recursive"},
	}); !errors.Is(err, ErrRecursiveDelegation) {
		t.Fatalf("expected ErrRecursiveDelegation, got %v", err)
	}

	// 3. Plan mode (ReadOnly) allows list/models/status, forbids delegate.
	roScope := pi.NativeScope{SessionID: "p1", ProjectRoot: "/tmp/proj", ReadOnly: true}
	if _, err := handler(ctx, roScope, protocol.NativeCall{Capability: "collab", Action: "list"}); err != nil {
		t.Fatalf("ReadOnly list failed: %v", err)
	}
	if _, err := handler(ctx, roScope, protocol.NativeCall{Capability: "collab", Action: "delegate_agent", Args: map[string]any{"task": "x"}}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("ReadOnly delegate should be forbidden, got %v", err)
	}

	// 4. Normal parent session: list_available_agent_models, delegate_agent, get_delegation_results (full multi-ID rejected), stop_delegation.
	parentScope := pi.NativeScope{SessionID: "p1", ProjectRoot: "/tmp/proj"}
	modelsRes, err := handler(ctx, parentScope, protocol.NativeCall{Capability: "collab", Action: "list_available_agent_models"})
	if err != nil || modelsRes == nil {
		t.Fatalf("list_available_agent_models failed: %v", err)
	}

	spawnRes, err := handler(ctx, parentScope, protocol.NativeCall{
		Capability: "collab",
		Action:     "delegate_agent",
		Args:       map[string]any{"task": "check tests", "role": "review", "toolCallId": "tc-1"},
	})
	if err != nil {
		t.Fatalf("delegate_agent failed: %v", err)
	}
	dlg := spawnRes.(map[string]any)["delegation"].(Delegation)

	// full=true with 2 IDs must be rejected.
	if _, err := handler(ctx, parentScope, protocol.NativeCall{
		Capability: "collab",
		Action:     "get_delegation_results",
		Args:       map[string]any{"ids": []string{dlg.ID, "dlg_other"}, "full": true},
	}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected ErrInvalid for full=true with >1 id, got %v", err)
	}

	// stop_delegation
	stopRes, err := handler(ctx, parentScope, protocol.NativeCall{
		Capability: "collab",
		Action:     "stop_delegation",
		Args:       map[string]any{"id": dlg.ID},
	})
	if err != nil {
		t.Fatalf("stop_delegation failed: %v", err)
	}
	stopped := stopRes.(map[string]any)["delegation"].(Delegation)
	if stopped.Status != StatusStopped {
		t.Fatalf("expected stopped, got %s", stopped.Status)
	}
}
