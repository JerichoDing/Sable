package chat

import (
	"errors"
	"testing"

	"github.com/egoist/mygo/ui"
	"sable/internal/theme"
)

func TestSessionPinFailureAndDismissedCompletion(t *testing.T) {
	h, client := historyFixture(t)
	ch := h.manager.Open(t.TempDir(), "stored", nil)
	h.ready(t, ch)
	h.manager.Show(ch)
	client.pinErr = errors.New("置顶失败")
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			ch.SidebarPinnedSessions(c.Key("pinned"), "")
			ch.SidebarSessions(c.Key("recent"), "")
		})
	}, 320, 500)
	tt.Frame()
	if err := tt.Click("会话操作 新会话"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("置顶会话"); err != nil {
		t.Fatal(err)
	}
	h.until(t, func() bool { return !ch.sessionActions.busy && ch.sessionActions.err != "" })
	tt.Frame()
	if !ch.sessionActions.open || !tt.HasText("置顶失败") || !tt.Focused("置顶会话") {
		t.Fatal("pin failure did not retain the menu and focus")
	}
	client.lock.Lock()
	client.pinErr = nil
	client.lock.Unlock()
	gate := make(chan struct{})
	client.pinGate = gate
	if err := tt.Click("置顶会话"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if ch.sessionActions.open || !tt.Focused("会话操作 新会话") {
		t.Fatal("Escape did not dismiss the pending pin menu")
	}
	close(gate)
	h.until(t, func() bool { return !h.manager.archiving["stored"] && ch.pinned })
	tt.Frame()
	if ch.sessionActions.open || ch.sessionActions.refocus || ch.sessionActions.busy {
		t.Fatal("late pin completion reopened the menu or restored focus")
	}
}

func TestSessionPinReturnsFocusToMovedRow(t *testing.T) {
	h, _ := historyFixture(t)
	ch := h.manager.Open(t.TempDir(), "stored", nil)
	h.ready(t, ch)
	h.manager.Show(ch)
	ch.OnSessionPinReveal = func(_, _, _ string, pinned bool) string {
		if pinned {
			return "pinned"
		}
		return "sidebar"
	}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			ch.SidebarPinnedSessions(c.Key("pinned"), "")
			ch.SidebarSessions(c.Key("recent"), "")
		})
	}, 320, 500)
	tt.Frame()
	for _, step := range []struct {
		label  string
		pinned bool
	}{{"置顶会话", true}, {"取消置顶", false}} {
		if err := tt.Click("会话操作 " + sessionTitle(ch.sessions[0])); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if err := tt.Click(step.label); err != nil {
			t.Fatal(err)
		}
		h.until(t, func() bool { return !h.manager.archiving["stored"] && ch.pinned == step.pinned })
		tt.Frame()
		tt.Frame()
		label := "会话操作 " + sessionTitle(ch.sessions[0])
		if ch.sessionActions.open || ch.sessionActions.refocus || !tt.Focused(label) {
			t.Fatalf("%s did not return focus to %s: state=%+v", step.label, label, ch.sessionActions)
		}
	}
}

func TestPinnedSessionMenuAndArchive(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(map[bool]string{false: "light", true: "dark"}[dark], func(t *testing.T) {
			h, client := historyFixture(t)
			root := t.TempDir()
			ch := h.manager.Open(root, "stored", nil)
			h.ready(t, ch)
			ch.input = "未发送草稿"
			tt := ui.NewTester(func(c *ui.Context) {
				ui.Column(c).Fill().Padding(theme.Space3).Children(func() {
					ch.SidebarPinnedSessions(c.Key("pinned"), "")
					ch.SidebarSessions(c.Key("recent"), "")
				})
			}, 320, 500)
			tt.SetDark(dark)
			tt.Frame()
			pin := func(label string, want bool) {
				t.Helper()
				if err := tt.Click("会话操作 " + sessionTitle(ch.sessions[0])); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				h.until(t, func() bool { return !h.manager.archiving["stored"] && ch.pinned == want })
				tt.Frame()
				if ch.HasPinnedSessions() != want || ch.input != "未发送草稿" {
					t.Fatal("pin failed or lost draft")
				}
			}
			pin("置顶会话", true)
			pin("取消置顶", false)
			pin("置顶会话", true)
			if err := tt.Click("会话操作 " + sessionTitle(ch.sessions[0])); err != nil {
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
			if ch.HasPinnedSessions() || ch.pinned || ch.input != "未发送草稿" {
				t.Fatal("archive kept pin or lost draft")
			}
			client.lock.Lock()
			pinned := client.pinned
			client.lock.Unlock()
			if pinned {
				t.Fatal("archive did not clear persisted pin")
			}
		})
	}
}

func TestPinnedSessionsRemainAvailableAcrossProjects(t *testing.T) {
	h := managerFixture(t)
	h.manager.UseClient(h.client)
	first, second := t.TempDir(), t.TempDir()
	ch := h.manager.Open(first, "one", nil)
	h.ready(t, ch)
	h.manager.directory[second] = []sessionMeta{{id: "two", projectRoot: second, name: "另一个项目", pinned: true}}
	var selected *Chat
	h.manager.OnSelect = func(_, target *Chat) { selected = target }
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Padding(theme.Space3).Children(func() { ch.SidebarPinnedSessions(c, "") })
	}, 320, 400)
	tt.Frame()
	if err := tt.Click("会话 另一个项目"); err != nil {
		t.Fatal(err)
	}
	if selected == nil || selected.projectRoot != second || selected.currentSessionID() != "two" {
		t.Fatal("pinned row did not open the original project's session")
	}
}
