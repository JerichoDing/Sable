package team

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/services/automation"
)

var automationNow = time.Date(2026, 11, 13, 9, 0, 0, 0, time.Local)

func TestBotAutomationAcceptedConsumerProcessExit(t *testing.T) {
	ctx := context.Background()
	if path := os.Getenv("MYGO_AUTOMATION_CRASH_FIXTURE"); path != "" {
		s, err := Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		history := automationHistoryTest(t, s, BotAutomation{Team: "t", ID: "crash-task"})
		if len(history) != 1 {
			t.Fatal(history)
		}
		d := history[0]
		_, _, err = s.AcceptRun(ctx, RunRequest{Team: d.Team, Actor: d.Actor, Context: d.Context, ID: d.ID, Request: d.ID, Payload: json.RawMessage(d.Payload), ExpectedBotRevision: d.BotRevision, automationDelivery: d.ID})
		if err != nil {
			t.Fatal(err)
		}
		os.Exit(23) // Consumer exits after commit, without Close or SDK dispatch.
	}
	s, path := fixture(t)
	a, err := s.SaveBotAutomation(ctx, "main", BotAutomation{Team: "t", ID: "crash-task", Bot: "worker", Enabled: true, Spec: automation.Task{Name: "Crash", Prompt: "do not replay", Sched: automation.Interval, Minutes: 60}}, automationNow)
	if err != nil {
		t.Fatal(err)
	}
	d := queueAutomationTest(t, s, a, "crash-delivery")
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestBotAutomationAcceptedConsumerProcessExit$")
	cmd.Env = append(os.Environ(), "MYGO_AUTOMATION_CRASH_FIXTURE="+path)
	output, err := cmd.CombinedOutput()
	var exited *exec.ExitError
	if !errors.As(err, &exited) || exited.ExitCode() != 23 {
		t.Fatalf("consumer did not reach committed boundary: %v %s", err, output)
	}
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.RecoverInterrupted(ctx, "t"); err != nil {
		t.Fatal(err)
	}
	rt := &testRuntime{}
	h := NewHost(s, rt)
	defer h.Disconnect()
	handoffDrain(t, h)
	history := automationHistoryTest(t, s, a)
	if len(history) != 1 || history[0].Run != d.ID || history[0].State != "accepted" || history[0].Outcome != "interrupted" || len(rt.prompts) != 0 {
		t.Fatal("committed automation lost or replayed", history, rt.prompts)
	}
	if got := reloadAutomation(t, s, a); got.Enabled || !got.Paused || got.Attention == "" {
		t.Fatal("unknown execution must hold future scheduling", got)
	}
	retry := queueAutomationTest(t, s, a, "crash-delivery")
	if retry.ID != d.ID || retry.Run != d.ID {
		t.Fatal("stable request did not retain original acceptance", retry)
	}
}

func automationFixture(t *testing.T) (*Store, *Host, *testRuntime, BotAutomation) {
	t.Helper()
	s, _ := fixture(t)
	a, err := s.SaveBotAutomation(context.Background(), "main", BotAutomation{Team: "t", ID: "schedule", Bot: "worker", Enabled: true, Spec: automation.Task{Name: "Review", Prompt: "review the local files", Sched: automation.Interval, Minutes: 60, SessionMode: "reuse"}}, automationNow)
	if err != nil {
		t.Fatal(err)
	}
	rt := &testRuntime{}
	h := NewHost(s, rt)
	t.Cleanup(func() { _ = h.Disconnect() })
	return s, h, rt, a
}

func queueAutomationTest(t *testing.T, s *Store, a BotAutomation, key string) AutomationDelivery {
	t.Helper()
	d, err := s.QueueBotAutomation(context.Background(), a.Team, "main", a.ID, key, automationNow)
	if err != nil {
		t.Fatal(err)
	}
	return d
}
func automationHistoryTest(t *testing.T, s *Store, a BotAutomation) []AutomationDelivery {
	t.Helper()
	out, err := s.AutomationHistory(context.Background(), a.Team, "main", a.ID)
	if err != nil {
		t.Fatal(err)
	}
	return out
}
func reloadAutomation(t *testing.T, s *Store, a BotAutomation) BotAutomation {
	t.Helper()
	out, err := s.BotAutomations(context.Background(), a.Team, "main", a.Bot)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range out {
		if b.ID == a.ID {
			return b
		}
	}
	t.Fatal("missing task")
	return a
}

func TestBotAutomationDurableAcceptanceAndGrant(t *testing.T) {
	s, h, rt, a := automationFixture(t)
	ctx := context.Background()
	if _, err := s.SaveBotAutomation(ctx, "worker", a, automationNow); !errors.Is(err, ErrForbidden) {
		t.Fatal("member configured unattended task", err)
	}
	if _, err := s.QueueBotAutomation(ctx, "t", "worker", a.ID, "forged", automationNow); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	d := queueAutomationTest(t, s, a, "one")
	if len(rt.prompts) != 0 {
		t.Fatal("producer executed Agent")
	}
	if again := queueAutomationTest(t, s, a, "one"); again.ID != d.ID {
		t.Fatal("unstable receipt")
	}
	if _, err := s.QueueBotAutomation(ctx, "t", "main", a.ID, "overlap", automationNow); !errors.Is(err, ErrContextBusy) {
		t.Fatal(err)
	}
	handoffDrain(t, h)
	if len(rt.prompts) != 1 || len(rt.creates) != 1 {
		t.Fatal(rt.prompts)
	}
	p := rt.prompts[0]
	if p.Automation == nil || p.Automation.TaskID != a.ID || len(p.Automation.Tools) != 0 || p.Automation.Shell {
		t.Fatal("missing restricted grant", p.Automation)
	}
	if rt.creates[0].Scope.BotID != a.Bot || rt.creates[0].Scope.ContextID != d.Context || rt.creates[0].GroupConversation {
		t.Fatal(rt.creates[0])
	}
	b, err := s.ContextBinding(ctx, "t", "main", d.Context)
	if err != nil || b.AutomationTask != a.ID {
		t.Fatal(b, err)
	}
	finishGoalRun(t, h, p, "cancelled")
	handoffDrain(t, h)
	history := automationHistoryTest(t, s, a)
	if len(history) != 1 || history[0].Run != p.RunID || history[0].Outcome != "cancelled" {
		t.Fatal(history)
	}
	if _, err := s.AutomationHistory(ctx, "t", "outsider", a.ID); !errors.Is(err, ErrForbidden) {
		t.Fatal("outsider history", err)
	}
	// Retry after terminal still returns the original receipt, never a new Run.
	queueAutomationTest(t, s, a, "one")
	handoffDrain(t, h)
	if len(rt.prompts) != 1 {
		t.Fatal("terminal replay")
	}
}

func TestBotAutomationPendingPauseResumeAndCAS(t *testing.T) {
	s, h, rt, a := automationFixture(t)
	ctx := context.Background()
	a.Spec.Sched, a.Spec.At, a.Spec.MaxRuns = automation.Once, automationNow.Add(time.Minute).Format(time.RFC3339), 1
	var err error
	a, err = s.SaveBotAutomation(ctx, "main", a, automationNow)
	if err != nil {
		t.Fatal(err)
	}
	if changed, err := s.QueueDueAutomations(ctx, automationNow.Add(time.Minute)); err != nil || !changed {
		t.Fatal(changed, err)
	}
	if err = s.SetBotAutomationState(ctx, "t", "main", a.ID, a.Revision, "pause", automationNow); err != nil {
		t.Fatal(err)
	}
	handoffDrain(t, h)
	if len(rt.prompts) != 0 || automationHistoryTest(t, s, a)[0].State != "pending" {
		t.Fatal("pause dispatched or dropped work")
	}
	if _, err = s.SaveBotAutomation(ctx, "main", a, automationNow); !errors.Is(err, ErrConflict) {
		t.Fatal("stale form undid pause", err)
	}
	a = reloadAutomation(t, s, a)
	if err = s.SetBotAutomationState(ctx, "t", "main", a.ID, a.Revision, "resume", automationNow); err != nil {
		t.Fatal("resume one-shot pending", err)
	}
	handoffDrain(t, h)
	if len(rt.prompts) != 1 {
		t.Fatal("pending was not resumed")
	}
	finishGoalRun(t, h, rt.prompts[0], "succeeded")
	if _, err = s.QueueBotAutomation(ctx, "t", "main", a.ID, "new-key", automationNow); !errors.Is(err, ErrConflict) {
		t.Fatal("once/limit admitted twice", err)
	}
}

func TestBotAutomationSnapshotEditingAndDispatchRevocation(t *testing.T) {
	t.Run("edit pending cancels stale snapshot", func(t *testing.T) {
		s, h, rt, a := automationFixture(t)
		ctx := context.Background()
		d := queueAutomationTest(t, s, a, "before")
		a.Spec.Prompt = "new work"
		a.Spec.Grant = &protocol.AutomationGrant{Shell: true, Roots: []string{a.Spec.ProjectRoot}}
		a, err := s.SaveBotAutomation(ctx, "main", a, automationNow)
		if err != nil {
			t.Fatal(err)
		}
		a.Spec.Grant.Shell = false // Returned configuration cannot mutate the store.
		handoffDrain(t, h)
		if len(rt.prompts) != 0 {
			t.Fatal("stale work executed")
		}
		if history := automationHistoryTest(t, s, a); history[0].State != "cancelled" || history[0].ID != d.ID {
			t.Fatal(history)
		}
		queueAutomationTest(t, s, a, "after")
		handoffDrain(t, h)
		if len(rt.prompts) != 1 || rt.prompts[0].Text != "new work" || !rt.prompts[0].Automation.Shell {
			t.Fatal("grant snapshot changed", rt.prompts)
		}
	})
	t.Run("cancel during SDK create", func(t *testing.T) {
		s, h, rt, a := automationFixture(t)
		d := queueAutomationTest(t, s, a, "cancel")
		rt.create = func(ctx context.Context, q protocol.SessionRequest) (protocol.SessionResponse, error) {
			if err := s.CancelAutomationDelivery(ctx, "t", "main", d.ID, "user cancelled before dispatch"); err != nil {
				t.Fatal(err)
			}
			return protocol.SessionResponse{SessionID: q.SessionID}, nil
		}
		handoffDrain(t, h)
		if len(rt.prompts) != 0 {
			t.Fatal("cancelled task prompted")
		}
		if history := automationHistoryTest(t, s, a); history[0].Outcome != "failed" || !history[0].CancelRequested {
			t.Fatal(history)
		}
	})
	t.Run("creator role revoked during SDK create", func(t *testing.T) {
		s, h, rt, a := automationFixture(t)
		queueAutomationTest(t, s, a, "role")
		// Add a second Main so demotion is valid, then revoke at the create gap.
		if _, err := s.db.Exec("UPDATE bots SET role='main' WHERE team_id='t' AND id='worker'"); err != nil {
			t.Fatal(err)
		}
		rt.create = func(ctx context.Context, q protocol.SessionRequest) (protocol.SessionResponse, error) {
			if _, err := s.db.Exec("UPDATE bots SET role='member' WHERE team_id='t' AND id='main'"); err != nil {
				t.Fatal(err)
			}
			return protocol.SessionResponse{SessionID: q.SessionID}, nil
		}
		handoffDrain(t, h)
		if len(rt.prompts) != 0 {
			t.Fatal("revoked creator prompted")
		}
	})
	t.Run("Bot edited before acceptance", func(t *testing.T) {
		s, h, rt, a := automationFixture(t)
		queueAutomationTest(t, s, a, "bot")
		b, err := s.Bot(context.Background(), "t", "worker")
		if err != nil {
			t.Fatal(err)
		}
		b.Instructions = "changed"
		if err = s.UpdateBot(context.Background(), "main", b); err != nil {
			t.Fatal(err)
		}
		handoffDrain(t, h)
		if len(rt.prompts) != 0 {
			t.Fatal("stale Bot grant executed")
		}
		if task := reloadAutomation(t, s, a); task.Enabled || task.Attention == "" {
			t.Fatal(task)
		}
	})
}

func TestBotAutomationCancelIntentWaitsForRealOutcome(t *testing.T) {
	s, h, rt, a := automationFixture(t)
	ctx := context.Background()
	d := queueAutomationTest(t, s, a, "late")
	handoffDrain(t, h)
	if err := s.CancelAutomationDelivery(ctx, "t", "main", d.ID, "stop this run"); err != nil {
		t.Fatal(err)
	}
	handoffDrain(t, h)
	if len(rt.aborts) != 1 {
		t.Fatal(rt.aborts)
	}
	if history := automationHistoryTest(t, s, a); history[0].Outcome != "cancelling" {
		t.Fatal("Abort ack became terminal", history)
	}
	finishGoalRun(t, h, rt.prompts[0], "succeeded")
	handoffDrain(t, h)
	if history := automationHistoryTest(t, s, a); history[0].Outcome != "succeeded" || !history[0].CancelRequested {
		t.Fatal("late actual outcome lost", history)
	}
}

func TestBotAutomationConcurrentProducersAndLostAcknowledgement(t *testing.T) {
	s, h, rt, a := automationFixture(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	errs := make(chan error, 12)
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.QueueBotAutomation(ctx, "t", "main", a.ID, "shared", automationNow)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	rt.prompt = func(protocol.PromptRequest) error { return errors.New("lost acknowledgement") }
	if _, err := h.DrainDeliveries(ctx); err == nil {
		t.Fatal("missing uncertain result")
	}
	handoffDrain(t, h)
	if _, err := s.QueueDueAutomations(ctx, automationNow.Add(3*time.Hour)); err != nil {
		t.Fatal(err)
	}
	handoffDrain(t, h)
	if history := automationHistoryTest(t, s, a); len(history) != 1 || history[0].Outcome != "interrupted" || len(rt.prompts) != 1 {
		t.Fatal("uncertain execution replayed", history)
	}
	h.Disconnect()
	second := NewHost(s, rt)
	defer second.Disconnect()
	handoffDrain(t, second)
	if len(rt.prompts) != 1 {
		t.Fatal("reconnect replayed accepted")
	}
}

func TestBotAutomationReceiptPayloadCannotBeForged(t *testing.T) {
	s, _, _, a := automationFixture(t)
	ctx := context.Background()
	d := queueAutomationTest(t, s, a, "proof")
	req := RunRequest{Team: "t", Actor: "main", ID: d.ID, Request: d.ID, Context: d.Context, Payload: []byte(`{"text":"other"}`), ExpectedBotRevision: d.BotRevision, automationDelivery: d.ID}
	if _, _, err := s.AcceptRun(ctx, req); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if h := automationHistoryTest(t, s, a); h[0].State != "pending" || h[0].Run != "" {
		t.Fatal("partial acceptance", h)
	}
	req.Payload = json.RawMessage(d.Payload)
	req.Actor = "worker"
	if _, _, err := s.AcceptRun(ctx, req); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	req.Actor = "main"
	if _, _, err := s.AcceptRun(ctx, req); err != nil {
		t.Fatal(err)
	}
	if h := automationHistoryTest(t, s, a); h[0].State != "accepted" || h[0].Run != d.ID {
		t.Fatal(h)
	}
}

func TestBotAutomationV7BackupPendingRestartAndMissedSchedule(t *testing.T) {
	ctx := context.Background()
	path := versionOneFixture(t)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("PRAGMA foreign_keys=OFF;" + migrationV2 + ";" + migrationV3 + ";" + migrationV4 + ";" + migrationV5 + ";" + migrationV6 + ";" + migrationV7 + ";PRAGMA user_version=7"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	backups, _ := filepath.Glob(path + ".backups/v7-*.db")
	if len(backups) != 1 {
		t.Fatal(backups)
	}
	a, err := s.SaveBotAutomation(ctx, "main", BotAutomation{Team: "t", ID: "reopen", Bot: "worker", Enabled: true, Spec: automation.Task{Name: "Schedule", Prompt: "task", Sched: automation.Interval, Minutes: 60}}, automationNow)
	if err != nil {
		t.Fatal(err)
	}
	d := queueAutomationTest(t, s, a, "stored")
	s.Close()
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err = s.RecoverAutomationSchedules(ctx, automationNow.Add(3*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got := reloadAutomation(t, s, a); !got.NextDue.After(automationNow.Add(3 * time.Hour)) {
		t.Fatal("missed backlog retained", got)
	}
	rt := &testRuntime{}
	h := NewHost(s, rt)
	defer h.Disconnect()
	handoffDrain(t, h)
	if len(rt.prompts) != 1 || rt.prompts[0].RunID != d.ID {
		t.Fatal("durable pending lost", rt.prompts)
	}
	handoffDrain(t, h)
	if len(rt.prompts) != 1 {
		t.Fatal("accepted replay")
	}
}

func TestBotAutomationTimeoutAndConsecutiveFailures(t *testing.T) {
	t.Run("persisted timeout requests abort only", func(t *testing.T) {
		s, h, rt, a := automationFixture(t)
		ctx := context.Background()
		queueAutomationTest(t, s, a, "timeout")
		handoffDrain(t, h)
		d := automationHistoryTest(t, s, a)[0]
		if d.AcceptedAt.IsZero() {
			t.Fatal("acceptance time not persisted")
		}
		if changed, err := s.expireAutomationRuns(ctx, d.AcceptedAt.Add(2*time.Hour-time.Millisecond)); err != nil || changed {
			t.Fatal("early timeout", err)
		}
		if changed, err := s.expireAutomationRuns(ctx, d.AcceptedAt.Add(2*time.Hour)); err != nil || !changed {
			t.Fatal("deadline not applied", err)
		}
		handoffDrain(t, h)
		if len(rt.aborts) != 1 || automationHistoryTest(t, s, a)[0].Outcome != "cancelling" {
			t.Fatal("timeout fabricated terminal")
		}
		finishGoalRun(t, h, rt.prompts[0], "cancelled")
		handoffDrain(t, h)
		if got := automationHistoryTest(t, s, a)[0]; got.Outcome != "cancelled" || !got.CancelRequested {
			t.Fatal(got)
		}
	})
	t.Run("five failures pause until explicit resume", func(t *testing.T) {
		s, h, rt, a := automationFixture(t)
		ctx := context.Background()
		for i := 0; i < 5; i++ {
			queueAutomationTest(t, s, a, fmt.Sprint("failure-", i))
			handoffDrain(t, h)
			finishGoalRun(t, h, rt.prompts[i], "failed")
			handoffDrain(t, h)
		}
		a = reloadAutomation(t, s, a)
		if a.Enabled || !a.Paused || a.Attention == "" {
			t.Fatal(a)
		}
		if _, err := s.QueueDueAutomations(ctx, automationNow.Add(24*time.Hour)); err != nil {
			t.Fatal(err)
		}
		handoffDrain(t, h)
		if len(rt.prompts) != 5 {
			t.Fatal("failed loop continued")
		}
		if err := s.SetBotAutomationState(ctx, "t", "main", a.ID, a.Revision, "resume", automationNow.Add(24*time.Hour)); err != nil {
			t.Fatal(err)
		}
		handoffDrain(t, h)
		a = reloadAutomation(t, s, a)
		if !a.Enabled || a.Attention != "" {
			t.Fatal("resume did not reset failure baseline", a)
		}
	})
}

func TestBotAutomationCreateFailureReleasesRegisteredView(t *testing.T) {
	s, h, rt, a := automationFixture(t)
	queueAutomationTest(t, s, a, "create-failure")
	var observed []string
	h.deliveryObserver = func(_ context.Context, b Context, r Run, _ *protocol.SessionResponse) error {
		if b.AutomationTask != a.ID {
			t.Fatal("missing task binding")
		}
		observed = append(observed, r.State)
		return nil
	}
	rt.create = func(context.Context, protocol.SessionRequest) (protocol.SessionResponse, error) {
		return protocol.SessionResponse{}, errors.New("create failed")
	}
	if _, err := h.DrainDeliveries(context.Background()); err == nil {
		t.Fatal("create failure lost")
	}
	if len(observed) != 2 || observed[0] != "accepted" || observed[1] != "failed" || len(rt.prompts) != 0 {
		t.Fatal("view remained preparing", observed)
	}
}

func TestMissedRecurringRequiresDecisionAndCatchupIsIdempotent(t *testing.T) {
	s, _, _, task := automationFixture(t)
	ctx := context.Background()
	now := automationNow.Add(4 * time.Hour)
	if err := s.RecoverAutomationSchedules(ctx, now); err != nil {
		t.Fatal(err)
	}
	after := reloadAutomation(t, s, task)
	if after.MissedSince == 0 || !after.NextDue.After(now) {
		t.Fatal("missing recovery choice", after.MissedSince, after.NextDue)
	}
	var count int
	if err := s.db.QueryRow("SELECT count(*) FROM automation_deliveries WHERE team_id=? AND task_id=?", task.Team, task.ID).Scan(&count); err != nil || count != 0 {
		t.Fatal("automatic backlog replay", count, err)
	}
	for i := 0; i < 2; i++ {
		if err := s.DecideMissedAutomation(ctx, task.Team, task.Actor, task.ID, after.MissedSince, true, now); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.db.QueryRow("SELECT count(*) FROM automation_deliveries WHERE team_id=? AND task_id=?", task.Team, task.ID).Scan(&count); err != nil || count != 1 {
		t.Fatal("catchup did not run once", count, err)
	}
}
