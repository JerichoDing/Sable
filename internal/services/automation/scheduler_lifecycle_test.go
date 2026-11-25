package automation

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestRunningHistoryAndNoReentry(t *testing.T) {
	store := testStore(t)
	due := time.Date(2026, 11, 13, 10, 0, 0, 0, time.UTC)
	if err := store.Upsert(Task{ID: "one", Sched: Interval, Minutes: 30, NextDue: due, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	scheduler := NewContextScheduler(store, func(ctx context.Context, task Task, report func(string, string) error) error {
		if err := report("session", "run"); err != nil {
			return err
		}
		close(entered)
		<-release
		return nil
	})
	history := NewHistory(filepath.Join(t.TempDir(), "runs"))
	scheduler.SetHistory(history)
	done := make(chan error, 1)
	go func() { done <- scheduler.RunNow("one") }()
	<-entered
	records := history.List("one")
	if len(records) != 1 || records[0].Status != "running" || records[0].SessionID != "session" || records[0].EndAt != 0 {
		t.Fatalf("not a durable running record: %+v", records)
	}
	if err := scheduler.RunNow("one"); err == nil {
		t.Fatal("reentered running task")
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	records = history.List("one")
	if len(records) != 1 || records[0].Status != "done" || records[0].RunID != "run" {
		t.Fatalf("bad terminal record: %+v", records)
	}
	list, _ := store.Load()
	if !list[0].NextDue.Equal(due) || list[0].RunCount != 1 {
		t.Fatalf("manual run moved regular schedule: %+v", list[0])
	}
}

func TestFailuresAttentionAndCancellation(t *testing.T) {
	for _, status := range []string{"error", "needs_attention", "cancelled"} {
		t.Run(status, func(t *testing.T) {
			store := testStore(t)
			_ = store.Upsert(Task{ID: "one", Sched: Interval, Minutes: 30, Enabled: true})
			entered := make(chan struct{})
			scheduler := NewContextScheduler(store, func(ctx context.Context, task Task, report func(string, string) error) error {
				if status == "cancelled" {
					close(entered)
					schedulerCtx := ctx
					<-schedulerCtx.Done()
					return schedulerCtx.Err()
				}
				return &RunError{Status: status, Message: "fixture"}
			})
			if status == "cancelled" {
				done := make(chan error, 1)
				go func() { done <- scheduler.RunNow("one") }()
				<-entered
				scheduler.Cancel("one")
				if !errors.Is(<-done, context.Canceled) {
					t.Fatal("cancel not propagated")
				}
			} else {
				for i := 0; i < 5; i++ {
					_ = scheduler.RunNow("one")
				}
			}
			list, _ := store.Load()
			got := list[0]
			if status == "error" && (got.Enabled || got.ConsecutiveFailures != 5 || got.RunCount != 5) {
				t.Fatalf("failed pause: %+v", got)
			}
			if status == "needs_attention" && (!got.NeedsAttention || got.Enabled || got.RunCount != 0) {
				t.Fatalf("attention counted as a run: %+v", got)
			}
			if status == "cancelled" && got.RunCount != 0 {
				t.Fatal("cancellation counted")
			}
		})
	}
}

func TestRecoveryDoesNotReplayMissedRuns(t *testing.T) {
	store := testStore(t)
	now := time.Date(2026, 11, 13, 10, 0, 0, 0, time.UTC)
	for _, task := range []Task{{ID: "loop", Sched: Interval, Minutes: 30, Enabled: true, NextDue: now.Add(-time.Hour)}, {ID: "once", Sched: Once, At: now.Add(-time.Hour).Format(time.RFC3339), Enabled: true, NextDue: now.Add(-time.Hour)}} {
		if err := store.Upsert(task); err != nil {
			t.Fatal(err)
		}
	}
	scheduler := NewScheduler(store, func(Task) error { t.Fatal("recovery executed task"); return nil })
	if err := scheduler.Recover(now); err != nil {
		t.Fatal(err)
	}
	list, _ := store.Load()
	for _, task := range list {
		if task.ID == "once" {
			if task.Enabled || !task.NeedsAttention {
				t.Fatal(task)
			}
		} else if !task.NextDue.Equal(now.Add(30 * time.Minute)) {
			t.Fatal(task)
		}
	}
}

func TestReusableSessionRequiresSameConfigAndLocalDay(t *testing.T) {
	now := time.Date(2026, 11, 13, 10, 0, 0, 0, time.UTC)
	task := Task{ProjectRoot: "/project", SessionMode: "daily", LastSessionID: "s", LastRun: now}
	task.LastSessionConfig = SessionConfig(task)
	if ReusableSession(task, now) != "s" || ReusableSession(task, now.AddDate(0, 0, 1)) != "" {
		t.Fatal("daily reuse boundary")
	}
	task.Model = "changed"
	if ReusableSession(task, now) != "" {
		t.Fatal("reused stale config")
	}
}
