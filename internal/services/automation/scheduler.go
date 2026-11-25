package automation

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"
)

// ContextRunner waits for the authoritative terminal event. report binds the
// already persisted running record to a session before its prompt is dispatched.
type ContextRunner func(context.Context, Task, func(sessionID, runID string) error) error

type RunError struct{ Status, Message string }

func (e *RunError) Error() string { return e.Message }

type Scheduler struct {
	store           *Store
	runner          ContextRunner
	history         *History
	mu              sync.Mutex
	running         map[string]context.CancelFunc
	stop            chan struct{}
	once, startOnce sync.Once
	now             func() time.Time
	timeout         time.Duration
	OnChanged       func()
}

func NewScheduler(store *Store, runner Runner) *Scheduler {
	return NewContextScheduler(store, func(_ context.Context, t Task, _ func(string, string) error) error { return runner(t) })
}
func NewContextScheduler(store *Store, runner ContextRunner) *Scheduler {
	return &Scheduler{store: store, runner: runner, running: map[string]context.CancelFunc{}, stop: make(chan struct{}), now: time.Now, timeout: 2 * time.Hour}
}
func (s *Scheduler) SetHistory(h *History) { s.mu.Lock(); defer s.mu.Unlock(); s.history = h }
func (s *Scheduler) History() *History     { s.mu.Lock(); defer s.mu.Unlock(); return s.history }
func (s *Scheduler) changed() {
	if s.OnChanged != nil {
		s.OnChanged()
	}
}
func (s *Scheduler) Running(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running[id] != nil
}
func (s *Scheduler) Cancel(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cancel := s.running[id]; cancel != nil {
		cancel()
	}
}

func (s *Scheduler) RunNow(id string) error {
	list, err := s.store.Load()
	if err != nil {
		return err
	}
	for _, task := range list {
		if task.ID == id {
			return s.run(task, true, s.now())
		}
	}
	return fmt.Errorf("unknown task: %s", id)
}

func (s *Scheduler) run(task Task, manual bool, at time.Time) error {
	s.mu.Lock()
	select {
	case <-s.stop:
		s.mu.Unlock()
		return context.Canceled
	default:
	}
	if s.running[task.ID] != nil {
		s.mu.Unlock()
		return &RunError{"skipped", "上一轮尚未结束"}
	}
	ctx, cancel := context.WithTimeout(context.Background(), s.timeout)
	s.running[task.ID] = cancel
	history := s.history
	s.mu.Unlock()
	defer func() { cancel(); s.mu.Lock(); delete(s.running, task.ID); s.mu.Unlock(); s.changed() }()
	// Reload under the single-task claim: a concurrent edit/delete must not run a
	// stale configuration, and mutable slices must not change the grant snapshot.
	list, err := s.store.Load()
	if err != nil {
		return err
	}
	found := false
	for _, current := range list {
		if current.ID == task.ID {
			task = current
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("任务已删除")
	}
	if task.RunOnce || (task.MaxRuns > 0 && task.RunCount >= task.MaxRuns) {
		return &RunError{"skipped", "任务已达到运行次数上限"}
	}
	if !manual && (!task.Enabled || task.NeedsAttention || task.NextDue.After(at)) {
		return nil
	}
	data, _ := json.Marshal(task)
	_ = json.Unmarshal(data, &task)
	var random [16]byte
	if _, err = rand.Read(random[:]); err != nil {
		return err
	}
	record := RunRecord{ID: hex.EncodeToString(random[:]), TaskID: task.ID, StartAt: at.UnixMilli(), Status: "running", ProjectRoot: task.ProjectRoot, Manual: manual, SessionConfig: SessionConfig(task)}
	if manual {
		record.Summary = "手动运行"
	}
	if history != nil {
		if err = history.Append(record); err != nil {
			return err
		}
	}
	if manual && task.MissedSince != 0 {
		if err := s.store.DismissMissed(task.ID, task.MissedSince); err != nil {
			return err
		}
	}
	s.changed()
	report := func(sessionID, runID string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		record.SessionID, record.RunID = sessionID, runID
		if history != nil {
			return history.Update(record)
		}
		return nil
	}
	// The production runner cancels its actual Agent when ctx expires. Keep the
	// task claimed until it returns, so a slow cancellation never permits overlap.
	runErr := s.runner(ctx, task, report)
	status, message := "done", ""
	if runErr != nil {
		status, message = "error", runErr.Error()
	}
	var classified *RunError
	if errors.As(runErr, &classified) {
		status = classified.Status
	}
	if ctx.Err() == context.DeadlineExceeded {
		status, message, runErr = "error", "执行超过两小时，已停止", ctx.Err()
	}
	if ctx.Err() == context.Canceled {
		status, message, runErr = "cancelled", "运行已停止", ctx.Err()
	}
	record.Status, record.Error, record.EndAt = status, message, s.now().UnixMilli()
	if history != nil {
		if err = history.Update(record); err != nil {
			return errors.Join(runErr, err)
		}
	}
	if err = s.store.finish(task.ID, at, record, manual); err != nil {
		return errors.Join(runErr, err)
	}
	return runErr
}

// finish merges only runtime fields into the latest configuration. Manual runs
// preserve the regular due time; UI edits during a run are never overwritten.
func (s *Store) finish(id string, at time.Time, record RunRecord, manual bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.loadLocked(); err != nil {
		return err
	}
	previous := s.tasks[id]
	if previous == nil {
		return nil
	}
	t := *previous
	t.LastErr = record.Error
	if record.Status == "done" || record.Status == "error" {
		t.LastRun = at
		t.RunCount++
		if record.Status == "error" {
			t.ConsecutiveFailures++
		} else {
			t.ConsecutiveFailures = 0
		}
	}
	if record.SessionID != "" {
		t.LastSessionID = record.SessionID
		t.LastSessionConfig = record.SessionConfig
	}
	t.NeedsAttention = record.Status == "needs_attention" || record.Status == "interrupted"
	if !manual && t.Sched != Once {
		t.NextDue = nextTrigger(t, at)
	}
	if t.Sched == Once && (record.Status == "done" || record.Status == "error") {
		t.RunOnce = true
		t.NextDue = time.Time{}
	}
	if t.NeedsAttention || t.RunOnce || t.ConsecutiveFailures >= 5 || (t.MaxRuns > 0 && t.RunCount >= t.MaxRuns) {
		t.Enabled = false
	}
	return s.saveTaskLocked(t)
}

// Recover never replays a backlog. A past one-shot remains available for a
// manual run. Interrupted records stay visible rather than becoming successes.
func (s *Scheduler) Recover(now time.Time) error { return s.recoverSchedules(now, true) }

func (s *Scheduler) recoverSchedules(now time.Time, restart bool) error {
	list, err := s.store.Load()
	if err != nil {
		return err
	}
	for _, task := range list {
		if h := s.History(); h != nil && restart {
			for _, r := range h.List(task.ID) {
				if r.Status == "running" {
					r.Status, r.Error, r.EndAt = "interrupted", "应用退出或连接中断", now.UnixMilli()
					if err := h.Update(r); err != nil {
						return err
					}
				}
			}
		}
		if err := s.store.recoverDue(task.ID, now); err != nil {
			return err
		}
	}
	return nil
}
func (s *Scheduler) Start() {
	s.startOnce.Do(func() {
		go func() {
			if err := s.Recover(s.now()); err != nil {
				return
			}
			s.changed()
			const poll = 20 * time.Second
			last := s.now().UnixMilli()
			ticker := time.NewTicker(poll)
			defer ticker.Stop()
			for {
				select {
				case <-ticker.C:
					now := s.now()
					gap := now.UnixMilli() - last
					last = now.UnixMilli()
					if gap > 2*poll.Milliseconds() {
						if s.recoverSchedules(now, false) == nil {
							s.changed()
						}
						continue
					}
					go s.tick(now)
				case <-s.stop:
					return
				}
			}
		}()
	})
}
func (s *Scheduler) Stop() {
	s.once.Do(func() {
		close(s.stop)
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, cancel := range s.running {
			cancel()
		}
	})
}
func (s *Scheduler) tick(now time.Time) {
	list, err := s.store.Load()
	if err != nil {
		return
	}
	var runs sync.WaitGroup
	for _, task := range list {
		if !task.Enabled || task.RunOnce || task.NeedsAttention || task.NextDue.IsZero() || task.NextDue.After(now) {
			continue
		}
		runs.Add(1)
		go func(t Task) { defer runs.Done(); _ = s.run(t, false, now) }(task)
	}
	runs.Wait()
}

func SessionConfig(t Task) string {
	data, _ := json.Marshal(struct {
		Root, Model string
		Grant       any
	}{t.ProjectRoot, t.Model, t.Grant})
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}
func ReusableSession(t Task, now time.Time) string {
	if t.LastSessionID == "" || t.LastSessionConfig != SessionConfig(t) {
		return ""
	}
	if t.SessionMode == "reuse" {
		return t.LastSessionID
	}
	if t.SessionMode == "daily" && !t.LastRun.IsZero() {
		y, m, d := t.LastRun.In(now.Location()).Date()
		ny, nm, nd := now.Date()
		if y == ny && m == nm && d == nd {
			return t.LastSessionID
		}
	}
	return ""
}
