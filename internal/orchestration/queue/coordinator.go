// Package queue implements Go's authoritative per-session Deferred Queue for
// user messages submitted while an Agent run is active. Go is the sole queue
// consumer; messages are never double-queued into Pi SDK followUp.
package queue

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"sable/internal/protocol"
)

const (
	// DefaultSettleGrace is the post-turn settle grace window before the next
	// queued message is automatically dispatched.
	DefaultSettleGrace = 2 * time.Second
)

var (
	// ErrRunNotActive is returned by Dispatcher.Steer or Dispatcher.Abort when
	// the target run already ended before the RPC reached sidecar.
	ErrRunNotActive = errors.New("run is not active")
	// ErrNotFound indicates the requested queued message does not exist.
	ErrNotFound = errors.New("queued message not found")
	// ErrEmptyMessage indicates an empty queued message without text or images.
	ErrEmptyMessage = errors.New("queued message cannot be empty")
	// ErrInvalidMode indicates an unsupported PromoteMode.
	ErrInvalidMode = errors.New("invalid promote mode")
)

// PromoteMode controls how a queued message is promoted for immediate execution.
type PromoteMode string

const (
	// PromoteSteer injects the message into the currently active run via Pi
	// session.steer(), falling back to an immediate new run on ErrRunNotActive.
	PromoteSteer PromoteMode = "steer"
	// PromoteInterrupt aborts the active run and immediately dispatches the
	// promoted message with zero settle grace once the old run ends.
	PromoteInterrupt PromoteMode = "interrupt"
)

// QueuedMessage is an immutable snapshot of a deferred user submission.
type QueuedMessage struct {
	ID              string                        `json:"id"`
	SessionID       string                        `json:"sessionId"`
	Text            string                        `json:"text"`
	Quote           string                        `json:"quote,omitempty"`
	Images          []protocol.PromptImage        `json:"images,omitempty"`
	Presentation    *protocol.MessagePresentation `json:"presentation,omitempty"`
	PlanningContext string                        `json:"planningContext,omitempty"`
	VaultContext    *protocol.VaultUserContext    `json:"vaultContext,omitempty"`
	SkillMentions   []string                      `json:"skillMentions,omitempty"`
	RolePurpose     string                        `json:"rolePurpose,omitempty"`
	CreatedAt       int64                         `json:"createdAt"`
}

func cloneMessage(m QueuedMessage) QueuedMessage {
	cp := m
	if m.Presentation != nil {
		presentation := *m.Presentation
		presentation.Attachments = slices.Clone(m.Presentation.Attachments)
		presentation.ImageNames = slices.Clone(m.Presentation.ImageNames)
		presentation.ImageWorkspace = slices.Clone(m.Presentation.ImageWorkspace)
		cp.Presentation = &presentation
	}
	if len(m.Images) > 0 {
		cp.Images = slices.Clone(m.Images)
	}
	if m.VaultContext != nil {
		vc := *m.VaultContext
		cp.VaultContext = &vc
	}
	if len(m.SkillMentions) > 0 {
		cp.SkillMentions = slices.Clone(m.SkillMentions)
	}
	return cp
}

// Dispatcher executes queue actions against the active session runtime.
type Dispatcher interface {
	// Dispatch starts a new run for item and returns its runID (optional if
	// OnRunStart is invoked synchronously by the caller).
	Dispatch(ctx context.Context, sessionID string, item QueuedMessage) (runID string, err error)
	// Steer delivers item into the active run. Must return ErrRunNotActive if
	// the run has already ended so Coordinator can seamlessly fall back.
	Steer(ctx context.Context, sessionID, runID string, item QueuedMessage) error
	// Abort cancels the active run. Returning ErrRunNotActive signals that the
	// run has already ended and the promoted item can dispatch immediately.
	Abort(ctx context.Context, sessionID, runID string) error
}

// Options configures a Coordinator.
type Options struct {
	Dispatcher       Dispatcher
	SettleGrace      time.Duration
	HasPendingCollab func(sessionID string) bool
	OnChanged        func(sessionID string)
	OnError          func(sessionID string, item QueuedMessage, err error)
	Now              func() time.Time
}

type sessionState struct {
	items              []QueuedMessage
	activeRunID        string
	dispatching        bool
	suppressAuto       bool
	pendingInterruptID string
	timer              *time.Timer
	timerGen           uint64
}

// Coordinator manages per-session deferred message queues, settle grace timers,
// steer/interrupt promotion, and post-stop auto-dispatch suppression.
type Coordinator struct {
	mu               sync.Mutex
	closed           bool
	sessions         map[string]*sessionState
	dispatcher       Dispatcher
	settleGrace      time.Duration
	hasPendingCollab func(sessionID string) bool
	onChanged        func(sessionID string)
	onError          func(sessionID string, item QueuedMessage, err error)
	now              func() time.Time
	wg               sync.WaitGroup
}

// NewCoordinator constructs a Deferred Queue Coordinator.
func NewCoordinator(opts Options) *Coordinator {
	grace := opts.SettleGrace
	if grace <= 0 {
		grace = DefaultSettleGrace
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	return &Coordinator{
		sessions:         map[string]*sessionState{},
		dispatcher:       opts.Dispatcher,
		settleGrace:      grace,
		hasPendingCollab: opts.HasPendingCollab,
		onChanged:        opts.OnChanged,
		onError:          opts.OnError,
		now:              now,
	}
}

func newMessageID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "qmsg_" + hex.EncodeToString(b[:])
}

func (c *Coordinator) sessionLocked(sessionID string) *sessionState {
	st := c.sessions[sessionID]
	if st == nil {
		st = &sessionState{}
		c.sessions[sessionID] = st
	}
	return st
}

func (c *Coordinator) stopTimerLocked(st *sessionState) {
	st.timerGen++
	if st.timer != nil {
		st.timer.Stop()
		st.timer = nil
	}
}

func (c *Coordinator) notifyChanged(sessionID string) {
	if c.onChanged != nil {
		c.onChanged(sessionID)
	}
}

// Enqueue appends item to sessionID's FIFO queue. Duplicate item.ID entries in
// the same session are idempotently ignored and return added=false.
func (c *Coordinator) Enqueue(sessionID string, item QueuedMessage) (QueuedMessage, bool, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return QueuedMessage{}, false, errors.New("sessionId is required")
	}
	if strings.TrimSpace(item.Text) == "" && len(item.Images) == 0 {
		return QueuedMessage{}, false, ErrEmptyMessage
	}

	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return QueuedMessage{}, false, errors.New("queue coordinator closed")
	}
	st := c.sessionLocked(sessionID)
	if item.ID != "" {
		for _, existing := range st.items {
			if existing.ID == item.ID {
				cp := cloneMessage(existing)
				c.mu.Unlock()
				return cp, false, nil
			}
		}
	} else {
		item.ID = newMessageID()
	}
	item.SessionID = sessionID
	if item.CreatedAt == 0 {
		item.CreatedAt = c.now().UnixMilli()
	}
	stored := cloneMessage(item)
	st.items = append(st.items, stored)
	c.mu.Unlock()

	c.notifyChanged(sessionID)
	return cloneMessage(stored), true, nil
}

// Cancel removes a queued item by ID. Returns true if an item was removed.
func (c *Coordinator) Cancel(sessionID, id string) bool {
	c.mu.Lock()
	st := c.sessions[sessionID]
	if st == nil {
		c.mu.Unlock()
		return false
	}
	idx := -1
	for i, it := range st.items {
		if it.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		c.mu.Unlock()
		return false
	}
	st.items = slices.Delete(st.items, idx, idx+1)
	if st.pendingInterruptID == id {
		st.pendingInterruptID = ""
	}
	if len(st.items) == 0 {
		c.stopTimerLocked(st)
	}
	c.mu.Unlock()

	c.notifyChanged(sessionID)
	return true
}

// Move reorders the item at fromIdx to toIdx within sessionID's queue.
func (c *Coordinator) Move(sessionID string, fromIdx, toIdx int) bool {
	c.mu.Lock()
	st := c.sessions[sessionID]
	if st == nil || fromIdx < 0 || fromIdx >= len(st.items) || toIdx < 0 || toIdx >= len(st.items) {
		c.mu.Unlock()
		return false
	}
	if fromIdx == toIdx {
		c.mu.Unlock()
		return true
	}
	item := st.items[fromIdx]
	st.items = slices.Delete(st.items, fromIdx, fromIdx+1)
	st.items = slices.Insert(st.items, toIdx, item)
	c.mu.Unlock()

	c.notifyChanged(sessionID)
	return true
}

// Clear removes all queued messages for sessionID and cancels any pending grace timer.
func (c *Coordinator) Clear(sessionID string) int {
	c.mu.Lock()
	st := c.sessions[sessionID]
	if st == nil || len(st.items) == 0 {
		if st != nil {
			c.stopTimerLocked(st)
			st.pendingInterruptID = ""
		}
		c.mu.Unlock()
		return 0
	}
	n := len(st.items)
	st.items = nil
	st.pendingInterruptID = ""
	c.stopTimerLocked(st)
	c.mu.Unlock()

	c.notifyChanged(sessionID)
	return n
}

// Snapshot returns a cloned copy of the queued messages for sessionID in FIFO order.
func (c *Coordinator) Snapshot(sessionID string) []QueuedMessage {
	c.mu.Lock()
	defer c.mu.Unlock()
	st := c.sessions[sessionID]
	if st == nil || len(st.items) == 0 {
		return nil
	}
	out := make([]QueuedMessage, len(st.items))
	for i, it := range st.items {
		out[i] = cloneMessage(it)
	}
	return out
}

// PendingDispatch includes the item handed to the dispatcher but not yet
// bound to a Chat run. A draft submitted in that window must not jump the FIFO.
func (c *Coordinator) PendingDispatch(sessionID string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	st := c.sessions[sessionID]
	return st != nil && (st.dispatching || len(st.items) > 0)
}

// Len returns the number of queued messages for sessionID.
func (c *Coordinator) Len(sessionID string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	if st := c.sessions[sessionID]; st != nil {
		return len(st.items)
	}
	return 0
}

// CutIn interrupts the active run (if any) and immediately executes the queued
// item identified by id with zero settle grace.
func (c *Coordinator) CutIn(ctx context.Context, sessionID, id string) error {
	return c.PromoteNow(ctx, sessionID, id, PromoteInterrupt)
}

// PromoteNow promotes a specific queued message for immediate execution either
// by steering into the active run (PromoteSteer) or interrupting the active run
// and launching a fresh run immediately (PromoteInterrupt).
func (c *Coordinator) PromoteNow(ctx context.Context, sessionID, id string, mode PromoteMode) error {
	if mode != PromoteSteer && mode != PromoteInterrupt {
		return ErrInvalidMode
	}
	if c.dispatcher == nil {
		return errors.New("queue dispatcher not configured")
	}

	switch mode {
	case PromoteSteer:
		return c.promoteSteer(ctx, sessionID, id)
	case PromoteInterrupt:
		return c.promoteInterrupt(ctx, sessionID, id)
	default:
		return ErrInvalidMode
	}
}

func (c *Coordinator) promoteSteer(ctx context.Context, sessionID, id string) error {
	c.mu.Lock()
	st := c.sessions[sessionID]
	if st == nil {
		c.mu.Unlock()
		return ErrNotFound
	}
	idx := findIndex(st.items, id)
	if idx < 0 {
		c.mu.Unlock()
		return ErrNotFound
	}
	item := cloneMessage(st.items[idx])
	st.items = slices.Delete(st.items, idx, idx+1)
	if st.pendingInterruptID == id {
		st.pendingInterruptID = ""
	}
	c.stopTimerLocked(st)
	st.suppressAuto = false
	runID := st.activeRunID
	c.mu.Unlock()

	c.notifyChanged(sessionID)

	if runID == "" {
		return c.dispatchDirect(ctx, sessionID, item)
	}

	err := c.dispatcher.Steer(ctx, sessionID, runID, item)
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrRunNotActive) {
		// Race fallback: the active run finished just before steer reached sidecar.
		c.mu.Lock()
		if cur := c.sessions[sessionID]; cur != nil && cur.activeRunID == runID {
			cur.activeRunID = ""
		}
		c.mu.Unlock()
		return c.dispatchDirect(ctx, sessionID, item)
	}

	// Non-race error: restore item to front of queue so no message is lost.
	c.reprepend(sessionID, item)
	return err
}

func (c *Coordinator) promoteInterrupt(ctx context.Context, sessionID, id string) error {
	c.mu.Lock()
	st := c.sessions[sessionID]
	if st == nil {
		c.mu.Unlock()
		return ErrNotFound
	}
	idx := findIndex(st.items, id)
	if idx < 0 {
		c.mu.Unlock()
		return ErrNotFound
	}
	item := st.items[idx]
	c.stopTimerLocked(st)
	st.suppressAuto = false
	runID := st.activeRunID

	if runID == "" && !st.dispatching {
		// Idle: pop and dispatch immediately with zero grace delay.
		st.items = slices.Delete(st.items, idx, idx+1)
		st.pendingInterruptID = ""
		st.dispatching = true
		c.mu.Unlock()

		c.notifyChanged(sessionID)
		return c.finishDirectDispatch(ctx, sessionID, cloneMessage(item))
	}

	// Active run: move item to front, mark pendingInterruptID, and abort old run.
	if idx > 0 {
		st.items = slices.Delete(st.items, idx, idx+1)
		st.items = slices.Insert(st.items, 0, item)
	}
	st.pendingInterruptID = item.ID
	c.mu.Unlock()

	c.notifyChanged(sessionID)

	if runID == "" {
		return nil
	}
	err := c.dispatcher.Abort(ctx, sessionID, runID)
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrRunNotActive) {
		// Old run already ended before Abort arrived: pop and dispatch immediately.
		c.mu.Lock()
		cur := c.sessions[sessionID]
		if cur == nil {
			c.mu.Unlock()
			return nil
		}
		if cur.activeRunID == runID {
			cur.activeRunID = ""
		}
		popped, ok := c.popMatchingLocked(cur, item.ID)
		if !ok {
			cur.pendingInterruptID = ""
			c.mu.Unlock()
			return nil
		}
		cur.pendingInterruptID = ""
		cur.dispatching = true
		c.mu.Unlock()

		c.notifyChanged(sessionID)
		return c.finishDirectDispatch(ctx, sessionID, popped)
	}
	return err
}

func (c *Coordinator) dispatchDirect(ctx context.Context, sessionID string, item QueuedMessage) error {
	c.mu.Lock()
	st := c.sessionLocked(sessionID)
	st.dispatching = true
	c.mu.Unlock()
	return c.finishDirectDispatch(ctx, sessionID, item)
}

func (c *Coordinator) finishDirectDispatch(ctx context.Context, sessionID string, item QueuedMessage) error {
	newRunID, err := c.dispatcher.Dispatch(ctx, sessionID, item)

	c.mu.Lock()
	st := c.sessionLocked(sessionID)
	st.dispatching = false
	if err == nil && newRunID != "" && st.activeRunID == "" {
		st.activeRunID = newRunID
	}
	c.mu.Unlock()

	if err != nil {
		c.reprepend(sessionID, item)
		if c.onError != nil {
			c.onError(sessionID, item, err)
		}
		return err
	}
	return nil
}

func (c *Coordinator) reprepend(sessionID string, item QueuedMessage) {
	c.mu.Lock()
	st := c.sessionLocked(sessionID)
	if findIndex(st.items, item.ID) < 0 {
		st.items = slices.Insert(st.items, 0, cloneMessage(item))
	}
	c.mu.Unlock()
	c.notifyChanged(sessionID)
}

func (c *Coordinator) popMatchingLocked(st *sessionState, id string) (QueuedMessage, bool) {
	idx := findIndex(st.items, id)
	if idx < 0 {
		return QueuedMessage{}, false
	}
	item := cloneMessage(st.items[idx])
	st.items = slices.Delete(st.items, idx, idx+1)
	return item, true
}

func findIndex(items []QueuedMessage, id string) int {
	for i, it := range items {
		if it.ID == id {
			return i
		}
	}
	return -1
}

// OnRunStart records that sessionID has started an active run, cancelling any
// pending settle grace timer and clearing explicit stop suppression.
func (c *Coordinator) OnRunStart(sessionID, runID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	st := c.sessionLocked(sessionID)
	st.activeRunID = runID
	st.suppressAuto = false
	c.stopTimerLocked(st)
}

// OnUserStop records an explicit user stop action so queued messages will NOT
// auto-dispatch when the aborted run ends. Queued messages are preserved for
// manual promotion or clearing.
func (c *Coordinator) OnUserStop(sessionID string) {
	c.mu.Lock()
	st := c.sessionLocked(sessionID)
	st.suppressAuto = true
	st.pendingInterruptID = ""
	c.stopTimerLocked(st)
	c.mu.Unlock()
	c.notifyChanged(sessionID)
}

// IsAutoPaused reports whether automatic queue dispatch for sessionID is
// currently suppressed (e.g. after explicit user stop or run cancellation).
func (c *Coordinator) IsAutoPaused(sessionID string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	st := c.sessions[sessionID]
	return st != nil && st.suppressAuto && len(st.items) > 0
}

// ResumeAutoDispatch clears stop suppression and re-evaluates the queue.
func (c *Coordinator) ResumeAutoDispatch(sessionID string) {
	c.mu.Lock()
	st := c.sessions[sessionID]
	if st == nil {
		c.mu.Unlock()
		return
	}
	st.suppressAuto = false
	c.mu.Unlock()
	c.notifyChanged(sessionID)
	c.Evaluate(sessionID)
}

// OnSessionEnd handles a terminal session-end event. If an interrupt promotion
// is pending, the promoted message dispatches immediately with zero grace delay.
// Otherwise, unless suppressed by explicit user stop/cancellation or blocked by
// pending collaboration children, the 2s settle grace timer is started.
func (c *Coordinator) OnSessionEnd(sessionID, runID, outcome string) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	st := c.sessions[sessionID]
	if st == nil {
		c.mu.Unlock()
		return
	}
	// Ignore stale end events from a previous run.
	if runID != "" && st.activeRunID != "" && st.activeRunID != runID {
		c.mu.Unlock()
		return
	}
	st.activeRunID = ""

	// Zero-grace dispatch for an intentional interrupt / cut-in promotion.
	if st.pendingInterruptID != "" {
		targetID := st.pendingInterruptID
		st.pendingInterruptID = ""
		st.suppressAuto = false
		c.stopTimerLocked(st)
		if popped, ok := c.popMatchingLocked(st, targetID); ok {
			st.dispatching = true
			c.wg.Add(1)
			c.mu.Unlock()
			c.notifyChanged(sessionID)
			go func() {
				defer c.wg.Done()
				_ = c.finishDirectDispatch(context.Background(), sessionID, popped)
			}()
			return
		}
	}

	// Explicit stop or cancelled outcome without cut-in suppresses auto-dispatch.
	if st.suppressAuto || outcome == "cancelled" {
		st.suppressAuto = true
		c.stopTimerLocked(st)
		hasItems := len(st.items) > 0
		c.mu.Unlock()
		if hasItems {
			c.notifyChanged(sessionID)
		}
		return
	}

	if len(st.items) == 0 || st.dispatching {
		c.mu.Unlock()
		return
	}
	c.mu.Unlock()

	c.Evaluate(sessionID)
}

// OnCollabSettled re-evaluates the session queue after collaboration children converge.
func (c *Coordinator) OnCollabSettled(sessionID string) {
	c.Evaluate(sessionID)
}

// Evaluate checks whether sessionID is idle, unsuppressed, has no pending
// collaboration children, and has queued messages; if so, it arms the settle
// grace timer.
func (c *Coordinator) Evaluate(sessionID string) {
	if c.hasPendingCollab != nil && c.hasPendingCollab(sessionID) {
		c.mu.Lock()
		if st := c.sessions[sessionID]; st != nil {
			c.stopTimerLocked(st)
		}
		c.mu.Unlock()
		return
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	st := c.sessions[sessionID]
	if st == nil || st.activeRunID != "" || st.dispatching || st.suppressAuto || len(st.items) == 0 {
		return
	}
	if st.timer != nil {
		return
	}
	st.timerGen++
	gen := st.timerGen
	st.timer = time.AfterFunc(c.settleGrace, func() {
		c.onGraceElapsed(sessionID, gen)
	})
}

func (c *Coordinator) onGraceElapsed(sessionID string, gen uint64) {
	if c.hasPendingCollab != nil && c.hasPendingCollab(sessionID) {
		c.mu.Lock()
		if st := c.sessions[sessionID]; st != nil && st.timerGen == gen {
			st.timer = nil
		}
		c.mu.Unlock()
		return
	}

	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	st := c.sessions[sessionID]
	if st == nil || st.timerGen != gen {
		c.mu.Unlock()
		return
	}
	st.timer = nil
	if st.activeRunID != "" || st.dispatching || st.suppressAuto || len(st.items) == 0 {
		c.mu.Unlock()
		return
	}
	if c.dispatcher == nil {
		c.mu.Unlock()
		return
	}
	item := cloneMessage(st.items[0])
	st.items = slices.Delete(st.items, 0, 1)
	st.dispatching = true
	c.wg.Add(1)
	c.mu.Unlock()

	c.notifyChanged(sessionID)
	defer c.wg.Done()
	_ = c.finishDirectDispatch(context.Background(), sessionID, item)
}

// Close cancels all pending grace timers and waits for in-flight dispatches.
func (c *Coordinator) Close() {
	c.mu.Lock()
	c.closed = true
	for _, st := range c.sessions {
		c.stopTimerLocked(st)
	}
	c.mu.Unlock()
	c.wg.Wait()
}
