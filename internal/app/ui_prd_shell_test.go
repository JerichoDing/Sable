package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestPRDSidebarQuickNavigationAndSettingsPage(t *testing.T) {
	a := newDialogTestApp()
	tt := ui.NewTester(a.view, 1180, 780)
	tt.Frame()
	scheduleClick(t, tt, "连接器")
	if !a.settingsOpen || a.settingsTab != "connectors" {
		t.Fatal("connector shortcut did not open its settings page")
	}
	panel := foundationRect(t, tt, "设置面板")
	sidebar := foundationRect(t, tt, "workspace-sidebar")
	if panel.X >= sidebar.X+sidebar.W || panel.W < 500 {
		t.Fatalf("settings did not occupy the main workspace: sidebar=%+v settings=%+v", sidebar, panel)
	}
	if err := tt.Click("更多"); err == nil || !a.settingsOpen {
		t.Fatal("settings leaked pointer input to the sidebar")
	}
	scheduleClick(t, tt, "关闭设置")
	scheduleClick(t, tt, "更多")
	scheduleClick(t, tt, "团队")
	if a.settingsOpen || a.nav != "team" {
		t.Fatal("sidebar navigation did not leave settings for the team")
	}
	scheduleClick(t, tt, "规划")
	if a.nav != "planning" {
		t.Fatal("planning shortcut did not open planning")
	}
}

func TestPRDTeamBotGridAdaptsToWorkspaceWidth(t *testing.T) {
	for _, width := range []int{880, 1180} {
		a := groupTestApp(t)
		a.nav, a.teamUI.tab = "team", 0
		tt := ui.NewTester(a.view, width, 1000)
		tt.Frame()
		first := foundationRect(t, tt, "查看 Bot "+a.teamUI.bots[0].Name)
		second := foundationRect(t, tt, "查看 Bot "+a.teamUI.bots[1].Name)
		if second.X <= first.X || second.Y != first.Y || second.X+second.W > float32(width) {
			t.Fatalf("Bot grid did not lay out reachable cards at %d: first=%+v second=%+v", width, first, second)
		}
	}
}

func TestSidebarTeamBootstrapLeavesSettings(t *testing.T) {
	a := teamTestApp(t)
	a.settingsOpen, a.settingsTab = true, "models"
	var jobs []func()
	a.teamUI.work = func(fn func()) { jobs = append(jobs, fn) }
	tt := ui.NewTester(a.view, 1180, 780)
	tt.Frame()
	scheduleClick(t, tt, "关闭设置")
	scheduleClick(t, tt, "一键创建 Chief 团队")
	if a.settingsOpen || a.nav != "team" || len(jobs) != 1 {
		t.Fatal("bootstrap must show team progress and errors instead of leaving settings in front")
	}
}

func selectTeamBotAction(t *testing.T, a *App, tt *ui.Tester, botID, action string) {
	t.Helper()
	for _, bot := range a.teamUI.bots {
		if bot.ID == botID {
			label := action + botID
			switch action {
			case "team-edit-":
				label = "编辑 Bot " + bot.Name
			case "team-chat-":
				label = "与 " + bot.Name + " 对话"
			}
			if _, ok := tt.Find(label); !ok {
				scheduleClick(t, tt, "查看 Bot "+bot.Name)
			}
			scheduleClick(t, tt, label)
			return
		}
	}
	t.Fatal("Bot not found")
}

func TestPRDTeamBotCardsExpandAndCollapse(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := groupTestApp(t)
		a.nav, a.teamUI.tab = "team", 0
		first, second := a.teamUI.bots[0], a.teamUI.bots[1]
		tt := ui.NewTester(a.view, 1180, 950)
		tt.SetDark(dark)
		tt.Frame()
		if _, ok := tt.Find("编辑 Bot " + first.Name); ok {
			t.Fatal("details shown before selecting a Bot")
		}
		scheduleClick(t, tt, "查看 Bot "+first.Name)
		if a.teamUI.selected != first.ID {
			t.Fatal("card did not expand")
		}
		foundationRect(t, tt, "Bot 详情 "+first.Name)
		foundationRect(t, tt, "与 "+first.Name+" 对话")
		scheduleClick(t, tt, "查看 Bot "+second.Name)
		if a.teamUI.selected != second.ID {
			t.Fatal("switching cards retained previous Bot")
		}
		if _, ok := tt.Find("编辑 Bot " + first.Name); ok {
			t.Fatal("previous details remained open")
		}
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		if a.teamUI.selected != "" || !tt.Focused("查看 Bot "+second.Name) {
			t.Fatal("Escape did not collapse details and restore card focus")
		}
	}
}

func selectTeamGroupAction(t *testing.T, a *App, tt *ui.Tester, groupID, action string) {
	t.Helper()
	for _, group := range a.teamUI.groups {
		if group.ID == groupID {
			label := action + groupID
			switch action {
			case "team-group-open-":
				label = "打开群聊 " + group.Name
			case "team-group-edit-":
				label = "配置群 " + group.Name
			}
			if _, ok := tt.Find(label); !ok {
				scheduleClick(t, tt, "查看群聊 "+group.Name)
			}
			scheduleClick(t, tt, label)
			return
		}
	}
	t.Fatal("group not found")
}

func TestPRDTeamGroupRowsExpandAndCollapse(t *testing.T) {
	a := groupConversationTestApp(t)
	a.nav, a.teamUI.tab = "team", 1
	a.teamUI.groupExpanded = ""
	g := a.teamUI.groups[0]
	tt := ui.NewTester(a.view, 1180, 950)
	tt.Frame()
	if _, ok := tt.Find("打开群聊 " + g.Name); ok {
		t.Fatal("group details appeared before selection")
	}
	scheduleClick(t, tt, "查看群聊 "+g.Name)
	foundationRect(t, tt, "群聊详情 "+g.Name)
	foundationRect(t, tt, "打开群聊 "+g.Name)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.teamUI.groupExpanded != "" || !tt.Focused("查看群聊 "+g.Name) {
		t.Fatal("Escape did not collapse group and restore row focus")
	}
}

func TestTeamSelectionRevealsDetailsInNarrowWindow(t *testing.T) {
	for _, group := range []bool{false, true} {
		a := groupConversationTestApp(t)
		a.nav = "team"
		key, detail := "查看 Bot "+a.teamUI.bots[0].Name, "Bot 详情 "+a.teamUI.bots[0].Name
		a.teamUI.tab, a.teamUI.selected = 0, ""
		if group {
			a.teamUI.tab, a.teamUI.groupExpanded = 1, ""
			key, detail = "查看群聊 "+a.teamUI.groups[0].Name, "群聊详情 "+a.teamUI.groups[0].Name
		}
		tt := foundationTester(a, 320, 580, a.teamView)
		tt.Frame()
		scheduleClick(t, tt, key)
		tt.Frame()
		r := foundationRect(t, tt, detail)
		if r.W <= 0 || r.H <= 0 || r.Y >= 580 || r.Y+r.H <= 0 {
			t.Fatalf("selected details are not visible: %+v", r)
		}
	}
}
