package planning

import "sync"

type EventKind string

const (
	EventPlanningChanged EventKind = "planning_changed"
	EventAgentOperation  EventKind = "agent_operation"
	EventReminderDue     EventKind = "reminder_due"
	EventSyncUpdated     EventKind = "sync_updated"
)

type Event struct {
	Kind        EventKind `json:"kind"`
	Entity      string    `json:"entity,omitempty"` // "todo" | "calendar_event" | "group" | "tag" | "reminder" | "sync"
	Action      string    `json:"action,omitempty"` // "created" | "updated" | "completed" | "deleted" | "snoozed" | "acknowledged"
	ID          string    `json:"id,omitempty"`
	Title       string    `json:"title,omitempty"`
	SessionID   string    `json:"sessionId,omitempty"`
	TargetType  string    `json:"targetType,omitempty"`
	TargetID    string    `json:"targetId,omitempty"`
	Reminder    *Reminder `json:"reminder,omitempty"`
	TimestampMS int64     `json:"timestampMs"`
}

type EventBus struct {
	mu     sync.RWMutex
	nextID int
	subs   map[int]func(Event)
}

func NewEventBus() *EventBus {
	return &EventBus{subs: make(map[int]func(Event))}
}

func (b *EventBus) Subscribe(fn func(Event)) func() {
	if b == nil || fn == nil {
		return func() {}
	}
	b.mu.Lock()
	id := b.nextID
	b.nextID++
	b.subs[id] = fn
	b.mu.Unlock()
	return func() {
		b.mu.Lock()
		delete(b.subs, id)
		b.mu.Unlock()
	}
}

func (b *EventBus) Emit(ev Event) {
	if b == nil {
		return
	}
	b.mu.RLock()
	listeners := make([]func(Event), 0, len(b.subs))
	for _, fn := range b.subs {
		listeners = append(listeners, fn)
	}
	b.mu.RUnlock()
	for _, fn := range listeners {
		fn(ev)
	}
}
