package chat

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"sable/internal/protocol"
)

type heldArchivedHistory struct {
	*historyTestClient
	started chan struct{}
	release chan struct{}
}

func (c *heldArchivedHistory) ReadSession(ctx context.Context, req protocol.ReadSessionRequest) (protocol.ReadSessionResponse, error) {
	close(c.started)
	<-c.release
	return c.historyTestClient.ReadSession(ctx, req)
}

func TestSidebarArchivedSessionOpensComposerAndRestoresOnSend(t *testing.T) {
	h, c := historyFixture(t)
	root := t.TempDir()
	c.lock.Lock()
	c.archived = true
	c.lock.Unlock()
	h.client.replay = true
	viewer := h.manager.Open(root, "current", nil)
	h.ready(t, viewer)
	h.manager.Refresh(root)
	h.until(t, func() bool { return h.manager.refreshing[root] == 0 })
	viewer.input = "另一会话的草稿"
	current := viewer
	h.manager.OnSelect = func(_, target *Chat) { current = target; h.manager.Show(target) }
	tt := ui.NewTester(func(ctx *ui.Context) {
		ui.Row(ctx).Fill().Children(func() {
			ui.Column(ctx).Width(280).FillHeight().Children(func() { current.SidebarFilteredSessions(ctx, "", "archived") })
			ui.Box(ctx).Grow(1).Fill().Children(func() { current.ViewCompact(ctx) })
		})
	}, 960, 700)
	tt.Frame()
	if err := tt.Click("会话 history"); err != nil {
		t.Fatal(err)
	}
	h.ready(t, current)
	tt.Frame()
	if current == viewer || current.history.only || !current.archived || !tt.Focused("消息输入") || viewer.input != "另一会话的草稿" {
		t.Fatalf("open: only=%v archived=%v", current.history.only, current.archived)
	}
	if len(current.messages) != 1 || current.messages[0].text != "restored" {
		t.Fatal("full SDK history was not replayed")
	}
	c.lock.Lock()
	archived := c.archived
	c.lock.Unlock()
	if !archived {
		t.Fatal("opening restored the archive before sending")
	}
	tt.Type("继续讨论")
	if err := tt.Click("发送"); err != nil {
		t.Fatal(err)
	}
	request := h.prompt(t)
	if request.SessionID != "stored" || request.Text != "继续讨论" {
		t.Fatalf("prompt: %+v", request)
	}
	h.until(t, func() bool { return !current.archived && !h.manager.archiving["stored"] })
	c.lock.Lock()
	archived = c.archived
	c.lock.Unlock()
	if archived || viewer.input != "另一会话的草稿" {
		t.Fatal("accepted prompt failed to restore or changed another draft")
	}
}

func TestSearchOpensConversationForSending(t *testing.T) {
	for _, archived := range []bool{false, true} {
		t.Run(map[bool]string{false: "active", true: "archived"}[archived], func(t *testing.T) {
			h, c := historyFixture(t)
			root := t.TempDir()
			c.lock.Lock()
			c.archived = archived
			c.lock.Unlock()
			h.client.replay = true
			viewer := h.manager.Open(root, "current", nil)
			h.ready(t, viewer)
			viewer.input = "另一会话的草稿"
			current := viewer
			h.manager.OnSelect = func(_, target *Chat) { current = target; h.manager.Show(target) }
			h.manager.Show(viewer)
			viewer.OpenNavigationSearch("history")
			h.until(t, func() bool { return !viewer.historySearch.loading && len(viewer.historySearch.rows) == 1 })
			tt := ui.NewTester(func(ctx *ui.Context) {
				current.ViewCompact(ctx)
				current.NavigationSearch(ctx)
			}, 960, 700)
			tt.Frame()
			if err := tt.Click("会话 history"); err != nil {
				t.Fatal(err)
			}
			h.ready(t, current)
			tt.Frame()
			if current == viewer || current.history.only || current.archived != archived || !tt.Focused("消息输入") || viewer.input != "另一会话的草稿" {
				t.Fatal("search did not open the selected conversation with its composer")
			}
			c.lock.Lock()
			beforeSend := c.archived
			c.lock.Unlock()
			if beforeSend != archived {
				t.Fatal("opening changed archive status")
			}
			tt.Type("继续讨论")
			if err := tt.Click("发送"); err != nil {
				t.Fatal(err)
			}
			req := h.prompt(t)
			if req.SessionID != "stored" || req.Text != "继续讨论" {
				t.Fatalf("prompt: %+v", req)
			}
			if archived {
				h.until(t, func() bool { return !current.archived && !h.manager.archiving["stored"] })
			}
		})
	}
}

func TestSidebarArchivedOpenSupersedesPendingReadOnlyPreview(t *testing.T) {
	h := managerFixture(t)
	client := &heldArchivedHistory{historyTestClient: &historyTestClient{managerClient: h.client}, started: make(chan struct{}), release: make(chan struct{})}
	client.archived = true
	h.client.replay = true
	h.manager.UseClient(client)
	root := t.TempDir()
	preview := h.manager.Inspect(root, "stored")
	<-client.started
	preview.input = "未发送草稿"
	opened := h.manager.OpenConversation(root, "stored")
	if opened != preview {
		t.Fatal("opened a second model for the same session")
	}
	h.ready(t, opened)
	h.until(t, func() bool { return h.manager.refreshing[root] == 0 })
	for len(h.ui) > 0 {
		(<-h.ui)()
	}
	close(client.release)
	select {
	case job := <-h.ui:
		job()
	case <-time.After(5 * time.Second):
		t.Fatal("late history result was not dispatched")
	}
	if opened.history.only || opened.input != "未发送草稿" || len(opened.messages) != 1 || opened.messages[0].text != "restored" {
		t.Fatal("late preview replaced resumed history or draft")
	}
}

func TestSidebarArchivedOpenFailureKeepsArchiveAndDraft(t *testing.T) {
	h, client := historyFixture(t)
	root := t.TempDir()
	client.lock.Lock()
	client.archived = true
	client.lock.Unlock()
	preview := h.manager.Inspect(root, "stored")
	h.until(t, func() bool { return !preview.history.loading })
	preview.input = "未发送草稿"
	client.failRestore = true
	opened := h.manager.OpenConversation(root, "stored")
	h.ready(t, opened)
	client.lock.Lock()
	archived := client.archived
	client.lock.Unlock()
	if !archived || !opened.history.only || opened.history.err == "" || opened.input != "未发送草稿" {
		t.Fatal("failed resume changed archive status or lost the draft")
	}
}
