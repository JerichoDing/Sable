package chat

import (
	"context"
	"testing"
	"time"

	"sable/internal/protocol"
)

type delayedHistoryClient struct {
	*historyTestClient
	release chan struct{}
}

type replacementHistoryClient struct{ *historyTestClient }

func (c *replacementHistoryClient) ReadSession(_ context.Context, req protocol.ReadSessionRequest) (protocol.ReadSessionResponse, error) {
	return protocol.ReadSessionResponse{Events: []protocol.Event{{Type: protocol.EventMessageEnd, SessionID: req.SessionID, Role: "user", Text: "新连接的消息", Replay: true}}, NextOffset: -1, Revision: "new"}, nil
}

func (c *replacementHistoryClient) SearchSessions(_ context.Context, req protocol.SearchSessionsRequest) (protocol.SearchSessionsResponse, error) {
	return protocol.SearchSessionsResponse{Sessions: []protocol.SessionInfo{{ID: "stored", Cwd: req.ProjectRoots[0], Name: "新连接的结果"}}, NextOffset: -1, Total: 1}, nil
}

func TestHistoryInFlightReadMovesToReplacementConnection(t *testing.T) {
	for _, search := range []bool{false, true} {
		t.Run(map[bool]string{false: "transcript", true: "search"}[search], func(t *testing.T) {
			h := managerFixture(t)
			old := &delayedHistoryClient{historyTestClient: &historyTestClient{managerClient: h.client}, release: make(chan struct{})}
			defer old.Close()
			h.manager.UseClient(old)
			ch := New("")
			ch.manager, ch.projectRoot, ch.sessionID = h.manager, t.TempDir(), "stored"
			ch.history.only, ch.input = true, "保留草稿"
			h.manager.views[ch.sessionID] = ch
			if search {
				ch.navigationSearchOpen = true
				ch.searchHistory(false)
			} else {
				h.manager.readHistory(ch, true)
			}
			next := &replacementHistoryClient{historyTestClient: &historyTestClient{managerClient: newManagerClient()}}
			h.manager.UseClient(next)
			h.until(t, func() bool {
				if search {
					return !ch.historySearch.loading && len(ch.historySearch.rows) == 1
				}
				return !ch.history.loading && len(ch.messages) == 1
			})
			if search && ch.historySearch.rows[0].name != "新连接的结果" || !search && ch.messages[0].text != "新连接的消息" {
				t.Fatal("replacement connection did not supply the current result")
			}
			h.until(t, func() bool { return h.manager.refreshing[ch.projectRoot] == 0 })
			for len(h.ui) > 0 {
				(<-h.ui)()
			}
			close(old.release)
			select {
			case fn := <-h.ui:
				fn()
			case <-time.After(5 * time.Second):
				t.Fatal("old result was not dispatched")
			}
			if ch.input != "保留草稿" || search && (ch.historySearch.loading || ch.historySearch.rows[0].name != "新连接的结果") || !search && (ch.history.loading || ch.messages[0].text != "新连接的消息") {
				t.Fatal("old connection overwrote the replacement result or draft")
			}
		})
	}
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
