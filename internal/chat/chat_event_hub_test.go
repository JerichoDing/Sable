package chat

import (
	"fmt"
	"testing"
	"time"

	"mygo-pilot/internal/protocol"
)

func takeHubEvent(t *testing.T, events <-chan protocol.Event) protocol.Event {
	t.Helper()
	select {
	case e, ok := <-events:
		if !ok {
			t.Fatal("subscription closed early")
		}
		return e
	case <-time.After(2 * time.Second):
		t.Fatal("shared event stream lost an event")
	}
	return protocol.Event{}
}

func TestUIAuditSharedEventsBroadcastAndUnsubscribe(t *testing.T) {
	client := newEventsClient()
	primary, secondary := New("a"), New("b")
	hub := eventHubFor(client)
	left, right := hub.subscribe(primary), eventHubFor(client).subscribe(secondary)
	for i := 0; i < 64; i++ {
		want := protocol.Event{SessionID: fmt.Sprintf("session-%d", i%2), Type: protocol.EventMessageDelta, Text: fmt.Sprint(i)}
		client.events <- want
		for _, sub := range []*eventSubscription{left, right} {
			got := takeHubEvent(t, sub.events)
			if got.SessionID != want.SessionID || got.Text != want.Text {
				t.Fatalf("event stolen/reordered: %+v != %+v", got, want)
			}
		}
	}
	secondary.Close()
	select {
	case <-right.done:
	default:
		t.Fatal("closing split chat did not release subscription")
	}
	client.events <- protocol.Event{Text: "primary continues"}
	if takeHubEvent(t, left.events).Text != "primary continues" {
		t.Fatal("closed sibling interferes with primary")
	}
	close(client.events)
	select {
	case _, ok := <-left.events:
		if ok {
			t.Fatal("unexpected residual event")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("transport close not propagated")
	}
	primary.Close()
}

func TestUIAuditDefaultModelDoesNotRelabelExistingSession(t *testing.T) {
	ch := New("alpha/one")
	ch.client = newFakeClient()
	ch.NewSession()
	ch.appendUser("existing", nil)
	ch.SetDefaultModel("beta/two")
	if ch.newReply().model != "alpha/one" {
		t.Fatal("next-session default relabelled current execution")
	}
	ch.NewSession()
	if ch.newReply().model != "beta/two" {
		t.Fatal("new session did not use chosen default")
	}
}

func TestUIAuditCompactionBlocksContextChanges(t *testing.T) {
	ch := New("alpha/one")
	fake := newFakeClient()
	ch.client = fake
	ch.sessionID = "original"
	ch.compacting = true
	ch.NewSession()
	ch.openSession("other")
	ch.NewSessionIn("/tmp/other")
	ch.switchModel("beta/two")
	if ch.sessionID != "original" || ch.model != "alpha/one" || len(fake.createdReqs) != 0 {
		t.Fatal("in-flight compaction crossed session context")
	}
}
