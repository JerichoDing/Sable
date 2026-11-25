package planning

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"
)

type spyNotifier struct {
	mu      sync.Mutex
	notices []string
	targets []string
}

func (n *spyNotifier) Notify(title, body string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.notices = append(n.notices, title+": "+body)
}

func (n *spyNotifier) NotifyWithTarget(title, body, targetType, targetID string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.notices = append(n.notices, title+": "+body)
	n.targets = append(n.targets, targetType+":"+targetID)
}

func TestSchedulerDeliversDueOnceAndSuppressesAppleReminderDuplicates(t *testing.T) {
	ctx := context.Background()
	svc, now := newTestService(t)
	spy := &spyNotifier{}
	sched := NewScheduler(svc, spy, time.Hour)

	var dueEvents []Event
	svc.Events().Subscribe(func(ev Event) {
		if ev.Kind == EventReminderDue {
			dueEvents = append(dueEvents, ev)
		}
	})

	duePast := now.Add(-time.Minute).UnixMilli()
	dueFuture := now.Add(time.Hour).UnixMilli()

	td1, err := svc.CreateTodo(ctx, CreateTodoInput{Title: "Pay rent", DueAt: &duePast})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.CreateTodo(ctx, CreateTodoInput{Title: "Future task", DueAt: &dueFuture})
	if err != nil {
		t.Fatal(err)
	}

	// Tick delivers td1 once
	sched.Tick(ctx)
	sched.Tick(ctx)
	if len(spy.notices) != 1 || !strings.Contains(spy.notices[0], "Pay rent") {
		t.Fatalf("expected 1 notice for Pay rent, got %+v", spy.notices)
	}
	if len(spy.targets) != 1 || spy.targets[0] != "todo:"+td1.ID {
		t.Fatalf("expected clickable target todo:%s, got %+v", td1.ID, spy.targets)
	}
	if len(dueEvents) != 1 {
		t.Fatalf("expected 1 EventReminderDue, got %d", len(dueEvents))
	}

	// Bind another todo to an enabled Apple Reminders managed sync profile -> suppress duplicate notification
	td2, err := svc.CreateTodo(ctx, CreateTodoInput{Title: "Synced with Apple Reminders", DueAt: &duePast})
	if err != nil {
		t.Fatal(err)
	}
	coord := NewSyncCoordinator(svc, &fakeEventKit{supported: true})
	prof, err := coord.UpsertSyncProfile(ctx, SyncProfile{
		Kind: SyncKindReminder, Enabled: true, TargetID: "apple-rem-list", TargetName: "Sable", Direction: SyncDirectionPushOnly,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.Store().DB().ExecContext(ctx, `INSERT INTO planning_sync_bindings
		(profile_id, local_type, local_id, external_id, external_etag, local_revision, last_synced_at)
		VALUES (?, 'todo', ?, 'ek-rem-1', 'etag-1', 1, 1)`, prof.ID, td2.ID)
	if err != nil {
		t.Fatal(err)
	}

	sched.Tick(ctx)
	if len(spy.notices) != 1 {
		t.Fatalf("expected Apple Reminders duplicate notification to be suppressed, got %+v", spy.notices)
	}
}
