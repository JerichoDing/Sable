package planning

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type fakeEventKit struct {
	mu        sync.Mutex
	supported bool
	items     map[string]EventKitItem
	failNext  bool
	nextID    int
}

func (f *fakeEventKit) Supported() bool { return f.supported }
func (f *fakeEventKit) AuthorizationStatus(string) EventKitAuthStatus {
	return EventKitAuthFullAccess
}
func (f *fakeEventKit) RequestAccess(context.Context, string) (EventKitAuthStatus, error) {
	return EventKitAuthFullAccess, nil
}
func (f *fakeEventKit) ListTargets(context.Context, string, bool) ([]EventKitTarget, error) {
	return []EventKitTarget{{ID: "cal-1", Title: "Personal", Writable: true}}, nil
}
func (f *fakeEventKit) ListItems(_ context.Context, kind, targetID string, _, _ int64) ([]EventKitItem, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []EventKitItem
	for _, it := range f.items {
		if it.Kind == kind && it.TargetID == targetID {
			out = append(out, it)
		}
	}
	return out, nil
}
func (f *fakeEventKit) UpsertItem(_ context.Context, item EventKitItem) (EventKitItem, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failNext {
		f.failNext = false
		return EventKitItem{}, errors.New("simulated EventKit transient error")
	}
	if f.items == nil {
		f.items = make(map[string]EventKitItem)
	}
	if item.ExternalID == "" {
		f.nextID++
		item.ExternalID = "ek-" + string(rune('0'+f.nextID))
	}
	item.ETag = "etag-" + item.Title
	f.items[item.ExternalID] = item
	return item, nil
}
func (f *fakeEventKit) RemoveItem(_ context.Context, _, _, externalID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.items, externalID)
	return nil
}
func (f *fakeEventKit) SubscribeChanges(func()) func() { return func() {} }

func TestSyncCoordinatorBidirectionalConflictAndResolution(t *testing.T) {
	ctx := context.Background()
	svc, now := newTestService(t)
	ek := &fakeEventKit{supported: true, items: make(map[string]EventKitItem)}
	coord := NewSyncCoordinator(svc, ek)

	// 1. Managed Calendar Profile: push Sable event -> EventKit
	prof, err := coord.UpsertSyncProfile(ctx, SyncProfile{
		Kind: SyncKindCalendar, Enabled: true, TargetID: "cal-1", TargetName: "Sable", Direction: SyncDirectionBidirectional,
	})
	if err != nil {
		t.Fatal(err)
	}
	ev, err := svc.CreateCalendarEvent(ctx, CreateCalendarEventInput{
		Title:   "Standup",
		StartAt: now.Add(time.Hour).UnixMilli(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := coord.SyncNow(ctx); err != nil {
		t.Fatal(err)
	}
	if len(ek.items) != 1 {
		t.Fatalf("expected event pushed to EventKit, got %+v", ek.items)
	}

	// 2. Modify BOTH local and remote concurrently -> SyncNow records conflict
	*now = now.Add(time.Minute)
	if _, err := svc.UpdateCalendarEvent(ctx, UpdateCalendarEventInput{
		ID:    ev.ID,
		Title: PatchValue("Standup (Sable Edit)"),
	}); err != nil {
		t.Fatal(err)
	}
	for id, it := range ek.items {
		it.Title = "Standup (Apple Edit)"
		it.ETag = "etag-apple-edit"
		ek.items[id] = it
	}
	if err := coord.SyncNow(ctx); err != nil {
		t.Fatal(err)
	}
	conflicts, err := coord.ListConflicts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(conflicts) != 1 || conflicts[0].SourceID != prof.ID {
		t.Fatalf("expected 1 conflict for profile %s, got %+v", prof.ID, conflicts)
	}

	// 3. Resolve conflict with keep_system -> local event updated to Apple Edit
	if err := coord.ResolveConflict(ctx, "profile", conflicts[0].ID, ConflictKeepSystem); err != nil {
		t.Fatal(err)
	}
	got, err := svc.GetCalendarEvent(ctx, ev.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "Standup (Apple Edit)" {
		t.Fatalf("expected keep_system title, got %q", got.Title)
	}
	conflictsAfter, _ := coord.ListConflicts(ctx)
	if len(conflictsAfter) != 0 {
		t.Fatalf("expected 0 unresolved conflicts, got %d", len(conflictsAfter))
	}
}

func TestSyncCoordinatorExternalConnectionAndBackoff(t *testing.T) {
	ctx := context.Background()
	svc, now := newTestService(t)
	ek := &fakeEventKit{
		supported: true,
		items: map[string]EventKitItem{
			"ext-1": {
				ExternalID: "ext-1",
				TargetID:   "ext-cal",
				Kind:       SyncKindCalendar,
				Title:      "External Meeting",
				StartAt:    now.Add(2 * time.Hour).UnixMilli(),
				ETag:       "v1",
			},
		},
	}
	coord := NewSyncCoordinator(svc, ek)
	conn, err := coord.UpsertNativeConnection(ctx, NativeConnection{
		Kind: SyncKindCalendar, TargetID: "ext-cal", TargetName: "Work iCloud", Writable: false, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := coord.SyncNow(ctx); err != nil {
		t.Fatal(err)
	}
	evs, err := svc.ListCalendarEvents(ctx, CalendarEventFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 1 || evs[0].Title != "External Meeting" || evs[0].NativeOrigin == nil || evs[0].NativeOrigin.ConnectionID != conn.ID {
		t.Fatalf("expected pulled external event with NativeOrigin, got %+v", evs)
	}

	// Verify exponential backoff curve: 5s, 10s, 20s, ..., capped at 1h
	if syncBackoffDuration(1) != 5*time.Second || syncBackoffDuration(2) != 10*time.Second || syncBackoffDuration(20) != time.Hour {
		t.Fatalf("unexpected backoff curve: 1=%v 2=%v 20=%v",
			syncBackoffDuration(1), syncBackoffDuration(2), syncBackoffDuration(20))
	}
}
