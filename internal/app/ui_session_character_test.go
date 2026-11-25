package app

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/chat"
	"mygo-pilot/internal/services/settings"
	"mygo-pilot/internal/theme"
	"mygo-pilot/internal/whale"
)

func TestRolePurposeSelectionIsExplicitAndSessionScoped(t *testing.T) {
	a := &App{settingsStore: settings.NewStore(filepath.Join(t.TempDir(), "settings.json"))}
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	root := t.TempDir()
	first := a.sessionManager.Open(root, "coding-expert", nil)
	second := a.sessionManager.Open(root, "writing-expert", nil)
	if first.RolePurpose() != "" || second.RolePurpose() != "" {
		t.Fatal("identity inferred a purpose")
	}
	selected := first
	tt := ui.NewTester(func(c *ui.Context) {
		a.pal = theme.PaletteFor(c.Theme())
		ui.Column(c).Fill().Children(func() { a.rolePurposePicker(c, selected) })
	}, 400, 300)
	choose := func(label string) {
		t.Helper()
		if err := tt.Click("选择角色用途"); err != nil {
			t.Fatal(err)
		}
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	choose("研究")
	if first.RolePurpose() != "research" || second.RolePurpose() != "" {
		t.Fatal("purpose leaked to another session")
	}
	a.setSessionAvatarLook(first, whale.Look{Shape: "heart", Color: "green"})
	if first.RolePurpose() != "research" {
		t.Fatal("appearance reset explicit purpose")
	}
	selected = second
	tt.Frame()
	choose("写作")
	s, err := a.settingsStore.Load()
	if err != nil {
		t.Fatal(err)
	}
	restored := &App{sessionCharacters: s.SessionCharacters}
	m := chat.NewManager(nil, restored.newChat, nil)
	if m.Inspect(root, "coding-expert").RolePurpose() != "research" || m.Open(root, "writing-expert", nil).RolePurpose() != "writing" {
		t.Fatal("restart did not restore independent purpose choices")
	}
	selected = first
	tt.Frame()
	choose("通用")
	if first.RolePurpose() != "" || second.RolePurpose() != "writing" || first.AvatarLook().Shape != "heart" {
		t.Fatal("general reset affected another choice")
	}
}

func TestSplitSessionDetailsEditTheirOwnCharacter(t *testing.T) {
	a := &App{nav: "chat", settingsStore: settings.NewStore(filepath.Join(t.TempDir(), "settings.json"))}
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	root := t.TempDir()
	a.chat = a.sessionManager.Open(root, "primary", nil)
	other := a.sessionManager.Open(root, "secondary", nil)
	tt := ui.NewTester(func(c *ui.Context) {
		a.pal = theme.PaletteFor(c.Theme())
		other.View(c)
	}, theme.WindowWidth, theme.WindowHeight)
	if err := tt.Click("会话详情"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("编辑角色"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("角色形状：爱心"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if other.AvatarLook().Shape != "heart" || a.chat.AvatarLook().Shape == "heart" {
		t.Fatal("secondary details edited the primary session")
	}
	if err := tt.Click("返回会话详情"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find("session-details-panel"); !ok {
		t.Fatal("return from character settings closed details")
	}
}
