package chat

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"sable/internal/theme"
)

func TestArchiveMenuFailureRetryAndRestore(t *testing.T) {
	h, client := historyFixture(t)
	ch := h.manager.Open(t.TempDir(), "stored", nil)
	h.ready(t, ch)
	h.manager.Show(ch)
	ch.input = "保留草稿"
	ch.OnSessionArchiveReveal = func(_, _, origin string, _ bool) string { return origin }
	client.archiveErr = errors.New("归档失败")
	tt := ui.NewTester(func(c *ui.Context) { ch.SidebarFilteredSessions(c, "", "all") }, 320, 400)
	tt.Frame()
	if err := tt.Click("会话操作 新会话"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("归档会话"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("确认归档会话"); err != nil {
		t.Fatal(err)
	}
	h.until(t, func() bool { return !ch.sessionActions.busy && ch.sessionActions.err != "" })
	tt.Frame()
	if !ch.sessionActions.open || !tt.HasText("归档失败") || !tt.Focused("取消归档会话") || ch.archived {
		t.Fatal("archive failure did not preserve the confirmation and its focus")
	}
	client.lock.Lock()
	client.archiveErr = nil
	client.lock.Unlock()
	if err := tt.Click("确认归档会话"); err != nil {
		t.Fatal(err)
	}
	h.until(t, func() bool { return !h.manager.archiving["stored"] && ch.archived })
	tt.Frame()
	label := "会话操作 " + sessionTitle(ch.archivedSessions[0])
	if ch.sessionActions.open || !tt.Focused(label) || ch.input != "保留草稿" {
		t.Fatal("archive did not retain the row, focus and draft")
	}
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	client.lock.Lock()
	client.archiveErr = errors.New("恢复失败")
	client.lock.Unlock()
	if err := tt.Click("恢复会话"); err != nil {
		t.Fatal(err)
	}
	h.until(t, func() bool { return !ch.sessionActions.busy && ch.sessionActions.err != "" })
	tt.Frame()
	if !ch.sessionActions.open || !tt.HasText("恢复失败") || !tt.Focused("恢复会话") || !ch.archived {
		t.Fatal("restore failure did not retain the menu and focus")
	}
	client.lock.Lock()
	client.archiveErr = nil
	client.lock.Unlock()
	if err := tt.Click("恢复会话"); err != nil {
		t.Fatal(err)
	}
	h.until(t, func() bool { return !h.manager.archiving["stored"] && !ch.archived })
	tt.Frame()
	label = "会话操作 " + sessionTitle(ch.sessions[0])
	if ch.sessionActions.open || !tt.Focused(label) || ch.input != "保留草稿" {
		t.Fatal("restore did not retain the row, focus and draft")
	}
}

func TestArchiveMenuDismissedBeforeCompletion(t *testing.T) {
	h, client := historyFixture(t)
	ch := h.manager.Open(t.TempDir(), "stored", nil)
	h.ready(t, ch)
	gate := make(chan struct{})
	client.archiveGate = gate
	tt := ui.NewTester(func(c *ui.Context) { ch.SidebarFilteredSessions(c, "", "all") }, 320, 400)
	tt.Frame()
	if err := tt.Click("会话操作 新会话"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("归档会话"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("确认归档会话"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if ch.sessionActions.open {
		t.Fatal("Escape did not dismiss pending confirmation")
	}
	close(gate)
	h.until(t, func() bool { return !h.manager.archiving["stored"] && ch.archived })
	tt.Frame()
	if ch.sessionActions.open || ch.sessionActions.refocus || ch.sessionActions.busy {
		t.Fatal("late archive reclaimed focus")
	}
}

func TestSidebarSessionArchiveConfirmation(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(map[bool]string{false: "light", true: "dark"}[dark], func(t *testing.T) {
			h, client := historyFixture(t)
			root := t.TempDir()
			ch := h.manager.Open(root, "stored", nil)
			h.ready(t, ch)
			ch.input = "未发送草稿"
			tt := ui.NewTester(func(c *ui.Context) {
				ui.Column(c).Fill().Padding(theme.Space3).Children(func() { ch.SidebarSessions(c, "") })
			}, 320, 400)
			tt.SetDark(dark)
			tt.Frame()
			if err := tt.Click("会话操作 新会话"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if err := tt.Click("归档会话"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !tt.Focused("取消归档会话") {
				t.Fatal("confirmation did not receive focus")
			}
			tt.Advance(theme.ColorFade * 4)
			tt.Frame()
			saveTestPNG(t, os.Getenv("SESSION_ACTION_SNAPSHOT_DIR"), map[bool]string{false: "archive-light.png", true: "archive-dark.png"}[dark], tt.Image())
			if err := tt.Click("取消归档会话"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if ch.archived || ch.input != "未发送草稿" || !tt.Focused("会话操作 新会话") {
				t.Fatal("cancel changed session or lost focus")
			}
			if err := tt.Click("会话操作 新会话"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if err := tt.Click("归档会话"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if ch.sessionActions.open || ch.archived || !tt.Focused("会话操作 新会话") {
				t.Fatal("Escape failed to dismiss and restore focus")
			}
			if err := tt.Click("会话操作 新会话"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if err := tt.Click("归档会话"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if err := tt.Click("确认归档会话"); err != nil {
				t.Fatal(err)
			}
			h.until(t, func() bool { return !h.manager.archiving["stored"] && ch.archived })
			client.lock.Lock()
			archived := client.archived
			client.lock.Unlock()
			if !archived || ch.input != "未发送草稿" {
				t.Fatal("confirmed archive lost session state")
			}
		})
	}
}

func TestSessionActionsSupportArrowNavigation(t *testing.T) {
	h, _ := historyFixture(t)
	root, destination := t.TempDir(), t.TempDir()
	h.manager.ProjectRoots = func() []string { return []string{root, destination} }
	ch := h.manager.Open(root, "stored", nil)
	h.ready(t, ch)
	ch.input = "保留草稿"
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Padding(theme.Space3).Children(func() { ch.SidebarSessions(c, "") })
	}, 320, 400)
	tt.Frame()
	if err := tt.Click("会话操作 新会话"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.Focused("置顶会话") {
		t.Fatal("menu did not focus its first action")
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if !tt.Focused("重命名会话") {
		t.Fatal("down arrow did not focus rename")
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if !tt.Focused("移动会话") {
		t.Fatal("down arrow did not focus move")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !tt.Focused("移动到项目 " + root) {
		t.Fatal("move menu did not focus its current project")
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if !tt.Focused("移动到项目 " + destination) {
		t.Fatal("down arrow did not reach the destination")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if ch.sessionActions.open || !tt.Focused("会话操作 新会话") || ch.input != "保留草稿" {
		t.Fatalf("Escape did not restore the trigger and preserve the draft: open=%v focus=%v draft=%q", ch.sessionActions.open, tt.Focused("会话操作 新会话"), ch.input)
	}
}

func TestSessionMoveMenuKeepsMissingCurrentDestination(t *testing.T) {
	h, _ := historyFixture(t)
	root, current := t.TempDir(), t.TempDir()
	h.manager.ProjectRoots = func() []string { return []string{root} }
	ch := h.manager.Open(root, "stored", nil)
	h.ready(t, ch)
	ch.groupRoot = &current
	for i := range ch.sessions {
		if ch.sessions[i].id == ch.sessionID {
			ch.sessions[i].groupRoot = &current
		}
	}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Padding(theme.Space3).Children(func() { ch.SidebarSessions(c, "") })
	}, 320, 400)
	tt.Frame()
	if err := tt.Click("会话操作 新会话"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("移动会话"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	label := "移动到项目 " + current
	item, ok := tt.AccessByRole(ui.RoleMenuItemRadio, label)
	if !ok || !item.Checked || item.Description != current || !tt.Focused(label) {
		t.Fatalf("missing current destination: %+v", item)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if ch.sessionActions.open || ch.ActiveSessionGroup() != current {
		t.Fatal("selecting the current destination changed the session")
	}
}

func TestSidebarDeleteAndContextMenuRequireConfirmation(t *testing.T) {
	h, client := historyFixture(t)
	root := t.TempDir()
	ch := h.manager.Open(root, "stored", nil)
	h.ready(t, ch)
	ch.input = "保留草稿"
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Padding(theme.Space3).Children(func() { ch.SidebarSessions(c, "") })
	}, 264, 400)
	tt.Frame()
	auditInside(t, tt, "会话操作 新会话", 264, 400)
	if err := tt.Click("会话操作 新会话"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("删除会话"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find("确认删除会话"); !ok {
		t.Fatal("delete confirmation missing")
	}
	if err := tt.Click("取消删除会话"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ch.input != "保留草稿" || h.manager.views["stored"] != ch {
		t.Fatal("cancel deleted the session or draft")
	}

	// The secondary-click menu must not bypass the same confirmation.
	if err := tt.Click("会话 新会话"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Shift, ui.KeyF10)
	if err := tt.ChooseMenuItem("归档（隐藏）会话"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find("确认归档会话"); !ok {
		t.Fatal("context menu skipped archive confirmation")
	}
	client.lock.Lock()
	archived := client.archived
	client.lock.Unlock()
	if archived {
		t.Fatal("context menu archived before confirmation")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if ch.sessionActions.open || ch.archived || !tt.Focused("会话 新会话") {
		t.Fatal("Escape changed archive state")
	}
}

func TestNewSessionButtonFocusesNewComposer(t *testing.T) {
	h := managerFixture(t)
	h.manager.UseClient(h.client)
	old := h.manager.Open(t.TempDir(), "existing", nil)
	h.ready(t, old)
	old.input = "旧会话草稿"
	current := old
	h.manager.OnSelect = func(_, target *Chat) { current = target }
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			current.NavigationActions(c)
			ui.Box(c).FillWidth().Grow(1).Children(func() { current.View(c) })
		})
	}, 960, 700)
	tt.Frame()
	if err := tt.Click("新会话"); err != nil {
		t.Fatal(err)
	}
	if current == old || old.input != "旧会话草稿" {
		t.Fatal("new session replaced the old draft")
	}
	h.ready(t, current)
	tt.Frame()
	if !tt.Focused("消息输入") {
		t.Fatal("new session did not focus its composer")
	}
}

func TestRailNewSessionUsesIndependentGroup(t *testing.T) {
	h := managerFixture(t)
	h.manager.UseClient(h.client)
	old := h.manager.Open(t.TempDir(), "existing", nil)
	h.ready(t, old)
	old.input = "旧草稿"
	current := old
	h.manager.OnSelect = func(_, target *Chat) { current = target }
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			current.NavigationRailActions(c)
			ui.Box(c).FillWidth().Grow(1).Children(func() { current.View(c) })
		})
	}, 960, 700)
	tt.Frame()
	if err := tt.Click("新会话"); err != nil {
		t.Fatal(err)
	}
	h.ready(t, current)
	tt.Frame()
	if current == old || current.ActiveSessionGroup() != "" || old.input != "旧草稿" || !tt.Focused("消息输入") {
		t.Fatal("rail new session lost independent grouping, draft, or composer focus")
	}
}

func TestLongSessionNameKeepsConfirmationControlsVisible(t *testing.T) {
	ch := New("")
	ch.client = newFakeClient()
	ch.sessionID = "long"
	name := strings.Repeat("很长的会话名称", 30)
	ch.sessions = []sessionMeta{{id: "long", name: name, current: true}}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Padding(theme.Space3).Children(func() { ch.SidebarSessions(c, "") })
	}, 264, 300)
	tt.Frame()
	if err := tt.Click("会话操作 " + name); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("删除会话"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	auditInside(t, tt, "确认删除会话", 264, 300)
	auditInside(t, tt, "取消删除会话", 264, 300)
}
