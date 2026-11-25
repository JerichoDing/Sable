package vault

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// DefaultPresentationTimeout is the 8-second ACK deadline for Agent-to-UI
// vault_open presentation handshakes.
const DefaultPresentationTimeout = 8 * time.Second

// ErrPresentationTimeout is returned when the UI fails to acknowledge a
// presentation request within the configured timeout.
var ErrPresentationTimeout = errors.New("vault presentation acknowledgement timed out")

// PresentationStatus describes the outcome of a vault_open UI handshake.
type PresentationStatus string

const (
	PresentationOpened      PresentationStatus = "opened"
	PresentationQueued      PresentationStatus = "queued"
	PresentationBlocked     PresentationStatus = "blocked"
	PresentationUnavailable PresentationStatus = "unavailable"
	PresentationCancelled   PresentationStatus = "cancelled"
)

// PresentationEventType distinguishes open dispatches from cancellations.
type PresentationEventType string

const (
	PresentationEventOpen      PresentationEventType = "open"
	PresentationEventCancelled PresentationEventType = "cancelled"
)

// PresentationRequest carries the validated target for a vault_open request.
type PresentationRequest struct {
	RequestID    string `json:"requestId"`
	SessionID    string `json:"sessionId,omitempty"`
	RunID        string `json:"runId,omitempty"`
	VaultID      string `json:"vaultId,omitempty"`
	ConfiguredAt int64  `json:"configuredAt,omitempty"`
	Kind         string `json:"kind,omitempty"` // "file" (default) | "folder"
	RelativePath string `json:"relativePath"`
	Heading      string `json:"heading,omitempty"`
}

// PresentationAck is returned by the UI (or coordinator on timeout/unavailability)
// to resolve a pending vault_open request.
type PresentationAck struct {
	RequestID    string             `json:"requestId"`
	Status       PresentationStatus `json:"status"`
	Kind         string             `json:"kind,omitempty"`
	RelativePath string             `json:"relativePath,omitempty"`
	Heading      string             `json:"heading,omitempty"`
	Reason       string             `json:"reason,omitempty"`
}

// PresentationEvent is emitted to UI subscribers when a presentation starts or
// is cancelled (due to caller cancellation or timeout).
type PresentationEvent struct {
	Type    PresentationEventType `json:"type"`
	Request PresentationRequest   `json:"request"`
}

type pendingPresentation struct {
	req PresentationRequest
	ch  chan PresentationAck
}

// PresentationCoordinator manages vault_open Agent-to-UI presentation requests
// with an 8s ACK handshake, cancellation broadcast, and safe concurrent
// completion.
type PresentationCoordinator struct {
	timeout time.Duration

	mu      sync.Mutex
	pending map[string]*pendingPresentation
	subSeq  uint64
	subs    map[uint64]chan PresentationEvent
}

// NewPresentationCoordinator constructs a PresentationCoordinator.
// If timeout <= 0, DefaultPresentationTimeout (8s) is used.
func NewPresentationCoordinator(timeout time.Duration) *PresentationCoordinator {
	if timeout <= 0 {
		timeout = DefaultPresentationTimeout
	}
	return &PresentationCoordinator{
		timeout: timeout,
		pending: make(map[string]*pendingPresentation),
		subs:    make(map[uint64]chan PresentationEvent),
	}
}

// Timeout returns the coordinator's ACK timeout duration.
func (c *PresentationCoordinator) Timeout() time.Duration {
	return c.timeout
}

// Subscribe attaches a UI consumer channel to receive PresentationEvents and
// returns an unsubscribe function.
func (c *PresentationCoordinator) Subscribe() (<-chan PresentationEvent, func()) {
	ch := make(chan PresentationEvent, 32)
	c.mu.Lock()
	c.subSeq++
	id := c.subSeq
	c.subs[id] = ch
	c.mu.Unlock()

	var once sync.Once
	unsub := func() {
		once.Do(func() {
			c.mu.Lock()
			delete(c.subs, id)
			c.mu.Unlock()
		})
	}
	return ch, unsub
}

// HasPresenter reports whether at least one UI subscriber is currently attached.
func (c *PresentationCoordinator) HasPresenter() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.subs) > 0
}

// PendingCount returns the number of currently in-flight presentation requests.
func (c *PresentationCoordinator) PendingCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.pending)
}

// Present dispatches req to attached UI subscribers and waits up to c.timeout
// (or ctx cancellation) for Complete(req.RequestID, ack).
//
// If no UI subscriber is attached, Present returns immediately with status
// PresentationUnavailable.
// If ctx is cancelled while waiting, Present broadcasts a cancelled event and
// returns PresentationCancelled along with ctx.Err().
// If the timeout expires before an ACK arrives, Present broadcasts a cancelled
// event and returns PresentationUnavailable along with ErrPresentationTimeout.
func (c *PresentationCoordinator) Present(ctx context.Context, req PresentationRequest) (PresentationAck, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return PresentationAck{
			RequestID:    req.RequestID,
			Status:       PresentationCancelled,
			RelativePath: req.RelativePath,
			Heading:      req.Heading,
			Reason:       err.Error(),
		}, err
	}
	if req.RequestID == "" {
		req.RequestID = "vopen-" + newShortID()
	}
	if req.Kind == "" {
		req.Kind = "file"
	}

	p := &pendingPresentation{
		req: req,
		ch:  make(chan PresentationAck, 1),
	}

	c.mu.Lock()
	if len(c.subs) == 0 {
		c.mu.Unlock()
		return PresentationAck{
			RequestID:    req.RequestID,
			Status:       PresentationUnavailable,
			Kind:         req.Kind,
			RelativePath: req.RelativePath,
			Heading:      req.Heading,
			Reason:       "vault UI presenter is unavailable",
		}, nil
	}
	c.pending[req.RequestID] = p
	targets := c.snapshotSubscribersLocked()
	c.mu.Unlock()

	c.deliverEvent(targets, PresentationEvent{
		Type:    PresentationEventOpen,
		Request: req,
	})

	timer := time.NewTimer(c.timeout)
	defer timer.Stop()

	select {
	case ack := <-p.ch:
		if ack.RequestID == "" {
			ack.RequestID = req.RequestID
		}
		if ack.Kind == "" {
			ack.Kind = req.Kind
		}
		if ack.RelativePath == "" {
			ack.RelativePath = req.RelativePath
		}
		if ack.Heading == "" {
			ack.Heading = req.Heading
		}
		return ack, nil

	case <-ctx.Done():
		if c.removePending(req.RequestID, p) {
			c.broadcast(PresentationEvent{
				Type:    PresentationEventCancelled,
				Request: req,
			})
		}
		return PresentationAck{
			RequestID:    req.RequestID,
			Status:       PresentationCancelled,
			Kind:         req.Kind,
			RelativePath: req.RelativePath,
			Heading:      req.Heading,
			Reason:       ctx.Err().Error(),
		}, ctx.Err()

	case <-timer.C:
		if c.removePending(req.RequestID, p) {
			c.broadcast(PresentationEvent{
				Type:    PresentationEventCancelled,
				Request: req,
			})
		}
		return PresentationAck{
			RequestID:    req.RequestID,
			Status:       PresentationUnavailable,
			Kind:         req.Kind,
			RelativePath: req.RelativePath,
			Heading:      req.Heading,
			Reason:       fmt.Sprintf("timed out after %s waiting for UI acknowledgement", c.timeout),
		}, ErrPresentationTimeout
	}
}

// Complete resolves a pending presentation request. Returns true if the request
// was still pending and accepted the acknowledgement, or false if it was
// unknown, already completed, timed out, or cancelled.
func (c *PresentationCoordinator) Complete(requestID string, ack PresentationAck) bool {
	if requestID == "" {
		return false
	}
	if ack.Status == "" {
		ack.Status = PresentationOpened
	}
	if ack.RequestID == "" {
		ack.RequestID = requestID
	}

	c.mu.Lock()
	p, ok := c.pending[requestID]
	if ok {
		delete(c.pending, requestID)
	}
	c.mu.Unlock()

	if !ok {
		return false
	}
	select {
	case p.ch <- ack:
	default:
	}
	return true
}

// CancelAll resolves all pending presentation requests as unavailable and
// broadcasts cancellation events (for example, when switching vaults or closing).
func (c *PresentationCoordinator) CancelAll(reason string) {
	if reason == "" {
		reason = "vault presentation cancelled"
	}
	c.mu.Lock()
	pending := make([]*pendingPresentation, 0, len(c.pending))
	for id, p := range c.pending {
		pending = append(pending, p)
		delete(c.pending, id)
	}
	targets := c.snapshotSubscribersLocked()
	c.mu.Unlock()

	for _, p := range pending {
		select {
		case p.ch <- PresentationAck{
			RequestID:    p.req.RequestID,
			Status:       PresentationUnavailable,
			RelativePath: p.req.RelativePath,
			Heading:      p.req.Heading,
			Reason:       reason,
		}:
		default:
		}
		c.deliverEvent(targets, PresentationEvent{
			Type:    PresentationEventCancelled,
			Request: p.req,
		})
	}
}

func (c *PresentationCoordinator) removePending(id string, expected *pendingPresentation) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	cur, ok := c.pending[id]
	if !ok || cur != expected {
		return false
	}
	delete(c.pending, id)
	return true
}

func (c *PresentationCoordinator) snapshotSubscribersLocked() []chan PresentationEvent {
	targets := make([]chan PresentationEvent, 0, len(c.subs))
	for _, ch := range c.subs {
		targets = append(targets, ch)
	}
	return targets
}

func (c *PresentationCoordinator) broadcast(ev PresentationEvent) {
	c.mu.Lock()
	targets := c.snapshotSubscribersLocked()
	c.mu.Unlock()
	c.deliverEvent(targets, ev)
}

func (c *PresentationCoordinator) deliverEvent(targets []chan PresentationEvent, ev PresentationEvent) {
	for _, ch := range targets {
		select {
		case ch <- ev:
		default:
			// Drop oldest event if a subscriber falls behind to avoid deadlocking coordinator.
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- ev:
			default:
			}
		}
	}
}
