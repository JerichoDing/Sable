package planning

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// Notifier delivers an OS-level reminder notification.
type Notifier interface {
	Notify(title, body string)
}

// ClickableNotifier is an optional extension for OS notifications that carry a
// deep-link target so clicking the notification focuses the corresponding item.
type ClickableNotifier interface {
	NotifyWithTarget(title, body, targetType, targetID string)
}

// Scheduler polls local SQLite planning_reminders every 30s and emits due reminders.
type Scheduler struct {
	svc      *Service
	notify   Notifier
	interval time.Duration
	now      func() time.Time

	ctx     context.Context
	cancel  context.CancelFunc
	tickMu  sync.Mutex
	mu      sync.Mutex
	stopped bool
	stopCh  chan struct{}
	once    sync.Once
}

func NewScheduler(svc *Service, notify Notifier, interval time.Duration) *Scheduler {
	if interval <= 0 {
		interval = 30 * time.Second
	}
	ctx, cancel := context.WithCancel(context.Background())
	nowFn := time.Now
	if svc != nil {
		nowFn = svc.Now
	}
	return &Scheduler{
		svc:      svc,
		notify:   notify,
		interval: interval,
		now:      nowFn,
		ctx:      ctx,
		cancel:   cancel,
		stopCh:   make(chan struct{}),
	}
}

func (s *Scheduler) Start() {
	s.once.Do(func() {
		go s.loop()
	})
}

func (s *Scheduler) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.stopped {
		s.stopped = true
		s.cancel()
		close(s.stopCh)
	}
}

func (s *Scheduler) loop() {
	t := time.NewTicker(s.interval)
	defer t.Stop()
	for {
		select {
		case <-s.stopCh:
			return
		case <-t.C:
			s.Tick(s.ctx)
		}
	}
}

// Tick claims all due pending reminders from SQLite and delivers notifications.
func (s *Scheduler) Tick(ctx context.Context) {
	s.tickMu.Lock()
	defer s.tickMu.Unlock()
	if s.svc == nil || ctx.Err() != nil || s.ctx.Err() != nil {
		return
	}
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(s.ctx, cancel)
	defer func() { stop(); cancel() }()

	nowMS := s.now().UnixMilli()
	dueList, err := s.svc.ClaimDueReminders(ctx, nowMS)
	if err != nil || len(dueList) == 0 {
		return
	}
	for _, due := range dueList {
		if ctx.Err() != nil || s.ctx.Err() != nil {
			return
		}
		if due.SuppressNotify {
			continue
		}
		rem := due.Reminder
		body := formatDueBody(due)
		s.svc.Events().Emit(Event{
			Kind:        EventReminderDue,
			Entity:      "reminder",
			Action:      "delivered",
			ID:          rem.ID,
			Title:       body,
			TargetType:  rem.TargetType,
			TargetID:    rem.TargetID,
			Reminder:    &rem,
			TimestampMS: nowMS,
		})
		if s.notify != nil {
			if cn, ok := s.notify.(ClickableNotifier); ok {
				cn.NotifyWithTarget("提醒", body, rem.TargetType, rem.TargetID)
			} else {
				s.notify.Notify("提醒", body)
			}
		}
	}
}

func formatDueBody(due DueReminder) string {
	switch due.Reminder.TargetType {
	case TargetTodo:
		if due.TargetTitle != "" {
			return fmt.Sprintf("清单：%s", due.TargetTitle)
		}
	case TargetCalendarEvent:
		if due.TargetTitle != "" {
			if due.TargetStartAt > 0 {
				return fmt.Sprintf("日程：%s（%s）", due.TargetTitle, time.UnixMilli(due.TargetStartAt).Format("15:04"))
			}
			return fmt.Sprintf("日程：%s", due.TargetTitle)
		}
	}
	return fmt.Sprintf("%s（%s）", due.Reminder.TargetType, due.Reminder.TargetID)
}
