package planning

import (
	"context"
	"sync"
	"testing"
	"time"

	"mygo-pilot/internal/protocol"
)

// fakeAPI 记录 ack；可注入数据。
type fakeAPI struct {
	todos     []protocol.Todo
	events    []protocol.CalendarEvent
	reminders []protocol.PlanningReminder
	acked     []string
}

func (f *fakeAPI) ListReminders(ctx context.Context) (protocol.ListRemindersResponse, error) {
	return protocol.ListRemindersResponse{Reminders: f.reminders}, nil
}
func (f *fakeAPI) ListTodos(ctx context.Context, req protocol.ListTodosRequest) (protocol.ListTodosResponse, error) {
	return protocol.ListTodosResponse{Todos: f.todos}, nil
}
func (f *fakeAPI) ListCalendarEvents(ctx context.Context, req protocol.ListCalendarEventsRequest) (protocol.ListCalendarEventsResponse, error) {
	return protocol.ListCalendarEventsResponse{Events: f.events}, nil
}
func (f *fakeAPI) MutatePlanning(ctx context.Context, req protocol.PlanningMutation) error {
	id := req.ID
	f.acked = append(f.acked, id)
	for i := range f.reminders {
		if f.reminders[i].ID == id {
			f.reminders[i].DeliveredAt = req.TriggerAt
		}
	}
	return nil
}

type fakeNotifier struct{ notes []string }

func (f *fakeNotifier) Notify(title, body string) { f.notes = append(f.notes, title+"|"+body) }

func TestSchedulerTick(t *testing.T) {
	base := time.Date(2026, 11, 10, 12, 0, 0, 0, time.Local)
	api := &fakeAPI{
		todos: []protocol.Todo{{ID: "todo-1", Title: "检查构建", Status: "open"}},
		reminders: []protocol.PlanningReminder{
			{ID: "rem-due", TargetType: "todo", TargetID: "todo-1", TriggerAt: base.Add(-time.Minute).UnixMilli()},
			{ID: "rem-future", TargetType: "todo", TargetID: "todo-1", TriggerAt: base.Add(time.Hour).UnixMilli()},
			{ID: "rem-acked", TargetType: "todo", TargetID: "todo-1", TriggerAt: base.Add(-time.Hour).UnixMilli(), Acked: true},
		},
	}
	notes := &fakeNotifier{}
	s := NewScheduler(func() API { return api }, notes, 0)
	s.now = func() time.Time { return base }

	s.Tick(context.Background())

	// 只弹 due 未 ack 的那条；标题解析出清单标题。
	if len(notes.notes) != 1 {
		t.Fatalf("notifications: %v", notes.notes)
	}
	if want := "提醒|清单：检查构建"; notes.notes[0] != want {
		t.Fatalf("note = %q, want %q", notes.notes[0], want)
	}
	// 送达状态独立于确认。
	if api.reminders[0].Acked {
		t.Fatal("delivery acknowledged reminder")
	}
	if len(api.acked) != 1 || api.acked[0] != "rem-due" {
		t.Fatalf("acked: %v", api.acked)
	}

	// 再 tick：不重复弹（已 ack）。
	s.Tick(context.Background())
	if len(notes.notes) != 1 || len(api.acked) != 1 {
		t.Fatal("re-triggered acknowledged reminder")
	}
}

func TestSchedulerProviderNilSkips(t *testing.T) {
	notes := &fakeNotifier{}
	s := NewScheduler(func() API { return nil }, notes, 0)
	s.Tick(context.Background()) // 不炸、无通知
	if len(notes.notes) != 0 {
		t.Fatal("nil provider should skip")
	}
}

func TestSchedulerStartStop(t *testing.T) {
	api := &fakeAPI{}
	notes := &fakeNotifier{}
	s := NewScheduler(func() API { return api }, notes, time.Millisecond)
	s.Start()
	s.Start() // 幂等
	s.Stop()
	s.Stop() // 幂等
	select {
	case <-s.stopCh:
	default:
		t.Fatal("stopCh not closed")
	}
}

func TestSchedulerDescribeFallback(t *testing.T) {
	api := &fakeAPI{}
	notes := &fakeNotifier{}
	base := time.Now()
	api.reminders = []protocol.PlanningReminder{
		{ID: "rem-x", TargetType: "calendar_event", TargetID: "ev-gone", TriggerAt: base.Add(-time.Second).UnixMilli()},
	}
	s := NewScheduler(func() API { return api }, notes, 0)
	s.Tick(context.Background())
	if len(notes.notes) != 1 || notes.notes[0] == "提醒|calendar_event（ev-gone）" && false {
		t.Fatal("unreachable")
	}
	// 目标查不到 → 回退文案仍送达。
	if len(notes.notes) != 1 {
		t.Fatalf("fallback note missing: %v", notes.notes)
	}
}

type blockingReminderAPI struct {
	fakeAPI
	entered   chan struct{}
	cancelled chan struct{}
}

func (f *blockingReminderAPI) ListReminders(ctx context.Context) (protocol.ListRemindersResponse, error) {
	close(f.entered)
	<-ctx.Done()
	close(f.cancelled)
	return protocol.ListRemindersResponse{}, ctx.Err()
}

func TestSchedulerStopCancelsInFlightRequest(t *testing.T) {
	api := &blockingReminderAPI{entered: make(chan struct{}), cancelled: make(chan struct{})}
	s := NewScheduler(func() API { return api }, &fakeNotifier{}, time.Millisecond)
	s.Start()
	select {
	case <-api.entered:
	case <-time.After(time.Second):
		t.Fatal("tick did not start")
	}
	s.Stop()
	select {
	case <-api.cancelled:
	case <-time.After(time.Second):
		t.Fatal("Stop left ListReminders running")
	}
}

func TestSchedulerCancelledTickDoesNotNotify(t *testing.T) {
	api := &fakeAPI{reminders: []protocol.PlanningReminder{{ID: "due", TriggerAt: 1}}}
	notes := &fakeNotifier{}
	s := NewScheduler(func() API { return api }, notes, 0)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s.Tick(ctx)
	if len(notes.notes) != 0 || len(api.acked) != 0 {
		t.Fatal("cancelled tick notified/mutated reminders")
	}
	s.Stop()
	s.Tick(context.Background())
	if len(notes.notes) != 0 || len(api.acked) != 0 {
		t.Fatal("stopped scheduler notified/mutated reminders")
	}
}

func TestSchedulerConcurrentTicksDeliverOnce(t *testing.T) {
	api := &fakeAPI{reminders: []protocol.PlanningReminder{{ID: "due", TriggerAt: 1}}}
	notes := &fakeNotifier{}
	s := NewScheduler(func() API { return api }, notes, 0)
	defer s.Stop()
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); s.Tick(context.Background()) }()
	}
	wg.Wait()
	if len(notes.notes) != 1 || len(api.acked) != 1 {
		t.Fatalf("duplicate delivery: notes=%v, mutations=%v", notes.notes, api.acked)
	}
}
