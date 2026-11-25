// Package planning：主进程侧的规划模块消费端（PP-03）。
// 本文件是提醒调度器：轮询 sidecar 的 listReminders，到点（TriggerAt
// <= now 且未 Acked/Delivered）弹系统通知并记录送达，确认保留给用户。
// 业务判定（何时触发）在本层（D-PP3：sidecar 只做 CRUD）。
package planning

import (
	"context"
	"fmt"
	"log"
	"sync"
	"time"

	"mygo-pilot/internal/protocol"
)

// Notifier 弹系统通知（真实实现走 mygo 通知；测试用 fake）。
type Notifier interface {
	Notify(title, body string)
}

// API 是调度器依赖的 sidecar 面（pi.Client 满足）。
type API interface {
	ListReminders(ctx context.Context) (protocol.ListRemindersResponse, error)
	ListTodos(ctx context.Context, req protocol.ListTodosRequest) (protocol.ListTodosResponse, error)
	ListCalendarEvents(ctx context.Context, req protocol.ListCalendarEventsRequest) (protocol.ListCalendarEventsResponse, error)
	MutatePlanning(ctx context.Context, req protocol.PlanningMutation) error
}

// Provider 返回当前可用的 API（连接断开时 nil——tick 跳过）。
type Provider func() API

// deliveryKey distinguishes a new snooze/target from a failed receipt retry.
type deliveryKey struct {
	id, targetType, targetID string
	triggerAt                int64
}

func reminderDeliveryKey(r protocol.PlanningReminder) deliveryKey {
	return deliveryKey{r.ID, r.TargetType, r.TargetID, r.TriggerAt}
}

// Scheduler 是提醒调度器（30s 轮询；分钟级精度足够）。
type Scheduler struct {
	provider Provider
	notify   Notifier
	interval time.Duration
	now      func() time.Time

	ctx             context.Context
	cancel          context.CancelFunc
	tickMu          sync.Mutex            // Serialize polling and manual refresh to avoid duplicate delivery.
	pendingReceipts map[deliveryKey]int64 // Guarded by tickMu; not crash-durable.
	mu              sync.Mutex
	stopped         bool
	stopCh          chan struct{}
	once            sync.Once
}

// NewScheduler 建调度器（interval/now 可注入；缺省 30s / 墙钟）。
func NewScheduler(provider Provider, notify Notifier, interval time.Duration) *Scheduler {
	if interval <= 0 {
		interval = 30 * time.Second
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Scheduler{
		ctx: ctx, cancel: cancel,
		pendingReceipts: make(map[deliveryKey]int64),
		provider:        provider,
		notify:          notify,
		interval:        interval,
		now:             time.Now,
		stopCh:          make(chan struct{}),
	}
}

// Start 启动轮询 goroutine（幂等）。
func (s *Scheduler) Start() {
	s.once.Do(func() {
		go s.loop()
	})
}

// Stop 停止（幂等）。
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

// Tick 执行一次检查（导出供测试与手动刷新）。
func (s *Scheduler) Tick(ctx context.Context) {
	s.tickMu.Lock()
	defer s.tickMu.Unlock()
	if ctx.Err() != nil || s.ctx.Err() != nil {
		return
	}
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(s.ctx, cancel)
	defer func() { stop(); cancel() }()
	api := s.provider()
	if api == nil {
		return // sidecar 未连接：本轮跳过（重启后 due 持久不丢）
	}
	rems, err := api.ListReminders(ctx)
	if err != nil {
		return
	}
	// Discard obsolete receipts only after a successful authoritative list.
	active := make(map[deliveryKey]bool)
	for _, r := range rems.Reminders {
		if !r.Acked && r.DeliveredAt == 0 {
			active[reminderDeliveryKey(r)] = true
		}
	}
	for key := range s.pendingReceipts {
		if !active[key] {
			delete(s.pendingReceipts, key)
		}
	}
	now := s.now()
	for _, r := range rems.Reminders {
		if ctx.Err() != nil || s.ctx.Err() != nil {
			return
		}
		if r.Acked || r.DeliveredAt > 0 || r.TriggerAt > now.UnixMilli() {
			continue
		}
		key := reminderDeliveryKey(r)
		deliveredAt, pending := s.pendingReceipts[key]
		if !pending {
			body := s.describe(ctx, api, r)
			if ctx.Err() != nil || s.ctx.Err() != nil {
				return
			}
			s.notify.Notify("提醒", body)
			deliveredAt = now.UnixMilli()
			s.pendingReceipts[key] = deliveredAt
		}
		// Retry only the receipt after a failed write, not the system notification.
		// A process restart can still redeliver; notification and storage cannot
		// be committed atomically. Never log reminder text or raw RPC errors.
		if err := api.MutatePlanning(ctx, protocol.PlanningMutation{Entity: "reminder", Action: "delivered", ID: r.ID, TriggerAt: deliveredAt}); err != nil {
			log.Print("planning: reminder delivery receipt could not be saved; will retry")
		} else {
			delete(s.pendingReceipts, key)
		}
	}
}

// describe 解析提醒目标标题（查不到就退回类型+ID）。
func (s *Scheduler) describe(ctx context.Context, api API, r protocol.PlanningReminder) string {
	switch r.TargetType {
	case "todo":
		if todos, err := api.ListTodos(ctx, protocol.ListTodosRequest{}); err == nil {
			for _, t := range todos.Todos {
				if t.ID == r.TargetID {
					return fmt.Sprintf("清单：%s", t.Title)
				}
			}
		}
	case "calendar_event":
		if evs, err := api.ListCalendarEvents(ctx, protocol.ListCalendarEventsRequest{}); err == nil {
			for _, e := range evs.Events {
				if e.ID == r.TargetID {
					return fmt.Sprintf("日程：%s（%s）", e.Title, time.UnixMilli(e.StartAt).Format("15:04"))
				}
			}
		}
	}
	return fmt.Sprintf("%s（%s）", r.TargetType, r.TargetID)
}
