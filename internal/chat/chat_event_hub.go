package chat

import (
	"reflect"
	"sync"

	"mygo-pilot/internal/protocol"
)

// eventHub is the one consumer of a shared Client event stream. A Chat gets a
// private subscription, so a split view cannot steal events belonging to its
// sibling while filtering by session ID.
type eventHub struct {
	client Client
	key    Client
	mu     sync.Mutex
	subs   map[*Chat]*eventSubscription
	start  sync.Once
	ended  bool
}

type eventSubscription struct {
	events chan protocol.Event
	done   chan struct{}
}

var sharedEventHubs = struct {
	sync.Mutex
	byClient map[Client]*eventHub
}{byClient: make(map[Client]*eventHub)}

func eventHubFor(c Client) *eventHub {
	if c == nil || !reflect.TypeOf(c).Comparable() || c.Events() == nil {
		return nil
	}
	sharedEventHubs.Lock()
	defer sharedEventHubs.Unlock()
	if h := sharedEventHubs.byClient[c]; h != nil {
		return h
	}
	h := &eventHub{client: c, key: c, subs: make(map[*Chat]*eventSubscription)}
	sharedEventHubs.byClient[c] = h
	return h
}

func (h *eventHub) subscribe(ch *Chat) *eventSubscription {
	sub := &eventSubscription{events: make(chan protocol.Event, 256), done: make(chan struct{})}
	h.mu.Lock()
	if h.ended {
		close(sub.events)
	} else {
		h.subs[ch] = sub
	}
	h.mu.Unlock()
	ch.mu.Lock()
	ch.eventHub = h
	ch.mu.Unlock()
	h.start.Do(func() { go h.run() })
	return sub
}

func (h *eventHub) unsubscribe(ch *Chat) {
	h.mu.Lock()
	sub := h.subs[ch]
	delete(h.subs, ch)
	h.mu.Unlock()
	if sub != nil {
		close(sub.done)
	}
	ch.mu.Lock()
	if ch.eventHub == h {
		ch.eventHub = nil
	}
	ch.mu.Unlock()
}

func (h *eventHub) run() {
	for e := range h.client.Events() {
		h.mu.Lock()
		subs := make([]*eventSubscription, 0, len(h.subs))
		for _, sub := range h.subs {
			subs = append(subs, sub)
		}
		h.mu.Unlock()
		for _, sub := range subs {
			select {
			case <-sub.done:
			case sub.events <- e:
			}
		}
	}
	h.mu.Lock()
	h.ended = true
	subs := make([]*eventSubscription, 0, len(h.subs))
	for _, sub := range h.subs {
		subs = append(subs, sub)
	}
	h.subs = make(map[*Chat]*eventSubscription)
	h.mu.Unlock()
	for _, sub := range subs {
		close(sub.events)
	}
	sharedEventHubs.Lock()
	if sharedEventHubs.byClient[h.key] == h {
		delete(sharedEventHubs.byClient, h.key)
	}
	sharedEventHubs.Unlock()
}
