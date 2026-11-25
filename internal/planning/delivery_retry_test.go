package planning

import (
	"context"
	"errors"
	"testing"
	"time"

	"mygo-pilot/internal/protocol"
)

type failingReceiptAPI struct {
	fakeAPI
	failures int
	attempts int
}

func (f *failingReceiptAPI) MutatePlanning(ctx context.Context, req protocol.PlanningMutation) error {
	f.attempts++
	if f.failures > 0 {
		f.failures--
		return errors.New("receipt unavailable")
	}
	return f.fakeAPI.MutatePlanning(ctx, req)
}

func TestDeliveryFailureRetriesReceiptWithoutRepeatingNotification(t *testing.T) {
	now := time.Date(2026, 11, 23, 8, 0, 0, 0, time.UTC)
	api := &failingReceiptAPI{failures: 2, fakeAPI: fakeAPI{reminders: []protocol.PlanningReminder{{ID: "r", TargetType: "todo", TargetID: "t", TriggerAt: now.Add(-time.Minute).UnixMilli()}}}}
	notes := &fakeNotifier{}
	s := NewScheduler(func() API { return api }, notes, 0)
	s.now = func() time.Time { return now }
	for i := 0; i < 3; i++ {
		s.Tick(context.Background())
	}
	if len(notes.notes) != 1 || api.attempts != 3 || api.reminders[0].DeliveredAt != now.UnixMilli() {
		t.Fatalf("notes=%v attempts=%d reminder=%+v", notes.notes, api.attempts, api.reminders[0])
	}
	// A snoozed reminder has a new trigger and is a genuinely new delivery.
	api.reminders[0].DeliveredAt = 0
	api.reminders[0].TriggerAt = now.UnixMilli()
	s.Tick(context.Background())
	if len(notes.notes) != 2 {
		t.Fatalf("snoozed reminder suppressed: %v", notes.notes)
	}
}

func TestPendingReceiptDoesNotSuppressChangedReminder(t *testing.T) {
	now := time.Date(2026, 11, 23, 8, 0, 0, 0, time.UTC)
	api := &failingReceiptAPI{failures: 1, fakeAPI: fakeAPI{reminders: []protocol.PlanningReminder{{ID: "r", TargetType: "todo", TargetID: "old", TriggerAt: now.UnixMilli()}}}}
	notes := &fakeNotifier{}
	s := NewScheduler(func() API { return api }, notes, 0)
	s.now = func() time.Time { return now }
	s.Tick(context.Background())
	api.reminders[0].TargetID = "new"
	s.Tick(context.Background())
	if len(notes.notes) != 2 {
		t.Fatalf("changed reminder suppressed: %v", notes.notes)
	}
}
