package chat

import (
	"context"
	"testing"
	"time"

	"mygo-pilot/internal/protocol"
)

type delayedHistoryClient struct {
	*historyTestClient
	release chan struct{}
}

func (c *delayedHistoryClient) ReadSession(ctx context.Context, req protocol.ReadSessionRequest) (protocol.ReadSessionResponse, error) {
	<-c.release
	return c.historyTestClient.ReadSession(ctx, req)
}
func (c *delayedHistoryClient) SearchSessions(ctx context.Context, req protocol.SearchSessionsRequest) (protocol.SearchSessionsResponse, error) {
	<-c.release
	return c.historyTestClient.SearchSessions(ctx, req)
}

func TestHistoryDisconnectReleasesBusyAndRejectsLateResponses(t *testing.T) {
	for _, search := range []bool{false, true} {
		t.Run(map[bool]string{false: "transcript", true: "search"}[search], func(t *testing.T) {
			callbacks := make(chan func(), 10)
			m := NewManager(nil, nil, func(fn func()) { callbacks <- fn })
			client := &delayedHistoryClient{historyTestClient: &historyTestClient{managerClient: newManagerClient()}, release: make(chan struct{})}
			m.client = client
			ch := New("")
			ch.manager, ch.projectRoot, ch.sessionID = m, t.TempDir(), "stored"
			ch.history.only = true
			ch.input = "unsent draft"
			m.views[ch.sessionID] = ch
			if search {
				ch.searchHistory(false)
			} else {
				m.readHistory(ch, true)
			}
			m.disconnect(client)
			busy := ch.history.loading || ch.historySearch.loading
			close(client.release)
			// The sole queued callback is the deliberately delayed read/search result.
			select {
			case fn := <-callbacks:
				fn()
			case <-time.After(5 * time.Second):
				t.Fatal("missing delayed result")
			}
			if busy {
				t.Error("disconnect left history controls busy")
			}
			if len(ch.messages) != 0 || len(ch.historySearch.rows) != 0 {
				t.Error("disconnected client replaced current history")
			}
			if ch.input != "unsent draft" {
				t.Error("disconnect discarded composer draft")
			}
			if search && ch.historySearch.err == "" || !search && ch.history.err == "" {
				t.Error("disconnect did not expose retryable read error")
			}
			replacement := &historyTestClient{managerClient: newManagerClient()}
			m.client = replacement
			defer replacement.Close()
			if search {
				ch.searchHistory(false)
			} else {
				m.readHistory(ch, true)
			}
			select {
			case fn := <-callbacks:
				fn()
			case <-time.After(5 * time.Second):
				t.Fatal("retry remained blocked")
			}
			if search && (len(ch.historySearch.rows) != 1 || ch.historySearch.err != "") || !search && (len(ch.messages) != 2 || ch.history.err != "") {
				t.Error("reconnected history retry failed")
			}
		})
	}
}
