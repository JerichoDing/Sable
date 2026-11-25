package planning

import (
	"context"
	"testing"
	"time"

	"mygo-pilot/internal/protocol"
)

func TestPendingReceiptsAreClearedAfterRemovalOrAcknowledgement(t *testing.T) {
	for _, action := range []string{"remove", "ack", "delivered"} {
		t.Run(action, func(t *testing.T) {
			api := &failingReceiptAPI{failures: 1, fakeAPI: fakeAPI{reminders: []protocol.PlanningReminder{{ID: "r", TargetType: "todo", TargetID: "t", TriggerAt: 1}}}}
			s := NewScheduler(func() API { return api }, &fakeNotifier{}, 0)
			s.Tick(context.Background())
			if len(s.pendingReceipts) != 1 {
				t.Fatal("missing failed receipt")
			}
			switch action {
			case "remove":
				api.reminders = nil
			case "ack":
				api.reminders[0].Acked = true
			case "delivered":
				api.reminders[0].DeliveredAt = 2
			}
			s.Tick(context.Background())
			if len(s.pendingReceipts) != 0 || api.attempts != 1 {
				t.Fatalf("obsolete receipt retried: %v attempts=%d", s.pendingReceipts, api.attempts)
			}
		})
	}
}

func TestReceiptRetryPreservesOriginalDeliveryTime(t *testing.T) {
	api := &failingReceiptAPI{failures: 1, fakeAPI: fakeAPI{reminders: []protocol.PlanningReminder{{ID: "r", TargetType: "todo", TargetID: "t", TriggerAt: 1}}}}
	notes := &fakeNotifier{}
	s := NewScheduler(func() API { return api }, notes, 0)
	now := time.Unix(100, 0)
	s.now = func() time.Time { return now }
	s.Tick(context.Background())
	now = now.Add(time.Minute)
	s.Tick(context.Background())
	if api.reminders[0].DeliveredAt != 100000 || len(notes.notes) != 1 {
		t.Fatalf("retry changed delivery: %+v notes=%v", api.reminders[0], notes.notes)
	}
}
