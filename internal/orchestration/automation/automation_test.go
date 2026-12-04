package automation

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"sable/internal/pi"
	"sable/internal/protocol"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "automation.db")
	st, err := Open(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("Open automation store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestMidnightCrossingWindowAndDST(t *testing.T) {
	// 1. Midnight-crossing window: 22:00 - 02:00 (end exclusive).
	task := Task{
		Name:        "night-watch",
		Prompt:      "check logs",
		Sched:       Interval,
		Minutes:     30,
		ActiveStart: "22:00",
		ActiveEnd:   "02:00",
		TimeZone:    "UTC",
	}
	if err := Validate(task); err != nil {
		t.Fatalf("Validate midnight window failed: %v", err)
	}
	// At 23:45 + 30m = 00:15 next day -> inside window!
	t1 := time.Date(2026, 11, 25, 23, 45, 0, 0, time.UTC)
	n1 := NextTrigger(task, t1)
	if n1.Hour() != 0 || n1.Minute() != 15 || n1.Day() != 26 {
		t.Fatalf("midnight crossing next=%v, want 2026-11-26 00:15", n1)
	}
	// At 01:45 + 30m = 02:15 (outside [22:00, 02:00)) -> jumps to 22:00 same day!
	t2 := time.Date(2026, 11, 26, 1, 45, 0, 0, time.UTC)
	n2 := NextTrigger(task, t2)
	if n2.Hour() != 22 || n2.Minute() != 0 || n2.Day() != 26 {
		t.Fatalf("post-window next=%v, want 2026-11-26 22:00", n2)
	}

	// 2. DST spring-forward gap in America/New_York: 2026-03-08 02:00->03:00 skipped.
	nyLoc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skipf("tzdata unavailable for America/New_York: %v", err)
	}
	dstGapTask := Task{
		Name:     "dst-gap",
		Prompt:   "run at 02:30",
		Sched:    Daily,
		At:       "02:30",
		TimeZone: "America/New_York",
	}
	beforeGap := time.Date(2026, 3, 8, 1, 0, 0, 0, nyLoc)
	nextGap := NextTrigger(dstGapTask, beforeGap)
	if nextGap.Day() != 9 || nextGap.Hour() != 2 || nextGap.Minute() != 30 {
		t.Fatalf("DST gap expected skip to Mar 9 02:30, got %v", nextGap)
	}

	// 3. DST fall-back fold in America/New_York: 2026-11-01 01:30 occurs twice; must pick first (EDT, -04:00).
	dstFoldTask := Task{
		Name:     "dst-fold",
		Prompt:   "run at 01:30",
		Sched:    Daily,
		At:       "01:30",
		TimeZone: "America/New_York",
	}
	beforeFold := time.Date(2026, 11, 1, 0, 30, 0, 0, nyLoc)
	nextFold := NextTrigger(dstFoldTask, beforeFold)
	_, offset := nextFold.Zone()
	if nextFold.Day() != 1 || nextFold.Hour() != 1 || nextFold.Minute() != 30 || offset != -4*3600 {
		t.Fatalf("DST fold expected first 01:30 EDT (-14400), got %v offset=%d", nextFold, offset)
	}

	// 4. Monthly short-month clamping (day 31 -> Feb 28).
	monthly := Task{Name: "month-end", Prompt: "summary", Sched: Monthly, DayOfMonth: 31, At: "09:00", TimeZone: "UTC"}
	feb := NextTrigger(monthly, time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC))
	if feb.Month() != time.February || feb.Day() != 28 || feb.Hour() != 9 {
		t.Fatalf("monthly clamp got %v, want 2026-02-28 09:00", feb)
	}
}

func TestUnifiedStoreWorkspaceAndBotDeliveries(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)

	wsTask, err := st.Upsert(ctx, Task{
		OwnerKind:   OwnerWorkspace,
		OwnerID:     "/tmp/ws-a",
		Name:        "WS Digest",
		Prompt:      "summarize repo",
		ProjectRoot: "/tmp/ws-a",
		Sched:       Daily,
		At:          "09:00",
		Enabled:     true,
	}, now)
	if err != nil {
		t.Fatalf("Upsert workspace task: %v", err)
	}

	botTask, err := st.Upsert(ctx, Task{
		OwnerKind:   OwnerBot,
		OwnerID:     "bot-alpha",
		TeamID:      "team-1",
		Name:        "Bot Patrol",
		Prompt:      "check PRs",
		ProjectRoot: "/tmp/ws-a",
		Sched:       Interval,
		Minutes:     15,
		Enabled:     true,
	}, now)
	if err != nil {
		t.Fatalf("Upsert bot task: %v", err)
	}

	all, err := st.List(ctx, ListFilter{})
	if err != nil || len(all) != 2 {
		t.Fatalf("List all: len=%d err=%v", len(all), err)
	}
	botsOnly, err := st.List(ctx, ListFilter{OwnerKind: OwnerBot, TeamID: "team-1"})
	if err != nil || len(botsOnly) != 1 || botsOnly[0].ID != botTask.ID {
		t.Fatalf("List bot only: %+v err=%v", botsOnly, err)
	}

	// Test unified automation_deliveries outbox.
	del, err := st.EnqueueDelivery(ctx, Delivery{
		TaskID:       botTask.ID,
		OwnerKind:    OwnerBot,
		TeamID:       "team-1",
		BotID:        "bot-alpha",
		ContextID:    "ctx-1",
		TaskRevision: botTask.ConfigRevision,
		Payload:      `{"text":"check PRs"}`,
	}, now)
	if err != nil || del.Sequence == 0 {
		t.Fatalf("EnqueueDelivery: %+v err=%v", del, err)
	}
	pending, err := st.ListPendingDeliveries(ctx, OwnerBot)
	if err != nil || len(pending) != 1 || pending[0].ID != del.ID {
		t.Fatalf("ListPendingDeliveries: %+v err=%v", pending, err)
	}
	if err := st.UpdateDeliveryState(ctx, del.ID, "accepted", "run-123", "", now); err != nil {
		t.Fatalf("UpdateDeliveryState: %v", err)
	}
	pending, _ = st.ListPendingDeliveries(ctx, OwnerBot)
	if len(pending) != 0 {
		t.Fatalf("expected 0 pending deliveries after accept, got %d", len(pending))
	}
	_ = wsTask
}

func TestDailyRolloverAt70PercentAndNotesInjection(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	now := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)
	managedDir := filepath.Join(t.TempDir(), "automation")

	task, err := st.Upsert(ctx, Task{
		OwnerKind:   OwnerWorkspace,
		OwnerID:     "/tmp/proj",
		Name:        "Hourly Repo Check",
		Prompt:      "check status",
		ProjectRoot: "/tmp/proj",
		Sched:       Interval,
		Minutes:     60,
		SessionMode: SessionModeDaily,
		TimeZone:    "UTC",
		Enabled:     true,
	}, now)
	if err != nil {
		t.Fatalf("Upsert: %v", err)
	}

	var ratioToReport float64 = 0.50
	var seenReusable []string
	var seenNotesPath string
	var seenAttached []string

	sched := NewScheduler(st, func(_ context.Context, rc RunContext, report func(string, string) error) (RunOutcome, error) {
		seenReusable = append(seenReusable, rc.ReusableSessionID)
		seenNotesPath = rc.NotesPath
		seenAttached = append([]string{}, rc.AttachedDirs...)
		sessID := rc.ReusableSessionID
		if sessID == "" {
			sessID = "sess-run-" + rc.RecordID
		}
		_ = report(sessID, "run-"+rc.RecordID)
		r := ratioToReport
		return RunOutcome{Summary: "ok", ContextUsageRatio: &r}, nil
	}, SchedulerOptions{
		ManagedBaseDir: managedDir,
		Now:            func() time.Time { return now },
	})
	defer sched.Stop()

	// Run 1: fresh session, ends with context usage 0.50 (< 0.7).
	if _, err := sched.RunNow(ctx, task.ID); err != nil {
		t.Fatalf("Run 1: %v", err)
	}
	if seenReusable[0] != "" {
		t.Fatalf("Run 1 expected fresh session, got %q", seenReusable[0])
	}
	// Verify managed notes.md created & injected into attachedDirs.
	if _, err := os.Stat(seenNotesPath); err != nil {
		t.Fatalf("notes.md not created at %s: %v", seenNotesPath, err)
	}
	if len(seenAttached) == 0 || seenAttached[0] != filepath.Dir(seenNotesPath) {
		t.Fatalf("managed notes dir missing from AttachedDirs: %v", seenAttached)
	}

	// Run 2 (same day, prev ratio 0.50): MUST reuse session from Run 1, then report 0.72 (>= 0.7)!
	now = now.Add(1 * time.Hour)
	ratioToReport = 0.72
	if _, err := sched.RunNow(ctx, task.ID); err != nil {
		t.Fatalf("Run 2: %v", err)
	}
	if seenReusable[1] == "" {
		t.Fatal("Run 2 should reuse same-day session when ratio was 0.50")
	}

	// Run 3 (same day, prev ratio 0.72 >= 0.7): MUST auto-rollover to a fresh session!
	now = now.Add(1 * time.Hour)
	if _, err := sched.RunNow(ctx, task.ID); err != nil {
		t.Fatalf("Run 3: %v", err)
	}
	if seenReusable[2] != "" {
		t.Fatalf("Run 3 should rollover to fresh session at ratio 0.72 >= 0.7, got %q", seenReusable[2])
	}
}

func TestMaxRunsResetAndCompletedTaskReEnable(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	now := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)

	task, err := st.Upsert(ctx, Task{
		Name:        "Limited Run",
		Prompt:      "ping",
		ProjectRoot: "/tmp/proj",
		Sched:       Interval,
		Minutes:     10,
		MaxRuns:     2,
		Enabled:     true,
		TimeZone:    "UTC",
	}, now)
	if err != nil {
		t.Fatalf("Upsert: %v", err)
	}

	sched := NewScheduler(st, func(_ context.Context, _ RunContext, _ func(string, string) error) (RunOutcome, error) {
		return RunOutcome{Summary: "done"}, nil
	}, SchedulerOptions{
		ManagedBaseDir: filepath.Join(t.TempDir(), "auto"),
		Now:            func() time.Time { return now },
	})
	defer sched.Stop()

	// Run twice -> reaches MaxRuns=2 and auto-disables.
	_, _ = sched.RunNow(ctx, task.ID)
	_, _ = sched.RunNow(ctx, task.ID)
	after2, _ := st.Get(ctx, task.ID)
	if after2.RunCount != 2 || after2.Enabled {
		t.Fatalf("expected RunCount=2 Enabled=false, got count=%d enabled=%v", after2.RunCount, after2.Enabled)
	}

	// Re-enabling completed task via Resume resets quota & consecutive failures!
	resumed, err := st.Resume(ctx, task.ID, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("Resume completed task: %v", err)
	}
	if !resumed.Enabled || resumed.RunCount != 0 || resumed.ConsecutiveFailures != 0 || resumed.NextDue.IsZero() {
		t.Fatalf("unexpected resumed state: %+v", resumed)
	}

	// Run once -> RunCount=1, then change MaxRuns (2 -> 5) -> RunCount resets to 0!
	_, _ = sched.RunNow(ctx, task.ID)
	mid, _ := st.Get(ctx, task.ID)
	if mid.RunCount != 1 {
		t.Fatalf("expected RunCount=1, got %d", mid.RunCount)
	}
	mid.MaxRuns = 5
	updated, err := st.Upsert(ctx, mid, now.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("Upsert MaxRuns change: %v", err)
	}
	if updated.RunCount != 0 {
		t.Fatalf("changing MaxRuns should reset RunCount to 0, got %d", updated.RunCount)
	}
}

func TestSourceSessionActiveAvoidanceAndMissedSinceAndAttentionModes(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	now := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)

	task, err := st.Upsert(ctx, Task{
		Name:                "Avoid Busy Source",
		Prompt:              "check",
		ProjectRoot:         "/tmp/proj",
		Sched:               Interval,
		Minutes:             10,
		SourceSessionID:     "src-sess-1",
		ResultAttentionMode: AttentionErrorsOnly,
		Enabled:             true,
		TimeZone:            "UTC",
	}, now)
	if err != nil {
		t.Fatalf("Upsert: %v", err)
	}

	var active atomic.Bool
	active.Store(true)
	var deferredCount, runCount, attentionCount atomic.Int32

	sched := NewScheduler(st, func(_ context.Context, _ RunContext, _ func(string, string) error) (RunOutcome, error) {
		runCount.Add(1)
		return RunOutcome{Summary: "all good"}, nil
	}, SchedulerOptions{
		ManagedBaseDir:  filepath.Join(t.TempDir(), "auto"),
		Now:             func() time.Time { return now },
		IsSessionActive: func(sid string) bool { return sid == "src-sess-1" && active.Load() },
		OnDeferred:      func(Task, string) { deferredCount.Add(1) },
		OnAttention:     func(Task, RunRecord) { attentionCount.Add(1) },
	})
	defer sched.Stop()

	// Advance to due time while source session is active -> MUST defer!
	now = task.NextDue.Add(time.Second)
	sched.Tick(ctx, now)
	if runCount.Load() != 0 || deferredCount.Load() != 1 {
		t.Fatalf("expected 1 defer and 0 runs, got runs=%d defers=%d", runCount.Load(), deferredCount.Load())
	}

	// Source session becomes idle -> next tick runs!
	active.Store(false)
	sched.Tick(ctx, now)
	if runCount.Load() != 1 {
		t.Fatalf("expected 1 run after source idle, got %d", runCount.Load())
	}
	// ResultAttentionMode == errorsOnly and status == done -> attentionCount must be 0!
	if attentionCount.Load() != 0 {
		t.Fatalf("errorsOnly should not notify on done, got %d", attentionCount.Load())
	}

	// Sleep-miss recovery sets MissedSince without replaying backlog.
	cur, _ := st.Get(ctx, task.ID)
	afterSleep := cur.NextDue.Add(2 * time.Hour)
	if err := sched.Recover(ctx, afterSleep); err != nil {
		t.Fatalf("Recover: %v", err)
	}
	recovered, _ := st.Get(ctx, task.ID)
	if recovered.MissedSince == 0 || !recovered.NextDue.After(afterSleep) {
		t.Fatalf("expected MissedSince set and NextDue advanced, got missed=%d next=%v", recovered.MissedSince, recovered.NextDue)
	}
}

func TestNativeHost7ActionsAndSecurityGuardrails(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	now := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)
	managedDir := filepath.Join(t.TempDir(), "auto")

	var mu sync.Mutex
	ranCh := make(chan string, 4)
	sched := NewScheduler(st, func(_ context.Context, rc RunContext, report func(string, string) error) (RunOutcome, error) {
		_ = report("auto-sess-"+rc.Task.ID, "auto-run-"+rc.Task.ID)
		mu.Lock()
		ranCh <- rc.Task.ID
		mu.Unlock()
		return RunOutcome{Summary: "ran ok"}, nil
	}, SchedulerOptions{
		ManagedBaseDir: managedDir,
		Now:            func() time.Time { return now },
	})
	defer sched.Stop()

	host := NewNativeHost(st, sched, HostOptions{
		ManagedBaseDir: managedDir,
		Now:            func() time.Time { return now },
		ListWorkspaces: func(context.Context) ([]WorkspaceInfo, error) {
			return []WorkspaceInfo{{ID: "ws-1", Name: "Sable", Root: "/tmp/sable", IsDefault: true}}, nil
		},
	})

	// Compile-time verification against pi.NativeHandler.
	var handler pi.NativeHandler = host.Handle

	userScope := pi.NativeScope{SessionID: "user-sess-1", ProjectRoot: "/tmp/sable", TriggeredBy: "user"}

	// 1. list_workspaces
	wsRes, err := handler(ctx, userScope, protocol.NativeCall{Capability: "automation", Action: "list_workspaces"})
	if err != nil {
		t.Fatalf("list_workspaces: %v", err)
	}
	wsList := wsRes.(map[string]any)["workspaces"].([]WorkspaceInfo)
	if len(wsList) != 1 || wsList[0].Root != "/tmp/sable" {
		t.Fatalf("unexpected workspaces: %+v", wsList)
	}

	// 2. create_automation (safe read-only + notes) -> approved immediately!
	safeRes, err := handler(ctx, userScope, protocol.NativeCall{
		Capability: "automation",
		Action:     "create_automation",
		Args: map[string]any{
			"name":    "Safe Patrol",
			"prompt":  "inspect git status",
			"sched":   "interval",
			"minutes": 20,
			"maxRuns": 5,
		},
	})
	if err != nil {
		t.Fatalf("create_automation safe: %v", err)
	}
	safeMap := safeRes.(map[string]any)
	safeTask := safeMap["automation"].(Task)
	if safeTask.GrantStatus != GrantApproved || !safeTask.Enabled || safeTask.SourceSessionID != "user-sess-1" {
		t.Fatalf("unexpected safe task: %+v", safeTask)
	}

	// 3. create_automation with privilege escalation (shell + project write + MCP) -> gated as pending_grant!
	escRes, err := handler(ctx, userScope, protocol.NativeCall{
		Capability: "automation",
		Action:     "create_automation",
		Args: map[string]any{
			"name":              "Risky Patrol",
			"prompt":            "auto fix code",
			"sched":             "daily",
			"at":                "09:00",
			"allowProjectWrite": true,
			"shell":             true,
			"mcpTools":          []string{"github.create_pr"},
		},
	})
	if err != nil {
		t.Fatalf("create_automation escalated: %v", err)
	}
	escMap := escRes.(map[string]any)
	escTask := escMap["automation"].(Task)
	if escMap["status"] != "pending_grant" || escMap["requiresConfirmation"] != true {
		t.Fatalf("expected pending_grant response, got %+v", escMap)
	}
	if escTask.Enabled || escTask.GrantStatus != GrantPending || !escTask.NeedsAttention || escTask.PendingGrant == nil || !escTask.PendingGrant.Shell {
		t.Fatalf("escalated task not properly gated: %+v", escTask)
	}
	// Active Grant must remain safe (Shell=false, no MCPTools).
	if escTask.Grant == nil || escTask.Grant.Shell || len(escTask.Grant.MCPTools) != 0 {
		t.Fatalf("active grant must remain read-only baseline: %+v", escTask.Grant)
	}

	// run_automation_now MUST refuse pending_grant task!
	if _, err := handler(ctx, userScope, protocol.NativeCall{
		Capability: "automation",
		Action:     "run_automation_now",
		Args:       map[string]any{"id": escTask.ID},
	}); !errors.Is(err, ErrPendingGrant) {
		t.Fatalf("expected ErrPendingGrant on run_automation_now, got %v", err)
	}

	// Approve pending grant explicitly, then run_automation_now succeeds!
	if _, err := st.ApprovePendingGrant(ctx, escTask.ID, true, now); err != nil {
		t.Fatalf("ApprovePendingGrant: %v", err)
	}
	runRes, err := handler(ctx, userScope, protocol.NativeCall{
		Capability: "automation",
		Action:     "run_automation_now",
		Args:       map[string]any{"id": safeTask.ID},
	})
	if err != nil {
		t.Fatalf("run_automation_now: %v", err)
	}
	if runRes.(map[string]any)["accepted"] != true {
		t.Fatalf("expected accepted=true: %+v", runRes)
	}
	select {
	case gotID := <-ranCh:
		if gotID != safeTask.ID {
			t.Fatalf("ran %q, want %q", gotID, safeTask.ID)
		}
	case <-time.After(1 * time.Second):
		t.Fatal("timed out waiting for TriggerNow execution")
	}

	// 4. Inside an automation run (TriggeredBy == "automation"):
	autoScope := pi.NativeScope{
		SessionID:   "auto-sess-" + safeTask.ID,
		ProjectRoot: "/tmp/sable",
		TriggeredBy: "automation",
	}

	// 4a. HARD-FORBID recursive create_automation!
	if _, err := handler(ctx, autoScope, protocol.NativeCall{
		Capability: "automation",
		Action:     "create_automation",
		RunID:      "auto-run-" + safeTask.ID,
		Args:       map[string]any{"name": "Spawned", "prompt": "loop", "sched": "interval", "minutes": 5},
	}); !errors.Is(err, ErrRecursiveAutomation) {
		t.Fatalf("expected ErrRecursiveAutomation, got %v", err)
	}

	// 4b. Allow omitting id in update_automation to self-update current task!
	selfUpdRes, err := handler(ctx, autoScope, protocol.NativeCall{
		Capability: "automation",
		Action:     "update_automation",
		RunID:      "auto-run-" + safeTask.ID,
		Args:       map[string]any{"prompt": "refined prompt v2", "minutes": 30},
	})
	if err != nil {
		t.Fatalf("self update_automation without id failed: %v", err)
	}
	updatedSelf := selfUpdRes.(map[string]any)["automation"].(Task)
	if updatedSelf.ID != safeTask.ID || updatedSelf.Prompt != "refined prompt v2" || updatedSelf.Minutes != 30 {
		t.Fatalf("unexpected self-updated task: %+v", updatedSelf)
	}

	// 4c. Self-update trying to escalate shell privilege must gate as pending_grant!
	escUpdRes, err := handler(ctx, autoScope, protocol.NativeCall{
		Capability: "automation",
		Action:     "update_automation",
		RunID:      "auto-run-" + safeTask.ID,
		Args:       map[string]any{"shell": true},
	})
	if err != nil {
		t.Fatalf("self update escalation failed: %v", err)
	}
	if escUpdRes.(map[string]any)["status"] != "pending_grant" {
		t.Fatalf("expected pending_grant on self-escalation, got %+v", escUpdRes)
	}

	// 4d. Automation run cannot update a DIFFERENT task or delete any task.
	if _, err := handler(ctx, autoScope, protocol.NativeCall{
		Capability: "automation",
		Action:     "update_automation",
		RunID:      "auto-run-" + safeTask.ID,
		Args:       map[string]any{"id": escTask.ID, "prompt": "hijack"},
	}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden updating other task from automation run, got %v", err)
	}
	if _, err := handler(ctx, autoScope, protocol.NativeCall{
		Capability: "automation",
		Action:     "delete_automation",
		RunID:      "auto-run-" + safeTask.ID,
		Args:       map[string]any{"id": safeTask.ID},
	}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden deleting from automation run, got %v", err)
	}

	// 5. list_automations, get_automation, delete_automation from normal user session.
	listRes, err := handler(ctx, userScope, protocol.NativeCall{Capability: "automation", Action: "list_automations"})
	if err != nil || len(listRes.(map[string]any)["automations"].([]Task)) != 2 {
		t.Fatalf("list_automations: %+v err=%v", listRes, err)
	}
	getRes, err := handler(ctx, userScope, protocol.NativeCall{
		Capability: "automation",
		Action:     "get_automation",
		Args:       map[string]any{"id": safeTask.ID},
	})
	if err != nil || getRes.(map[string]any)["automation"].(Task).ID != safeTask.ID {
		t.Fatalf("get_automation: %+v err=%v", getRes, err)
	}
	if _, err := handler(ctx, userScope, protocol.NativeCall{
		Capability: "automation",
		Action:     "delete_automation",
		Args:       map[string]any{"id": escTask.ID},
	}); err != nil {
		t.Fatalf("delete_automation: %v", err)
	}

	// Verify plan mode (ReadOnly) rejects write actions but allows read actions.
	roScope := pi.NativeScope{SessionID: "ro-1", ProjectRoot: "/tmp/sable", ReadOnly: true}
	if _, err := handler(ctx, roScope, protocol.NativeCall{Capability: "automation", Action: "list_automations"}); err != nil {
		t.Fatalf("ReadOnly list_automations failed: %v", err)
	}
	if _, err := handler(ctx, roScope, protocol.NativeCall{
		Capability: "automation",
		Action:     "create_automation",
		Args:       map[string]any{"name": "x", "prompt": "y", "sched": "daily", "at": "09:00"},
	}); !errors.Is(err, ErrForbidden) || !strings.Contains(err.Error(), "plan mode") {
		t.Fatalf("expected plan mode forbidden error, got %v", err)
	}
}

func TestPrepareManagedNotesPreservesExistingNotesAndRejectsDirectory(t *testing.T) {
	base, task := t.TempDir(), Task{ID: "task-1", Name: "Daily"}
	_, path, err := PrepareManagedNotes(base, task)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("previous run"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := PrepareManagedNotes(base, task); err != nil {
		t.Fatal(err)
	}
	if body, err := os.ReadFile(path); err != nil || string(body) != "previous run" {
		t.Fatalf("notes after restart = %q, %v", body, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if _, _, err := PrepareManagedNotes(base, task); err == nil {
		t.Fatal("a directory cannot be used as a notes file")
	}
}
