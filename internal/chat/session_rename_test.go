package chat

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/egoist/mygo/ui"
	"sable/internal/protocol"
	"sable/internal/theme"
)

func TestSessionRenamePopoverValidationAndSave(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(map[bool]string{false: "light", true: "dark"}[dark], func(t *testing.T) {
			h, client := historyFixture(t)
			root := t.TempDir()
			ch := h.manager.Open(root, "stored", nil)
			h.ready(t, ch)
			h.manager.Show(ch)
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
			if err := tt.Click("重命名会话"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !tt.Focused("会话名称") {
				t.Fatal("rename input did not receive focus")
			}
			tt.Advance(theme.ColorFade * 4)
			tt.Frame()
			saveTestPNG(t, os.Getenv("SESSION_RENAME_SNAPSHOT_DIR"), map[bool]string{false: "rename-light.png", true: "rename-dark.png"}[dark], tt.Image())
			tt.Compose("pinyin", 6)
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if !ch.sessionActions.open || !tt.Focused("会话名称") {
				t.Fatal("IME Escape dismissed rename")
			}
			tt.Compose("", 0)
			tt.Key(ui.Cmd, ui.KeyA)
			tt.Key(0, ui.KeyBackspace)
			tt.Frame()
			if err := tt.Click("保存会话名称"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !tt.HasText("请输入会话名称") || !ch.sessionActions.open {
				t.Fatal("empty name was accepted")
			}
			if err := tt.Click("会话名称"); err != nil {
				t.Fatal(err)
			}
			tt.Type("产品讨论")
			tt.Key(0, ui.KeyEnter)
			h.until(t, func() bool { return !h.manager.archiving["stored"] && ch.currentTitle() == "产品讨论" })
			tt.Frame()
			if ch.sessionActions.open || ch.input != "未发送草稿" {
				t.Fatal("save did not close or retained draft changed")
			}
			if !tt.Focused("会话操作 产品讨论") {
				t.Fatal("save did not return focus to action")
			}
			client.lock.Lock()
			name := client.name
			client.lock.Unlock()
			if name != "产品讨论" {
				t.Fatalf("saved name = %q", name)
			}
		})
	}
}

func TestSessionRenameFailureAndLateCompletion(t *testing.T) {
	h, client := historyFixture(t)
	ch := h.manager.Open(t.TempDir(), "stored", nil)
	h.ready(t, ch)
	client.renameErr = errors.New("写入失败")
	tt := ui.NewTester(func(c *ui.Context) { ui.Column(c).Fill().Children(func() { ch.SidebarSessions(c, "") }) }, 320, 400)
	tt.Frame()
	if err := tt.Click("会话操作 新会话"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("重命名会话"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("新名称")
	if err := tt.Click("保存会话名称"); err != nil {
		t.Fatal(err)
	}
	h.until(t, func() bool { return !ch.sessionActions.busy && ch.sessionActions.err != "" })
	tt.Frame()
	if !tt.HasText("写入失败") || ch.sessionActions.draft != "新名称" {
		t.Fatal("failure discarded editor draft")
	}
	client.lock.Lock()
	client.renameErr = nil
	client.lock.Unlock()
	gate := make(chan struct{})
	client.renameGate = gate
	if err := tt.Click("保存会话名称"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if ch.sessionActions.open {
		t.Fatal("Escape did not close busy editor")
	}
	if err := tt.Click("会话操作 新会话"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// Reopening the menu before the first save completes must not be closed by it.
	close(gate)
	h.until(t, func() bool { return !h.manager.archiving["stored"] && ch.currentTitle() == "新名称" })
	tt.Frame()
	if !ch.sessionActions.open || ch.sessionActions.confirm != "" {
		t.Fatal("late result closed the reopened menu")
	}
}

func TestRenameSessionReportsFailureAfterMenuDismissal(t *testing.T) {
	for _, reopen := range []bool{false, true} {
		t.Run(map[bool]string{false: "closed", true: "reopened"}[reopen], func(t *testing.T) {
			h, client := historyFixture(t)
			ch := h.manager.Open(t.TempDir(), "stored", nil)
			h.ready(t, ch)
			h.manager.Show(ch)
			gate := make(chan struct{})
			client.renameGate, client.renameErr = gate, errors.New("重命名失败")
			tt := ui.NewTester(func(c *ui.Context) { ch.SidebarSessions(c, "") }, 320, 400)
			tt.Frame()
			for _, label := range []string{"会话操作 新会话", "重命名会话"} {
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
			}
			tt.Key(ui.Cmd, ui.KeyA)
			tt.Type("新名称")
			if err := tt.Click("保存会话名称"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if reopen {
				if err := tt.Click("会话操作 新会话"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
			}
			close(gate)
			h.until(t, func() bool { return !h.manager.archiving["stored"] })
			ch.mu.RLock()
			connectionError := ch.connErr
			ch.mu.RUnlock()
			if ch.composer.notice != "重命名失败" || connectionError != "" || ch.sessionActions.open != reopen || ch.sessionActions.busy || ch.currentTitle() == "新名称" {
				t.Fatalf("late rename failure was lost or disturbed the new menu: notice=%q connection=%q state=%+v", ch.composer.notice, connectionError, ch.sessionActions)
			}
		})
	}
}

type emptyRenameClient struct{ *historyTestClient }

func (c *emptyRenameClient) ListSessions(context.Context, protocol.ListSessionsRequest) (protocol.ListSessionsResponse, error) {
	return protocol.ListSessionsResponse{}, nil
}

func TestRenamingNewLiveSessionSurvivesEmptyDirectoryRefresh(t *testing.T) {
	h := managerFixture(t)
	client := &emptyRenameClient{&historyTestClient{managerClient: h.client}}
	h.manager.UseClient(client)
	root := t.TempDir()
	ch := h.manager.Open(root, "new-session", nil)
	h.ready(t, ch)
	var completed bool
	h.manager.renameSession(ch, root, "new-session", "新的名称", func(err error) {
		if err != nil {
			t.Error(err)
		}
		completed = true
	})
	h.until(t, func() bool { return completed && h.manager.refreshing[root] == 0 })
	if ch.currentTitle() != "新的名称" {
		t.Fatalf("refresh lost unsaved session name: %q", ch.currentTitle())
	}
}
