package collab

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"sable/internal/protocol"
)

const (
	MaxConcurrencyPerParent = 50
	MaxBatchSize            = 50
	MaxScopeTurns           = 128
	MaxScopeDuration        = 2 * time.Hour
	MaxIdempotencyEntries   = 512
	MaxRetainedCompleted    = 200
	DefaultWaitTimeout      = 3600 * time.Second
	MaxWaitTimeout          = 7200 * time.Second
	DefaultListLimit        = 50
)

// ModelOption describes an available model and its supported thinking levels.
type ModelOption struct {
	ID             string   `json:"id"`
	Name           string   `json:"name,omitempty"`
	Provider       string   `json:"provider,omitempty"`
	ThinkingLevels []string `json:"thinkingLevels,omitempty"`
	ContextWindow  int      `json:"contextWindow,omitempty"`
}

// ChildStartRequest instructs the host runtime (chat.Manager / sidecar) to open
// a real visible child session and dispatch the delegation task.
type ChildStartRequest struct {
	DelegationID   string          `json:"delegationId"`
	ParentID       string          `json:"parentId"`
	ProjectRoot    string          `json:"projectRoot"`
	AttachedDirs   []string        `json:"attachedDirs,omitempty"`
	Title          string          `json:"title,omitempty"`
	Role           string          `json:"role"`
	Task           string          `json:"task"`
	ExpectedOutput string          `json:"expectedOutput,omitempty"`
	ModelID        string          `json:"modelId,omitempty"`
	ThinkingLevel  string          `json:"thinkingLevel,omitempty"`
	Grant          DelegationGrant `json:"grant"`
}

// ChildContinueRequest dispatches a follow-up prompt into an existing child session.
type ChildContinueRequest struct {
	DelegationID   string          `json:"delegationId"`
	ParentID       string          `json:"parentId"`
	ChildSessionID string          `json:"childSessionId"`
	ProjectRoot    string          `json:"projectRoot"`
	AttachedDirs   []string        `json:"attachedDirs,omitempty"`
	Message        string          `json:"message"`
	ModelID        string          `json:"modelId,omitempty"`
	ThinkingLevel  string          `json:"thinkingLevel,omitempty"`
	Grant          DelegationGrant `json:"grant"`
}

// Runtime abstracts child session execution (implemented by internal/app + chat.Manager).
type Runtime interface {
	StartChild(ctx context.Context, req ChildStartRequest) (childSessionID string, err error)
	ContinueChild(ctx context.Context, req ChildContinueRequest) error
	StopChild(ctx context.Context, childSessionID string) error
	ResolveQuestion(ctx context.Context, childSessionID, questionID string, answers map[string]string) error
	ListModels(ctx context.Context) ([]ModelOption, error)
}

// Options configures a collaboration Coordinator.
type Options struct {
	MaxConcurrency      int
	MaxScopeTurns       int
	MaxScopeDuration    time.Duration
	MaxRetained         int
	MaxIdempotency      int
	Now                 func() time.Time
	OnDelegationChanged func(d Delegation)
	OnWaitingChanged    func(parentSessionID string, waiting bool, activeCount int)
}

// Coordinator is Go's authoritative manager for child agent delegations.
type Coordinator struct {
	store            *Store
	runtime          Runtime
	notifier         *Notifier
	mu               sync.Mutex
	closed           bool
	maxConcurrency   int
	maxScopeTurns    int
	maxScopeDuration time.Duration
	maxRetained      int
	maxIdempotency   int
	now              func() time.Time
	onChanged        func(d Delegation)
	onWaiting        func(parentSessionID string, waiting bool, activeCount int)
	wg               sync.WaitGroup
}

// NewCoordinator constructs a Coordinator backed by store and runtime.
func NewCoordinator(store *Store, runtime Runtime, opts Options) *Coordinator {
	maxConc := opts.MaxConcurrency
	if maxConc <= 0 {
		maxConc = MaxConcurrencyPerParent
	}
	maxTurns := opts.MaxScopeTurns
	if maxTurns <= 0 {
		maxTurns = MaxScopeTurns
	}
	maxDur := opts.MaxScopeDuration
	if maxDur <= 0 {
		maxDur = MaxScopeDuration
	}
	maxRetained := opts.MaxRetained
	if maxRetained <= 0 {
		maxRetained = MaxRetainedCompleted
	}
	maxIdemp := opts.MaxIdempotency
	if maxIdemp <= 0 {
		maxIdemp = MaxIdempotencyEntries
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	return &Coordinator{
		store:            store,
		runtime:          runtime,
		notifier:         NewNotifier(),
		maxConcurrency:   maxConc,
		maxScopeTurns:    maxTurns,
		maxScopeDuration: maxDur,
		maxRetained:      maxRetained,
		maxIdempotency:   maxIdemp,
		now:              now,
		onChanged:        opts.OnDelegationChanged,
		onWaiting:        opts.OnWaitingChanged,
	}
}

// Close stops background promotions and wakes all waiters.
func (c *Coordinator) Close() {
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
	c.notifier.NotifyAll()
	c.wg.Wait()
}

// Recover reconciles interrupted delegations after an application restart.
func (c *Coordinator) Recover(ctx context.Context) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.store.ReconcileInterrupted(ctx, c.now())
}

func (c *Coordinator) emitChanged(d Delegation) {
	if c.onChanged != nil {
		c.onChanged(d)
	}
}

func (c *Coordinator) emitWaiting(parentID string, waiting bool, activeCount int) {
	if c.onWaiting != nil {
		c.onWaiting(parentID, waiting, activeCount)
	}
}

func normalizeRole(role string) (string, error) {
	r := strings.ToLower(strings.TrimSpace(role))
	if r == "" {
		return "custom", nil
	}
	switch r {
	case "explore", "research", "implement", "review", "custom":
		return r, nil
	default:
		return "", fmt.Errorf("%w: unsupported role %q", ErrInvalid, role)
	}
}

func defaultGrantForRole(role string, parentReadOnly bool) DelegationGrant {
	if parentReadOnly {
		return DelegationGrant{ReadOnly: true, AllowAskUser: true}
	}
	switch role {
	case "explore", "research", "review":
		return DelegationGrant{ReadOnly: true, AllowAskUser: true}
	default:
		// "implement" and "custom" receive writable project access + ask_user support.
		return DelegationGrant{ReadOnly: false, AllowAskUser: true}
	}
}

// StartItem defines one delegation task inside Start or StartBatch.
type StartItem struct {
	Task           string `json:"task"`
	Title          string `json:"title,omitempty"`
	Role           string `json:"role,omitempty"`
	ExpectedOutput string `json:"expectedOutput,omitempty"`
	ModelID        string `json:"modelId,omitempty"`
	ThinkingLevel  string `json:"thinkingLevel,omitempty"`
}

// StartRequest spawns a single delegation child.
type StartRequest struct {
	ParentSessionID string
	ProjectRoot     string
	AttachedDirs    []string
	ParentReadOnly  bool
	ToolCallID      string
	Item            StartItem
}

// StartBatchRequest spawns up to 50 delegation children in one batch.
type StartBatchRequest struct {
	ParentSessionID string
	ProjectRoot     string
	AttachedDirs    []string
	ParentReadOnly  bool
	ToolCallID      string
	SharedContext   string
	Items           []StartItem
}

// Start creates and schedules a single child delegation.
func (c *Coordinator) Start(ctx context.Context, req StartRequest) (Delegation, error) {
	if req.ToolCallID != "" {
		if raw, ok, err := c.store.GetIdempotentResponse(ctx, req.ParentSessionID, req.ToolCallID); err != nil {
			return Delegation{}, err
		} else if ok {
			var cached Delegation
			if err := json.Unmarshal([]byte(raw), &cached); err == nil {
				return cached, nil
			}
		}
	}
	list, err := c.startItems(ctx, req.ParentSessionID, req.ProjectRoot, req.AttachedDirs, req.ParentReadOnly, "", []StartItem{req.Item})
	if err != nil {
		return Delegation{}, err
	}
	d := list[0]
	if req.ToolCallID != "" {
		if b, err := json.Marshal(d); err == nil {
			_ = c.store.PutIdempotentResponse(ctx, req.ParentSessionID, req.ToolCallID, "delegate_agent", string(b), c.now(), c.maxIdempotency)
		}
	}
	return d, nil
}

// StartBatch creates and schedules up to MaxBatchSize (50) child delegations.
func (c *Coordinator) StartBatch(ctx context.Context, req StartBatchRequest) ([]Delegation, error) {
	if len(req.Items) == 0 {
		return nil, fmt.Errorf("%w: items cannot be empty", ErrInvalid)
	}
	if len(req.Items) > MaxBatchSize {
		return nil, fmt.Errorf("%w: batch size %d exceeds max %d", ErrInvalid, len(req.Items), MaxBatchSize)
	}
	if req.ToolCallID != "" {
		if raw, ok, err := c.store.GetIdempotentResponse(ctx, req.ParentSessionID, req.ToolCallID); err != nil {
			return nil, err
		} else if ok {
			var cached []Delegation
			if err := json.Unmarshal([]byte(raw), &cached); err == nil {
				return cached, nil
			}
		}
	}
	list, err := c.startItems(ctx, req.ParentSessionID, req.ProjectRoot, req.AttachedDirs, req.ParentReadOnly, req.SharedContext, req.Items)
	if err != nil {
		return nil, err
	}
	if req.ToolCallID != "" {
		if b, err := json.Marshal(list); err == nil {
			_ = c.store.PutIdempotentResponse(ctx, req.ParentSessionID, req.ToolCallID, "delegate_agents", string(b), c.now(), c.maxIdempotency)
		}
	}
	return list, nil
}

func (c *Coordinator) startItems(ctx context.Context, parentSessionID, projectRoot string, attachedDirs []string, parentReadOnly bool, sharedContext string, items []StartItem) ([]Delegation, error) {
	parentSessionID = strings.TrimSpace(parentSessionID)
	if parentSessionID == "" {
		return nil, fmt.Errorf("%w: parentSessionId is required", ErrInvalid)
	}
	if c.runtime == nil {
		return nil, errors.New("collaboration runtime unavailable")
	}

	normalized := make([]Delegation, len(items))
	now := c.now()
	nowMS := now.UnixMilli()
	shared := strings.TrimSpace(sharedContext)

	for i, it := range items {
		task := strings.TrimSpace(it.Task)
		if task == "" {
			return nil, fmt.Errorf("%w: item[%d].task is required", ErrInvalid, i)
		}
		role, err := normalizeRole(it.Role)
		if err != nil {
			return nil, err
		}
		fullTask := task
		if shared != "" {
			fullTask = fmt.Sprintf("【共享背景】\n%s\n\n【任务】\n%s", shared, task)
		}
		title := strings.TrimSpace(it.Title)
		if title == "" {
			title, _ = truncateRunes(task, 60)
		}
		normalized[i] = Delegation{
			ID:              newID("dlg"),
			ParentSessionID: parentSessionID,
			Title:           title,
			Role:            role,
			ModelID:         strings.TrimSpace(it.ModelID),
			ThinkingLevel:   strings.TrimSpace(it.ThinkingLevel),
			Status:          StatusPending,
			Task:            fullTask,
			ExpectedOutput:  strings.TrimSpace(it.ExpectedOutput),
			ProjectRoot:     projectRoot,
			AttachedDirs:    slices.Clone(attachedDirs),
			TurnCount:       1,
			Grant:           defaultGrantForRole(role, parentReadOnly),
			CreatedAt:       nowMS + int64(i), // preserve strict FIFO ordering within batch
			UpdatedAt:       nowMS + int64(i),
		}
	}

	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, errors.New("collaboration coordinator closed")
	}
	scope, err := c.store.ConsumeScopeTurns(ctx, parentSessionID, len(normalized), c.maxScopeTurns, c.maxScopeDuration, now)
	if err != nil {
		c.mu.Unlock()
		return nil, err
	}
	activeCount, err := c.store.CountActiveByParent(ctx, parentSessionID)
	if err != nil {
		c.mu.Unlock()
		return nil, err
	}

	var toLaunch []int
	for i := range normalized {
		normalized[i].ScopeID = scope.ScopeID
		if activeCount < c.maxConcurrency {
			normalized[i].Status = StatusRunning
			normalized[i].StartedAt = nowMS
			activeCount++
			toLaunch = append(toLaunch, i)
		}
		if err := c.store.SaveDelegation(ctx, normalized[i]); err != nil {
			c.mu.Unlock()
			return nil, err
		}
	}
	c.mu.Unlock()

	// Launch immediately-admitted children outside the mutex.
	for _, idx := range toLaunch {
		d := normalized[idx]
		childID, startErr := c.runtime.StartChild(ctx, ChildStartRequest{
			DelegationID:   d.ID,
			ParentID:       d.ParentSessionID,
			ProjectRoot:    d.ProjectRoot,
			AttachedDirs:   slices.Clone(d.AttachedDirs),
			Title:          d.Title,
			Role:           d.Role,
			Task:           d.Task,
			ExpectedOutput: d.ExpectedOutput,
			ModelID:        d.ModelID,
			ThinkingLevel:  d.ThinkingLevel,
			Grant:          d.Grant,
		})
		c.mu.Lock()
		cur, getErr := c.store.GetDelegation(ctx, d.ID)
		if getErr == nil {
			if startErr != nil {
				cur.Status = StatusFailed
				cur.Error = startErr.Error()
				cur.EndedAt = c.now().UnixMilli()
				cur.UpdatedAt = cur.EndedAt
			} else {
				cur.ChildSessionID = childID
				cur.UpdatedAt = c.now().UnixMilli()
			}
			_ = c.store.SaveDelegation(ctx, cur)
			normalized[idx] = cur
		}
		c.mu.Unlock()
		c.emitChanged(normalized[idx])
		if startErr != nil {
			c.notifier.Notify(parentSessionID)
			c.schedulePendingPromotion(parentSessionID)
		}
	}

	// Emit queued pending items too.
	launchedSet := map[int]bool{}
	for _, idx := range toLaunch {
		launchedSet[idx] = true
	}
	for i, d := range normalized {
		if !launchedSet[i] {
			c.emitChanged(d)
		}
	}
	c.notifier.Notify(parentSessionID)
	return normalized, nil
}

func (c *Coordinator) schedulePendingPromotion(parentSessionID string) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.wg.Add(1)
	c.mu.Unlock()

	go func() {
		defer c.wg.Done()
		c.promotePending(parentSessionID)
	}()
}

func (c *Coordinator) promotePending(parentSessionID string) {
	ctx := context.Background()
	for {
		c.mu.Lock()
		if c.closed {
			c.mu.Unlock()
			return
		}
		active, err := c.store.CountActiveByParent(ctx, parentSessionID)
		if err != nil || active >= c.maxConcurrency {
			c.mu.Unlock()
			return
		}
		pending, err := c.store.ListPendingByParent(ctx, parentSessionID)
		if err != nil || len(pending) == 0 {
			c.mu.Unlock()
			return
		}
		d := pending[0]
		nowMS := c.now().UnixMilli()
		d.Status = StatusRunning
		d.StartedAt = nowMS
		d.UpdatedAt = nowMS
		if err := c.store.SaveDelegation(ctx, d); err != nil {
			c.mu.Unlock()
			return
		}
		c.mu.Unlock()

		c.emitChanged(d)
		childID, startErr := c.runtime.StartChild(ctx, ChildStartRequest{
			DelegationID:   d.ID,
			ParentID:       d.ParentSessionID,
			ProjectRoot:    d.ProjectRoot,
			AttachedDirs:   slices.Clone(d.AttachedDirs),
			Title:          d.Title,
			Role:           d.Role,
			Task:           d.Task,
			ExpectedOutput: d.ExpectedOutput,
			ModelID:        d.ModelID,
			ThinkingLevel:  d.ThinkingLevel,
			Grant:          d.Grant,
		})

		c.mu.Lock()
		cur, err := c.store.GetDelegation(ctx, d.ID)
		if err == nil {
			if startErr != nil {
				cur.Status = StatusFailed
				cur.Error = startErr.Error()
				cur.EndedAt = c.now().UnixMilli()
				cur.UpdatedAt = cur.EndedAt
			} else {
				cur.ChildSessionID = childID
				cur.UpdatedAt = c.now().UnixMilli()
			}
			_ = c.store.SaveDelegation(ctx, cur)
			d = cur
		}
		c.mu.Unlock()
		c.emitChanged(d)
		c.notifier.Notify(parentSessionID)
	}
}

// CompleteChild transitions a child delegation into its terminal state, frees
// its concurrency slot, promotes queued pending children, evicts old drained
// completed records beyond MaxRetained, and wakes waiting parent goroutines.
func (c *Coordinator) CompleteChild(ctx context.Context, childSessionID string, status Status, resultText, errMsg string) error {
	if !status.IsTerminal() {
		return fmt.Errorf("%w: status %q is not terminal", ErrInvalid, status)
	}
	c.mu.Lock()
	d, err := c.store.GetDelegationByChild(ctx, childSessionID)
	if err != nil {
		c.mu.Unlock()
		return err
	}
	nowMS := c.now().UnixMilli()
	d.Status = status
	d.ResultText = resultText
	d.ResultPreview = makeStoredPreview(resultText)
	d.Error = errMsg
	d.Blocker = nil
	d.ContinuationPending = false
	d.EndedAt = nowMS
	d.UpdatedAt = nowMS
	if err := c.store.SaveDelegation(ctx, d); err != nil {
		c.mu.Unlock()
		return err
	}
	_, _ = c.store.EvictCompleted(ctx, d.ParentSessionID, c.maxRetained)
	parentID := d.ParentSessionID
	c.mu.Unlock()

	c.emitChanged(d)
	c.notifier.Notify(parentID)
	c.schedulePendingPromotion(parentID)
	return nil
}

// ReportBlocker marks a running child delegation as blocked on ask_user and
// immediately wakes any parent Wait or Boundary call with status="blocked".
func (c *Coordinator) ReportBlocker(ctx context.Context, childSessionID, questionID string, questions []protocol.Question) error {
	if strings.TrimSpace(questionID) == "" {
		return fmt.Errorf("%w: questionId is required", ErrInvalid)
	}
	c.mu.Lock()
	d, err := c.store.GetDelegationByChild(ctx, childSessionID)
	if err != nil {
		c.mu.Unlock()
		return err
	}
	if d.Status.IsTerminal() {
		c.mu.Unlock()
		return nil
	}
	nowMS := c.now().UnixMilli()
	d.Status = StatusBlocked
	d.Blocker = &Blocker{
		QuestionID: questionID,
		Questions:  slices.Clone(questions),
		CreatedAt:  nowMS,
	}
	d.UpdatedAt = nowMS
	if err := c.store.SaveDelegation(ctx, d); err != nil {
		c.mu.Unlock()
		return err
	}
	parentID := d.ParentSessionID
	c.mu.Unlock()

	c.emitChanged(d)
	c.notifier.Notify(parentID)
	return nil
}

// ClearBlocker clears an active blocker after the desktop user answers the
// child session directly (ask_user_resolved).
func (c *Coordinator) ClearBlocker(ctx context.Context, childSessionID, questionID string) error {
	c.mu.Lock()
	d, err := c.store.GetDelegationByChild(ctx, childSessionID)
	if err != nil {
		c.mu.Unlock()
		return err
	}
	if d.Status != StatusBlocked {
		c.mu.Unlock()
		return nil
	}
	if questionID != "" && d.Blocker != nil && d.Blocker.QuestionID != questionID {
		c.mu.Unlock()
		return nil
	}
	d.Status = StatusRunning
	d.Blocker = nil
	d.UpdatedAt = c.now().UnixMilli()
	if err := c.store.SaveDelegation(ctx, d); err != nil {
		c.mu.Unlock()
		return err
	}
	parentID := d.ParentSessionID
	c.mu.Unlock()

	c.emitChanged(d)
	c.notifier.Notify(parentID)
	return nil
}

// AnswerQuestionRequest delivers the parent Agent's answer to a blocked child.
type AnswerQuestionRequest struct {
	ParentSessionID string            `json:"-"`
	ToolCallID      string            `json:"toolCallId,omitempty"`
	DelegationID    string            `json:"id"`
	QuestionID      string            `json:"questionId,omitempty"`
	Answers         map[string]string `json:"answers"`
}

// AnswerQuestion resolves a blocked child delegation's ask_user question.
func (c *Coordinator) AnswerQuestion(ctx context.Context, req AnswerQuestionRequest) (Delegation, error) {
	if req.ToolCallID != "" {
		if raw, ok, err := c.store.GetIdempotentResponse(ctx, req.ParentSessionID, req.ToolCallID); err != nil {
			return Delegation{}, err
		} else if ok {
			var cached Delegation
			if err := json.Unmarshal([]byte(raw), &cached); err == nil {
				return cached, nil
			}
		}
	}
	if strings.TrimSpace(req.DelegationID) == "" || len(req.Answers) == 0 {
		return Delegation{}, fmt.Errorf("%w: id and answers are required", ErrInvalid)
	}
	if c.runtime == nil {
		return Delegation{}, errors.New("collaboration runtime unavailable")
	}

	c.mu.Lock()
	d, err := c.store.GetDelegation(ctx, req.DelegationID)
	if err != nil {
		c.mu.Unlock()
		return Delegation{}, err
	}
	if d.ParentSessionID != req.ParentSessionID {
		c.mu.Unlock()
		return Delegation{}, ErrForbidden
	}
	if d.Status != StatusBlocked || d.Blocker == nil {
		c.mu.Unlock()
		return Delegation{}, ErrNotBlocked
	}
	qid := strings.TrimSpace(req.QuestionID)
	if qid == "" {
		qid = d.Blocker.QuestionID
	}
	if qid != d.Blocker.QuestionID {
		c.mu.Unlock()
		return Delegation{}, fmt.Errorf("%w: questionId %q does not match active blocker %q", ErrInvalid, qid, d.Blocker.QuestionID)
	}
	childID := d.ChildSessionID
	c.mu.Unlock()

	if err := c.runtime.ResolveQuestion(ctx, childID, qid, req.Answers); err != nil {
		return Delegation{}, err
	}

	c.mu.Lock()
	cur, err := c.store.GetDelegation(ctx, req.DelegationID)
	if err != nil {
		c.mu.Unlock()
		return Delegation{}, err
	}
	if cur.Status == StatusBlocked && cur.Blocker != nil && cur.Blocker.QuestionID == qid {
		cur.Status = StatusRunning
		cur.Blocker = nil
		cur.UpdatedAt = c.now().UnixMilli()
		if err := c.store.SaveDelegation(ctx, cur); err != nil {
			c.mu.Unlock()
			return Delegation{}, err
		}
	}
	c.mu.Unlock()

	if req.ToolCallID != "" {
		if b, err := json.Marshal(cur); err == nil {
			_ = c.store.PutIdempotentResponse(ctx, req.ParentSessionID, req.ToolCallID, "answer_delegation_question", string(b), c.now(), c.maxIdempotency)
		}
	}
	c.emitChanged(cur)
	c.notifier.Notify(req.ParentSessionID)
	return cur, nil
}

// ContinueRequest appends a follow-up prompt to a finished or interrupted child.
type ContinueRequest struct {
	ParentSessionID string `json:"-"`
	ToolCallID      string `json:"toolCallId,omitempty"`
	DelegationID    string `json:"id"`
	Message         string `json:"message"`
}

// Continue resumes a completed, failed, stopped, or interrupted delegation (including across restarts).
func (c *Coordinator) Continue(ctx context.Context, req ContinueRequest) (Delegation, error) {
	if req.ToolCallID != "" {
		if raw, ok, err := c.store.GetIdempotentResponse(ctx, req.ParentSessionID, req.ToolCallID); err != nil {
			return Delegation{}, err
		} else if ok {
			var cached Delegation
			if err := json.Unmarshal([]byte(raw), &cached); err == nil {
				return cached, nil
			}
		}
	}
	msg := strings.TrimSpace(req.Message)
	if strings.TrimSpace(req.DelegationID) == "" || msg == "" {
		return Delegation{}, fmt.Errorf("%w: id and message are required", ErrInvalid)
	}
	if c.runtime == nil {
		return Delegation{}, errors.New("collaboration runtime unavailable")
	}

	now := c.now()
	nowMS := now.UnixMilli()

	c.mu.Lock()
	d, err := c.store.GetDelegation(ctx, req.DelegationID)
	if err != nil {
		c.mu.Unlock()
		return Delegation{}, err
	}
	if d.ParentSessionID != req.ParentSessionID {
		c.mu.Unlock()
		return Delegation{}, ErrForbidden
	}
	if !d.Status.IsTerminal() {
		c.mu.Unlock()
		return Delegation{}, fmt.Errorf("%w: delegation %q is still %s", ErrInvalid, d.ID, d.Status)
	}
	scope, err := c.store.ConsumeScopeTurns(ctx, req.ParentSessionID, 1, c.maxScopeTurns, c.maxScopeDuration, now)
	if err != nil {
		c.mu.Unlock()
		return Delegation{}, err
	}
	d.ScopeID = scope.ScopeID
	d.TurnCount++
	d.Drained = false
	d.ContinuationPending = true
	d.Error = ""
	d.Blocker = nil
	if d.NextThinkingLevel != "" {
		d.ThinkingLevel = d.NextThinkingLevel
		d.NextThinkingLevel = ""
	}
	d.Status = StatusRunning
	d.UpdatedAt = nowMS
	if err := c.store.SaveDelegation(ctx, d); err != nil {
		c.mu.Unlock()
		return Delegation{}, err
	}
	c.mu.Unlock()

	var runErr error
	var newChildID string
	if d.ChildSessionID != "" {
		runErr = c.runtime.ContinueChild(ctx, ChildContinueRequest{
			DelegationID:   d.ID,
			ParentID:       d.ParentSessionID,
			ChildSessionID: d.ChildSessionID,
			ProjectRoot:    d.ProjectRoot,
			AttachedDirs:   slices.Clone(d.AttachedDirs),
			Message:        msg,
			ModelID:        d.ModelID,
			ThinkingLevel:  d.ThinkingLevel,
			Grant:          d.Grant,
		})
	} else {
		newChildID, runErr = c.runtime.StartChild(ctx, ChildStartRequest{
			DelegationID:   d.ID,
			ParentID:       d.ParentSessionID,
			ProjectRoot:    d.ProjectRoot,
			AttachedDirs:   slices.Clone(d.AttachedDirs),
			Title:          d.Title,
			Role:           d.Role,
			Task:           d.Task + "\n\n【后续指令】\n" + msg,
			ExpectedOutput: d.ExpectedOutput,
			ModelID:        d.ModelID,
			ThinkingLevel:  d.ThinkingLevel,
			Grant:          d.Grant,
		})
	}

	c.mu.Lock()
	cur, err := c.store.GetDelegation(ctx, d.ID)
	if err == nil {
		if runErr != nil {
			cur.Status = StatusFailed
			cur.Error = runErr.Error()
			cur.ContinuationPending = false
			cur.EndedAt = c.now().UnixMilli()
			cur.UpdatedAt = cur.EndedAt
		} else {
			if newChildID != "" {
				cur.ChildSessionID = newChildID
			}
			cur.UpdatedAt = c.now().UnixMilli()
		}
		_ = c.store.SaveDelegation(ctx, cur)
		d = cur
	}
	c.mu.Unlock()

	c.emitChanged(d)
	c.notifier.Notify(req.ParentSessionID)
	if runErr != nil {
		return d, runErr
	}
	if req.ToolCallID != "" {
		if b, err := json.Marshal(d); err == nil {
			_ = c.store.PutIdempotentResponse(ctx, req.ParentSessionID, req.ToolCallID, "continue_delegation", string(b), c.now(), c.maxIdempotency)
		}
	}
	return d, nil
}

// SetThinkingLevelResult confirms the queued thinking level update.
type SetThinkingLevelResult struct {
	ID              string `json:"id"`
	ThinkingLevel   string `json:"thinkingLevel"`
	EffectiveTiming string `json:"effectiveTiming"`
}

// SetThinkingLevel queues a thinking level change for the delegation's next turn.
func (c *Coordinator) SetThinkingLevel(ctx context.Context, parentSessionID, delegationID, level string) (SetThinkingLevelResult, error) {
	level = strings.TrimSpace(level)
	if strings.TrimSpace(delegationID) == "" || level == "" {
		return SetThinkingLevelResult{}, fmt.Errorf("%w: id and thinkingLevel are required", ErrInvalid)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	d, err := c.store.GetDelegation(ctx, delegationID)
	if err != nil {
		return SetThinkingLevelResult{}, err
	}
	if d.ParentSessionID != parentSessionID {
		return SetThinkingLevelResult{}, ErrForbidden
	}
	d.NextThinkingLevel = level
	if d.Status == StatusPending {
		d.ThinkingLevel = level
		d.NextThinkingLevel = ""
	}
	d.UpdatedAt = c.now().UnixMilli()
	if err := c.store.SaveDelegation(ctx, d); err != nil {
		return SetThinkingLevelResult{}, err
	}
	return SetThinkingLevelResult{
		ID:              d.ID,
		ThinkingLevel:   level,
		EffectiveTiming: "next_turn",
	}, nil
}

// Stop stops a pending, running, or blocked child delegation.
func (c *Coordinator) Stop(ctx context.Context, parentSessionID, delegationID string) (Delegation, error) {
	c.mu.Lock()
	d, err := c.store.GetDelegation(ctx, delegationID)
	if err != nil {
		c.mu.Unlock()
		return Delegation{}, err
	}
	if d.ParentSessionID != parentSessionID {
		c.mu.Unlock()
		return Delegation{}, ErrForbidden
	}
	if d.Status.IsTerminal() {
		c.mu.Unlock()
		return d, nil
	}
	childID := d.ChildSessionID
	nowMS := c.now().UnixMilli()
	d.Status = StatusStopped
	d.Blocker = nil
	d.ContinuationPending = false
	d.EndedAt = nowMS
	d.UpdatedAt = nowMS
	if err := c.store.SaveDelegation(ctx, d); err != nil {
		c.mu.Unlock()
		return Delegation{}, err
	}
	_, _ = c.store.EvictCompleted(ctx, parentSessionID, c.maxRetained)
	c.mu.Unlock()

	if childID != "" && c.runtime != nil {
		_ = c.runtime.StopChild(ctx, childID)
	}
	c.emitChanged(d)
	c.notifier.Notify(parentSessionID)
	c.schedulePendingPromotion(parentSessionID)
	return d, nil
}

// StopItemResult reports per-ID status for StopBatch.
type StopItemResult struct {
	ID     string `json:"id"`
	Status Status `json:"status,omitempty"`
	Error  string `json:"error,omitempty"`
}

// StopBatch stops multiple delegations.
func (c *Coordinator) StopBatch(ctx context.Context, parentSessionID string, ids []string) ([]StopItemResult, error) {
	if len(ids) == 0 {
		return nil, fmt.Errorf("%w: ids cannot be empty", ErrInvalid)
	}
	out := make([]StopItemResult, 0, len(ids))
	for _, id := range ids {
		d, err := c.Stop(ctx, parentSessionID, id)
		if err != nil {
			out = append(out, StopItemResult{ID: id, Error: err.Error()})
		} else {
			out = append(out, StopItemResult{ID: d.ID, Status: d.Status})
		}
	}
	return out, nil
}

// WaitRequest configures a zero-polling wait barrier.
type WaitRequest struct {
	ParentSessionID string   `json:"-"`
	IDs             []string `json:"ids,omitempty"`
	Mode            string   `json:"mode,omitempty"`           // "all" (default) | "any"
	MinCompleted    int      `json:"minCompleted,omitempty"`   // used when mode=="any", default 1
	TimeoutSeconds  int      `json:"timeoutSeconds,omitempty"` // default 3600, max 7200
}

// WaitResult is returned by Wait once converged, blocked, or timed out.
type WaitResult struct {
	Status      string        `json:"status"` // "completed" | "blocked" | "timeout" | "empty"
	Results     []ResultItem  `json:"results,omitempty"`
	Blocked     []BlockedItem `json:"blocked,omitempty"`
	BlockerText string        `json:"blockerText,omitempty"`
	PendingIDs  []string      `json:"pendingIds,omitempty"`
}

func resolveWaitTimeout(seconds int) time.Duration {
	if seconds <= 0 {
		return DefaultWaitTimeout
	}
	d := time.Duration(seconds) * time.Second
	if d > MaxWaitTimeout {
		return MaxWaitTimeout
	}
	return d
}

// Wait blocks without polling until the targeted delegations converge, any
// target becomes blocked on ask_user, timeout elapses, or ctx is cancelled.
func (c *Coordinator) Wait(ctx context.Context, req WaitRequest) (WaitResult, error) {
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = "all"
	}
	if mode != "all" && mode != "any" {
		return WaitResult{}, fmt.Errorf("%w: unsupported wait mode %q", ErrInvalid, req.Mode)
	}
	minCompleted := req.MinCompleted
	if minCompleted < 1 {
		minCompleted = 1
	}
	timeout := resolveWaitTimeout(req.TimeoutSeconds)
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	wantSet := map[string]bool{}
	for _, id := range req.IDs {
		wantSet[id] = true
	}

	for {
		// Subscribe BEFORE reading state to guarantee zero missed wakeups.
		ch := c.notifier.Subscribe(req.ParentSessionID)

		targets, err := c.selectWaitTargets(ctx, req.ParentSessionID, wantSet)
		if err != nil {
			return WaitResult{}, err
		}
		if len(targets) == 0 {
			return WaitResult{Status: "empty"}, nil
		}

		// Immediate wakeup on any blocked child.
		var blockedList, terminalList []Delegation
		var pendingIDs []string
		for _, d := range targets {
			switch {
			case d.Status == StatusBlocked:
				blockedList = append(blockedList, d)
			case d.Status.IsTerminal():
				terminalList = append(terminalList, d)
			default:
				pendingIDs = append(pendingIDs, d.ID)
			}
		}
		if len(blockedList) > 0 {
			blockerText, blockedItems := FormatBlockers(blockedList, MaxBlockerChars)
			return WaitResult{
				Status:      "blocked",
				Results:     FormatPreviewResults(terminalList, DefaultPreviewBudget),
				Blocked:     blockedItems,
				BlockerText: blockerText,
				PendingIDs:  pendingIDs,
			}, nil
		}

		converged := false
		if mode == "all" {
			converged = len(pendingIDs) == 0
		} else {
			threshold := min(minCompleted, len(targets))
			converged = len(terminalList) >= threshold || len(pendingIDs) == 0
		}

		if converged {
			idsToDrain := make([]string, 0, len(terminalList))
			for _, d := range terminalList {
				idsToDrain = append(idsToDrain, d.ID)
			}
			c.mu.Lock()
			_ = c.store.MarkDrained(ctx, idsToDrain, c.now())
			_, _ = c.store.EvictCompleted(ctx, req.ParentSessionID, c.maxRetained)
			c.mu.Unlock()
			return WaitResult{
				Status:     "completed",
				Results:    FormatPreviewResults(targets, DefaultPreviewBudget),
				PendingIDs: pendingIDs,
			}, nil
		}

		select {
		case <-ch:
			continue
		case <-timer.C:
			return WaitResult{
				Status:     "timeout",
				Results:    FormatPreviewResults(targets, DefaultPreviewBudget),
				PendingIDs: pendingIDs,
			}, nil
		case <-ctx.Done():
			return WaitResult{}, ctx.Err()
		}
	}
}

func (c *Coordinator) selectWaitTargets(ctx context.Context, parentSessionID string, wantSet map[string]bool) ([]Delegation, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if len(wantSet) > 0 {
		all, err := c.store.ListByParent(ctx, parentSessionID, "")
		if err != nil {
			return nil, err
		}
		var out []Delegation
		for _, d := range all {
			if wantSet[d.ID] {
				out = append(out, d)
			}
		}
		return out, nil
	}
	sc, ok, err := c.store.GetActiveScope(ctx, parentSessionID)
	if err != nil || !ok {
		return nil, err
	}
	return c.store.ListByParent(ctx, parentSessionID, sc.ScopeID)
}

// ListRequest queries delegations with scope and cursor pagination.
type ListRequest struct {
	ParentSessionID string `json:"-"`
	Scope           string `json:"scope,omitempty"` // "current" (default) | "history"
	Cursor          string `json:"cursor,omitempty"`
	Limit           int    `json:"limit,omitempty"`
}

// ListResult returns a paginated list of delegations.
type ListResult struct {
	Scope       string       `json:"scope"`
	Delegations []Delegation `json:"delegations"`
	Total       int          `json:"total"`
	NextCursor  string       `json:"nextCursor,omitempty"`
}

// List returns delegations for parentSessionID in "current" or "history" scope.
func (c *Coordinator) List(ctx context.Context, req ListRequest) (ListResult, error) {
	scopeKind := strings.ToLower(strings.TrimSpace(req.Scope))
	if scopeKind == "" {
		scopeKind = "current"
	}
	if scopeKind != "current" && scopeKind != "history" {
		return ListResult{}, fmt.Errorf("%w: unsupported scope %q", ErrInvalid, req.Scope)
	}
	limit := req.Limit
	if limit <= 0 {
		limit = DefaultListLimit
	}
	if limit > 200 {
		limit = 200
	}
	offset := 0
	if strings.TrimSpace(req.Cursor) != "" {
		n, err := strconv.Atoi(req.Cursor)
		if err != nil || n < 0 {
			return ListResult{}, fmt.Errorf("%w: invalid cursor %q", ErrInvalid, req.Cursor)
		}
		offset = n
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	var scopeID string
	if scopeKind == "current" {
		sc, ok, err := c.store.GetActiveScope(ctx, req.ParentSessionID)
		if err != nil {
			return ListResult{}, err
		}
		if !ok {
			return ListResult{Scope: scopeKind, Delegations: []Delegation{}}, nil
		}
		scopeID = sc.ScopeID
	}
	all, err := c.store.ListByParent(ctx, req.ParentSessionID, scopeID)
	if err != nil {
		return ListResult{}, err
	}
	total := len(all)
	if offset >= total {
		return ListResult{Scope: scopeKind, Delegations: []Delegation{}, Total: total}, nil
	}
	end := min(offset+limit, total)
	page := all[offset:end]
	nextCursor := ""
	if end < total {
		nextCursor = strconv.Itoa(end)
	}
	return ListResult{
		Scope:       scopeKind,
		Delegations: page,
		Total:       total,
		NextCursor:  nextCursor,
	}, nil
}

// GetResultsRequest reads delegation results either in fair-waterline preview
// mode or single-ID full mode (up to 50K chars).
type GetResultsRequest struct {
	ParentSessionID string   `json:"-"`
	IDs             []string `json:"ids"`
	Full            bool     `json:"full,omitempty"`
	Budget          int      `json:"budget,omitempty"`
}

// GetResultsResponse returns formatted results for the requested delegation IDs.
type GetResultsResponse struct {
	Results []ResultItem `json:"results"`
	Missing []string     `json:"missing,omitempty"`
}

// GetResults fetches formatted results for ids. Full=true is strictly limited to 1 ID.
func (c *Coordinator) GetResults(ctx context.Context, req GetResultsRequest) (GetResultsResponse, error) {
	if len(req.IDs) == 0 {
		return GetResultsResponse{}, fmt.Errorf("%w: ids cannot be empty", ErrInvalid)
	}
	if req.Full && len(req.IDs) > 1 {
		return GetResultsResponse{}, fmt.Errorf("%w: full=true only permits a single delegation id", ErrInvalid)
	}

	c.mu.Lock()
	found := make([]Delegation, 0, len(req.IDs))
	var missing []string
	var drainIDs []string
	for _, id := range req.IDs {
		d, err := c.store.GetDelegation(ctx, id)
		if errors.Is(err, ErrNotFound) || (err == nil && d.ParentSessionID != req.ParentSessionID) {
			missing = append(missing, id)
			continue
		}
		if err != nil {
			c.mu.Unlock()
			return GetResultsResponse{}, err
		}
		found = append(found, d)
		if d.Status.IsTerminal() {
			drainIDs = append(drainIDs, d.ID)
		}
	}
	if len(drainIDs) > 0 {
		_ = c.store.MarkDrained(ctx, drainIDs, c.now())
	}
	c.mu.Unlock()

	if req.Full {
		var items []ResultItem
		if len(found) == 1 {
			items = []ResultItem{FormatFullResult(found[0])}
		}
		return GetResultsResponse{Results: items, Missing: missing}, nil
	}
	return GetResultsResponse{
		Results: FormatPreviewResults(found, req.Budget),
		Missing: missing,
	}, nil
}

// Receipt records that the parent session has already persisted a delegation's
// outcome in its transcript (scanned by sable-collaboration-boundary).
type Receipt struct {
	ID        string `json:"id"`
	Status    Status `json:"status"`
	TurnCount int    `json:"turnCount"`
	EndedAt   int64  `json:"endedAt,omitempty"`
}

// BoundaryRequest is sent by sidecar's agent_before_settle boundary extension.
type BoundaryRequest struct {
	Receipts       []Receipt `json:"receipts,omitempty"`
	TimeoutSeconds int       `json:"timeoutSeconds,omitempty"`
}

// BoundaryResult tells agent_before_settle whether the parent may settle or must
// inject a hidden sable-collaboration-result custom message and continue.
type BoundaryResult struct {
	Settled     bool          `json:"settled"`
	Continue    bool          `json:"continue"`
	Status      string        `json:"status"` // "settled" | "converged" | "blocked" | "timeout"
	Results     []ResultItem  `json:"results,omitempty"`
	Blocked     []BlockedItem `json:"blocked,omitempty"`
	BlockerText string        `json:"blockerText,omitempty"`
	PendingIDs  []string      `json:"pendingIds,omitempty"`
	Receipts    []Receipt     `json:"receipts,omitempty"`
	Summary     string        `json:"summary,omitempty"`
}

func hasReceipt(receipts []Receipt, d Delegation) bool {
	for _, r := range receipts {
		if r.ID == d.ID && r.Status == d.Status && r.TurnCount == d.TurnCount {
			return true
		}
	}
	return false
}

// Boundary enforces agent_before_settle convergence: if any child in the parent's
// active scope is still running/pending, it blocks (zero-polling) until all finish
// or a child becomes blocked, then returns undelivered results & receipts so the
// parent cannot finish its turn prematurely.
func (c *Coordinator) Boundary(ctx context.Context, parentSessionID string, req BoundaryRequest) (BoundaryResult, error) {
	timeout := resolveWaitTimeout(req.TimeoutSeconds)
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	waitingNotified := false
	defer func() {
		if waitingNotified {
			c.emitWaiting(parentSessionID, false, 0)
		}
	}()

	for {
		ch := c.notifier.Subscribe(parentSessionID)

		c.mu.Lock()
		sc, ok, err := c.store.GetActiveScope(ctx, parentSessionID)
		if err != nil {
			c.mu.Unlock()
			return BoundaryResult{}, err
		}
		if !ok {
			c.mu.Unlock()
			return BoundaryResult{Settled: true, Continue: false, Status: "settled"}, nil
		}
		all, err := c.store.ListByParent(ctx, parentSessionID, sc.ScopeID)
		c.mu.Unlock()
		if err != nil {
			return BoundaryResult{}, err
		}
		if len(all) == 0 {
			return BoundaryResult{Settled: true, Continue: false, Status: "settled"}, nil
		}

		var blocked, active, undeliveredTerminal []Delegation
		var pendingIDs []string
		for _, d := range all {
			switch {
			case d.Status == StatusBlocked:
				blocked = append(blocked, d)
			case d.Status == StatusPending || d.Status == StatusRunning:
				active = append(active, d)
				pendingIDs = append(pendingIDs, d.ID)
			case d.Status.IsTerminal():
				if !d.Drained && !hasReceipt(req.Receipts, d) {
					undeliveredTerminal = append(undeliveredTerminal, d)
				}
			}
		}

		// Immediately wake parent if any child is blocked on ask_user.
		if len(blocked) > 0 {
			blockerText, blockedItems := FormatBlockers(blocked, MaxBlockerChars)
			resItems := FormatPreviewResults(undeliveredTerminal, DefaultPreviewBudget)
			receipts := makeReceipts(undeliveredTerminal)
			c.markDrainedLocked(ctx, parentSessionID, undeliveredTerminal)
			return BoundaryResult{
				Settled:     false,
				Continue:    true,
				Status:      "blocked",
				Results:     resItems,
				Blocked:     blockedItems,
				BlockerText: blockerText,
				PendingIDs:  pendingIDs,
				Receipts:    receipts,
				Summary:     buildBoundarySummary("blocked", resItems, blockedItems, pendingIDs),
			}, nil
		}

		// If no children are active, either inject undelivered results or allow settle.
		if len(active) == 0 {
			if len(undeliveredTerminal) == 0 {
				return BoundaryResult{Settled: true, Continue: false, Status: "settled"}, nil
			}
			resItems := FormatPreviewResults(undeliveredTerminal, DefaultPreviewBudget)
			receipts := makeReceipts(undeliveredTerminal)
			c.markDrainedLocked(ctx, parentSessionID, undeliveredTerminal)
			return BoundaryResult{
				Settled:  false,
				Continue: true,
				Status:   "converged",
				Results:  resItems,
				Receipts: receipts,
				Summary:  buildBoundarySummary("converged", resItems, nil, nil),
			}, nil
		}

		if !waitingNotified {
			waitingNotified = true
			c.emitWaiting(parentSessionID, true, len(active))
		}

		select {
		case <-ch:
			continue
		case <-timer.C:
			resItems := FormatPreviewResults(undeliveredTerminal, DefaultPreviewBudget)
			receipts := makeReceipts(undeliveredTerminal)
			c.markDrainedLocked(ctx, parentSessionID, undeliveredTerminal)
			return BoundaryResult{
				Settled:    false,
				Continue:   true,
				Status:     "timeout",
				Results:    resItems,
				PendingIDs: pendingIDs,
				Receipts:   receipts,
				Summary:    buildBoundarySummary("timeout", resItems, nil, pendingIDs),
			}, nil
		case <-ctx.Done():
			return BoundaryResult{}, ctx.Err()
		}
	}
}

func (c *Coordinator) markDrainedLocked(ctx context.Context, parentSessionID string, items []Delegation) {
	if len(items) == 0 {
		return
	}
	ids := make([]string, len(items))
	for i, d := range items {
		ids[i] = d.ID
	}
	c.mu.Lock()
	_ = c.store.MarkDrained(ctx, ids, c.now())
	_, _ = c.store.EvictCompleted(ctx, parentSessionID, c.maxRetained)
	c.mu.Unlock()
}

func makeReceipts(items []Delegation) []Receipt {
	if len(items) == 0 {
		return nil
	}
	out := make([]Receipt, len(items))
	for i, d := range items {
		out[i] = Receipt{
			ID:        d.ID,
			Status:    d.Status,
			TurnCount: d.TurnCount,
			EndedAt:   d.EndedAt,
		}
	}
	return out
}

func buildBoundarySummary(status string, results []ResultItem, blocked []BlockedItem, pendingIDs []string) string {
	var sb strings.Builder
	switch status {
	case "blocked":
		fmt.Fprintf(&sb, "%d 个协作子会话正在等待回答，请处理阻塞问题后继续收敛。", len(blocked))
	case "timeout":
		fmt.Fprintf(&sb, "等待协作子会话收敛超时，仍有 %d 个运行中：%s。", len(pendingIDs), strings.Join(pendingIDs, ", "))
	default:
		fmt.Fprintf(&sb, "%d 个协作子会话已完成，请整合以下结果后再结束本轮回复。", len(results))
	}
	for _, r := range results {
		fmt.Fprintf(&sb, "\n\n### [%s] %s (%s)\n%s", r.ID, r.Title, r.Status, r.Text)
		if r.Error != "" {
			fmt.Fprintf(&sb, "\nError: %s", r.Error)
		}
	}
	return sb.String()
}

// AssertSettled verifies that parentSessionID has no remaining pending, running,
// or blocked children (used as a post-prompt safety assertion).
func (c *Coordinator) AssertSettled(ctx context.Context, parentSessionID string) error {
	c.mu.Lock()
	n, err := c.store.CountPendingOrActiveByParent(ctx, parentSessionID)
	c.mu.Unlock()
	if err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("%w: %d delegations still active or pending", ErrNotSettled, n)
	}
	return nil
}

// HasPending reports whether parentSessionID currently has any pending, running,
// or blocked child delegations (consumed by queue.Coordinator).
func (c *Coordinator) HasPending(parentSessionID string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	n, err := c.store.CountPendingOrActiveByParent(context.Background(), parentSessionID)
	return err == nil && n > 0
}

// StatusSummary provides a read-only overview of a parent's collaboration state.
type StatusSummary struct {
	ParentSessionID string `json:"parentSessionId"`
	ScopeID         string `json:"scopeId,omitempty"`
	ActiveCount     int    `json:"activeCount"`
	PendingCount    int    `json:"pendingCount"`
	BlockedCount    int    `json:"blockedCount"`
	HasPending      bool   `json:"hasPending"`
	ScopeTurnsUsed  int    `json:"scopeTurnsUsed"`
	ScopeTurnsMax   int    `json:"scopeTurnsMax"`
	ScopeExpiresAt  int64  `json:"scopeExpiresAt,omitempty"`
}

// Status returns a read-only summary for parentSessionID.
func (c *Coordinator) Status(ctx context.Context, parentSessionID string) (StatusSummary, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	sum := StatusSummary{
		ParentSessionID: parentSessionID,
		ScopeTurnsMax:   c.maxScopeTurns,
	}
	sc, ok, err := c.store.GetActiveScope(ctx, parentSessionID)
	if err != nil {
		return sum, err
	}
	if !ok {
		return sum, nil
	}
	sum.ScopeID = sc.ScopeID
	sum.ScopeTurnsUsed = sc.TurnsUsed
	sum.ScopeExpiresAt = sc.ExpiresAt

	list, err := c.store.ListByParent(ctx, parentSessionID, sc.ScopeID)
	if err != nil {
		return sum, err
	}
	for _, d := range list {
		switch d.Status {
		case StatusRunning:
			sum.ActiveCount++
		case StatusPending:
			sum.PendingCount++
		case StatusBlocked:
			sum.BlockedCount++
		}
	}
	sum.HasPending = sum.ActiveCount+sum.PendingCount+sum.BlockedCount > 0
	return sum, nil
}

// ListModels returns available models for child delegation selection.
func (c *Coordinator) ListModels(ctx context.Context) ([]ModelOption, error) {
	if c.runtime == nil {
		return nil, errors.New("collaboration runtime unavailable")
	}
	return c.runtime.ListModels(ctx)
}
