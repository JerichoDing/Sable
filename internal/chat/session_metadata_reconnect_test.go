package chat

import (
	"context"
	"strings"
	"sync"
	"testing"

	"sable/internal/protocol"
)

type heldMetadataClient struct {
	*managerClient
	started chan struct{}
	release chan struct{}
}

type archiveStateClient struct {
	*managerClient
	mu       sync.Mutex
	archived bool
}

func (c *archiveStateClient) ListSessions(_ context.Context, req protocol.ListSessionsRequest) (protocol.ListSessionsResponse, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return protocol.ListSessionsResponse{Sessions: []protocol.SessionInfo{{ID: "session", Cwd: req.ProjectRoot, Name: "会话", Archived: c.archived}}}, nil
}

type delayedReconnectArchiveClient struct {
	*historyTestClient
	started, release chan struct{}
	current          *archiveStateClient
}

func (c *delayedReconnectArchiveClient) SetSessionArchived(_ context.Context, req protocol.SetSessionArchivedRequest) error {
	close(c.started)
	<-c.release
	c.current.mu.Lock()
	c.current.archived = req.Archived
	c.current.mu.Unlock()
	return nil
}

func TestArchiveReconnectRefreshesLateCommittedState(t *testing.T) {
	for _, archived := range []bool{true, false} {
		t.Run(map[bool]string{true: "archive", false: "restore"}[archived], func(t *testing.T) {
			h := managerFixture(t)
			current := &archiveStateClient{managerClient: newManagerClient(), archived: !archived}
			old := &delayedReconnectArchiveClient{historyTestClient: &historyTestClient{managerClient: h.client}, started: make(chan struct{}), release: make(chan struct{}), current: current}
			defer old.Close()
			h.manager.UseClient(old)
			root := t.TempDir()
			ch := h.manager.Open(root, "session", nil)
			h.ready(t, ch)
			ch.input = "保留草稿"
			var result error
			completed := false
			h.manager.archiveSession(ch, root, "session", archived, func(err error) { result, completed = err, true })
			<-old.started
			h.manager.UseClient(current)
			h.ready(t, ch)
			h.until(t, func() bool { return h.manager.refreshing[root] == 0 && ch.archived == !archived })
			close(old.release)
			h.until(t, func() bool { return completed && h.manager.refreshing[root] == 0 })
			if result == nil || !strings.Contains(result.Error(), "连接已更换") || ch.archived != archived || ch.input != "保留草稿" {
				t.Fatalf("late archive did not refresh authoritative state: err=%v archived=%v draft=%q", result, ch.archived, ch.input)
			}
		})
	}
}

func (c *heldMetadataClient) MoveSession(context.Context, protocol.MoveSessionRequest) error {
	close(c.started)
	<-c.release
	return nil
}

func (c *heldMetadataClient) RenameSession(context.Context, protocol.RenameSessionRequest) error {
	close(c.started)
	<-c.release
	return nil
}

func (c *heldMetadataClient) SetSessionPinned(context.Context, protocol.SetSessionPinnedRequest) error {
	close(c.started)
	<-c.release
	return nil
}

type currentMetadataClient struct{ *managerClient }

func (c *currentMetadataClient) ListSessions(_ context.Context, req protocol.ListSessionsRequest) (protocol.ListSessionsResponse, error) {
	group := req.ProjectRoot
	return protocol.ListSessionsResponse{Sessions: []protocol.SessionInfo{{ID: "session", Cwd: req.ProjectRoot, Name: "当前名称", GroupRoot: &group}}}, nil
}

func TestSessionMetadataLateCompletionAfterReconnect(t *testing.T) {
	for _, action := range []string{"move", "rename", "pin"} {
		t.Run(action, func(t *testing.T) {
			h := managerFixture(t)
			old := &heldMetadataClient{managerClient: h.client, started: make(chan struct{}), release: make(chan struct{})}
			defer old.Close()
			h.manager.UseClient(old)
			root, destination := t.TempDir(), t.TempDir()
			ch := h.manager.Open(root, "session", nil)
			h.ready(t, ch)
			ch.input = "保留草稿"
			var result error
			completed := false
			done := func(err error) { result, completed = err, true }
			switch action {
			case "move":
				h.manager.moveSession(ch, sessionMeta{id: "session", projectRoot: root}, destination, done)
			case "rename":
				h.manager.renameSession(ch, root, "session", "过期名称", done)
			case "pin":
				h.manager.pinSession(ch, root, "session", true, done)
			}
			<-old.started
			current := &currentMetadataClient{managerClient: newManagerClient()}
			h.manager.UseClient(current)
			h.ready(t, ch)
			h.until(t, func() bool { return h.manager.refreshing[root] == 0 && ch.currentTitle() == "当前名称" })
			close(old.release)
			h.until(t, func() bool { return completed && h.manager.refreshing[root] == 0 })
			if result == nil || !strings.Contains(result.Error(), "连接已更换") {
				t.Fatalf("late result was accepted: %v", result)
			}
			if ch.ActiveSessionGroup() != root || ch.currentTitle() != "当前名称" || ch.pinned || ch.input != "保留草稿" {
				t.Fatal("late result overwrote current metadata or draft")
			}
		})
	}
}
