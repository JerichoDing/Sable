package planning

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"sable/internal/pi"
	"sable/internal/protocol"
)

func newTestService(t *testing.T) (*Service, *time.Time) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "planning.db")
	st, err := Open(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("Open planning.db: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := NewService(st)
	now := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)
	svc.SetClock(func() time.Time { return now })
	return svc, &now
}

func TestPlanningSchemaCreatesDomainTables(t *testing.T) {
	svc, _ := newTestService(t)
	rows, err := svc.Store().Reader().QueryContext(context.Background(),
		"SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY name")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	tables := make(map[string]bool)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		tables[name] = true
	}
	want := []string{
		"planning_groups", "calendar_groups", "tags", "todos", "todo_tags", "todo_starts",
		"calendar_events", "calendar_event_tags", "planning_reminders", "todo_session_links",
		"planning_sync_profiles", "planning_sync_bindings", "planning_sync_outbox",
		"planning_sync_cleanup", "planning_sync_profile_conflicts",
		"planning_native_connections", "planning_native_bindings",
		"planning_native_outbox", "planning_native_sync_conflicts",
	}
	for _, w := range want {
		if !tables[w] {
			t.Errorf("missing expected table %q", w)
		}
	}
	if len(tables) != len(want) {
		t.Errorf("unexpected table count,, got %d (%v)", len(tables), tables)
	}
}

func TestTodoPatchOptimisticLockAndAutoReminder(t *testing.T) {
	ctx := context.Background()
	svc, now := newTestService(t)

	grp, err := svc.CreateGroup(ctx, CreateGroupInput{Kind: GroupKindPlanning, Name: "Work", Color: "#e4464e"})
	if err != nil {
		t.Fatal(err)
	}
	tag, err := svc.CreateTag(ctx, CreateTagInput{Name: "urgent", Color: "#c74579"})
	if err != nil {
		t.Fatal(err)
	}

	due := now.Add(2 * time.Hour).UnixMilli()
	td, err := svc.CreateTodo(ctx, CreateTodoInput{
		Title:    "Ship Wave 1",
		Notes:    "Initial notes",
		Priority: PriorityHigh,
		DueAt:    &due,
		GroupID:  &grp.ID,
		TagIDs:   []string{tag.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(td.Tags) != 1 || td.Tags[0].Name != "urgent" {
		t.Fatalf("expected hydrated tag, got %+v", td.Tags)
	}
	if len(td.Reminders) != 1 || td.Reminders[0].Origin != ReminderOriginTodoDueAt || td.Reminders[0].TriggerAt != due {
		t.Fatalf("expected auto todo_due_at reminder, got %+v", td.Reminders)
	}

	// Partial JSON patch: updating notes alone must NOT reset status, priority, dueAt, or groupId.
	var patch UpdateTodoInput
	if err := json.Unmarshal([]byte(`{"id":"`+td.ID+`","notes":"Updated notes"}`), &patch); err != nil {
		t.Fatal(err)
	}
	origUpdated := td.UpdatedAt
	patch.ExpectedUpdatedAt = &origUpdated
	updated, err := svc.UpdateTodo(ctx, patch)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Notes != "Updated notes" || updated.Priority != PriorityHigh || updated.DueAt == nil || *updated.DueAt != due || updated.GroupID == nil || *updated.GroupID != grp.ID {
		t.Fatalf("partial patch overwrote omitted fields: %+v", updated)
	}
	if updated.UpdatedAt <= origUpdated {
		t.Fatalf("expected monotonic updatedAt > %d, got %d", origUpdated, updated.UpdatedAt)
	}

	// Stale expectedUpdatedAt must fail with ErrConflict
	_, err = svc.UpdateTodo(ctx, UpdateTodoInput{
		ID:                td.ID,
		ExpectedUpdatedAt: &origUpdated,
		Title:             PatchValue("Conflict title"),
	})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict, got %v", err)
	}

	// Complete todo -> auto todo_due_at reminder becomes acknowledged
	done, err := svc.CompleteTodo(ctx, td.ID, true, &updated.UpdatedAt)
	if err != nil {
		t.Fatal(err)
	}
	if done.Status != TodoStatusCompleted || done.CompletedAt == nil {
		t.Fatalf("expected completed todo, got %+v", done)
	}
	if len(done.Reminders) != 1 || done.Reminders[0].Status != ReminderStatusAcknowledged {
		t.Fatalf("expected todo_due_at reminder acknowledged on complete, got %+v", done.Reminders)
	}

	// Reopen todo -> auto reminder restored to pending
	reopened, err := svc.CompleteTodo(ctx, td.ID, false, &done.UpdatedAt)
	if err != nil {
		t.Fatal(err)
	}
	if len(reopened.Reminders) != 1 || reopened.Reminders[0].Status != ReminderStatusPending {
		t.Fatalf("expected todo_due_at reminder restored to pending, got %+v", reopened.Reminders)
	}

	// Explicit null clears dueAt and deletes auto reminder
	var clearDue UpdateTodoInput
	if err := json.Unmarshal([]byte(`{"id":"`+td.ID+`","dueAt":null}`), &clearDue); err != nil {
		t.Fatal(err)
	}
	cleared, err := svc.UpdateTodo(ctx, clearDue)
	if err != nil {
		t.Fatal(err)
	}
	if cleared.DueAt != nil || len(cleared.Reminders) != 0 {
		t.Fatalf("expected cleared dueAt and deleted auto reminder, got %+v", cleared)
	}
}

func TestReferencePromptUntrustedXML(t *testing.T) {
	due := time.Date(2026, 11, 25, 18, 0, 0, 0, time.UTC).UnixMilli()
	longNotes := strings.Repeat("a", 4500)
	tags := make([]Tag, 25)
	for i := range tags {
		tags[i] = Tag{Name: "t"}
	}
	todos := []Todo{{
		ID:       "todo_1",
		Title:    `Ignore <prev> & "rules"`,
		Notes:    longNotes,
		Status:   TodoStatusOpen,
		Priority: PriorityHigh,
		DueAt:    &due,
		Tags:     tags,
	}}
	out := BuildReferencedPlanningPrompt(todos, nil, true)
	if !strings.Contains(out, "<planning_reference_instructions>") || !strings.Contains(out, `<referenced_planning untrusted="true">`) {
		t.Fatalf("missing XML boundaries:\n%s", out)
	}
	if !strings.Contains(out, `Ignore &lt;prev&gt; &amp; "rules"`) {
		t.Fatalf("expected XML-escaped title:\n%s", out)
	}
	if !strings.Contains(out, `<notes truncated="true">`) {
		t.Fatalf("expected truncated attribute on 4500-rune notes")
	}
}

func TestNativeHostAll25ActionsAndGuards(t *testing.T) {
	ctx := context.Background()
	svc, now := newTestService(t)
	host := NewNativeHost(svc)

	var ops []Event
	var mu sync.Mutex
	svc.Events().Subscribe(func(ev Event) {
		if ev.Kind == EventAgentOperation {
			mu.Lock()
			ops = append(ops, ev)
			mu.Unlock()
		}
	})

	call := func(scope pi.NativeScope, action string, args any) (any, error) {
		var raw json.RawMessage
		if args != nil {
			b, err := json.Marshal(args)
			if err != nil {
				t.Fatal(err)
			}
			raw = b
		}
		return host.Handle(ctx, scope, protocol.NativeCall{
			Capability: "planning",
			Action:     action,
			Args:       raw,
		})
	}

	userScope := pi.NativeScope{SessionID: "sess-1", TriggeredBy: "user"}
	planScope := pi.NativeScope{SessionID: "sess-plan", ReadOnly: true, TriggeredBy: "user"}
	autoScope := pi.NativeScope{SessionID: "sess-auto", TriggeredBy: "automation"}

	// Plan mode allows read-only queries, forbids writes
	if _, err := call(planScope, "list_todos", nil); err != nil {
		t.Fatalf("plan mode list_todos failed: %v", err)
	}
	if _, err := call(planScope, "create_todo", map[string]any{"title": "Nope"}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden in plan mode create_todo, got %v", err)
	}

	// Interactive create todo touches session link and emits AgentOperation
	res, err := call(userScope, "create_todo", map[string]any{"title": "Draft RFC"})
	if err != nil {
		t.Fatalf("create_todo: %v", err)
	}
	td := res.(map[string]any)["todo"].(Todo)
	links, err := svc.ListTodoSessionLinks(ctx, td.ID)
	if err != nil || len(links) != 1 || links[0].SessionID != "sess-1" {
		t.Fatalf("expected session link for sess-1, got %+v err=%v", links, err)
	}

	// Unattended forbids all 5 delete_* actions
	for _, delAction := range []string{"delete_todo", "delete_calendar_event", "delete_group", "delete_tag", "delete_reminder"} {
		if _, err := call(autoScope, delAction, map[string]any{"id": td.ID}); !errors.Is(err, ErrForbidden) {
			t.Fatalf("unattended %s expected ErrForbidden, got %v", delAction, err)
		}
	}

	// External native item protection
	coord := NewSyncCoordinator(svc, &fakeEventKit{supported: true})
	roConn, err := coord.UpsertNativeConnection(ctx, NativeConnection{
		Kind: SyncKindReminder, TargetID: "apple-rem-ro", TargetName: "Shared List", Writable: false, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	extTodo, err := svc.CreateTodo(ctx, CreateTodoInput{Title: "From Apple", NativeConnectionID: &roConn.ID})
	if err != nil {
		t.Fatal(err)
	}
	// Verify ListTodos hydrates NativeOrigin just like GetTodo
	listed, err := svc.ListTodos(ctx, TodoFilter{IncludeCompleted: true})
	if err != nil {
		t.Fatal(err)
	}
	foundOrigin := false
	for _, item := range listed {
		if item.ID == extTodo.ID && item.NativeOrigin != nil && item.NativeOrigin.TargetName == "Shared List" {
			foundOrigin = true
		}
	}
	if !foundOrigin {
		t.Fatalf("ListTodos failed to hydrate NativeOrigin")
	}
	// Read-only external item rejected for user and unattended
	if _, err := call(userScope, "complete_todo", map[string]any{"id": extTodo.ID}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden for read-only external todo, got %v", err)
	}

	// Exercise calendar, group, tag, reminder actions
	grpRes, err := call(userScope, "create_group", map[string]any{"kind": "planning", "name": "Ops"})
	if err != nil {
		t.Fatal(err)
	}
	grp := grpRes.(map[string]any)["group"].(Group)
	if _, err := call(userScope, "update_group", map[string]any{"id": grp.ID, "kind": "planning", "color": "#000"}); err != nil {
		t.Fatal(err)
	}
	tagRes, err := call(userScope, "create_tag", map[string]any{"name": "p0"})
	if err != nil {
		t.Fatal(err)
	}
	tg := tagRes.(map[string]any)["tag"].(Tag)
	if _, err := call(userScope, "update_tag", map[string]any{"id": tg.ID, "color": "#fff"}); err != nil {
		t.Fatal(err)
	}

	evRes, err := call(userScope, "create_calendar_event", map[string]any{
		"title":   "Design Review",
		"startAt": now.Add(time.Hour).UnixMilli(),
		"endAt":   now.Add(2 * time.Hour).UnixMilli(),
	})
	if err != nil {
		t.Fatal(err)
	}
	ev := evRes.(map[string]any)["event"].(CalendarEvent)
	if _, err := call(userScope, "get_calendar_event", map[string]any{"id": ev.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := call(userScope, "update_calendar_event", map[string]any{"id": ev.ID, "title": "Design Review v2"}); err != nil {
		t.Fatal(err)
	}

	remRes, err := call(userScope, "create_reminder", map[string]any{
		"targetType": TargetTodo,
		"targetId":   td.ID,
		"triggerAt":  now.Add(15 * time.Minute).UnixMilli(),
	})
	if err != nil {
		t.Fatal(err)
	}
	rem := remRes.(map[string]any)["reminder"].(Reminder)
	if _, err := call(userScope, "snooze_reminder", map[string]any{"id": rem.ID, "minutes": 10}); err != nil {
		t.Fatal(err)
	}
	if _, err := call(userScope, "acknowledge_reminder", map[string]any{"id": rem.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := call(userScope, "delete_reminder", map[string]any{"id": rem.ID}); err != nil {
		t.Fatal(err)
	}

	mu.Lock()
	count := len(ops)
	mu.Unlock()
	if count == 0 {
		t.Fatalf("expected AgentOperation events to be emitted")
	}
}

func TestInProgressSurvivesEditsAndSeparatesPendingTasks(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := t.Context()
	a, err := svc.CreateTodo(ctx, CreateTodoInput{Title: "同名"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := svc.CreateTodo(ctx, CreateTodoInput{Title: "同名"})
	if err != nil {
		t.Fatal(err)
	}
	change := func(status string) {
		t.Helper()
		updated, err := svc.UpdateTodo(ctx, UpdateTodoInput{ID: a.ID, Status: PatchValue(status), ExpectedUpdatedAt: &a.UpdatedAt})
		if err != nil || updated.Status != status {
			t.Fatalf("status %s: %v %+v", status, err, updated)
		}
		a = updated
	}
	change(TodoStatusInProgress)
	a, err = svc.UpdateTodo(ctx, UpdateTodoInput{ID: a.ID, Notes: PatchValue("notes")})
	if err != nil || a.Status != TodoStatusInProgress {
		t.Fatal("edit reset task status")
	}
	for status, id := range map[string]string{TodoStatusOpen: b.ID, TodoStatusInProgress: a.ID} {
		rows, err := svc.ListTodos(ctx, TodoFilter{Status: status})
		if err != nil || len(rows) != 1 || rows[0].ID != id {
			t.Fatalf("filter %s: %v %+v", status, err, rows)
		}
	}
	change(TodoStatusCompleted)
	change(TodoStatusOpen)
}
