package automation

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"sable/internal/protocol"
)

// RunError carries a classified terminal status (e.g. "skipped", "needs_attention").
type RunError struct {
	Status  string
	Message string
}

func (e *RunError) Error() string { return e.Message }

// RunOutcome captures optional output metadata reported when an automation run finishes.
type RunOutcome struct {
	Summary           string
	ContextUsageRatio *float64
}

// RunContext provides the host Runner with resolved session reuse, managed notes
// paths, attached directories, prompt context, and immutable capability grant.
type RunContext struct {
	Task              Task
	RecordID          string
	Manual            bool
	ReusableSessionID string
	NotesDir          string
	NotesPath         string
	AttachedDirs      []string
	AutomationContext string
	Grant             *protocol.AutomationGrant
}

// Runner executes one automation run and blocks until its authoritative terminal
// event. Calling report binds the persisted running record to its sessionID/runID
// before prompt dispatch.
type Runner func(ctx context.Context, rc RunContext, report func(sessionID, runID string) error) (RunOutcome, error)

// SchedulerOptions configures the unified Automation Scheduler.
type SchedulerOptions struct {
	ManagedBaseDir  string
	PollInterval    time.Duration
	Timeout         time.Duration
	Now             func() time.Time
	IsSessionActive func(sessionID string) bool
	OnChanged       func()
	OnDeferred      func(task Task, reason string)
	OnAttention     func(task Task, run RunRecord)
}

type activeRun struct {
	cancel    context.CancelFunc
	sessionID string
	runID     string
}

// Scheduler drives due workspace and bot automations from the unified SQLite store.
type Scheduler struct {
	store           *Store
	runner          Runner
	managedBaseDir  string
	pollInterval    time.Duration
	timeout         time.Duration
	now             func() time.Time
	isSessionActive func(sessionID string) bool
	onChanged       func()
	onDeferred      func(task Task, reason string)
	onAttention     func(task Task, run RunRecord)

	mu        sync.Mutex
	running   map[string]*activeRun
	stop      chan struct{}
	stopOnce  sync.Once
	startOnce sync.Once
	wg        sync.WaitGroup
}

// NewScheduler constructs a Scheduler backed by store and runner.
func NewScheduler(store *Store, runner Runner, opts SchedulerOptions) *Scheduler {
	poll := opts.PollInterval
	if poll <= 0 {
		poll = 20 * time.Second
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 2 * time.Hour
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	return &Scheduler{
		store:           store,
		runner:          runner,
		managedBaseDir:  opts.ManagedBaseDir,
		pollInterval:    poll,
		timeout:         timeout,
		now:             now,
		isSessionActive: opts.IsSessionActive,
		onChanged:       opts.OnChanged,
		onDeferred:      opts.OnDeferred,
		onAttention:     opts.OnAttention,
		running:         map[string]*activeRun{},
		stop:            make(chan struct{}),
	}
}

func (s *Scheduler) changed() {
	if s.onChanged != nil {
		s.onChanged()
	}
}

// Running reports whether task id currently has an active run.
func (s *Scheduler) Running(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running[id] != nil
}

// Cancel aborts a currently running automation task.
func (s *Scheduler) Cancel(id string) {
	s.mu.Lock()
	ar := s.running[id]
	s.mu.Unlock()
	if ar != nil && ar.cancel != nil {
		ar.cancel()
	}
}

// ActiveTaskIDForRunOrSession returns the running task ID matching runID or sessionID.
func (s *Scheduler) ActiveTaskIDForRunOrSession(runID, sessionID string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for taskID, ar := range s.running {
		if runID != "" && ar.runID == runID {
			return taskID
		}
		if sessionID != "" && ar.sessionID == sessionID {
			return taskID
		}
	}
	return ""
}

// Recover reconciles interrupted runs from a prior process and advances overdue
// schedules while setting MissedSince (never replaying a backlog).
func (s *Scheduler) Recover(ctx context.Context, now time.Time) error {
	return s.recoverSchedules(ctx, now, true)
}

func (s *Scheduler) recoverSchedules(ctx context.Context, now time.Time, restart bool) error {
	if restart {
		if _, err := s.store.MarkInterruptedRuns(ctx, now); err != nil {
			return err
		}
	}
	list, err := s.store.List(ctx, ListFilter{})
	if err != nil {
		return err
	}
	for _, t := range list {
		if err := s.store.RecoverDue(ctx, t.ID, now); err != nil {
			return err
		}
	}
	return nil
}

// Start launches the 20s scheduling loop with sleep-gap miss detection.
func (s *Scheduler) Start() {
	s.startOnce.Do(func() {
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			if err := s.Recover(context.Background(), s.now()); err != nil {
				return
			}
			s.changed()
			last := s.now().UnixMilli()
			ticker := time.NewTicker(s.pollInterval)
			defer ticker.Stop()
			for {
				select {
				case <-ticker.C:
					now := s.now()
					gap := now.UnixMilli() - last
					last = now.UnixMilli()
					if gap > 2*s.pollInterval.Milliseconds() {
						if s.recoverSchedules(context.Background(), now, false) == nil {
							s.changed()
						}
						continue
					}
					s.wg.Add(1)
					go func(ts time.Time) {
						defer s.wg.Done()
						s.Tick(context.Background(), ts)
					}(now)
				case <-s.stop:
					return
				}
			}
		}()
	})
}

// Stop halts the scheduler loop, cancels active runs, and waits for goroutines to finish.
func (s *Scheduler) Stop() {
	s.stopOnce.Do(func() {
		close(s.stop)
		s.mu.Lock()
		for _, ar := range s.running {
			if ar.cancel != nil {
				ar.cancel()
			}
		}
		s.mu.Unlock()
	})
	s.wg.Wait()
}

// Tick evaluates all enabled automations due at or before now.
// Tasks whose sourceSessionId is currently active are deferred without running.
func (s *Scheduler) Tick(ctx context.Context, now time.Time) {
	list, err := s.store.List(ctx, ListFilter{})
	if err != nil {
		return
	}
	var wg sync.WaitGroup
	for _, task := range list {
		if !task.Enabled || task.Archived || task.RunOnce || task.NeedsAttention || task.GrantStatus == GrantPending {
			continue
		}
		if task.NextDue.IsZero() || task.NextDue.After(now) {
			continue
		}
		// Plan 05: defer tick if sourceSessionId is actively running/busy.
		if task.SourceSessionID != "" && s.isSessionActive != nil && s.isSessionActive(task.SourceSessionID) {
			if s.onDeferred != nil {
				s.onDeferred(task, "source session is active")
			}
			continue
		}
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			_, _ = s.execute(ctx, id, false, now)
		}(task.ID)
	}
	wg.Wait()
}

// RunNow executes task id manually and synchronously waits for completion.
func (s *Scheduler) RunNow(ctx context.Context, id string) (RunRecord, error) {
	return s.execute(ctx, id, true, s.now())
}

// TriggerNow claims task id, persists its initial running RunRecord, and runs
// the runner asynchronously. Used by NativeHost.run_automation_now so tool calls
// return immediately once accepted.
func (s *Scheduler) TriggerNow(ctx context.Context, id string) (RunRecord, error) {
	claim, err := s.claimAndPrepare(ctx, id, true, s.now())
	if err != nil {
		return RunRecord{}, err
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		_, _ = s.finishClaimed(claim)
	}()
	return claim.record, nil
}

type claimedRun struct {
	ctx    context.Context
	cancel context.CancelFunc
	task   Task
	rc     RunContext
	record RunRecord
	manual bool
	at     time.Time
}

func (s *Scheduler) execute(ctx context.Context, id string, manual bool, at time.Time) (RunRecord, error) {
	claim, err := s.claimAndPrepare(ctx, id, manual, at)
	if err != nil {
		return RunRecord{}, err
	}
	return s.finishClaimed(claim)
}

func (s *Scheduler) claimAndPrepare(parentCtx context.Context, id string, manual bool, at time.Time) (*claimedRun, error) {
	if s.runner == nil {
		return nil, errors.New("automation runner unavailable")
	}

	s.mu.Lock()
	select {
	case <-s.stop:
		s.mu.Unlock()
		return nil, context.Canceled
	default:
	}
	if s.running[id] != nil {
		s.mu.Unlock()
		return nil, &RunError{Status: "skipped", Message: "上一轮尚未结束"}
	}
	runCtx, cancel := context.WithTimeout(context.WithoutCancel(parentCtx), s.timeout)
	if parentCtx.Done() != nil {
		go func() {
			select {
			case <-parentCtx.Done():
				cancel()
			case <-runCtx.Done():
			}
		}()
	}
	s.running[id] = &activeRun{cancel: cancel}
	s.mu.Unlock()

	release := func() {
		cancel()
		s.mu.Lock()
		delete(s.running, id)
		s.mu.Unlock()
		s.changed()
	}

	// Reload under claim so concurrent edits/deletes never run stale configuration.
	task, err := s.store.Get(parentCtx, id)
	if err != nil {
		release()
		return nil, err
	}
	if task.Archived {
		release()
		return nil, &RunError{Status: "skipped", Message: "任务已归档"}
	}
	if task.GrantStatus == GrantPending {
		release()
		return nil, ErrPendingGrant
	}
	if task.IsCompleted() {
		release()
		return nil, &RunError{Status: "skipped", Message: "任务已达到运行次数上限"}
	}
	if !manual && (!task.Enabled || task.NeedsAttention || task.NextDue.After(at)) {
		release()
		return nil, &RunError{Status: "skipped", Message: "任务当前无需触发"}
	}

	notesDir, notesPath, err := PrepareManagedNotes(s.managedBaseDir, task)
	if err != nil {
		release()
		return nil, err
	}

	var grantCopy *protocol.AutomationGrant
	if task.Grant != nil {
		g := *task.Grant
		g.Roots = slices.Clone(task.Grant.Roots)
		g.Tools = slices.Clone(task.Grant.Tools)
		g.BrowserSites = slices.Clone(task.Grant.BrowserSites)
		g.MCPTools = slices.Clone(task.Grant.MCPTools)
		g.CalendarTargets = slices.Clone(task.Grant.CalendarTargets)
		grantCopy = &g
	}

	attachedDirs := []string{notesDir}
	if grantCopy != nil {
		for _, r := range grantCopy.Roots {
			if r != "" && r != task.ProjectRoot && !slices.Contains(attachedDirs, r) {
				attachedDirs = append(attachedDirs, r)
			}
		}
	}

	reusable := ReusableSession(task, at)
	autoContext := buildAutomationContext(task, notesPath, reusable)

	record := RunRecord{
		ID:            newID("arun"),
		TaskID:        task.ID,
		OwnerKind:     task.OwnerKind,
		ProjectRoot:   task.ProjectRoot,
		Manual:        manual,
		SessionConfig: SessionConfig(task),
		Status:        "running",
		StartAt:       at.UnixMilli(),
	}
	if manual {
		record.Summary = "手动运行"
	}
	if err := s.store.InsertRun(parentCtx, record); err != nil {
		release()
		return nil, err
	}
	if manual && task.MissedSince != 0 {
		_ = s.store.DismissMissed(parentCtx, task.ID, task.MissedSince, at)
	}
	s.changed()

	return &claimedRun{
		ctx:    runCtx,
		cancel: cancel,
		task:   task,
		rc: RunContext{
			Task:              task,
			RecordID:          record.ID,
			Manual:            manual,
			ReusableSessionID: reusable,
			NotesDir:          notesDir,
			NotesPath:         notesPath,
			AttachedDirs:      attachedDirs,
			AutomationContext: autoContext,
			Grant:             grantCopy,
		},
		record: record,
		manual: manual,
		at:     at,
	}, nil
}

func (s *Scheduler) finishClaimed(claim *claimedRun) (RunRecord, error) {
	defer func() {
		claim.cancel()
		s.mu.Lock()
		delete(s.running, claim.task.ID)
		s.mu.Unlock()
		s.changed()
	}()

	record := claim.record
	report := func(sessionID, runID string) error {
		if err := claim.ctx.Err(); err != nil {
			return err
		}
		record.SessionID = sessionID
		record.RunID = runID
		s.mu.Lock()
		if ar := s.running[claim.task.ID]; ar != nil {
			ar.sessionID = sessionID
			ar.runID = runID
		}
		s.mu.Unlock()
		return s.store.UpdateRun(context.Background(), record)
	}

	outcome, runErr := s.runner(claim.ctx, claim.rc, report)
	status, message := "done", ""
	if runErr != nil {
		status, message = "error", runErr.Error()
	}
	var classified *RunError
	if errors.As(runErr, &classified) {
		status = classified.Status
	}
	if claim.ctx.Err() == context.DeadlineExceeded {
		status, message, runErr = "error", "执行超过两小时，已停止", claim.ctx.Err()
	} else if claim.ctx.Err() == context.Canceled {
		status, message, runErr = "cancelled", "运行已停止", claim.ctx.Err()
	}

	record.Status = status
	record.Error = message
	if strings.TrimSpace(outcome.Summary) != "" {
		record.Summary = strings.TrimSpace(outcome.Summary)
	}
	if outcome.ContextUsageRatio != nil {
		record.ContextUsageRatio = *outcome.ContextUsageRatio
	}
	record.EndAt = s.now().UnixMilli()
	shouldNotify := ShouldNotifyAttention(claim.task.ResultAttentionMode, record.Status)
	record.AttentionNotified = shouldNotify

	if err := s.store.UpdateRun(context.Background(), record); err != nil {
		return record, errors.Join(runErr, err)
	}
	updatedTask, err := s.store.FinishRun(context.Background(), claim.task.ID, claim.at, record, claim.manual)
	if err != nil {
		return record, errors.Join(runErr, err)
	}
	if shouldNotify && s.onAttention != nil {
		s.onAttention(updatedTask, record)
	}
	return record, runErr
}

func buildAutomationContext(task Task, notesPath, reusableSessionID string) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "[Automation Run Context]\n")
	fmt.Fprintf(&sb, "- Task ID: %s\n", task.ID)
	fmt.Fprintf(&sb, "- Name: %s\n", task.Name)
	fmt.Fprintf(&sb, "- Owner: %s\n", task.OwnerKind)
	fmt.Fprintf(&sb, "- Session Mode: %s", task.SessionMode)
	if reusableSessionID != "" {
		fmt.Fprintf(&sb, " (reusing session %s)\n", reusableSessionID)
	} else {
		fmt.Fprintf(&sb, " (fresh session)\n")
	}
	fmt.Fprintf(&sb, "- Persistent Notes File (writable): %s\n", notesPath)
	fmt.Fprintf(&sb, "- Tip: Record concise cross-run state in notes.md. You may self-update this task with update_automation (omitting id), but creating new automations or escalating permissions is restricted.\n")
	return sb.String()
}
