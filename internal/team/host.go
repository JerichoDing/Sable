package team

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"sable/internal/protocol"
)

// Runtime is implemented by pi.Client. The application retains the single
// event consumer and forwards events belonging to this connection to HandleEvent.
type Runtime interface {
	CreateSession(context.Context, protocol.SessionRequest) (protocol.SessionResponse, error)
	Prompt(context.Context, protocol.PromptRequest) error
	Abort(context.Context, protocol.AbortRequest) error
}

type Prompt struct {
	ThinkingLevel string                    `json:"thinkingLevel,omitempty"`
	ServiceTier   string                    `json:"serviceTier,omitempty"`
	Text          string                    `json:"text"`
	Images        []protocol.PromptImage    `json:"images,omitempty"`
	Automation    *protocol.AutomationGrant `json:"automation,omitempty"`
}
type activeRun struct {
	run        Run
	binding    Context
	cancel     context.CancelFunc
	dispatched bool
}
type Host struct {
	deliveryMu       sync.Mutex
	queueOnce        sync.Once
	queueWake        chan struct{}
	queueStop        chan struct{}
	deliveryObserver func(context.Context, Context, Run, *protocol.SessionResponse) error
	mu               sync.Mutex
	store            *Store
	runtime          Runtime
	closed           bool
	active           map[string]*activeRun
	resolving        map[string]bool
	sideFlights      map[string]sideFlight
}

func NewHost(store *Store, runtime Runtime) *Host {
	return &Host{store: store, runtime: runtime, active: make(map[string]*activeRun), resolving: make(map[string]bool), queueWake: make(chan struct{}, 1), queueStop: make(chan struct{})}
}
func runKey(team, id string) string { return team + "\x00" + id }

func (c Context) sessionRequest(reuse bool, capabilities *protocol.BotCapabilityManifest) protocol.SessionRequest {
	return protocol.SessionRequest{
		ProjectRoot:         c.ProjectRoot,
		Model:               c.Model,
		SessionID:           c.SessionID,
		ReuseLive:           reuse,
		Scope:               c.scope(),
		GroupConversation:   c.Kind == "group",
		DirectModelControls: c.Kind == "direct" && c.AutomationTask == "",
		GroupNotice:         c.GroupNotice,
		ProtectedPaths:      c.ProtectedPaths,
		BotSecrets:          c.BotSecrets,
		BotConfig:           &protocol.BotConfiguration{Name: c.Name, Instructions: c.Instructions, Revision: c.BotRevision},
		BotCapabilities:     capabilities,
	}
}

// OpenContext restores a scoped transcript without dispatching any prompt.
// The UI registers its stable model before calling this, so replay has an owner.
func (h *Host) OpenContext(ctx context.Context, team, actor, id string, reuse bool) (protocol.SessionResponse, error) {
	h.mu.Lock()
	if h.resolving[runKey(team, id)] {
		h.mu.Unlock()
		return protocol.SessionResponse{}, errors.New("context resolution is in progress")
	}
	if h.closed {
		h.mu.Unlock()
		return protocol.SessionResponse{}, errors.New("team runtime disconnected")
	}
	b, capabilities, err := h.store.bindContext(ctx, team, actor, id, "", true)
	h.mu.Unlock()
	if err != nil {
		return protocol.SessionResponse{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return h.runtime.CreateSession(ctx, b.sessionRequest(reuse, capabilities))
}

// Submit consumes a product request once. The caller supplies a stable request
// ID for retries. RPC failure after dispatch leaves an interrupted run for
// reconciliation; it never causes an automatic repeat of model/tool work.
func (h *Host) Submit(ctx context.Context, team, actor, contextID, runID, requestID string, prompt Prompt) (Run, error) {
	return h.submit(ctx, team, actor, contextID, runID, requestID, "", prompt, "")
}

// Resume is an explicit new user request, never a replay of the stored payload.
func (h *Host) Resume(ctx context.Context, team, actor, contextID, runID, requestID, sourceRun string, prompt Prompt) (Run, error) {
	if sourceRun == "" {
		return Run{}, errors.New("resume source is required")
	}
	return h.submit(ctx, team, actor, contextID, runID, requestID, sourceRun, prompt, "")
}

func (h *Host) submit(ctx context.Context, team, actor, contextID, runID, requestID, resumeOf string, prompt Prompt, delivery string) (Run, error) {
	return h.submitIntent(ctx, team, actor, contextID, runID, requestID, resumeOf, prompt, delivery, "", delivery != "")
}

func (h *Host) submitIntent(ctx context.Context, team, actor, contextID, runID, requestID, resumeOf string, prompt Prompt, delivery, automationDelivery string, background bool) (Run, error) {
	payload, err := json.Marshal(prompt)
	if err != nil {
		return Run{}, err
	}
	h.mu.Lock()
	if h.resolving[runKey(team, contextID)] {
		h.mu.Unlock()
		return Run{}, errors.New("context resolution is in progress")
	}
	if h.closed {
		h.mu.Unlock()
		return Run{}, errors.New("team runtime disconnected")
	}
	binding, capabilities, err := h.store.bindContext(ctx, team, actor, contextID, delivery, true)
	if err != nil {
		h.mu.Unlock()
		return Run{}, err
	}
	if (prompt.ThinkingLevel != "" || prompt.ServiceTier != "") && (binding.Kind != "direct" || binding.AutomationTask != "" || background || prompt.Automation != nil) {
		h.mu.Unlock()
		return Run{}, errors.New("仅用户发送的 Bot 私聊支持回合模型选项")
	}
	r, reused, err := h.store.AcceptRun(ctx, RunRequest{Team: team, Actor: actor, ID: runID, Context: contextID, Request: requestID, Payload: payload, ResumeOf: resumeOf, ExpectedBotRevision: binding.BotRevision, delivery: delivery, automationDelivery: automationDelivery})
	if err != nil || reused {
		h.mu.Unlock()
		return r, err
	}
	// Dispatch the committed snapshot, not caller-owned grant/image slices that
	// may be edited while asynchronous SDK creation is in progress.
	prompt = Prompt{}
	if err = json.Unmarshal([]byte(r.Payload), &prompt); err != nil {
		h.mu.Unlock()
		return r, err
	}
	// Run lifetime belongs to the host, not a tab/render request's context.
	work, cancel := context.WithCancel(context.Background())
	a := &activeRun{run: r, binding: binding, cancel: cancel}
	key := runKey(team, r.ID)
	h.active[key] = a
	observer := h.deliveryObserver
	h.mu.Unlock()

	if background && observer != nil {
		if err := observer(work, binding, r, nil); err != nil {
			h.mu.Lock()
			if h.active[key] == a {
				stateErr := h.transition(a, "failed")
				err = errors.Join(err, stateErr)
				if stateErr == nil {
					delete(h.active, key)
					cancel()
				}
			}
			r = a.run
			h.mu.Unlock()
			return r, err
		}
	}
	createCtx, stopCreate := context.WithTimeout(work, 30*time.Second)
	response, createErr := h.runtime.CreateSession(createCtx, binding.sessionRequest(true, capabilities))
	stopCreate()
	if createErr == nil && background && observer != nil {
		createErr = observer(work, binding, r, &response)
	}
	h.mu.Lock()
	if h.active[key] != a || h.closed {
		h.mu.Unlock()
		return h.store.Run(context.Background(), team, r.ID)
	}
	if createErr != nil || response.SessionID != binding.SessionID {
		if createErr == nil {
			createErr = errors.New("runtime session binding mismatch")
		}
		stateErr := h.transition(a, "failed")
		r = a.run
		if stateErr == nil {
			delete(h.active, key)
			cancel()
		}
		h.mu.Unlock()
		return r, errors.Join(createErr, stateErr)
	}
	if err = h.recordTransition(a, "running", nil, actor); err != nil {
		if errors.Is(err, ErrForbidden) {
			stateErr := h.transition(a, "failed")
			if stateErr == nil {
				delete(h.active, key)
				cancel()
			}
			r = a.run
			err = errors.Join(err, stateErr)
		}
		h.mu.Unlock()
		return r, err
	}
	a.dispatched = true
	h.mu.Unlock()
	promptCtx, stopPrompt := context.WithTimeout(work, 30*time.Second)
	err = h.runtime.Prompt(promptCtx, protocol.PromptRequest{SessionID: binding.SessionID, RunID: r.ID, Text: prompt.Text, Images: prompt.Images, Automation: prompt.Automation,
		ThinkingLevel: prompt.ThinkingLevel, ServiceTier: prompt.ServiceTier})
	stopPrompt()
	if err != nil {
		h.mu.Lock()
		if h.active[key] == a {
			err = errors.Join(err, h.transition(a, "interrupted"))
			r = a.run
		} else {
			h.mu.Unlock()
			// A matching terminal event may beat the RPC acknowledgement.
			return h.store.Run(context.Background(), team, r.ID)
		}
		h.mu.Unlock()
		return r, err
	}
	return h.store.Run(context.Background(), team, r.ID)
}

// transition runs with h.mu held. Sequence numbers describe durable host state
// changes; they do not pretend to be sidecar transcript entry IDs.
func (h *Host) transition(a *activeRun, state string) error {
	return h.transitionMessages(a, state, nil)
}

func (h *Host) transitionMessages(a *activeRun, state string, refs []protocol.RunMessageRef, capabilities ...*protocol.ExecutionCapabilities) error {
	return h.recordTransition(a, state, refs, "", capabilities...)
}

func (h *Host) recordTransition(a *activeRun, state string, refs []protocol.RunMessageRef, actor string, capabilities ...*protocol.ExecutionCapabilities) error {
	ctx := context.Background()
	seq, err := h.store.nextRunSequence(ctx, a.run.Team, a.run.ID)
	if err != nil {
		return err
	}
	messages := make([]MessageRef, 0, len(refs))
	for _, ref := range refs {
		messages = append(messages, MessageRef{ID: ref.EntryID, Role: ref.Role, SDKEntry: ref.EntryID})
	}
	var execution *RunExecution
	if len(capabilities) > 0 && capabilities[0] != nil {
		execution = &RunExecution{Capabilities: capabilities[0], Messages: refs}
	}
	if execution == nil {
		for _, ref := range refs {
			if ref.Usage != nil || ref.Tool != nil {
				execution = &RunExecution{Messages: refs}
				break
			}
		}
	}
	event := RunEvent{Team: a.run.Team, Run: a.run.ID, Generation: a.run.Generation, Sequence: seq, State: state, Messages: messages, Execution: execution}
	// Reuse the exact sequence and payload; recordEvent is idempotent on that pair.
	for attempt := 0; ; attempt++ {
		err = h.store.recordEvent(ctx, event, actor)
		var sqliteErr interface{ Code() int }
		if attempt >= 2 || !errors.As(err, &sqliteErr) {
			break
		}
		code := sqliteErr.Code() & 0xff
		if code != 5 && code != 6 {
			break
		} // SQLITE_BUSY / SQLITE_LOCKED
		time.Sleep(time.Duration(attempt+1) * 10 * time.Millisecond)
	}
	if err == nil {
		a.run.State = state
	}
	return err
}

func (h *Host) Cancel(ctx context.Context, team, actor, id string) error {
	defer h.WakeDeliveries()
	h.mu.Lock()
	key := runKey(team, id)
	a := h.active[key]
	if a == nil {
		h.mu.Unlock()
		return errors.New("run is not attached; reconcile before cancelling")
	}
	if _, err := h.store.ContextBinding(ctx, team, actor, a.run.Context); err != nil {
		h.mu.Unlock()
		return err
	}
	if !a.dispatched {
		err := h.transition(a, "cancelled")
		if err == nil {
			delete(h.active, key)
			a.cancel()
		}
		h.mu.Unlock()
		return err
	}
	if a.run.State == "interrupted" || a.run.State == "needs_attention" {
		h.mu.Unlock()
		return errors.New("run outcome requires reconciliation")
	}
	if a.run.State != "cancelling" {
		if err := h.transition(a, "cancelling"); err != nil {
			h.mu.Unlock()
			return err
		}
	}
	binding := a.binding
	h.mu.Unlock()
	// Abort acknowledgement is not a terminal outcome. Wait for session-end.
	return h.runtime.Abort(ctx, protocol.AbortRequest{SessionID: binding.SessionID, RunID: id})
}

func (h *Host) HandleEvent(e protocol.Event) error {
	if e.Replay || e.Type != protocol.EventSessionEnd {
		return nil
	}
	defer h.WakeDeliveries()
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil
	}
	for key, a := range h.active {
		if e.RunID != a.run.ID || e.SessionID != a.binding.SessionID {
			continue
		}
		switch e.Outcome {
		case "succeeded", "failed", "cancelled", "interrupted", "needs_attention":
		default:
			return errors.New("invalid runtime terminal outcome")
		}
		if err := h.transitionMessages(a, e.Outcome, e.Messages, e.Capabilities); err != nil {
			return err
		}
		if e.Outcome == "succeeded" || e.Outcome == "failed" || e.Outcome == "cancelled" {
			delete(h.active, key)
			a.cancel()
		}
		return nil
	}
	return nil // Old/foreign runs cannot mutate this host's ledger.
}

// Disconnect must be called when this host's connection is lost or shut down.
// A new connection gets a new Host; it cannot accept old connection events.
func (h *Host) Disconnect() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.closed {
		close(h.queueStop)
	}
	h.closed = true
	var result error
	for key, flight := range h.sideFlights {
		flight.cancel()
		_, err := h.store.finishSideQuestion(context.Background(), flight.question, protocol.SideQuestionResponse{}, errors.New("连接已中断，侧边问答未自动重发"))
		result = errors.Join(result, err)
		delete(h.sideFlights, key)
	}
	for key, a := range h.active {
		a.cancel()
		if a.run.State != "interrupted" && a.run.State != "needs_attention" {
			if err := h.transition(a, "interrupted"); err != nil {
				result = errors.Join(result, err)
				continue
			}
		}
		delete(h.active, key)
	}
	return result
}

// Reconcile reads a durable sidecar receipt; neither absence nor acceptance is
// proof of completion. The caller must use a new Host after a lost connection.
func (h *Host) Reconcile(ctx context.Context, team, actor, id string) (Run, error) {
	defer h.WakeDeliveries()
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return Run{}, errors.New("team runtime disconnected")
	}
	r, err := h.store.Run(ctx, team, id)
	if err != nil {
		h.mu.Unlock()
		return r, err
	}
	binding, err := h.store.ContextBinding(ctx, team, actor, r.Context)
	h.mu.Unlock()
	if err != nil {
		return Run{}, err
	}
	if binding.Generation != r.Generation {
		return r, ErrConflict
	}
	if terminal(r.State) {
		return r, nil
	}
	query, ok := h.runtime.(interface {
		RunStatus(context.Context, protocol.RunStatusRequest) (protocol.RunStatusResponse, error)
	})
	if !ok {
		return r, errors.New("runtime does not support durable run receipts")
	}
	queryCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	status, err := query.RunStatus(queryCtx, protocol.RunStatusRequest{ProjectRoot: binding.ProjectRoot,
		Scope: protocol.SessionScope{TeamID: team, BotID: binding.Bot, ContextID: binding.ID}, SessionID: binding.SessionID, RunID: id})
	if err != nil {
		return r, err
	}
	if status.SessionID != binding.SessionID || status.RunID != id {
		return r, ErrConflict
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return r, errors.New("team runtime disconnected during reconciliation")
	}
	r, err = h.store.Run(ctx, team, id)
	if err != nil {
		return r, err
	}
	if status.State == "unknown" || status.State == "accepted" {
		return r, nil
	}
	if status.State == r.State {
		complete, err := h.store.hasMessageRefs(ctx, r, status.Messages)
		if err != nil || complete {
			return r, err
		}
	}
	switch status.State {
	case "succeeded", "failed", "cancelled", "interrupted", "needs_attention":
	default:
		return r, errors.New("invalid runtime receipt state")
	}
	a := &activeRun{run: r, binding: binding}
	if err := h.transitionMessages(a, status.State, status.Messages, status.Capabilities); err != nil {
		return r, err
	}
	if active := h.active[runKey(team, id)]; active != nil {
		active.run = a.run
		if status.State == "succeeded" || status.State == "failed" || status.State == "cancelled" {
			active.cancel()
			delete(h.active, runKey(team, id))
		}
	}
	return a.run, nil
}

// Abandon requires Main and a reason, and refuses a run still attached to this
// connection (even if a prompt RPC timed out). Reconcile/close that connection
// first; an uncertain external outcome remains explicitly unknown in the audit.
func (h *Host) Abandon(ctx context.Context, team, actor, id, request, reason string) (Run, error) {
	defer h.WakeDeliveries()
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return Run{}, errors.New("team runtime disconnected")
	}
	if h.active[runKey(team, id)] != nil {
		return Run{}, errors.New("run is still attached; reconcile or disconnect before manual resolution")
	}
	return h.store.abandonRun(ctx, team, actor, id, request, reason)
}

// ReconcilePending is the trusted application startup/reconnect command. It
// resolves identities from the database and never creates sessions or prompts.
func (h *Host) ReconcilePending(ctx context.Context) error {
	rows, err := h.store.db.QueryContext(ctx, `SELECT r.team_id,c.bot_id,r.id FROM runs r
 JOIN contexts c ON c.team_id=r.team_id AND c.id=r.context_id
 WHERE r.state IN ('accepted','running','cancelling','interrupted','needs_attention') ORDER BY r.team_id,r.id`)
	if err != nil {
		return err
	}
	var pending [][3]string
	for rows.Next() {
		var row [3]string
		if err := rows.Scan(&row[0], &row[1], &row[2]); err != nil {
			rows.Close()
			return err
		}
		pending = append(pending, row)
	}
	err = rows.Err()
	rows.Close() // Release the single connection before calling transactions.
	if err != nil {
		return err
	}
	var result error
	for _, row := range pending {
		if ctx.Err() != nil {
			return errors.Join(result, ctx.Err())
		}
		_, err := h.Reconcile(ctx, row[0], row[1], row[2])
		result = errors.Join(result, err)
	}
	return result
}
