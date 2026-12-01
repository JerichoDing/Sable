package app

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"sable/internal/chat"
	"sable/internal/services/settings"
	"sable/internal/theme"
)

func TestSidebarBotDisplayAndCollapsedAvatars(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := groupTestApp(t)
		a.settingsStore = settings.NewStore(filepath.Join(t.TempDir(), "settings.json"))
		a.sessionManager = chat.NewManager(nil, a.newChat, nil)
		t.Cleanup(a.sessionManager.Close)
		a.projectChats = map[string]*chat.Chat{}
		a.frame.width = theme.SidebarMinWidth
		tt := ui.NewTester(a.view, 1000, 700)
		tt.SetDark(dark)
		tt.Frame()
		bot := a.teamUI.bots[0]
		row := foundationRect(t, tt, "Bot "+bot.Name)
		if row.W <= theme.ControlHeightNav {
			t.Fatal("default Bot list is not a full row")
		}
		scheduleClick(t, tt, "Bot 显示设置")
		if !tt.Focused("Bot 样式 列表") {
			t.Fatal("Bot display menu did not focus the selected list option")
		}
		if item, ok := tt.AccessByRole(ui.RoleMenuItemRadio, "Bot 样式 列表"); !ok || !item.Checked {
			t.Fatal("list style should be the selected menu item")
		}
		if item, ok := tt.AccessByRole(ui.RoleMenuItemCheckBox, "收起时显示头像"); !ok || !item.Checked {
			t.Fatal("collapsed avatars should be enabled in the menu")
		}
		scheduleClick(t, tt, "Bot 样式 图标")
		if item, ok := tt.AccessByRole(ui.RoleMenuItemRadio, "Bot 样式 图标"); !ok || !item.Checked {
			t.Fatal("icon style should be the selected menu item")
		}
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		if a.sidebarBotDisplayOpen || !tt.Focused("Bot 显示设置") {
			t.Fatal("Escape did not return focus to Bot settings")
		}
		row = foundationRect(t, tt, "Bot "+bot.Name)
		if row.W != theme.ControlHeightNav {
			t.Fatalf("icon width = %v", row.W)
		}
		scheduleClick(t, tt, "分区 团队 Bot")
		row = foundationRect(t, tt, "Bot "+bot.Name)
		if row.W != theme.ControlHeightNav {
			t.Fatal("collapsed section did not retain avatars")
		}
		scheduleClick(t, tt, "Bot "+bot.Name)
		teamID, botID := a.chat.TeamIdentity()
		if teamID != bot.Team || botID != bot.ID || a.chat.IsProjectConversation() {
			t.Fatal("avatar did not open the Bot's direct conversation")
		}
		scheduleClick(t, tt, "Bot 显示设置")
		if !tt.Focused("Bot 样式 图标") {
			t.Fatal("Bot display menu did not restore focus to the selected icon option")
		}
		scheduleClick(t, tt, "收起时显示头像")
		if item, ok := tt.AccessByRole(ui.RoleMenuItemCheckBox, "收起时显示头像"); !ok || item.Checked {
			t.Fatal("collapsed avatars should be disabled in the menu")
		}
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		if _, ok := tt.Find("Bot " + bot.Name); ok {
			t.Fatal("collapsed Bot avatar remained visible after disabling it")
		}
		saved, err := a.settingsStore.Load()
		if err != nil || !saved.SidebarBotIcons || !saved.SidebarBotHideCollapsed {
			t.Fatalf("preferences were not saved: %+v, %v", saved, err)
		}
		scheduleClick(t, tt, "分区 团队 Bot")
		row = foundationRect(t, tt, "Bot "+bot.Name)
		if row.W != theme.ControlHeightNav {
			t.Fatal("expanding lost the icon preference")
		}
	}
}

func TestSidebarBotIconsWrapAtMinimumWidth(t *testing.T) {
	a := groupTestApp(t)
	a.sidebarBotIcons = true
	a.frame.width = theme.SidebarMinWidth
	for i := 0; i < 9; i++ {
		bot := a.teamUI.bots[0]
		bot.ID, bot.Name = fmt.Sprintf("extra-%d", i), fmt.Sprintf("Extra %d", i)
		a.teamUI.bots = append(a.teamUI.bots, bot)
	}
	tt := ui.NewTester(a.view, 1000, 700)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	first := foundationRect(t, tt, "Bot "+a.teamUI.bots[0].Name)
	last := foundationRect(t, tt, "Bot Extra 8")
	if last.Y <= first.Y || last.X+last.W > theme.SidebarMinWidth {
		t.Fatalf("icons did not wrap within sidebar: first=%+v last=%+v", first, last)
	}
}

func TestSidebarBotEmptyStateCreatesBotInExistingTeam(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := groupTestApp(t)
		for i := range a.teamUI.bots {
			a.teamUI.bots[i].Hidden = true
		}
		tt := ui.NewTester(a.view, 1000, 700)
		tt.SetDark(dark)
		tt.Frame()
		if _, ok := tt.Find("一键创建 Chief 团队"); ok {
			t.Fatal("existing team offered to initialize another team")
		}
		scheduleClick(t, tt, "暂无可见 Bot，创建 Bot")
		if a.nav != "team" || a.teamUI.mode != "create" || a.teamUI.draft.Team != a.teamUI.teamID {
			t.Fatal("empty state did not open the existing team's Bot creation form")
		}
	}
}

func TestSidebarBotWithUnknownSectionRemainsAccessible(t *testing.T) {
	a := groupTestApp(t)
	bot := a.teamUI.bots[0]
	a.teamUI.bots[0].SectionID = "unknown-section"
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	tt := ui.NewTester(a.view, 1000, 700)
	tt.Frame()
	scheduleClick(t, tt, "Bot "+bot.Name)
	teamID, botID := a.chat.TeamIdentity()
	if teamID != bot.Team || botID != bot.ID || !a.chat.IsPersonalBotConversation() {
		t.Fatal("Bot with an unknown section did not open its personal conversation")
	}
}
