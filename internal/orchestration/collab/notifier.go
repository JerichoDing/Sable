package collab

import "sync"

// Notifier provides zero-polling, channel-based wakeups keyed by parent session ID.
// Waiters subscribe before inspecting coordinator state, so state transitions can
// never be missed between predicate checks and blocking selects.
type Notifier struct {
	mu       sync.Mutex
	channels map[string]chan struct{}
}

// NewNotifier constructs a Notifier.
func NewNotifier() *Notifier {
	return &Notifier{channels: map[string]chan struct{}{}}
}

// Subscribe returns a channel that will be closed the next time Notify(parentID)
// is called. Callers must call Subscribe before evaluating their wait predicate.
func (n *Notifier) Subscribe(parentID string) <-chan struct{} {
	n.mu.Lock()
	defer n.mu.Unlock()
	ch := n.channels[parentID]
	if ch == nil {
		ch = make(chan struct{})
		n.channels[parentID] = ch
	}
	return ch
}

// Notify wakes all waiters currently subscribed to parentID.
func (n *Notifier) Notify(parentID string) {
	n.mu.Lock()
	ch := n.channels[parentID]
	if ch != nil {
		delete(n.channels, parentID)
		close(ch)
	}
	n.mu.Unlock()
}

// NotifyAll wakes every waiter across all parent sessions (used on shutdown).
func (n *Notifier) NotifyAll() {
	n.mu.Lock()
	for id, ch := range n.channels {
		delete(n.channels, id)
		close(ch)
	}
	n.mu.Unlock()
}
