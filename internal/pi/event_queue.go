package pi

import (
	"sync"

	"mygo-pilot/internal/protocol"
)

// eventQueue decouples the socket reader from UI rendering. RPC responses must
// still be read while the UI is waiting for that RPC, even during a large replay.
// Only the pump closes out; socket failure drains already received events first.
type eventQueue struct {
	mu       sync.Mutex
	pending  []protocol.Event
	finished bool
	wake     chan struct{}
	stop     chan struct{}
	stopOnce sync.Once
	out      chan protocol.Event
}

func newEventQueue() *eventQueue {
	q := &eventQueue{wake: make(chan struct{}, 1), stop: make(chan struct{}), out: make(chan protocol.Event, 256)}
	go q.run()
	return q
}

func (q *eventQueue) push(e protocol.Event) {
	q.mu.Lock()
	if !q.finished {
		q.pending = append(q.pending, e)
	}
	q.mu.Unlock()
	q.signal()
}

func (q *eventQueue) signal() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (q *eventQueue) finish() {
	q.mu.Lock()
	q.finished = true
	q.mu.Unlock()
	q.signal()
}

// Explicit application shutdown has no consumer left; release the pump.
func (q *eventQueue) cancel() {
	q.finish()
	q.stopOnce.Do(func() { close(q.stop) })
}

func (q *eventQueue) run() {
	defer close(q.out)
	defer func() { q.mu.Lock(); q.pending = nil; q.mu.Unlock() }()
	for {
		q.mu.Lock()
		batch, finished := q.pending, q.finished
		q.pending = nil
		q.mu.Unlock()
		for i := range batch {
			select {
			case q.out <- batch[i]:
				batch[i] = protocol.Event{}
			case <-q.stop:
				return
			}
		}
		if finished {
			return
		}
		select {
		case <-q.wake:
		case <-q.stop:
			return
		}
	}
}
