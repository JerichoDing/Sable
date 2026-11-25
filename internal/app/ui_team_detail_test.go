package app

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/chat"
	"mygo-pilot/internal/theme"
)

func TestBotDetailTaskEscapeKeepsContainerAndSplit(t *testing.T) {
	for _, variant := range []struct{ inline, dark bool }{{false, false}, {false, true}, {true, false}, {true, true}} {
		inline := variant.inline
		a := groupTestApp(t)
		a.sessionManager = chat.NewManager(nil, a.newChat, nil)
		a.sessionManager.OnBotAutomationSelect = a.openBotAutomationsFromChat
		t.Cleanup(a.sessionManager.Close)
		a.projectChats = map[string]*chat.Chat{}
		a.openTeamBot(a.teamUI.bots[0])
		ch := a.chat
		a.chats[1] = chat.New("")
		a.split = true
		secondary := a.chats[1]
		width := float32(1400)
		if !inline {
			width = 700
		}
		tt := ui.NewTester(func(c *ui.Context) { a.pal = theme.PaletteFor(c.Theme()); ch.ViewInShell(c, inline) }, int(width), 900)
		tt.SetDark(variant.dark)
		scheduleClick(t, tt, "会话详情")
		panel := foundationRect(t, tt, "session-details-panel")
		tt.Scroll(panel.X+panel.W-theme.Space4, panel.Y+panel.H-theme.Space4, 0, 1600)
		tt.Frame()
		scheduleClick(t, tt, "管理 Bot 定时任务")
		if !a.teamDetailVisible() || a.chat != ch || a.chats[1] != secondary || !a.split {
			t.Fatal("details replaced the split layout")
		}
		scheduleClick(t, tt, "新建定时任务")
		scheduleClick(t, tt, "编辑定时任务名称")
		tt.Type("kept task")
		panel = foundationRect(t, tt, "session-details-panel")
		tt.Scroll(panel.X+panel.W-theme.Space4, panel.Y+panel.H-theme.Space4, 0, 1500)
		tt.Frame()
		foundationInside(t, foundationRect(t, tt, "返回任务列表"), width, 900)
		tt.Advance(theme.MotionSlow * 2)
		tt.Frame()
		deepNavigationPreview(t, tt, fmt.Sprintf("detail-task-inline-%v-dark-%v.png", inline, variant.dark))
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		tt.Frame()
		if !ch.PanelOpen() || a.botAutomationPage().creating || !a.teamDetailVisible() || !tt.Focused("继续编辑任务") {
			t.Fatal("first Escape skipped the task list")
		}
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		tt.Frame()
		if !ch.BotDetailsVisible() || a.teamUI.detailChat != nil || !tt.Focused("管理 Bot 定时任务") {
			t.Fatal("second Escape did not restore detail entry")
		}
		scheduleClick(t, tt, "管理 Bot 定时任务")
		scheduleClick(t, tt, "继续编辑任务")
		if a.botAutomationPage().draft.name != "kept task" {
			t.Fatal("details round trip lost task draft")
		}
		scheduleClick(t, tt, "关闭详情")
		if ch.PanelOpen() || a.teamUI.detailChat != nil || a.teamUI.routes.Len() != 0 {
			t.Fatal("closing details left a hidden team route")
		}
		if a.chat != ch || a.chats[1] != secondary || !a.split {
			t.Fatal("closing details changed split layout")
		}
	}
}

func TestBotDetailOwnerSwitchDoesNotRenderOtherBotAssignments(t *testing.T) {
	a := groupTestApp(t)
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	a.projectChats = map[string]*chat.Chat{}
	firstBot, secondBot := a.teamUI.bots[0], a.teamUI.bots[1]
	a.openTeamBot(firstBot)
	first := a.chat
	a.openTeamBot(secondBot)
	second := a.chat
	a.chat, a.chats, a.split = first, [2]*chat.Chat{first, second}, true
	first.RestoreDetails()
	second.RestoreDetails()
	a.openBotCapabilitiesFromChat(first, firstBot, nil)
	firstDraft := a.capabilityPage(firstBot.Team).assignments[firstBot.ID]
	firstDraft.picked["retained"] = true
	a.openBotCapabilitiesFromChat(second, secondBot, nil)
	if !first.BotDetailsVisible() || a.teamUI.detailChat != second {
		t.Fatal("previous detail still renders global assignment state")
	}
	a.returnFromBotCapabilities()
	if a.teamUI.detailChat != first || !second.BotDetailsVisible() || a.teamUI.capabilityBot != firstBot.ID || !firstDraft.picked["retained"] {
		t.Fatal("return did not restore the originating detail owner")
	}
	a.returnFromBotCapabilities()
	if !first.BotDetailsVisible() || a.teamUI.detailChat != nil {
		t.Fatal("return did not unwind both owners")
	}
}

func TestBotCapabilitySaveAfterCloseDoesNotReopenDetails(t *testing.T) {
	a := groupTestApp(t)
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	a.projectChats = map[string]*chat.Chat{}
	a.openTeamBot(a.teamUI.bots[0])
	ch := a.chat
	tt := ui.NewTester(func(c *ui.Context) { a.pal = theme.PaletteFor(c.Theme()); ch.ViewInShell(c, true) }, 1400, 1000)
	scheduleClick(t, tt, "会话详情")
	scheduleClick(t, tt, "管理 Bot 能力")
	var jobs []func()
	a.teamUI.work = func(job func()) { jobs = append(jobs, job) }
	scheduleClick(t, tt, "bot-capability-save")
	if len(jobs) != 1 {
		t.Fatal("missing save")
	}
	scheduleClick(t, tt, "关闭详情")
	jobs[0]()
	tt.Frame()
	if a.nav != "chat" || ch.PanelOpen() || a.teamUI.detailChat != nil || a.teamUI.routes.Len() != 0 {
		t.Fatal("late save reopened closed details")
	}
}

func TestBotDetailCloseDuringCrossTeamReadRestoresParent(t *testing.T) {
	a := groupTestApp(t)
	firstBot := a.teamUI.bots[0]
	a.newTeamBot(true)
	a.teamUI.teamName = "Other team"
	a.saveTeamBot()
	if a.teamUI.err != "" {
		t.Fatal(a.teamUI.err)
	}
	secondBot := a.teamUI.bots[0]
	if secondBot.Team == firstBot.Team {
		t.Fatalf("fixture did not create another team: %+v", a.teamUI.teams)
	}
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	a.projectChats = map[string]*chat.Chat{}
	a.openTeamBot(secondBot)
	second := a.chat
	a.openTeamBot(firstBot)
	first := a.chat
	a.chats[1], a.split = second, true
	first.RestoreDetails()
	second.RestoreDetails()
	a.openBotCapabilitiesFromChat(first, firstBot, nil)
	var jobs []func()
	a.teamUI.work = func(job func()) { jobs = append(jobs, job) }
	a.openBotCapabilitiesFromChat(second, secondBot, nil)
	if len(jobs) != 1 || a.teamUI.detailChat != second {
		t.Fatal("missing second-team read")
	}
	second.ClosePanel()
	if a.teamUI.detailChat != first || a.teamUI.teamID != firstBot.Team {
		t.Fatalf("closing did not restore first-team parent: owner=%p first=%p second=%p team=%s want=%s routes=%d", a.teamUI.detailChat, first, second, a.teamUI.teamID, firstBot.Team, a.teamUI.routes.Len())
	}
	jobs[0]()
	if a.teamUI.teamID != firstBot.Team || len(jobs) != 2 {
		t.Fatal("late child read replaced the parent team")
	}
	jobs[1]()
	if a.teamUI.busy || a.teamUI.detailChat != first || a.teamUI.capabilityBot != firstBot.ID {
		t.Fatal("parent did not finish reloading")
	}
	for _, bot := range a.teamUI.bots {
		if bot.Team != firstBot.Team {
			t.Fatal("another team's Bot leaked into parent details")
		}
	}
}
