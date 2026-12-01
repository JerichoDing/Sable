package chat

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"sable/internal/protocol"
	"sable/internal/theme"
)

type moveFixtureClient struct {
	*emptyRenameClient
	requests chan protocol.MoveSessionRequest
}

type heldMoveClient struct {
	*emptyRenameClient
	started chan struct{}
	result  chan error
}

func TestNewIndependentSessionPersistsGroupBeforeReady(t *testing.T) {
	h := managerFixture(t)
	client := &heldMoveClient{&emptyRenameClient{&historyTestClient{managerClient: h.client}}, make(chan struct{}, 2), make(chan error, 2)}
	h.manager.UseClient(client)
	root := t.TempDir()
	source := h.manager.Open(root, "existing", nil)
	h.ready(t, source)
	source.input = "保留原会话草稿"
	var target *Chat
	h.manager.OnSelect = func(_, next *Chat) { target = next }
	source.NewIndependentSession()
	<-client.started
	if target == nil || target == source || target.projectRoot != root || target.ActiveSessionGroup() != "" || target.ready.closed || source.input != "保留原会话草稿" {
		t.Fatal("new independent session lost its group, working directory, or original draft")
	}
	client.result <- errors.New("分组写入失败")
	h.until(t, func() bool { return target.ready.closed })
	if target.ready.err == nil || !target.initialGroupPending {
		t.Fatal("failed group write allowed the session to become ready")
	}
	tt := ui.NewTester(target.ViewCompact, 420, 580)
	tt.Frame()
	if err := tt.Click("重连"); err != nil {
		t.Fatal(err)
	}
	<-client.started
	client.result <- nil
	h.ready(t, target)
	if target.initialGroupPending || target.ActiveSessionGroup() != "" || source.input != "保留原会话草稿" {
		t.Fatal("retry did not persist independent group")
	}
}

func (f *heldMoveClient) MoveSession(_ context.Context, _ protocol.MoveSessionRequest) error {
	f.started <- struct{}{}
	return <-f.result
}

func (f *moveFixtureClient) MoveSession(_ context.Context, req protocol.MoveSessionRequest) error {
	f.requests <- req
	return nil
}

func TestMoveSessionFailureAndLateDismissal(t *testing.T) {
	h := managerFixture(t)
	client := &heldMoveClient{&emptyRenameClient{&historyTestClient{managerClient: h.client}}, make(chan struct{}, 2), make(chan error, 2)}
	h.manager.UseClient(client)
	root, destination := t.TempDir(), t.TempDir()
	h.manager.ProjectRoots = func() []string { return []string{root, destination} }
	ch := h.manager.Open(root, "new-session", nil)
	h.ready(t, ch)
	h.manager.Show(ch)
	ch.input = "保留草稿"
	tt := ui.NewTester(func(c *ui.Context) { ch.SidebarProjectSessions(c, root, "", "active") }, 340, 600)
	open := func() {
		t.Helper()
		tt.Frame()
		if err := tt.Click("会话操作 新会话"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if err := tt.Click("移动会话"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if err := tt.Click("移动到项目 " + destination); err != nil {
			t.Fatal(err)
		}
		<-client.started
	}
	open()
	client.result <- errors.New("写入失败")
	h.until(t, func() bool { return !ch.sessionActions.busy })
	tt.Frame()
	if !ch.sessionActions.open || !tt.HasText("写入失败") || !tt.Focused("移动到项目 "+root) || ch.input != "保留草稿" || ch.ActiveSessionGroup() != root {
		t.Fatal("failed move lost state or focus")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	open()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if ch.sessionActions.open || !tt.Focused("会话操作 新会话") {
		t.Fatal("busy move could not be dismissed")
	}
	client.result <- nil
	h.until(t, func() bool { return !h.manager.archiving["new-session"] && ch.ActiveSessionGroup() == destination })
	if ch.sessionActions.open || ch.sessionActions.refocus || ch.input != "保留草稿" {
		t.Fatal("late result stole focus or lost draft")
	}
}

func TestMoveSessionReportsFailureAfterMenuDismissal(t *testing.T) {
	for _, reopen := range []bool{false, true} {
		t.Run(map[bool]string{false: "closed", true: "reopened"}[reopen], func(t *testing.T) {
			h := managerFixture(t)
			client := &heldMoveClient{&emptyRenameClient{&historyTestClient{managerClient: h.client}}, make(chan struct{}, 2), make(chan error, 2)}
			h.manager.UseClient(client)
			root, destination := t.TempDir(), t.TempDir()
			h.manager.ProjectRoots = func() []string { return []string{root, destination} }
			ch := h.manager.Open(root, "new-session", nil)
			h.ready(t, ch)
			h.manager.Show(ch)
			tt := ui.NewTester(func(c *ui.Context) { ch.SidebarProjectSessions(c, root, "", "active") }, 340, 600)
			tt.Frame()
			for _, label := range []string{"会话操作 新会话", "移动会话", "移动到项目 " + destination} {
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
			}
			<-client.started
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if reopen {
				if err := tt.Click("会话操作 新会话"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
			}
			client.result <- errors.New("移动失败")
			h.until(t, func() bool { return !h.manager.archiving["new-session"] })
			ch.mu.RLock()
			connectionError := ch.connErr
			ch.mu.RUnlock()
			if ch.composer.notice != "移动失败" || connectionError != "" || ch.sessionActions.open != reopen || ch.sessionActions.busy || ch.ActiveSessionGroup() != root {
				t.Fatalf("late move failure was lost or disturbed the new menu: notice=%q connection=%q state=%+v", ch.composer.notice, connectionError, ch.sessionActions)
			}
			view := ui.NewTester(ch.ViewCompact, 420, 700)
			view.Frame()
			if _, ok := view.Find("输入提示：移动失败"); !ok {
				t.Fatal("late move failure was not visible in the conversation")
			}
		})
	}
}

func TestMovingPinnedSessionKeepsPinnedFocus(t *testing.T) {
	h := managerFixture(t)
	client := &moveFixtureClient{&emptyRenameClient{&historyTestClient{managerClient: h.client}}, make(chan protocol.MoveSessionRequest, 1)}
	h.manager.UseClient(client)
	root, destination := t.TempDir(), t.TempDir()
	h.manager.ProjectRoots = func() []string { return []string{root, destination} }
	ch := h.manager.Open(root, "new-session", nil)
	h.ready(t, ch)
	h.manager.directory[root] = []sessionMeta{{id: "new-session", projectRoot: root, name: "新会话", pinned: true}}
	h.manager.updateDirectory(root)
	h.manager.Show(ch)
	tt := ui.NewTester(func(c *ui.Context) { ch.SidebarPinnedSessions(c, "") }, 340, 600)
	tt.Frame()
	if err := tt.Click("会话操作 新会话"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("移动会话"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("移动到项目 " + destination); err != nil {
		t.Fatal(err)
	}
	h.until(t, func() bool { return !h.manager.archiving["new-session"] && ch.ActiveSessionGroup() == destination })
	tt.Frame()
	if !tt.Focused("会话操作 新会话") || !ch.pinned {
		t.Fatal("moving a pinned session lost the pinned entry or focus")
	}
}

func TestMoveSessionPreservesDraftAndUpdatesProjectGroups(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(map[bool]string{false: "light", true: "dark"}[dark], func(t *testing.T) {
			h := managerFixture(t)
			client := &moveFixtureClient{&emptyRenameClient{&historyTestClient{managerClient: h.client}}, make(chan protocol.MoveSessionRequest, 2)}
			h.manager.UseClient(client)
			root, destination := t.TempDir(), t.TempDir()
			h.manager.ProjectRoots = func() []string { return []string{root, destination} }
			ch := h.manager.Open(root, "new-session", nil)
			h.ready(t, ch)
			h.manager.Show(ch)
			ch.input = "draft"
			tt := ui.NewTester(func(c *ui.Context) {
				ui.Column(c).Fill().Children(func() {
					ch.SidebarProjectSessions(c.Key("source"), root, "", "active")
					ch.SidebarProjectSessions(c.Key("destination"), destination, "", "active")
				})
			}, 340, 600)
			tt.SetDark(dark)
			tt.Frame()
			if err := tt.Click("会话操作 新会话"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if err := tt.Click("移动会话"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !tt.HasText("工作目录保持为 " + root) {
				t.Fatal("execution directory not explained")
			}
			selected, ok := tt.AccessByRole(ui.RoleMenuItemRadio, "移动到项目 "+root)
			if !ok || !selected.Checked || selected.Description != root {
				t.Fatalf("current project is not identified: %+v", selected)
			}
			if !tt.Focused("移动到项目 " + root) {
				t.Fatal("current destination did not receive keyboard focus")
			}
			tt.Move(0, 590)
			tt.Advance(theme.MotionSlow * 2)
			tt.Frame()
			saveTestPNG(t, os.Getenv("SESSION_MOVE_SNAPSHOT_DIR"), map[bool]string{false: "move-light.png", true: "move-dark.png"}[dark], tt.Image())
			if err := tt.Click("移动到项目 " + root); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if ch.sessionActions.open || !tt.Focused("会话操作 新会话") {
				t.Fatal("current target did not close and restore focus")
			}
			select {
			case req := <-client.requests:
				t.Fatalf("current target wrote metadata: %+v", req)
			default:
			}
			if err := tt.Click("会话操作 新会话"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if err := tt.Click("移动会话"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if err := tt.Click("移动到项目 " + destination); err != nil {
				t.Fatal(err)
			}
			h.until(t, func() bool {
				return !h.manager.archiving["new-session"] && ch.ActiveSessionGroup() == destination && h.manager.refreshing[root] == 0
			})
			select {
			case req := <-client.requests:
				if req.ProjectRoot != root || req.GroupRoot != destination {
					t.Fatalf("move: %+v", req)
				}
			default:
				t.Fatal("move not sent")
			}
			if ch.input != "draft" || ch.projectRoot != root || len(ch.groupSessions(root, "active")) != 0 || len(ch.groupSessions(destination, "active")) != 1 {
				t.Fatal("move changed draft, execution root, or grouping")
			}
			tt.Frame()
			if !tt.Focused("会话操作 新会话") {
				t.Fatal("moving did not focus the destination row")
			}
		})
	}
}

func TestMovedSessionContextUsesOriginalWorkingDirectory(t *testing.T) {
	h := managerFixture(t)
	client := &moveFixtureClient{&emptyRenameClient{&historyTestClient{managerClient: h.client}}, make(chan protocol.MoveSessionRequest, 1)}
	h.manager.UseClient(client)
	root, destination := t.TempDir(), t.TempDir()
	for _, file := range []struct{ dir, name, content string }{
		{root, "already.txt", "原草稿内容"}, {root, "same.txt", "原目录内容"}, {destination, "same.txt", "目标目录内容"},
	} {
		if err := os.WriteFile(filepath.Join(file.dir, file.name), []byte(file.content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ch := h.manager.Open(root, "new-session", nil)
	h.ready(t, ch)
	h.manager.Show(ch)
	ch.input = "保留草稿"
	file, err := readAttachment(filepath.Join(root, "already.txt"))
	if err != nil {
		t.Fatal(err)
	}
	file.workspacePath = file.name
	ch.pending = []attachment{file}
	var moved bool
	h.manager.moveSession(ch, sessionMeta{id: ch.sessionID, projectRoot: root}, destination, func(err error) {
		if err != nil {
			t.Error(err)
		}
		moved = true
	})
	h.until(t, func() bool { return moved })
	ch.openWorkspaceContext()
	h.until(t, func() bool { return !ch.composer.workspace.loading })
	tt := ui.NewTester(ch.ViewCompact, 420, 700)
	tt.Frame()
	if !tt.HasText("工作目录："+root) || !tt.HasText("文件来自工作目录；所属项目分组不会改变工作目录。") {
		t.Fatal("context picker did not explain the actual working directory")
	}
	selected, ok := tt.AccessByRole(ui.RoleCheckBox, "选择上下文 already.txt")
	if !ok || !selected.Checked {
		t.Fatal("moving lost the existing context selection")
	}
	if err := tt.Click("选择上下文 same.txt"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("完成添加上下文"); err != nil {
		t.Fatal(err)
	}
	h.until(t, func() bool { return !ch.attachmentReadPending() })
	if len(ch.pending) != 2 || ch.pending[0].content != "原草稿内容" || ch.pending[1].content != "原目录内容" || ch.input != "保留草稿" {
		t.Fatalf("move changed draft context: %+v", ch.pending)
	}
	tt.Frame()
	if err := tt.Click("消息输入"); err != nil {
		t.Fatal(err)
	}
	tt.Type(" @same")
	tt.Frame()
	if !tt.HasText("文件目录：" + root) {
		t.Fatal("file mention did not identify the actual working directory")
	}
}
