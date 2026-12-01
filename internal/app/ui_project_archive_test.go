package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"sable/internal/chat"
	"sable/internal/pi"
	"sable/internal/team"
	"sable/internal/theme"
)

func TestProjectMoveMenuKeepsMissingCurrentDestination(t *testing.T) {
	a := groupTestApp(t)
	root, current := a.projectRoot, t.TempDir()
	a.projectRoots = []string{root}
	binding := team.Context{ID: "project-context", Team: a.teamUI.teamID, ProjectRoot: root, ProjectConversation: true}
	a.projectSidebar = map[string]*projectSidebarState{root: {teamID: a.teamUI.teamID, actor: a.teamUI.actor, loaded: true,
		groups: map[string]string{binding.ID: current}, known: map[string]bool{binding.ID: true}}}
	tt := ui.NewTester(func(c *ui.Context) {
		a.pal = theme.PaletteFor(c.Theme())
		ui.Column(c).Fill().Children(func() {
			a.projectArchiveButton(c, binding, a.teamUI.actor, root, "会话", false, false, true, "sidebar")
		})
	}, 320, 580)
	tt.Frame()
	if err := tt.Click("项目会话操作 " + binding.ID); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("移动项目会话"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	label := "移动项目会话到 " + current
	item, ok := tt.AccessByRole(ui.RoleMenuItemRadio, label)
	if !ok || !item.Checked || item.Description != current || !tt.Focused(label) {
		t.Fatalf("missing current group or focus: %+v", item)
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if !tt.Focused("移动项目会话到 ") {
		t.Fatal("arrow navigation did not reach independent conversations")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.projectArchive.open || !tt.Focused("项目会话操作 "+binding.ID) {
		t.Fatal("Escape did not restore the project session action")
	}
}

func TestProjectActionMenuDoesNotCrossActors(t *testing.T) {
	a := groupTestApp(t)
	root := a.projectRoot
	binding := team.Context{ID: "project-context", Team: a.teamUI.teamID, ProjectRoot: root, ProjectConversation: true}
	tt := ui.NewTester(func(c *ui.Context) {
		a.pal = theme.PaletteFor(c.Theme())
		ui.Column(c).Fill().Children(func() {
			a.projectArchiveButton(c, binding, a.teamUI.actor, root, "会话", false, false, true, "sidebar")
		})
	}, 320, 580)
	tt.Frame()
	if err := tt.Click("项目会话操作 " + binding.ID); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("重命名项目会话"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("其他操作者的草稿")
	a.projectArchive.busy = true
	previousActor, previousEpoch := a.teamUI.actor, a.projectArchive.epoch
	a.teamUI.actor = "another-actor"
	tt.Frame()
	if _, ok := tt.Find("项目会话名称"); ok {
		t.Fatal("previous actor's menu remained visible")
	}
	if err := tt.Click("项目会话操作 " + binding.ID); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.projectArchive.actor != "another-actor" || a.projectArchive.busy || a.projectArchive.rename || !tt.Focused("重命名项目会话") {
		t.Fatal("new actor could not open a fresh action menu")
	}
	a.teamUI.actor = previousActor
	tt.Frame()
	if err := tt.Click("项目会话操作 " + binding.ID); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.projectArchive.actor != previousActor || a.projectArchive.epoch == previousEpoch || a.projectArchive.busy || !a.projectArchive.open {
		t.Fatal("returning to the first actor reused an obsolete action")
	}
}

func TestProjectArchiveFilterRealSidecar(t *testing.T) {
	if os.Getenv("MYGO_PI_SIDECAR") == "" {
		t.Skip("set MYGO_PI_SIDECAR for the compiled sidecar")
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("SABLE_ENV", "test")
	t.Setenv("PI_SIDECAR_SESSION_MODE", "echo")
	a := groupTestApp(t)
	root, err := filepath.EvalSymlinks(a.projectRoot)
	if err != nil {
		t.Fatal(err)
	}
	a.projectRoot, a.projectRoots = root, []string{root}
	destination, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.projectRoots = append(a.projectRoots, destination)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	client, err := pi.Connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_, err = a.teamRuntime.Attach(ctx, client)
	if err != nil {
		t.Fatal(err)
	}
	jobs := make(chan func(), 64)
	a.sessionManager = chat.NewManager(nil, func() *chat.Chat { ch := a.newChat(); ch.OnSessionStarted = nil; return ch }, func(fn func()) { jobs <- fn })
	a.sessionManager.TeamConnection = func(c chat.Client) (*team.Store, *team.Host, error) { return a.teamRuntime.ForRuntime(c) }
	a.sessionManager.OnProjectArchiveChanged = a.projectArchiveChanged
	a.sessionManager.OnSelect = a.showManagedSession
	a.projectChats = make(map[string]*chat.Chat)
	a.sessionManager.UseClient(client)
	t.Cleanup(a.sessionManager.Close)
	store, err := a.teamRuntime.Repository(ctx)
	if err != nil {
		t.Fatal(err)
	}
	bot := a.teamUI.bots[1]
	if err := store.SetProjectBots(ctx, bot.Team, a.teamUI.actor, root, nil, []string{bot.ID}); err != nil {
		t.Fatal(err)
	}
	binding, err := store.CreateProjectContext(ctx, bot.Team, a.teamUI.actor, root, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Empty scoped contexts can own topics before their SDK transcript exists.
	// Host access must resolve the authorized context instead of trusting a
	// caller-supplied project or session ID.
	_, topicHost, err := a.teamRuntime.ForRuntime(client)
	if err != nil {
		t.Fatal(err)
	}
	createdTopic, err := topicHost.CreateTopic(ctx, bot.Team, a.teamUI.actor, binding.ID, "项目话题", "原始消息")
	if err != nil {
		t.Fatal(err)
	}
	topics, err := topicHost.ListTopics(ctx, bot.Team, a.teamUI.actor, binding.ID)
	if err != nil || len(topics.Topics) != 1 || topics.Topics[0].Text != "原始消息" {
		t.Fatalf("scoped topics: %+v, %v", topics, err)
	}
	if _, err = topicHost.ListTopics(ctx, bot.Team, "unknown-actor", binding.ID); err == nil {
		t.Fatal("unauthorized actor read a topic")
	}
	if err = topicHost.DeleteTopic(ctx, bot.Team, a.teamUI.actor, binding.ID, createdTopic.Topic.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = topicHost.OpenContext(ctx, bot.Team, a.teamUI.actor, binding.ID, true); err != nil {
		t.Fatal(err)
	}
	welcome, err := topicHost.ProjectSessionPreview(ctx, bot.Team, a.teamUI.actor, binding.ID)
	if err != nil || welcome == "" {
		t.Fatalf("project welcome preview: %q %v", welcome, err)
	}
	a.openProject(root)
	tt := ui.NewTester(a.view, 1100, 850)
	tt.Frame()
	if _, ok := tt.Find("项目详情会话摘要 " + binding.ID + " " + welcome); !ok {
		t.Fatal("project details omitted the real welcome preview")
	}
	if _, ok := tt.Find("项目会话摘要 " + binding.ID + " " + welcome); ok {
		t.Fatal("compact sidebar unexpectedly displayed the preview")
	}
	if err := tt.Click("项目侧栏 Bot 会话 " + binding.ID); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.chat.MatchesProjectContext(binding.Team, a.teamUI.actor, binding.ID) {
		t.Fatal("opened project view did not retain its viewer identity")
	}
	if err := tt.Click("消息输入"); err != nil {
		t.Fatal(err)
	}
	tt.Type("保留的项目草稿")
	if err := tt.Click("返回所属项目 " + root); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	label := "项目会话操作 " + binding.ID
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("重命名项目会话"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.Focused("项目会话名称") {
		t.Fatal("rename input was not focused")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("  ")
	if err := tt.Click("保存项目会话名称"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("请输入会话名称") {
		t.Fatal("empty name was accepted")
	}
	if err := tt.Click("项目会话名称"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("项目计划")
	if err := tt.Click("保存项目会话名称"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.projectArchive.open || !tt.Focused(label) {
		t.Fatal("Escape did not dismiss the pending rename and return focus")
	}
	for a.projectArchive.busy {
		select {
		case job := <-jobs:
			job()
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	tt.Frame()
	if a.projectArchive.busy || a.projectArchive.refocus {
		t.Fatal("late rename left the menu busy or reclaimed focus")
	}
	if state := a.projectSidebar[root]; state == nil || state.names[binding.ID] != "项目计划" || !tt.HasText("项目计划") {
		t.Fatal("project name did not reach the list")
	}
	if err := topicHost.RenameSession(ctx, bot.Team, "unknown-actor", binding.ID, "禁止"); err == nil {
		t.Fatal("unauthorized actor renamed session")
	}
	if err := tt.Click("项目侧栏 Bot 会话 " + binding.ID); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.nav != "chat" || a.chat.CurrentTitle() != "项目计划" {
		t.Fatal("renamed project conversation did not show its title")
	}
	if field, ok := tt.Access("消息输入"); !ok || field.Value != "保留的项目草稿" {
		t.Fatalf("renaming lost the project draft: %+v", field)
	}
	if err := tt.Click("返回所属项目 " + root); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := topicHost.MoveProjectSession(ctx, bot.Team, "unknown-actor", binding.ID, destination); err == nil {
		t.Fatal("unauthorized actor moved the project session")
	}
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("移动项目会话"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("移动项目会话到 " + destination); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.projectArchive.open || !tt.Focused(label) {
		t.Fatal("Escape did not dismiss the pending move and return focus")
	}
	for a.projectArchive.busy {
		select {
		case job := <-jobs:
			job()
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	tt.Frame()
	if a.projectArchive.busy || a.projectArchive.open || a.projectArchive.refocus {
		t.Fatal("late move left the menu busy or reclaimed focus")
	}
	state, err := topicHost.GetSessionState(ctx, bot.Team, a.teamUI.actor, binding.ID)
	if err != nil || state.GroupRoot == nil || *state.GroupRoot != destination || a.chat.ProjectRoot() != root || a.chat.ActiveSessionGroup() != destination {
		t.Fatalf("move did not preserve execution directory: %+v %v", state, err)
	}
	a.invalidateProjectSidebar(root)
	tt.Frame()
	if refreshed := a.projectSidebar[root]; refreshed == nil || refreshed.groups[binding.ID] != destination {
		t.Fatal("project grouping did not survive reload")
	}
	a.openProject(destination)
	tt.Frame()
	if _, ok := tt.Find("项目 Bot 会话 " + binding.ID); !ok {
		t.Fatal("moved session absent from destination project")
	}
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("置顶项目会话"); err != nil {
		t.Fatal(err)
	}
	// A different action can own the shared menu before this result arrives.
	// The completed pin must still update its session, without closing that menu.
	a.projectArchive = projectArchiveState{id: "another-context", teamID: binding.Team, actor: a.teamUI.actor, open: true, epoch: a.projectArchive.epoch + 1}
	for a.projectSidebar[root] == nil || !a.projectSidebar[root].pinned[binding.ID] {
		select {
		case job := <-jobs:
			job()
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	if !a.projectArchive.open || a.projectArchive.id != "another-context" {
		t.Fatal("late pin result disturbed the current action menu")
	}
	a.projectArchive.open = false
	a.projectCollapsed[root], a.projectCollapsed[destination] = true, true
	tt.Frame()
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("取消置顶项目会话"); err != nil {
		t.Fatal(err)
	}
	for a.projectArchive.busy {
		select {
		case job := <-jobs:
			job()
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	tt.Frame()
	if a.projectCollapsed[destination] || !a.projectCollapsed[root] || !tt.Focused(label) {
		t.Fatal("unpin did not reveal the moved session in its current project")
	}
	if err := tt.Click("项目 Bot 会话 " + binding.ID); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.chat.CurrentTitle() != "项目计划" || a.chat.ProjectRoot() != root || a.chat.ActiveSessionGroup() != destination {
		t.Fatal("opening moved session lost its title or execution context")
	}
	if field, ok := tt.Access("消息输入"); !ok || field.Value != "保留的项目草稿" {
		t.Fatalf("moving lost the draft: %+v", field)
	}
	if err := tt.Click("返回所属项目 " + destination); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("移动项目会话"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("移动项目会话到 "); err != nil {
		t.Fatal(err)
	}
	for a.projectArchive.busy {
		select {
		case job := <-jobs:
			job()
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	tt.Frame()
	if _, ok := tt.Find("项目侧栏 Bot 会话 " + binding.ID); !ok || a.chat.ActiveSessionGroup() != "" {
		t.Fatal("moving to independent conversations did not reveal the session")
	}
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("置顶项目会话"); err != nil {
		t.Fatal(err)
	}
	for a.projectArchive.busy {
		select {
		case job := <-jobs:
			job()
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	a.sessionsCollapsed = true
	tt.Frame()
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("取消置顶项目会话"); err != nil {
		t.Fatal(err)
	}
	for a.projectArchive.busy {
		select {
		case job := <-jobs:
			job()
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	tt.Frame()
	if a.sessionsCollapsed || !tt.Focused(label) {
		t.Fatal("unpin did not reveal the session among independent conversations")
	}
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("移动项目会话"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("移动项目会话到 " + root); err != nil {
		t.Fatal(err)
	}
	for a.projectArchive.busy {
		select {
		case job := <-jobs:
			job()
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	a.openProject(root)
	tt.Frame()
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("置顶项目会话"); err != nil {
		t.Fatal(err)
	}
	for a.projectArchive.busy {
		select {
		case job := <-jobs:
			job()
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	tt.Frame()
	if state := a.projectSidebar[root]; state == nil || !state.pinned[binding.ID] || !tt.HasText("置顶") {
		t.Fatal("project session did not appear in pinned section")
	}
	a.pinnedCollapsed, a.projectCollapsed[root] = true, true
	tt.Frame()
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.projectArchive.origin != "page" {
		t.Fatal("project page action was not selected")
	}
	if err := tt.Click("归档项目会话"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("确认归档项目会话"); err != nil {
		t.Fatal(err)
	}
	for a.projectArchive.busy {
		select {
		case job := <-jobs:
			job()
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	tt.Frame()
	if !tt.Focused("新建项目会话") || a.projectArchive.refocus {
		t.Fatal("archiving from project details did not return focus to the new session action")
	}
	restored := false
	a.sessionManager.SetProjectArchived(binding, a.teamUI.actor, false, func(err error) {
		if err != nil {
			t.Error(err)
		}
		restored = true
	})
	for !restored {
		select {
		case job := <-jobs:
			job()
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	a.projectCollapsed[root] = false
	tt.Frame()
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("置顶项目会话"); err != nil {
		t.Fatal(err)
	}
	for a.projectArchive.busy {
		select {
		case job := <-jobs:
			job()
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	tt.Frame()
	a.sidebarSessionStatus = "all"
	a.projectCollapsed[root] = true
	tt.Frame()
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("归档项目会话"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("确认归档项目会话"); err != nil {
		t.Fatal(err)
	}
	for a.projectArchive.busy {
		select {
		case job := <-jobs:
			job()
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	tt.Frame()
	if a.projectCollapsed[root] || !tt.Focused(label) || a.projectArchive.refocus {
		t.Fatal("archiving a pinned session did not reveal its archived row in all filter")
	}
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("恢复项目会话"); err != nil {
		t.Fatal(err)
	}
	for a.projectArchive.busy {
		select {
		case job := <-jobs:
			job()
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	tt.Frame()
	if !tt.Focused(label) || a.projectArchive.refocus {
		t.Fatal("restoring a session in all filter did not return focus to its row")
	}
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("置顶项目会话"); err != nil {
		t.Fatal(err)
	}
	for a.projectArchive.busy {
		select {
		case job := <-jobs:
			job()
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	tt.Frame()
	a.sidebarSessionStatus = "archived"
	tt.Frame()
	if _, ok := tt.Find("项目侧栏 Bot 会话 " + binding.ID); !ok {
		t.Fatal("archive filter hid the independently pinned session")
	}
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("取消置顶项目会话"); err != nil {
		t.Fatal(err)
	}
	for a.projectArchive.busy {
		select {
		case job := <-jobs:
			job()
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	tt.Frame()
	if a.sidebarSessionStatus != "archived" {
		t.Fatal("unpin changed the archive filter")
	}
	if _, ok := tt.Find("项目侧栏 Bot 会话 " + binding.ID); ok {
		t.Fatal("unpinned active session remained visible in archive filter")
	}
	if !tt.Focused("会话列表显示设置") || a.projectArchive.refocus {
		t.Fatal("unpin did not return focus to the display settings")
	}
	a.sidebarSessionStatus = "active"
	tt.Frame()
	if _, ok := tt.Find("项目侧栏 Bot 会话 " + binding.ID); !ok {
		t.Fatal("unpinned session did not reappear in active filter")
	}
	if !tt.Focused("会话列表显示设置") {
		t.Fatal("session stole focus after changing the filter")
	}
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("置顶项目会话"); err != nil {
		t.Fatal(err)
	}
	for a.projectArchive.busy {
		select {
		case job := <-jobs:
			job()
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	a.invalidateProjectSidebar(root)
	tt.Frame()
	if state := a.projectSidebar[root]; state == nil || !state.known[binding.ID] || !state.pinned[binding.ID] || state.names[binding.ID] != "项目计划" {
		t.Fatal("refresh did not restore pinned and renamed project session")
	}
	if _, err := topicHost.GetSessionState(ctx, bot.Team, "unknown-actor", binding.ID); err == nil {
		t.Fatal("unauthorized actor read session pin state")
	}
	if err := topicHost.SetPinned(ctx, bot.Team, "unknown-actor", binding.ID, false); err == nil {
		t.Fatal("unauthorized actor changed session pin")
	}
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("归档项目会话"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("取消归档项目会话"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find("项目侧栏 Bot 会话 " + binding.ID); !ok {
		t.Fatal("cancel hid the conversation")
	}
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("归档项目会话"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("确认归档项目会话"); err != nil {
		t.Fatal(err)
	}
	for a.projectArchive.busy {
		select {
		case job := <-jobs:
			job()
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	tt.Frame()
	if _, ok := tt.Find("项目侧栏 Bot 会话 " + binding.ID); ok {
		t.Fatal("archived conversation stayed in active filter")
	}
	if !tt.Focused("会话列表显示设置") || a.projectArchive.refocus {
		t.Fatal("archiving the pinned session did not return focus to display settings")
	}
	if status, err := topicHost.GetSessionState(ctx, bot.Team, a.teamUI.actor, binding.ID); err != nil || !status.Archived || status.Pinned {
		t.Fatalf("archive did not clear pin: %+v %v", status, err)
	}
	items := a.navigationSearchItems(a.chat, "项目计划")
	found := false
	for _, item := range items {
		if item.SessionID == binding.SessionID && item.Archived && item.Title == "项目计划" {
			found = true
		}
	}
	if !found {
		t.Fatal("shortcut search omitted the renamed archived project session")
	}
	if err := tt.Click("搜索会话"); err != nil {
		t.Fatal(err)
	}
	tt.Type("项目计划")
	tt.Frame()
	if item, ok := tt.Access("项目计划"); !ok || !strings.Contains(item.Description, "已归档") {
		t.Fatalf("sidebar search omitted archive marker: %+v", item)
	}
	if err := tt.Click("项目计划"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.nav != "chat" || a.chat.TeamContextID() != binding.ID || !a.chat.ProjectArchived() || a.sidebarSessionStatus != "all" {
		t.Fatal("search did not open and reveal the archived project session")
	}
	if err := tt.Click("返回所属项目 " + root); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	a.sidebarSessionStatus = "archived"
	tt.Frame()
	if _, ok := tt.Find("项目侧栏 Bot 会话 " + binding.ID); !ok {
		t.Fatal("archived filter omitted the conversation")
	}
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("恢复项目会话"); err != nil {
		t.Fatal(err)
	}
	for a.projectArchive.busy {
		select {
		case job := <-jobs:
			job()
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	tt.Frame()
	if _, ok := tt.Find("项目侧栏 Bot 会话 " + binding.ID); ok {
		t.Fatal("restored conversation stayed in archived filter")
	}
	if !tt.Focused("会话列表显示设置") || a.projectArchive.refocus {
		t.Fatal("restoring the session did not return focus to display settings")
	}
	a.sidebarSessionStatus = "active"
	tt.Frame()
	if _, ok := tt.Find("项目侧栏 Bot 会话 " + binding.ID); !ok {
		t.Fatal("restored conversation missing from active filter")
	}
	if !tt.Focused("会话列表显示设置") {
		t.Fatal("restored session stole focus after changing the filter")
	}
	a.sidebarSessionStatus = "archived"
	tt.Frame()
	if err := tt.Click("项目 Bot 会话 " + binding.ID); err != nil {
		t.Fatal(err)
	}
	for a.nav != "chat" {
		select {
		case job := <-jobs:
			job()
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	tt.Frame()
	if a.sidebarSessionStatus != "all" {
		t.Fatal("opening an active project session left it hidden in archive filter")
	}
	if row, ok := tt.Access("项目侧栏 Bot 会话 " + binding.ID); !ok || !row.Checked {
		t.Fatal("active project session did not appear selected in the sidebar")
	}
	// Re-archive and send from the retained conversation. A durable acceptance
	// restores it without waiting for the model's final response.
	archivedDone := false
	a.sessionManager.SetProjectArchived(binding, a.teamUI.actor, true, func(err error) {
		if err != nil {
			t.Error(err)
		}
		archivedDone = true
	})
	for !archivedDone {
		select {
		case job := <-jobs:
			job()
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	a.sidebarSessionStatus = "archived"
	tt.Frame()
	if err := tt.Click("项目侧栏 Bot 会话 " + binding.ID); err != nil {
		t.Fatal(err)
	}
	for a.chat.TeamContextID() != binding.ID {
		select {
		case job := <-jobs:
			job()
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	if !a.chat.ProjectArchived() {
		t.Fatal("opening archive lost its status")
	}
	a.chat.SendPrompt("continue archived discussion")
	for a.chat.ProjectArchived() {
		select {
		case job := <-jobs:
			job()
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	_, host, err := a.teamRuntime.ForRuntime(client)
	if err != nil {
		t.Fatal(err)
	}
	archived, err := host.GetArchived(ctx, binding.Team, a.teamUI.actor, binding.ID)
	if err != nil || archived {
		t.Fatalf("accepted send did not restore archive: %v %v", archived, err)
	}
	if err := host.SetArchived(ctx, binding.Team, a.teamUI.actor, binding.ID, true); err != nil {
		t.Fatal(err)
	}
	a.refreshUncertainProjectSession(binding, a.teamUI.actor)
	if !a.chat.ProjectArchived() || !a.projectSidebar[root].archived[binding.ID] {
		t.Fatal("refresh did not reconcile the open project session's archive state")
	}
}
