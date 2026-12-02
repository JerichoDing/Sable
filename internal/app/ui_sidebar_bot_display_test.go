package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"sable/internal/chat"
	"sable/internal/theme"
)

func TestSidebarCreatesBotWithNameAndResponsibility(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := groupTestApp(t)
		tt := ui.NewTester(a.view, 1000, 800)
		tt.SetDark(dark)
		tt.Frame()
		scheduleClick(t, tt, "创建 Bot")
		if !tt.Focused("编辑Bot 名称") {
			t.Fatal("new Bot name did not receive focus")
		}
		if _, ok := tt.Find("编辑Bot 工作目录"); ok {
			t.Fatal("creation exposed advanced configuration")
		}
		if _, ok := tt.Find("选择 Bot 模型"); ok {
			t.Fatal("creation exposed model configuration")
		}
		scheduleClick(t, tt, "编辑Bot 名称")
		tt.Type("文档助手")
		scheduleClick(t, tt, "Bot 角色说明")
		tt.Type("整理项目文档并核对事实")
		if dir := os.Getenv("SABLE_BOT_FORM_SNAPSHOT_DIR"); dir != "" {
			tt.Advance(theme.MotionSlow * 2)
			tt.Frame()
			name := "bot-create-light.png"
			if dark {
				name = "bot-create-dark.png"
			}
			writeBotIdentityPNG(t, filepath.Join(dir, name), tt.Image())
		}
		scheduleClick(t, tt, "保存 Bot")
		found := false
		for _, b := range a.teamUI.bots {
			if b.Name == "文档助手" && b.Instructions == "整理项目文档并核对事实" && b.ProjectRoot == a.projectRoot {
				found = true
			}
		}
		if !found || a.teamUI.mode != "" {
			t.Fatal("simple form did not save the real Bot")
		}
	}
}

func TestSidebarBotsRemainVisible(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := groupTestApp(t)
		a.sessionManager = chat.NewManager(nil, a.newChat, nil)
		t.Cleanup(a.sessionManager.Close)
		tt := ui.NewTester(a.view, 1000, 700)
		tt.SetDark(dark)
		tt.Frame()
		bot := a.teamUI.bots[0]
		if _, ok := tt.Find("Bot " + bot.Name); !ok {
			t.Fatal("Bot is not visible")
		}
		if _, ok := tt.Find("分区 团队 Bot"); ok {
			t.Fatal("Bot list must not require expansion")
		}
		scheduleClick(t, tt, "Bot "+bot.Name)
		teamID, botID := a.chat.TeamIdentity()
		if teamID != bot.Team || botID != bot.ID || !a.chat.IsPersonalBotConversation() {
			t.Fatal("Bot did not open its personal conversation")
		}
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
