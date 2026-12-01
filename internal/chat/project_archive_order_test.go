package chat

import (
	"context"
	"strings"
	"sync"
	"testing"

	"sable/internal/protocol"
	"sable/internal/team"
)

func TestProjectArchiveReconnectRequestsScopedRefresh(t *testing.T) {
	h, service, store, base, _, _ := teamManagerFixture(t)
	ctx := context.Background()
	root := t.TempDir()
	if err := store.SetProjectBots(ctx, "t", "main", root, nil, []string{"worker"}); err != nil {
		t.Fatal(err)
	}
	binding, err := store.CreateProjectContext(ctx, "t", "main", root, "worker")
	if err != nil {
		t.Fatal(err)
	}
	old := &projectArchiveOrderClient{scopedHistoryClient: &scopedHistoryClient{scopedManagerClient: base, binding: binding, searches: make(chan protocol.SearchSessionsRequest, 4), reads: make(chan protocol.ReadSessionRequest, 4)}, archiveStarted: make(chan struct{}), archiveGate: make(chan struct{})}
	host, err := service.Attach(ctx, old)
	if err != nil {
		t.Fatal(err)
	}
	h.manager.useClient(old, host)
	var refreshed team.Context
	var refreshedActor string
	h.manager.OnProjectStateUncertain = func(b team.Context, actor string) { refreshed, refreshedActor = b, actor }
	var result error
	done := false
	h.manager.SetProjectArchived(binding, "main", true, func(err error) { result, done = err, true })
	<-old.archiveStarted
	h.manager.UseClient(newManagerClient())
	close(old.archiveGate)
	h.until(t, func() bool { return done })
	if result == nil || !strings.Contains(result.Error(), "连接已更换") || refreshed.ID != binding.ID || refreshed.Team != binding.Team || refreshedActor != "main" {
		t.Fatalf("uncertain result did not request a scoped refresh: err=%v binding=%+v actor=%q", result, refreshed, refreshedActor)
	}
}

type projectArchiveOrderClient struct {
	*scopedHistoryClient
	started        chan struct{}
	gate           chan struct{}
	archiveStarted chan struct{}
	archiveGate    chan struct{}
	mu             sync.Mutex
	archived       bool
}

func (c *projectArchiveOrderClient) Prompt(ctx context.Context, req protocol.PromptRequest) error {
	close(c.started)
	<-c.gate
	c.mu.Lock()
	c.archived = false // Sidecar restores the scoped session on acceptance.
	c.mu.Unlock()
	return c.managerClient.Prompt(ctx, req)
}

func (c *projectArchiveOrderClient) SetSessionArchived(_ context.Context, req protocol.SetSessionArchivedRequest) error {
	if c.archiveGate != nil && req.Archived {
		close(c.archiveStarted)
		<-c.archiveGate
	}
	c.mu.Lock()
	c.archived = req.Archived
	c.mu.Unlock()
	return nil
}

func TestProjectPromptWaitsForEarlierArchive(t *testing.T) {
	h, service, store, base, _, _ := teamManagerFixture(t)
	ctx := context.Background()
	root := t.TempDir()
	if err := store.SetProjectBots(ctx, "t", "main", root, nil, []string{"worker"}); err != nil {
		t.Fatal(err)
	}
	binding, err := store.CreateProjectContext(ctx, "t", "main", root, "worker")
	if err != nil {
		t.Fatal(err)
	}
	c := &projectArchiveOrderClient{scopedHistoryClient: &scopedHistoryClient{scopedManagerClient: base, binding: binding, searches: make(chan protocol.SearchSessionsRequest, 4), reads: make(chan protocol.ReadSessionRequest, 4)}, started: make(chan struct{}), gate: make(chan struct{}), archiveStarted: make(chan struct{}), archiveGate: make(chan struct{})}
	host, err := service.Attach(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	h.manager.useClient(c, host)
	ch, err := h.manager.OpenTeam(binding, "main", team.Run{})
	if err != nil {
		t.Fatal(err)
	}
	ch.SetTeamMainActor(binding.Team, "main")
	ch.SetProjectViewer(binding.Team, "main")
	h.ready(t, ch)
	done := false
	h.manager.SetProjectArchived(binding, "main", true, func(err error) {
		if err != nil {
			t.Error(err)
		}
		done = true
	})
	<-c.archiveStarted
	ch.SendPrompt("归档后继续")
	if h.manager.archiveAcceptance[binding.SessionID] == nil {
		t.Fatal("prompt did not retain prior archive")
	}
	close(c.archiveGate)
	h.until(t, func() bool { return done })
	<-c.started
	close(c.gate)
	h.prompt(t)
	h.until(t, func() bool { return !ch.ProjectArchived() && !h.manager.archiving[binding.SessionID] })
	c.mu.Lock()
	archived := c.archived
	c.mu.Unlock()
	if archived {
		t.Fatal("later project prompt did not restore the session")
	}
}

func TestProjectArchiveWaitsForEarlierPromptAcceptance(t *testing.T) {
	h, service, store, base, _, _ := teamManagerFixture(t)
	ctx := context.Background()
	root := t.TempDir()
	if err := store.SetProjectBots(ctx, "t", "main", root, nil, []string{"worker"}); err != nil {
		t.Fatal(err)
	}
	binding, err := store.CreateProjectContext(ctx, "t", "main", root, "worker")
	if err != nil {
		t.Fatal(err)
	}
	c := &projectArchiveOrderClient{scopedHistoryClient: &scopedHistoryClient{scopedManagerClient: base, binding: binding, searches: make(chan protocol.SearchSessionsRequest, 4), reads: make(chan protocol.ReadSessionRequest, 4)}, started: make(chan struct{}), gate: make(chan struct{})}
	host, err := service.Attach(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	h.manager.useClient(c, host)
	ch, err := h.manager.OpenTeam(binding, "main", team.Run{})
	if err != nil {
		t.Fatal(err)
	}
	ch.SetTeamMainActor(binding.Team, "main")
	ch.SetProjectViewer(binding.Team, "main")
	h.ready(t, ch)
	ch.SendPrompt("项目任务")
	<-c.started
	done := false
	h.manager.SetProjectArchived(binding, "main", true, func(err error) {
		if err != nil {
			t.Error(err)
		}
		done = true
	})
	if !h.manager.archiving[binding.SessionID] || len(h.manager.promptAcceptance[binding.SessionID]) == 0 {
		t.Fatal("project archive did not wait for prompt")
	}
	close(c.gate)
	h.until(t, func() bool { return done })
	c.mu.Lock()
	archived := c.archived
	c.mu.Unlock()
	if !archived || !ch.ProjectArchived() {
		t.Fatal("project archive was overwritten by the older prompt")
	}
}
