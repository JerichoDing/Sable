package chat

import (
	"context"
	"sync"
	"testing"

	"sable/internal/protocol"
)

type metadataSearchClient struct {
	*historyTestClient
	mu     sync.Mutex
	group  string
	pinned bool
}

func (c *metadataSearchClient) SearchSessions(_ context.Context, req protocol.SearchSessionsRequest) (protocol.SearchSessionsResponse, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	group := c.group
	return protocol.SearchSessionsResponse{Sessions: []protocol.SessionInfo{{ID: "stored", Cwd: req.ProjectRoots[0], Name: "计划", GroupRoot: &group, Pinned: c.pinned}}, Total: 1, NextOffset: -1}, nil
}

func (c *metadataSearchClient) ListSessions(_ context.Context, req protocol.ListSessionsRequest) (protocol.ListSessionsResponse, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	group := c.group
	return protocol.ListSessionsResponse{Sessions: []protocol.SessionInfo{{ID: "stored", Cwd: req.ProjectRoot, Name: "计划", GroupRoot: &group, Pinned: c.pinned}}}, nil
}

func (c *metadataSearchClient) MoveSession(_ context.Context, req protocol.MoveSessionRequest) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.group = req.GroupRoot
	return nil
}

func (c *metadataSearchClient) SetSessionPinned(_ context.Context, req protocol.SetSessionPinnedRequest) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pinned = req.Pinned
	return nil
}

func TestOpenHistorySearchTracksMoveAndPin(t *testing.T) {
	h := managerFixture(t)
	root, destination := t.TempDir(), t.TempDir()
	client := &metadataSearchClient{historyTestClient: &historyTestClient{managerClient: h.client}, group: root}
	h.manager.UseClient(client)
	ch := h.manager.Open(root, "stored", nil)
	h.ready(t, ch)
	ch.input = "保留草稿"
	ch.OpenNavigationSearch("计划")
	h.until(t, func() bool { return !ch.historySearch.loading && len(ch.historySearch.rows) == 1 })
	if group := sessionGroup(ch.historySearch.rows[0]); group != root {
		t.Fatalf("initial group = %q", group)
	}
	moved := false
	h.manager.moveSession(ch, sessionMeta{id: "stored", projectRoot: root}, destination, func(err error) {
		if err != nil {
			t.Error(err)
		}
		moved = true
	})
	h.until(t, func() bool {
		return moved && !ch.historySearch.loading && len(ch.historySearch.rows) == 1 && sessionGroup(ch.historySearch.rows[0]) == destination
	})
	pinned := false
	h.manager.pinSession(ch, root, "stored", true, func(err error) {
		if err != nil {
			t.Error(err)
		}
		pinned = true
	})
	h.until(t, func() bool {
		return pinned && !ch.historySearch.loading && len(ch.historySearch.rows) == 1 && ch.historySearch.rows[0].pinned
	})
	if !ch.navigationSearchOpen || ch.navigationQuery != "计划" || ch.input != "保留草稿" {
		t.Fatal("refresh lost the search or draft")
	}
}
