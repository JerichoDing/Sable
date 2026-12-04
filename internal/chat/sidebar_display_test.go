package chat

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"sable/internal/protocol"
	"sable/internal/theme"
)

func TestSidebarSearchDistinguishesSessionGroups(t *testing.T) {
	h := managerFixture(t)
	h.manager.UseClient(h.client)
	root := t.TempDir()
	ch := h.manager.Open(root, "current", nil)
	h.ready(t, ch)
	h.until(t, func() bool { return h.manager.refreshing[root] == 0 })
	alpha, beta, independent := filepath.Join(root, "Alpha"), filepath.Join(root, "Beta"), ""
	h.manager.directory[root] = []sessionMeta{
		{id: "one", projectRoot: root, groupRoot: &alpha, name: "相同标题", firstMessage: "摘要"},
		{id: "two", projectRoot: root, groupRoot: &beta, name: "相同标题", firstMessage: "摘要", archived: true},
		{id: "three", projectRoot: root, groupRoot: &independent, name: "相同标题", firstMessage: "摘要"},
	}
	h.manager.updateDirectory(root)
	matches := ch.SidebarSessionMatches("相同标题")
	byID := map[string]NavigationSearchItem{}
	for _, match := range matches {
		byID[match.SessionID] = match
	}
	if len(byID) != 3 || !strings.Contains(byID["one"].Subtitle, "Alpha") || !strings.Contains(byID["two"].Subtitle, "Beta") || !strings.Contains(byID["two"].Subtitle, "已归档") || !strings.Contains(byID["three"].Subtitle, "独立对话") {
		t.Fatalf("same-title conversations lost their group or archive context: %+v", matches)
	}
	var selected *Chat
	h.manager.OnSelect = func(_, target *Chat) { selected = target }
	byID["two"].Run()
	if selected == nil || selected.SessionID() != "two" {
		t.Fatal("grouped search result opened the wrong conversation")
	}
}

func TestHistorySearchDescribesCurrentGroupAndArchive(t *testing.T) {
	ch := New("")
	group := filepath.Join(t.TempDir(), "目标项目")
	s := sessionMeta{id: "old", projectRoot: t.TempDir(), groupRoot: &group, name: "相同标题", firstMessage: "摘要", archived: true, historyResult: true}
	tt := ui.NewTester(func(c *ui.Context) {
		ch.pal = theme.PaletteFor(c.Theme())
		ch.sessionRow(c, s)
	}, 420, 200)
	tt.Frame()
	row, ok := tt.Access("会话 相同标题")
	if !ok || !strings.Contains(row.Description, "目标项目") || !strings.Contains(row.Description, "已归档") || !tt.HasText("已归档 · 目标项目 · 摘要") {
		t.Fatalf("history result lost its current group or archive status: %+v", row)
	}
}

type projectPreviewClient struct {
	*historyTestClient
	requests chan protocol.ListSessionsRequest
}

func (c *projectPreviewClient) ListSessions(ctx context.Context, req protocol.ListSessionsRequest) (protocol.ListSessionsResponse, error) {
	c.requests <- req
	return c.historyTestClient.ListSessions(ctx, req)
}

func TestSidebarFilterPreviewAndRestore(t *testing.T) {
	h, client := historyFixture(t)
	root := t.TempDir()
	ch := h.manager.Open(root, "stored", nil)
	h.ready(t, ch)
	h.until(t, func() bool { return h.manager.refreshing[root] == 0 })
	client.lock.Lock()
	client.archived = true
	client.lock.Unlock()
	h.manager.sidebarPreview = true
	h.manager.directory[root] = []sessionMeta{
		{id: "active", projectRoot: root, name: "活跃项", firstMessage: "首条", lastMessage: "最近回复"},
		{id: "stored", projectRoot: root, name: "归档项", archived: true, lastMessage: "归档回复"},
		{id: "pinned", projectRoot: root, name: "置顶项", pinned: true, lastMessage: "置顶回复"},
	}
	h.manager.updateDirectory(root)
	ch.input = "保留草稿"
	filter := "active"
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Padding(theme.Space3).Children(func() {
			ch.SidebarPinnedSessions(c.Key("pinned"), "")
			ch.SidebarFilteredSessions(c.Key("filtered"), "", filter)
		})
	}, 320, 500)
	tt.Frame()
	if _, ok := tt.Find("会话摘要 活跃项 最近回复"); !ok {
		t.Fatal("active preview missing")
	}
	if _, ok := tt.Find("会话摘要 置顶项 置顶回复"); !ok {
		t.Fatal("pinned preview missing")
	}
	if _, ok := tt.Find("会话 归档项"); ok {
		t.Fatal("archive visible under active filter")
	}
	filter = "archived"
	tt.Frame()
	if _, ok := tt.Find("会话 活跃项"); ok {
		t.Fatal("active visible under archived filter")
	}
	if _, ok := tt.Find("会话 置顶项"); !ok {
		t.Fatal("pinned section changed with filter")
	}
	if _, ok := tt.Find("会话摘要 归档项 归档回复"); !ok || !tt.HasText("已归档") {
		t.Fatal("archive status or preview missing")
	}
	filter = "all"
	tt.Frame()
	if _, ok := tt.Find("会话 活跃项"); !ok {
		t.Fatal("all filter omitted active session")
	}
	if err := tt.Click("会话操作 归档项"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("恢复会话"); err != nil {
		t.Fatal(err)
	}
	h.until(t, func() bool { return !h.manager.archiving["stored"] && !ch.archived })
	if ch.input != "保留草稿" {
		t.Fatal("restore discarded draft")
	}
}

func TestProjectPageShowsPreviewWithCompactSidebar(t *testing.T) {
	h, _ := historyFixture(t)
	root := t.TempDir()
	ch := h.manager.Open(root, "stored", nil)
	h.ready(t, ch)
	h.until(t, func() bool { return h.manager.refreshing[root] == 0 })
	h.manager.directory[root] = []sessionMeta{{id: "active", projectRoot: root, name: "项目会话", lastMessage: "最新消息"}}
	h.manager.updateDirectory(root)
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			ui.Column(c.Key("details")).FillWidth().Children(func() { ch.ProjectSessions(c, root, false) })
			ui.Column(c.Key("sidebar")).FillWidth().Children(func() { ch.SidebarProjectSessions(c, root, "", "active") })
		})
	}, 700, 600)
	tt.Frame()
	if _, ok := tt.Find("会话摘要 项目会话 最新消息"); !ok {
		t.Fatal("project page omitted the latest message")
	}
	if h.manager.sidebarPreview {
		t.Fatal("project page changed the sidebar preference")
	}
}

func TestProjectPageRequestsPreviewInCompactMode(t *testing.T) {
	h, base := historyFixture(t)
	root := t.TempDir()
	ch := h.manager.Open(root, "stored", nil)
	h.ready(t, ch)
	h.until(t, func() bool { return h.manager.refreshing[root] == 0 })
	client := &projectPreviewClient{historyTestClient: base, requests: make(chan protocol.ListSessionsRequest, 8)}
	h.manager.UseClient(client)
	h.manager.SetProjectPagePreview(true)
	request := <-client.requests
	if request.ProjectRoot != root || !request.IncludePreview || h.manager.sidebarPreview {
		t.Fatalf("project page requested the wrong session data: %+v", request)
	}
	h.until(t, func() bool { return h.manager.refreshing[root] == 0 })
	h.manager.SetProjectPagePreview(false)
}

func TestSidebarSearchIncludesArchivedAcrossProjects(t *testing.T) {
	h := managerFixture(t)
	h.manager.UseClient(h.client)
	root, other := t.TempDir(), t.TempDir()
	ch := h.manager.Open(root, "current", nil)
	h.ready(t, ch)
	h.until(t, func() bool { return h.manager.refreshing[root] == 0 })
	ch.input = "保留草稿"
	h.manager.directory[other] = []sessionMeta{{id: "old", projectRoot: other, name: "旧设计", firstMessage: "历史内容", archived: true}}
	var selected *Chat
	h.manager.OnSelect = func(_, target *Chat) { selected = target }
	matches := ch.SidebarSessionMatches("旧设计")
	if len(matches) != 1 || !matches[0].Archived || matches[0].SessionID != "old" || !strings.Contains(matches[0].Subtitle, "已归档") {
		t.Fatalf("matches = %+v", matches)
	}
	matches[0].Run()
	if selected == nil || selected.projectRoot != other || selected.currentSessionID() != "old" || ch.input != "保留草稿" {
		t.Fatal("search opened the wrong session or discarded draft")
	}
}

func TestNavigationSearchStartsWithAllProjectsAndArchives(t *testing.T) {
	h, client := historyFixture(t)
	root, other := t.TempDir(), t.TempDir()
	h.manager.ProjectRoots = func() []string { return []string{other} }
	ch := h.manager.Open(root, "stored", nil)
	h.ready(t, ch)
	client.lock.Lock()
	client.archived = true
	client.lock.Unlock()
	ch.OpenNavigationSearch("history")
	h.until(t, func() bool { return !ch.historySearch.loading })
	client.lock.Lock()
	request := client.searches[len(client.searches)-1]
	client.lock.Unlock()
	if request.Archive != "all" || !slices.Contains(request.ProjectRoots, root) || !slices.Contains(request.ProjectRoots, other) {
		t.Fatalf("search request = %+v", request)
	}
	if len(ch.historySearch.rows) != 1 || !ch.historySearch.rows[0].archived {
		t.Fatal("archived history omitted")
	}
	tt := ui.NewTester(func(c *ui.Context) { ch.NavigationSearch(c) }, 800, 700)
	tt.Frame()
	if !tt.HasText("已归档 · " + filepath.Base(other) + " · history") {
		t.Fatalf("archive marker missing: %v", tt.Texts())
	}
}

func TestArchivedFilterShowsPinnedGroupIndicator(t *testing.T) {
	h := managerFixture(t)
	h.manager.UseClient(h.client)
	root := t.TempDir()
	ch := h.manager.Open(root, "pinned", nil)
	h.ready(t, ch)
	h.until(t, func() bool { return h.manager.refreshing[root] == 0 })
	h.manager.directory[root] = []sessionMeta{{id: "pinned", projectRoot: root, name: "置顶对话", pinned: true}}
	h.manager.updateDirectory(root)
	filter := "archived"
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { ch.SidebarProjectSessions(c, root, "", filter) })
	}, 320, 500)
	tt.Frame()
	if !tt.HasText("会话已置顶") {
		t.Fatal("archived filter did not indicate the pinned active conversation")
	}
	h.manager.directory[root][0].pinned = false
	h.manager.updateDirectory(root)
	tt.Frame()
	if !tt.HasText("暂无会话") {
		t.Fatal("empty group retained an obsolete pinned indicator")
	}
}

func TestSidebarHoverTradesTimestampForSessionActions(t *testing.T) {
	ch := New("")
	ch.manager = managerFixture(t).manager
	ch.clock = func() time.Time { return time.Date(2025, 9, 13, 12, 0, 0, 0, time.Local) }
	item := sessionMeta{id: "row", name: "代码审查", modified: time.Date(2025, 9, 12, 11, 30, 0, 0, time.Local)}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			ch.sidebarSessions(c, "", []sessionMeta{item}, "sidebar", false)
		})
	}, 240, 240)
	tt.Move(100, 160)
	tt.Frame()
	if !tt.HasText("09-12") {
		t.Fatal("idle row lost its date")
	}
	r, _ := tt.Find("会话 代码审查")
	tt.Move(r.X+8, r.Y+r.H/2)
	tt.Frame()
	if tt.HasText("09-12") {
		t.Fatal("hover left timestamp in action slot")
	}
	if _, ok := tt.Find("归档会话 代码审查"); !ok {
		t.Fatal("hover did not reveal archive")
	}
	tt.Move(100, 160)
	tt.Frame()
	if !tt.HasText("09-12") {
		t.Fatal("moving away did not restore date")
	}
	tt.Move(r.X+8, r.Y+r.H/2)
	tt.Frame()
	if err := tt.Click("归档会话 代码审查"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find("确认归档会话"); !ok {
		t.Fatal("archive shortcut did not open confirmation")
	}
}
