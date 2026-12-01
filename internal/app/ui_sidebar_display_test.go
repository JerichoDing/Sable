package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"sable/internal/chat"
	"sable/internal/services/settings"
	"sable/internal/theme"
)

func TestSidebarDisplayFilterAndPreference(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(map[bool]string{false: "light", true: "dark"}[dark], func(t *testing.T) {
			a := newDialogTestApp()
			a.settingsStore = settings.NewStore(filepath.Join(t.TempDir(), "settings.json"))
			a.chat.AttachClient(nil, t.TempDir(), &sidebarFixtureClient{})
			tt := ui.NewTester(a.view, 880, 680)
			tt.SetDark(dark)
			tt.Frame()
			if _, ok := tt.Find("会话 代码审查"); !ok {
				t.Fatal("active session missing")
			}
			if _, ok := tt.Find("会话 已完成的讨论"); ok {
				t.Fatal("archived session visible by default")
			}
			if err := tt.Click("会话列表显示设置"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if dir := os.Getenv("SIDEBAR_DISPLAY_SNAPSHOT_DIR"); dir != "" {
				tt.Advance(theme.ColorFade * 4)
				tt.Frame()
				writeBotIdentityPNG(t, filepath.Join(dir, map[bool]string{false: "display-light.png", true: "display-dark.png"}[dark]), tt.Image())
			}
			if err := tt.Click("会话状态 已归档"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if _, ok := tt.Find("会话 已完成的讨论"); !ok {
				t.Fatal("archived filter did not show session")
			}
			if _, ok := tt.Find("会话 代码审查"); ok {
				t.Fatal("active session remained in archived filter")
			}
			if err := tt.Click("会话状态 全部"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if _, ok := tt.Find("会话 已完成的讨论"); !ok {
				t.Fatal("all filter omitted archive")
			}
			if _, ok := tt.Find("会话 代码审查"); !ok {
				t.Fatal("all filter omitted active")
			}
			if err := tt.Click("会话样式 预览"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			settings, err := a.settingsStore.Load()
			if err != nil || settings.SidebarSessionStatus != "all" || !settings.SidebarSessionPreview {
				t.Fatalf("saved settings = %+v, %v", settings, err)
			}
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if a.sidebarDisplayOpen || !tt.Focused("会话列表显示设置") {
				t.Fatal("Escape did not close settings and restore focus")
			}
		})
	}
}

func TestSidebarSearchFindsArchivedAndRevealsSelection(t *testing.T) {
	a := newDialogTestApp()
	a.chat.AttachClient(nil, t.TempDir(), &sidebarFixtureClient{})
	tt := ui.NewTester(a.view, 880, 680)
	tt.Frame()
	if err := tt.Click("搜索会话"); err != nil {
		t.Fatal(err)
	}
	tt.Type("已完成的讨论")
	tt.Frame()
	item, ok := tt.Access("已完成的讨论")
	if !ok || !strings.Contains(item.Description, "已归档") {
		t.Fatalf("archived search result missing status: %+v", item)
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.chat.SessionID() != "archived" || a.sidebarSessionStatus != "all" {
		t.Fatal("search did not open and reveal archived conversation")
	}
	row, ok := tt.Access("会话 已完成的讨论")
	if !ok || !row.Checked {
		t.Fatal("selected archived row is hidden")
	}
}

func TestSidebarSearchRevealsActiveSessionFromArchiveFilter(t *testing.T) {
	a := newDialogTestApp()
	a.chat = a.newChat()
	a.chat.OnSessionStarted = nil
	a.chat.AttachClient(nil, t.TempDir(), &sidebarFixtureClient{})
	a.sidebarSessionStatus = "archived"
	tt := ui.NewTester(a.view, 880, 680)
	tt.Frame()
	if err := tt.Click("搜索会话"); err != nil {
		t.Fatal(err)
	}
	tt.Type("代码审查")
	tt.Frame()
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	row, ok := tt.Access("会话 代码审查")
	if a.chat.SessionID() != "code" || a.sidebarSessionStatus != "all" || !ok || !row.Checked {
		t.Fatal("search opened an active conversation without revealing its selected row")
	}
}

func TestSidebarSearchRevealsSessionWhenSettingsCannotBeSaved(t *testing.T) {
	for _, tc := range []struct {
		query, status, sessionID, row string
	}{
		{"已完成的讨论", "active", "archived", "会话 已完成的讨论"},
		{"代码审查", "archived", "code", "会话 代码审查"},
	} {
		t.Run(tc.status, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "settings.json")
			if err := os.WriteFile(path, []byte("{broken"), 0600); err != nil {
				t.Fatal(err)
			}
			a := newDialogTestApp()
			a.settingsStore = settings.NewStore(path)
			a.chat.AttachClient(nil, t.TempDir(), &sidebarFixtureClient{})
			a.sidebarSessionStatus = tc.status
			tt := ui.NewTester(a.view, 880, 680)
			tt.Frame()
			if err := tt.Click("搜索会话"); err != nil {
				t.Fatal(err)
			}
			tt.Type(tc.query)
			tt.Frame()
			tt.Key(0, ui.KeyDown)
			tt.Key(0, ui.KeyEnter)
			tt.Frame()
			row, ok := tt.Access(tc.row)
			if a.chat.SessionID() != tc.sessionID || a.sidebarSessionStatus != "all" || !ok || !row.Checked {
				t.Fatal("settings failure hid the selected search result")
			}
			if _, ok := tt.AccessByRole(ui.RoleAlert, "操作失败提示"); !ok || !strings.Contains(a.actionError, "无法保存侧栏筛选设置") {
				t.Fatal("settings failure was not reported independently")
			}
			data, err := os.ReadFile(path)
			if err != nil || string(data) != "{broken" {
				t.Fatal("failed preference write altered the settings file")
			}
		})
	}
}

func TestNewSessionRemainsVisibleWhenFilterCannotBeSaved(t *testing.T) {
	for _, shortcut := range []bool{false, true} {
		t.Run(map[bool]string{false: "button", true: "shortcut"}[shortcut], func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "settings.json")
			if err := os.WriteFile(path, []byte("{broken"), 0600); err != nil {
				t.Fatal(err)
			}
			a := groupTestApp(t)
			a.settingsStore = settings.NewStore(path)
			a.sessionManager = chat.NewManager(nil, a.newChat, nil)
			t.Cleanup(a.sessionManager.Close)
			a.sessionManager.OnSelect = a.showManagedSession
			old := a.sessionManager.Open(a.projectRoot, "existing", nil)
			a.chat, a.chats[0], a.sidebarSessionStatus = old, old, "archived"
			tt := ui.NewTester(a.view, 880, 680)
			tt.Frame()
			if shortcut {
				tt.Key(ui.Cmd, ui.KeyN)
			} else if err := tt.Click("新建会话"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			row, ok := tt.Access("会话 新会话")
			if a.chat == old || a.sidebarSessionStatus != "all" || !ok || !row.Checked || !tt.Focused("消息输入") {
				t.Fatal("new session was hidden or lost focus after the preference write failed")
			}
			if _, ok := tt.AccessByRole(ui.RoleAlert, "操作失败提示"); !ok {
				t.Fatal("preference failure was not reported")
			}
		})
	}
}

func TestPinnedSessionRevealPreservesArchiveFilter(t *testing.T) {
	a := newDialogTestApp()
	a.sidebarSessionStatus = "archived"
	a.revealSidebarSessionStatus(false, true)
	if a.sidebarSessionStatus != "archived" {
		t.Fatal("opening an independently pinned session changed the filter")
	}
}
