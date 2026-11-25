package chat

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/team"
)

type testObserver struct {
	mu     sync.Mutex
	closed bool
	events chan protocol.Event
}

func (o *testObserver) HandleEvent(e protocol.Event) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if !o.closed {
		o.events <- e
	}
	return nil
}
func (o *testObserver) Disconnect() error { o.mu.Lock(); o.closed = true; o.mu.Unlock(); return nil }

func TestManagerObserverPersistsWithoutWaitingForUIAndDisconnects(t *testing.T) {
	h := managerFixture(t)
	o := &testObserver{events: make(chan protocol.Event, 8)}
	h.manager.useClient(h.client, o)
	want := protocol.Event{Type: protocol.EventSessionEnd, SessionID: "team-not-a-chat-view", RunID: "run", Outcome: "succeeded"}
	h.client.events <- want
	// Do not drain the UI queue. Product persistence does not depend on a
	// visible chat, a window redraw or the UI thread being available.
	select {
	case got := <-o.events:
		if got.Type != want.Type || got.SessionID != want.SessionID || got.RunID != want.RunID || got.Outcome != want.Outcome {
			t.Fatal(got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("observer waited for UI")
	}
	next := newManagerClient()
	h.manager.useClient(next, &testObserver{events: make(chan protocol.Event, 8)})
	o.mu.Lock()
	closed := o.closed
	o.mu.Unlock()
	if !closed {
		t.Fatal("old connection observer stayed active")
	}
	h.manager.Close()
	_ = h.client.Close()
}

func TestManagerAttachesObserverBeforePublishingConnection(t *testing.T) {
	h := managerFixture(t)
	original := dial
	t.Cleanup(func() { dial = original })
	client := &configuredManagerClient{h.client}
	dial = func(context.Context) (Client, error) { return client, nil }
	o := &testObserver{events: make(chan protocol.Event, 8)}
	h.manager.AttachObserver = func(ctx context.Context, c Client) (EventObserver, error) {
		if c != client || h.manager.Client() != nil {
			t.Error("connection published before observer")
		}
		return o, nil
	}
	h.manager.Connect()
	h.until(t, func() bool { return h.manager.Client() != nil })
	h.manager.Close()
	o.mu.Lock()
	closed := o.closed
	o.mu.Unlock()
	if !closed {
		t.Fatal("shutdown did not close observer")
	}
}

func TestManagerSingleReaderCommitsTeamHostTerminal(t *testing.T) {
	h := managerFixture(t)
	ctx := context.Background()
	service := team.NewService(filepath.Join(t.TempDir(), "team.db"))
	defer service.Close()
	host, err := service.Attach(ctx, h.client)
	if err != nil {
		t.Fatal(err)
	}
	store, _, err := service.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Bootstrap(ctx, "team", "Team", "main", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateContext(ctx, "team", "main", "main", "context"); err != nil {
		t.Fatal(err)
	}
	h.manager.useClient(h.client, host)
	if _, err := host.Submit(ctx, "team", "main", "context", "run", "request", team.Prompt{Text: "test"}); err != nil {
		t.Fatal(err)
	}
	prompt := h.prompt(t)
	h.client.events <- protocol.Event{Type: protocol.EventSessionEnd, SessionID: prompt.SessionID, RunID: prompt.RunID, Outcome: "succeeded", Messages: []protocol.RunMessageRef{{EntryID: "sdk-entry", Role: "assistant"}}}
	h.until(t, func() bool {
		r, err := store.Run(ctx, "team", "run")
		if err != nil {
			t.Fatal(err)
		}
		return r.State == "succeeded"
	})
	h.manager.Close()
}
