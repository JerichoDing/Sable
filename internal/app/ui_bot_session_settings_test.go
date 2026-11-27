package app

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"sable/internal/chat"
	"sable/internal/protocol"
	"sable/internal/team"
	"sable/internal/theme"
)

func TestBotSessionSettingsDraftAndRevision(t *testing.T) {
	a := teamTestApp(t)
	a.newTeamBot(true)
	a.teamUI.teamName = "Team"
	a.saveTeamBot()
	bot := a.teamUI.bots[0]
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	var scheduled team.Context
	a.sessionManager.OnBotAutomationSelect = func(b team.Context) { scheduled = b }
	a.projectChats = map[string]*chat.Chat{}
	a.openTeamBot(bot)
	ch := a.chat
	tt := ui.NewTester(func(c *ui.Context) {
		a.pal = theme.PaletteFor(c.Theme())
		ch.ViewInShell(c, true)
	}, 1400, 1400)
	scheduleClick(t, tt, "会话详情")
	scheduleClick(t, tt, "编辑 Bot 配置")
	if a.nav != "chat" || !tt.Focused("返回 Bot 详情") {
		t.Fatal("editor did not stay in conversation or focus back")
	}
	scheduleClick(t, tt, "保存 Bot 配置")
	store, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	unchanged, err := store.Bot(context.Background(), bot.Team, bot.ID)
	if err != nil || unchanged.Revision != bot.Revision {
		t.Fatal("unchanged form created a new revision")
	}
	scheduleClick(t, tt, "编辑 Bot 形象")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if _, ok := tt.Find("Bot 会话配置"); !ok {
		t.Fatal("picker Escape closed the editor")
	}
	scheduleClick(t, tt, "编辑Bot 名称")
	tt.Type(" draft")
	tt.Frame()
	if _, ok := tt.Find("Bot 配置未保存"); !ok {
		t.Fatal("edited draft not indicated")
	}
	scheduleClick(t, tt, "管理 Bot 定时任务")
	if scheduled.Team != bot.Team || scheduled.Bot != bot.ID {
		t.Fatal("settings routed to a different Bot")
	}
	scheduleClick(t, tt, "返回 Bot 详情")
	a.openTeamBot(bot) // Selecting the same Bot must not replace its editor draft.
	scheduleClick(t, tt, "编辑 Bot 配置")
	s, _ := a.teamRuntime.Repository(context.Background())
	before, _ := s.Bot(context.Background(), bot.Team, bot.ID)
	if before.Name != bot.Name {
		t.Fatal("back saved a draft")
	}
	scheduleClick(t, tt, "保存 Bot 配置")
	got, err := s.Bot(context.Background(), bot.Team, bot.ID)
	if err != nil || got.Name != bot.Name+" draft" || got.Revision != bot.Revision+1 {
		t.Fatalf("save lost draft: %+v %v", got, err)
	}
	if _, ok := tt.Find("编辑 Bot 配置"); !ok {
		t.Fatal("save did not return to details")
	}

	scheduleClick(t, tt, "编辑 Bot 配置")
	scheduleClick(t, tt, "编辑Bot 名称")
	tt.Type(" local")
	external := got
	external.Name = "External"
	if err := s.UpdateBot(context.Background(), bot.ID, external); err != nil {
		t.Fatal(err)
	}
	scheduleClick(t, tt, "保存 Bot 配置")
	if _, ok := tt.Find("Bot 配置错误"); !ok {
		t.Fatal("revision conflict not visible")
	}
	scheduleClick(t, tt, "取消 Bot 配置")
	scheduleClick(t, tt, "编辑 Bot 配置")
	scheduleClick(t, tt, "取消 Bot 配置")
	after, _ := s.Bot(context.Background(), bot.Team, bot.ID)
	if after.Name != "External" {
		t.Fatalf("cancel or reload overwrote external edit: %+v", after)
	}
	scheduleClick(t, tt, "编辑 Bot 配置")
	scheduleClick(t, tt, "编辑Bot 名称")
	tt.Type(" retained")
	scheduleClick(t, tt, "返回 Bot 详情")
	scheduleClick(t, tt, "编辑 Bot 模型配置")
	scheduleClick(t, tt, "返回 Bot 详情")
	tt.Frame()
	if !tt.Focused("编辑 Bot 模型配置") {
		t.Fatal("return did not restore the model entry focus")
	}
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	scheduleClick(t, tt, "编辑 Bot 配置")
	if _, ok := tt.Find("Bot 会话配置"); !ok {
		t.Fatal("reduced motion prevented opening settings")
	}
	scheduleClick(t, tt, "返回 Bot 详情")
}

func TestBotResponsibilityFromChatSettings(t *testing.T) {
	a := teamTestApp(t)
	a.newTeamBot(true)
	a.teamUI.teamName = "Team"
	a.teamUI.draft.RoleTitle = "发布负责人"
	a.saveTeamBot()
	bot := a.teamUI.bots[0]
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	a.projectChats = map[string]*chat.Chat{}
	a.openTeamBot(bot)
	ch := a.chat
	tt := ui.NewTester(func(c *ui.Context) {
		a.pal = theme.PaletteFor(c.Theme())
		ch.ViewInShell(c, true)
	}, 1200, 1000)
	scheduleClick(t, tt, "会话详情")
	if !tt.HasText("Main · 团队管理 · 发布负责人") {
		t.Fatal("opening the conversation dropped the stored responsibility")
	}
	scheduleClick(t, tt, "编辑 Bot 配置")
	scheduleClick(t, tt, "编辑职责头衔（选填）")
	tt.Key(ui.Super, ui.KeyA)
	tt.Type("质量负责人")
	scheduleClick(t, tt, "返回 Bot 详情")
	if !tt.HasText("Main · 团队管理 · 发布负责人") {
		t.Fatal("the unsaved title leaked into the overview")
	}
	scheduleClick(t, tt, "编辑 Bot 配置")
	scheduleClick(t, tt, "保存 Bot 配置")
	if !tt.HasText("Main · 团队管理 · 质量负责人") {
		t.Fatal("saving the responsibility did not update the owning conversation")
	}
	store, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	saved, err := store.Bot(context.Background(), bot.Team, bot.ID)
	if err != nil || saved.RoleTitle != "质量负责人" || saved.Role != bot.Role || saved.Revision != bot.Revision+1 {
		t.Fatalf("unexpected persisted responsibility: %+v, %v", saved, err)
	}
	scheduleClick(t, tt, "编辑 Bot 配置")
	scheduleClick(t, tt, "返回 Bot 详情")
	saved.RoleTitle = "维护负责人"
	if err := store.UpdateBot(context.Background(), bot.ID, saved); err != nil {
		t.Fatal(err)
	}
	scheduleClick(t, tt, "编辑 Bot 配置")
	scheduleClick(t, tt, "返回 Bot 详情")
	if !tt.HasText("Main · 团队管理 · 维护负责人") {
		t.Fatal("reopening a clean editor reused an obsolete revision")
	}
}

func TestBotSettingsLateSaveKeepsReopenedEditor(t *testing.T) {
	a := teamTestApp(t)
	a.newTeamBot(true)
	a.teamUI.teamName = "Team"
	a.saveTeamBot()
	bot := a.teamUI.bots[0]
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	a.projectChats = map[string]*chat.Chat{}
	a.openTeamBot(bot)
	ch := a.chat
	tt := ui.NewTester(func(c *ui.Context) {
		a.pal = theme.PaletteFor(c.Theme())
		ch.ViewInShell(c, true)
	}, 1400, 1400)
	scheduleClick(t, tt, "会话详情")
	scheduleClick(t, tt, "编辑 Bot 配置")
	scheduleClick(t, tt, "编辑Bot 名称")
	tt.Type(" saved")
	var jobs []func()
	a.teamUI.work = func(fn func()) { jobs = append(jobs, fn) }
	scheduleClick(t, tt, "保存 Bot 配置")
	if len(jobs) != 1 {
		t.Fatal("save was not scheduled")
	}
	scheduleClick(t, tt, "返回 Bot 详情")
	scheduleClick(t, tt, "编辑 Bot 配置")
	jobs[0]()
	tt.Frame()
	if _, ok := tt.Find("Bot 会话配置"); !ok {
		t.Fatal("late save closed the newly reopened editor")
	}
	if _, ok := tt.Find("Bot 配置未保存"); ok {
		t.Fatal("saved draft still marked dirty")
	}
	store, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	saved, err := store.Bot(context.Background(), bot.Team, bot.ID)
	if err != nil || saved.Name != bot.Name+" saved" {
		t.Fatalf("save did not persist: %+v %v", saved, err)
	}
}

func TestBotSettingsCapabilityRouteKeepsDraft(t *testing.T) {
	a := teamTestApp(t)
	a.newTeamBot(true)
	a.teamUI.teamName = "Team"
	a.saveTeamBot()
	bot := a.teamUI.bots[0]
	a.teamUI.tab = 2
	capabilities := foundationTester(a, 1000, 1100, a.teamView)
	enterCapabilitySkill(t, capabilities, "summary")
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	a.projectChats = map[string]*chat.Chat{}
	a.openTeamBot(bot)
	ch := a.chat
	tt := ui.NewTester(func(c *ui.Context) {
		a.pal = theme.PaletteFor(c.Theme())
		if a.nav == "chat" {
			ch.ViewInShell(c, true)
		} else {
			a.teamView(c)
		}
	}, 1400, 1400)
	scheduleClick(t, tt, "会话详情")
	scheduleClick(t, tt, "编辑 Bot 配置")
	scheduleClick(t, tt, "编辑Bot 名称")
	tt.Type(" draft")
	scheduleClick(t, tt, "管理 Bot 能力")
	if a.nav != "chat" || !a.teamDetailVisible() || a.teamUI.capabilityBot != bot.ID || a.capabilityPage(bot.Team).assignments[bot.ID] == nil {
		t.Fatalf("capability route did not load the owning Bot: %s", a.teamUI.err)
	}
	scheduleClick(t, tt, "分配能力 summary")
	scheduleClick(t, tt, "bot-capability-save")
	if a.nav != "chat" || a.chat != ch {
		t.Fatalf("capability save changed the owning conversation: %s", a.teamUI.err)
	}
	tt.Frame()
	if !tt.Focused("管理 Bot 能力") {
		t.Fatal("capability return did not restore focus to its entry")
	}
	if _, ok := tt.Find("Bot 配置未保存"); !ok {
		t.Fatal("capability route lost the configuration draft")
	}
	scheduleClick(t, tt, "保存 Bot 配置")
	store, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	saved, err := store.Bot(context.Background(), bot.Team, bot.ID)
	if err != nil || saved.Name != bot.Name+" draft" {
		t.Fatalf("returned draft was not saved: %+v %v", saved, err)
	}
}

func TestBotSettingsMemoryReturnKeepsDraftAndFocus(t *testing.T) {
	for _, settings := range []bool{false, true} {
		a := teamTestApp(t)
		a.newTeamBot(true)
		a.teamUI.teamName = "Team"
		a.saveTeamBot()
		bot := a.teamUI.bots[0]
		dispatched := make(chan func(), 8)
		a.sessionManager = chat.NewManager(nil, a.newChat, func(fn func()) { dispatched <- fn })
		t.Cleanup(a.sessionManager.Close)
		a.projectChats = map[string]*chat.Chat{}
		a.openTeamBot(bot)
		ch := a.chat
		tt := ui.NewTester(func(c *ui.Context) {
			a.pal = theme.PaletteFor(c.Theme())
			ch.ViewInShell(c, true)
		}, 1400, 1400)
		scheduleClick(t, tt, "会话详情")
		if settings {
			scheduleClick(t, tt, "编辑 Bot 配置")
			scheduleClick(t, tt, "编辑Bot 名称")
			tt.Type(" draft")
		}
		scheduleClick(t, tt, "管理 Bot 的记忆")
		select {
		case deliver := <-dispatched:
			deliver()
		case <-time.After(2 * time.Second):
			t.Fatal("memory read did not finish")
		}
		tt.Frame()
		scheduleClick(t, tt, "关闭 Bot 记忆")
		if settings {
			if _, ok := tt.Find("Bot 配置未保存"); !ok {
				t.Fatal("memory dialog lost the settings draft")
			}
		}
		if !tt.Focused("管理 Bot 的记忆") {
			t.Fatal("closing memory did not return focus to its settings entry")
		}
	}
}

func TestBotDetailsCapabilityOpensAndReturnsToEntry(t *testing.T) {
	a := teamTestApp(t)
	a.newTeamBot(true)
	a.teamUI.teamName = "Team"
	a.saveTeamBot()
	bot := a.teamUI.bots[0]
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	a.projectChats = map[string]*chat.Chat{}
	a.openTeamBot(bot)
	ch := a.chat
	tt := ui.NewTester(func(c *ui.Context) {
		a.pal = theme.PaletteFor(c.Theme())
		if a.nav == "chat" {
			ch.ViewInShell(c, true)
		} else {
			a.teamView(c)
		}
	}, 1400, 1400)
	scheduleClick(t, tt, "会话详情")
	scheduleClick(t, tt, "管理 Bot 能力")
	if a.nav != "chat" || !a.teamDetailVisible() || a.teamUI.capabilityBot != bot.ID || a.capabilityPage(bot.Team).assignments[bot.ID] == nil {
		t.Fatalf("details did not open its Bot's capabilities: %s", a.teamUI.err)
	}
	scheduleClick(t, tt, "返回 Bot 详情")
	if a.nav != "chat" || a.chat != ch || !tt.Focused("管理 Bot 能力") {
		t.Fatal("return did not restore the details entry and focus")
	}
}

func TestBotDetailsCapabilityShowsLoadingUntilReadCompletes(t *testing.T) {
	a := teamTestApp(t)
	a.newTeamBot(true)
	a.teamUI.teamName = "Team"
	a.saveTeamBot()
	bot := a.teamUI.bots[0]
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	a.projectChats = map[string]*chat.Chat{}
	a.openTeamBot(bot)
	ch := a.chat
	tt := ui.NewTester(func(c *ui.Context) {
		a.pal = theme.PaletteFor(c.Theme())
		if a.nav == "chat" {
			ch.ViewInShell(c, true)
		} else {
			a.teamView(c)
		}
	}, 1400, 1000)
	scheduleClick(t, tt, "会话详情")
	var jobs []func()
	a.teamUI.work = func(fn func()) { jobs = append(jobs, fn) }
	scheduleClick(t, tt, "管理 Bot 能力")
	if len(jobs) != 1 || !tt.HasText("正在读取 Bot 能力…") || tt.HasText("无法读取 Bot 能力，请重新加载或返回。") {
		t.Fatal("pending read was presented as a failure")
	}
	jobs[0]()
	tt.Frame()
	if a.teamUI.err != "" || tt.HasText("正在读取 Bot 能力…") || a.capabilityPage(bot.Team).assignments[bot.ID] == nil {
		t.Fatalf("capability read did not finish: %s", a.teamUI.err)
	}
}

func TestBotSettingsCapabilityRebaseRejectsOtherEdits(t *testing.T) {
	base := team.Bot{Team: "team", ID: "bot", Name: "before", Role: "member", Revision: 3}
	for _, current := range []team.Bot{
		{Team: "team", ID: "bot", Name: "external edit", Role: "member", Revision: 4},
		{Team: "team", ID: "bot", Name: "before", Role: "member", Revision: 5},
	} {
		s := &botSessionSettings{loaded: true, original: base}
		s.form.draft = base
		s.form.draft.Name = "local draft"
		s.capabilitySaved(base.Revision, current)
		if s.form.draft.Revision != base.Revision || s.original.Revision != base.Revision || s.form.draft.Name != "local draft" {
			t.Fatal("capability save concealed a concurrent Bot change")
		}
	}
}

func TestBotSettingsProtectsOnlyMainUntilAnotherIsPromoted(t *testing.T) {
	a := teamTestApp(t)
	a.newTeamBot(true)
	a.teamUI.teamName = "Team"
	a.saveTeamBot()
	main := a.teamUI.bots[0]
	a.newTeamBot(false)
	a.teamUI.draft.Name = "Second"
	a.saveTeamBot()
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	a.projectChats = map[string]*chat.Chat{}
	a.openTeamBot(main)
	ch := a.chat
	tt := ui.NewTester(func(c *ui.Context) {
		a.pal = theme.PaletteFor(c.Theme())
		ch.ViewInShell(c, true)
	}, 1400, 1400)
	scheduleClick(t, tt, "会话详情")
	scheduleClick(t, tt, "编辑 Bot 配置")
	scheduleClick(t, tt, "普通 Bot")
	scheduleClick(t, tt, "编辑Bot 名称")
	tt.Type(" draft")
	scheduleClick(t, tt, "保存 Bot 配置")
	store, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.Bot(context.Background(), main.Team, main.ID)
	if err != nil || got.Role != "main" || got.Revision != main.Revision {
		t.Fatalf("only Main was changed: %+v %v", got, err)
	}
	var other team.Bot
	for _, b := range a.teamUI.bots {
		if b.ID != main.ID {
			other = b
		}
	}
	other.Role = "main"
	if err := store.UpdateBot(context.Background(), main.ID, other); err != nil {
		t.Fatal(err)
	}
	a.refreshTeam()
	tt.Frame()
	scheduleClick(t, tt, "保存 Bot 配置")
	got, err = store.Bot(context.Background(), main.Team, main.ID)
	if err != nil || got.Role != "member" || got.Name != main.Name+" draft" {
		t.Fatalf("could not transfer Main after promotion: %+v %v", got, err)
	}
}

func TestBotAutomationReturnsToOriginatingSettingsDraft(t *testing.T) {
	a := teamTestApp(t)
	a.newTeamBot(true)
	a.teamUI.teamName = "Team"
	a.saveTeamBot()
	bot := a.teamUI.bots[0]
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	a.sessionManager.OnBotAutomationSelect = a.openBotAutomationsFromChat
	a.projectChats = map[string]*chat.Chat{}
	a.openTeamBot(bot)
	ch := a.chat
	tt := ui.NewTester(func(c *ui.Context) {
		a.pal = theme.PaletteFor(c.Theme())
		if a.nav == "chat" {
			ch.ViewInShell(c, true)
		} else {
			a.teamView(c)
		}
	}, 1400, 1200)
	scheduleClick(t, tt, "会话详情")
	scheduleClick(t, tt, "编辑 Bot 配置")
	scheduleClick(t, tt, "编辑Bot 名称")
	tt.Type(" draft")
	r, ok := tt.Find("Bot 会话配置")
	if !ok {
		t.Fatal("settings scroll area missing")
	}
	tt.Scroll(r.X+r.W/2, r.Y+r.H/2, 0, r.H)
	tt.Frame()
	scheduleClick(t, tt, "管理 Bot 定时任务")
	if a.nav != "chat" || !a.teamDetailVisible() || a.teamUI.automationBot != bot.ID {
		t.Fatal("automation did not open for the originating Bot")
	}
	scheduleClick(t, tt, "返回 Bot 详情")
	if a.nav != "chat" || a.chat != ch {
		t.Fatal("back did not return to the originating conversation")
	}
	if !tt.Focused("管理 Bot 定时任务") {
		t.Fatal("automation return did not restore focus to its entry")
	}
	if _, ok := tt.Find("Bot 配置未保存"); !ok {
		t.Fatal("returning lost the Bot settings draft")
	}
	if _, ok := tt.Find("Bot 会话配置"); !ok {
		t.Fatal("returning lost the settings panel")
	}
}

func TestBotUsageReturnsToDetailsAndReusesPanel(t *testing.T) {
	a := teamTestApp(t)
	a.newTeamBot(true)
	a.teamUI.teamName = "Team"
	a.saveTeamBot()
	bot := a.teamUI.bots[0]
	dispatched := make(chan func(), 1)
	a.sessionManager = chat.NewManager(nil, a.newChat, func(fn func()) { dispatched <- fn })
	a.projectChats = map[string]*chat.Chat{}
	a.openTeamBot(bot)
	ch := a.chat
	tt := ui.NewTester(func(c *ui.Context) {
		a.pal = theme.PaletteFor(c.Theme())
		if d := a.currentDock(); d != nil {
			a.conversationDockView(c, d)
		} else {
			ch.ViewInShell(c, true)
		}
	}, 1400, 1200)
	scheduleClick(t, tt, "会话详情")
	for i := 0; i < 2; i++ {
		scheduleClick(t, tt, "查看 Bot 会话用量")
		if i == 0 {
			// The production manager delivers completion on the UI thread.
			// Drain the fixture queue between frames rather than racing render.
			(<-dispatched)()
		}
		if a.currentDock() != nil || ch.BotDetailsVisible() {
			t.Fatal("usage left the owning detail container")
		}
		if _, ok := tt.Find("用量与能力面板"); !ok {
			t.Fatal("usage detail subpage was not displayed")
		}
		scheduleClick(t, tt, "返回 Bot 详情")
		if !ch.BotDetailsVisible() || a.currentDock() != nil {
			t.Fatal("usage did not return to the owning Bot details")
		}
		if !tt.Focused("查看 Bot 会话用量") {
			t.Fatal("return did not restore focus to the usage entry")
		}
	}
	select {
	case <-dispatched:
		t.Fatal("reopening usage replaced its existing page")
	default:
	}
}

func TestBotDetailsBrowserNeverReusesAnotherBotTab(t *testing.T) {
	a := groupTestApp(t)
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	a.projectChats = map[string]*chat.Chat{}
	fake := &fakeDockBrowser{closed: make(chan string, 8), url: "about:blank"}
	a.dockBrowserOverride = fake
	a.workspaceIOLaunch = func(work func() func()) { work()() }
	t.Cleanup(a.closeConversationDocks)
	a.openTeamBot(a.teamUI.bots[0])
	first := a.chat
	a.openConversationDock(first, "detail-browser")
	firstDock := a.conversationDocks[first]
	a.openTeamBot(a.teamUI.bots[1])
	second := a.chat
	a.openConversationDock(second, "detail-browser")
	secondDock := a.conversationDocks[second]
	if first == second || firstDock == secondDock || len(fake.scopes) != 2 || fake.scopes[0].SessionID == fake.scopes[1].SessionID {
		t.Fatal("different Bots shared a browser tab or its conversation scope")
	}
	a.openConversationDock(first, "detail-browser")
	if fake.next != 2 || a.dockOwner != first || a.conversationDocks[first].tabs[0] != firstDock.tabs[0] {
		t.Fatal("returning to the first Bot did not reuse its own browser tab")
	}
}

func TestBotDetailsBrowserKeepsConversationScopeAndReturns(t *testing.T) {
	a := teamTestApp(t)
	a.newTeamBot(true)
	a.teamUI.teamName = "Team"
	a.saveTeamBot()
	bot := a.teamUI.bots[0]
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	a.projectChats = map[string]*chat.Chat{}
	a.openTeamBot(bot)
	ch := a.chat
	fake := &fakeDockBrowser{closed: make(chan string, 8), url: "about:blank"}
	a.dockBrowserOverride = fake
	a.workspaceIOLaunch = func(work func() func()) { work()() }
	t.Cleanup(a.closeConversationDocks)
	tt := ui.NewTester(func(c *ui.Context) {
		a.pal = theme.PaletteFor(c.Theme())
		if d := a.currentDock(); d != nil {
			a.conversationDockView(c, d)
		} else {
			ch.ViewInShell(c, true)
		}
	}, 1400, 1200)
	scheduleClick(t, tt, "会话详情")
	for i := 0; i < 2; i++ {
		if i == 0 {
			scheduleClick(t, tt, "打开会话浏览器")
		} else {
			scheduleClick(t, tt, "会话更多操作")
			scheduleClick(t, tt, "打开右侧浏览器")
		}
		d := a.conversationDocks[ch]
		if a.currentDock() != nil || !ch.DetailBrowserVisible() || d == nil || len(d.tabs) != 1 || d.tabs[0].kind != "browser" || fake.next != 1 {
			t.Fatal("details did not reuse its conversation browser")
		}
		if len(fake.scopes) != 1 || fake.scopes[0].SessionID != ch.SessionID() || fake.scopes[0].ProjectRoot != ch.ProjectRoot() {
			t.Fatal("browser used another conversation's scope")
		}
		scheduleClick(t, tt, "Bot 详情标签")
		focus := "打开会话浏览器"
		if i == 1 {
			focus = "会话更多操作"
		}
		if !ch.BotDetailsVisible() || !tt.Focused(focus) {
			t.Fatal("browser did not restore the owning details and focus")
		}
	}
}

func TestBotDetailRenameSaveCancelAndConflict(t *testing.T) {
	a := teamTestApp(t)
	a.newTeamBot(true)
	a.teamUI.teamName = "Team"
	a.saveTeamBot()
	bot := a.teamUI.bots[0]
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	a.projectChats = map[string]*chat.Chat{}
	a.openTeamBot(bot)
	ch := a.chat
	tt := ui.NewTester(func(c *ui.Context) { a.pal = theme.PaletteFor(c.Theme()); ch.ViewInShell(c, true) }, 1200, 900)
	scheduleClick(t, tt, "会话详情")
	store, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	scheduleClick(t, tt, "重命名 Bot")
	if !tt.Focused("Bot 详情名称") {
		t.Fatal("rename input did not receive focus")
	}
	tt.Type(" cancel")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	cancelled, _ := store.Bot(context.Background(), bot.Team, bot.ID)
	if cancelled.Name != bot.Name || cancelled.Revision != bot.Revision || !tt.Focused("重命名 Bot") {
		t.Fatal("Escape saved a name or failed to restore focus")
	}
	scheduleClick(t, tt, "重命名 Bot")
	tt.Type(" renamed")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	saved, err := store.Bot(context.Background(), bot.Team, bot.ID)
	if err != nil || saved.Name != bot.Name+" renamed" || saved.Revision != bot.Revision+1 {
		t.Fatalf("rename failed: %+v %v", saved, err)
	}
	if _, ok := tt.Find("Bot 详情名称"); ok || !tt.Focused("重命名 Bot") {
		t.Fatal("rename did not return focus to the title")
	}
	scheduleClick(t, tt, "重命名 Bot")
	tt.Type(" local")
	external := saved
	external.Instructions = "external revision"
	if err := store.UpdateBot(context.Background(), bot.ID, external); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if _, ok := tt.Find("Bot 名称错误"); !ok {
		t.Fatal("conflicting rename did not report an error")
	}
	if _, ok := tt.Find("Bot 详情名称"); !ok {
		t.Fatal("conflicting rename lost its draft")
	}
	after, _ := store.Bot(context.Background(), bot.Team, bot.ID)
	if after.Name != saved.Name || after.Instructions != "external revision" {
		t.Fatal("rename overwrote a newer revision")
	}
	scheduleClick(t, tt, "重新读取 Bot 名称")
	if !tt.Focused("Bot 详情名称") {
		t.Fatal("reload did not return focus to the retained name")
	}
	unchanged, _ := store.Bot(context.Background(), bot.Team, bot.ID)
	if unchanged.Revision != after.Revision {
		t.Fatal("reload committed the draft without confirmation")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	resolved, err := store.Bot(context.Background(), bot.Team, bot.ID)
	if err != nil || resolved.Name != saved.Name+" local" || resolved.Instructions != "external revision" {
		t.Fatalf("retry lost draft or newer configuration: %+v %v", resolved, err)
	}
}

func TestBotDetailRenameBlurAndRetainedSettingsDraft(t *testing.T) {
	a := teamTestApp(t)
	a.newTeamBot(true)
	a.teamUI.teamName = "Team"
	a.saveTeamBot()
	bot := a.teamUI.bots[0]
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	a.projectChats = map[string]*chat.Chat{}
	a.openTeamBot(bot)
	ch := a.chat
	tt := ui.NewTester(func(c *ui.Context) { a.pal = theme.PaletteFor(c.Theme()); ch.ViewInShell(c, true) }, 1200, 900)
	scheduleClick(t, tt, "会话详情")
	scheduleClick(t, tt, "重命名 Bot")
	tt.Type(" blur")
	tt.Frame()
	scheduleClick(t, tt, "编辑 Bot 配置")
	store, _ := a.teamRuntime.Repository(context.Background())
	saved, err := store.Bot(context.Background(), bot.Team, bot.ID)
	if err != nil || saved.Name != bot.Name+" blur" {
		t.Fatalf("blur did not save the name: %+v %v", saved, err)
	}
	scheduleClick(t, tt, "编辑Bot 名称")
	tt.Type(" retained")
	scheduleClick(t, tt, "返回 Bot 详情")
	scheduleClick(t, tt, "重命名 Bot")
	if _, ok := tt.Find("Bot 配置未保存"); !ok {
		t.Fatal("rename shortcut did not return to the existing draft")
	}
	after, _ := store.Bot(context.Background(), bot.Team, bot.ID)
	if after.Name != saved.Name || after.Revision != saved.Revision {
		t.Fatal("rename shortcut saved unrelated draft")
	}
}

func TestBotDetailRenameLookupDoesNotOpenAfterClose(t *testing.T) {
	a := teamTestApp(t)
	a.newTeamBot(true)
	a.teamUI.teamName = "Team"
	a.saveTeamBot()
	bot := a.teamUI.bots[0]
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	a.projectChats = map[string]*chat.Chat{}
	a.openTeamBot(bot)
	ch := a.chat
	tt := ui.NewTester(func(c *ui.Context) { a.pal = theme.PaletteFor(c.Theme()); ch.ViewInShell(c, true) }, 1200, 900)
	scheduleClick(t, tt, "会话详情")
	var pending []func()
	a.teamUI.work = func(fn func()) { pending = append(pending, fn) }
	scheduleClick(t, tt, "重命名 Bot")
	if len(pending) != 1 {
		t.Fatal("rename lookup not queued")
	}
	scheduleClick(t, tt, "关闭详情")
	pending[0]()
	tt.Frame()
	scheduleClick(t, tt, "会话详情")
	if _, ok := tt.Find("Bot 详情名称"); ok {
		t.Fatal("late lookup opened rename after details were closed")
	}
}

func TestBotDetailRenameDoesNotOverwriteNewSettingsDraft(t *testing.T) {
	a := teamTestApp(t)
	a.newTeamBot(true)
	a.teamUI.teamName = "Team"
	a.saveTeamBot()
	bot := a.teamUI.bots[0]
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	a.projectChats = map[string]*chat.Chat{}
	a.openTeamBot(bot)
	ch := a.chat
	tt := ui.NewTester(func(c *ui.Context) { a.pal = theme.PaletteFor(c.Theme()); ch.ViewInShell(c, true) }, 1200, 900)
	scheduleClick(t, tt, "会话详情")
	scheduleClick(t, tt, "重命名 Bot")
	tt.Key(ui.Super, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if _, ok := tt.Find("Bot 名称错误"); !ok {
		t.Fatal("empty name was not rejected")
	}
	scheduleClick(t, tt, "编辑 Bot 配置")
	scheduleClick(t, tt, "编辑Bot 名称")
	tt.Type(" settings draft")
	scheduleClick(t, tt, "返回 Bot 详情")
	scheduleClick(t, tt, "Bot 详情名称")
	tt.Type("new name")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if _, ok := tt.Find("Bot 名称错误"); !ok {
		t.Fatal("inline save ignored the newer settings draft")
	}
	store, _ := a.teamRuntime.Repository(context.Background())
	after, _ := store.Bot(context.Background(), bot.Team, bot.ID)
	if after.Name != bot.Name || after.Revision != bot.Revision {
		t.Fatal("inline rename committed while a settings draft existed")
	}
	scheduleClick(t, tt, "编辑 Bot 配置")
	if _, ok := tt.Find("Bot 配置未保存"); !ok {
		t.Fatal("settings draft was discarded")
	}
}

func TestBotSessionSettingsNarrowScroll(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := teamTestApp(t)
		a.newTeamBot(true)
		a.teamUI.teamName = "Team"
		a.saveTeamBot()
		b := a.teamUI.bots[0]
		ch := chat.New("")
		state := &botSessionSettings{teamID: b.Team, botID: b.ID}
		a.loadBotSessionSettings(state)
		state.form.draft.Name = "Narrow Bot"
		tt := foundationTester(a, 320, 580, func(c *ui.Context) {
			ui.Column(c).Fill().Children(func() {
				ui.Scroll(c.Key("narrow-settings")).Label("窄配置面板").Grow(1).MinHeight(0).FillWidth().Padding(theme.Space4).Children(func() { a.botSessionSettingsView(c, ch, state) })
				ui.Column(c).Shrink(0).FillWidth().Padding(theme.Space3, theme.Space4).Children(func() { a.botSessionSettingsFooter(c, ch, state) })
			})
		})
		tt.SetDark(dark)
		tt.Frame()
		foundationInside(t, foundationRect(t, tt, "编辑Bot 名称"), 320, 580)
		save := foundationRect(t, tt, "保存 Bot 配置")
		foundationInside(t, save, 320, 580)
		r := foundationRect(t, tt, "窄配置面板")
		tt.Scroll(r.X+r.W/2, r.Y+r.H/2, 0, 10000)
		tt.Frame()
		foundationInside(t, foundationRect(t, tt, "普通 Bot"), 320, 580)
		foundationInside(t, foundationRect(t, tt, "Main"), 320, 580)
		if after := foundationRect(t, tt, "保存 Bot 配置"); after.Y != save.Y {
			t.Fatalf("footer scrolled: %v -> %v", save, after)
		}
		state.form.err = "配置冲突，草稿已保留。"
		tt.Frame()
		foundationInside(t, foundationRect(t, tt, "Bot 配置错误"), 320, 580)
		foundationInside(t, foundationRect(t, tt, "保存 Bot 配置"), 320, 580)
	}
}

func TestBotSessionSettingsDraftsStayWithTheirBot(t *testing.T) {
	a := teamTestApp(t)
	a.newTeamBot(true)
	a.teamUI.teamName = "Team"
	a.saveTeamBot()
	firstBot := a.teamUI.bots[0]
	a.newTeamBot(false)
	a.teamUI.draft.Name = "Other"
	a.saveTeamBot()
	var secondBot team.Bot
	for _, b := range a.teamUI.bots {
		if b.Name == "Other" {
			secondBot = b
		}
	}
	if secondBot.ID == "" {
		t.Fatal("second Bot was not created")
	}
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	a.projectChats = map[string]*chat.Chat{}
	a.openTeamBot(firstBot)
	first := a.chat
	a.openTeamBot(secondBot)
	second := a.chat
	selected := first
	tt := ui.NewTester(func(c *ui.Context) {
		a.pal = theme.PaletteFor(c.Theme())
		selected.ViewInShell(c, true)
	}, 1400, 1400)
	scheduleClick(t, tt, "会话详情")
	scheduleClick(t, tt, "编辑 Bot 配置")
	scheduleClick(t, tt, "编辑Bot 名称")
	tt.Type(" draft")
	selected = second
	tt.Frame()
	scheduleClick(t, tt, "会话详情")
	scheduleClick(t, tt, "编辑 Bot 配置")
	scheduleClick(t, tt, "编辑Bot 名称")
	tt.Type(" changed")
	scheduleClick(t, tt, "保存 Bot 配置")
	selected = first
	tt.Frame()
	scheduleClick(t, tt, "保存 Bot 配置")
	store, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	firstSaved, err := store.Bot(context.Background(), firstBot.Team, firstBot.ID)
	if err != nil {
		t.Fatal(err)
	}
	secondSaved, err := store.Bot(context.Background(), secondBot.Team, secondBot.ID)
	if err != nil {
		t.Fatal(err)
	}
	if firstSaved.Name != firstBot.Name+" draft" || secondSaved.Name != "Other changed" {
		t.Fatalf("draft crossed Bot identity: %q / %q", firstSaved.Name, secondSaved.Name)
	}
}

func TestBotDetailModelPickerSavesOnlySelectedModel(t *testing.T) {
	a := teamTestApp(t)
	longName := "One " + strings.Repeat("Model", 15)
	a.channelModels = []protocol.ModelInfo{{ID: "local/one", Name: longName, Provider: "local"}, {ID: "local/two", Name: "Two", Provider: "local"}}
	a.channelLoading, a.channelModelsError = false, ""
	a.newTeamBot(true)
	a.teamUI.teamName, a.teamUI.draft.Model = "Team", "local/one"
	a.saveTeamBot()
	bot := a.teamUI.bots[0]
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	a.projectChats = map[string]*chat.Chat{}
	a.openTeamBot(bot)
	ch := a.chat
	tt := ui.NewTester(func(c *ui.Context) { a.pal = theme.PaletteFor(c.Theme()); ch.ViewInShell(c, true) }, 1200, 900)
	scheduleClick(t, tt, "会话详情")
	scheduleClick(t, tt, "编辑 Bot 模型配置")
	if !tt.Focused("搜索 Bot 模型") {
		t.Fatal("model menu did not focus search")
	}
	anchor := foundationRect(t, tt, "编辑 Bot 模型配置")
	menu := foundationRect(t, tt, "Bot 模型选择器")
	foundationInside(t, menu, 1200, 900)
	if menu.W > anchor.W+1 {
		t.Fatalf("model menu overflows details: anchor=%+v menu=%+v", anchor, menu)
	}
	mark := foundationRect(t, tt, "当前模型")
	if mark.W <= 0 || mark.H <= 0 || mark.X < menu.X || mark.X+mark.W > menu.X+menu.W {
		t.Fatalf("selected check clipped by menu: %+v, menu=%+v", mark, menu)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !tt.Focused("编辑 Bot 模型配置") {
		t.Fatal("model Escape did not restore its trigger")
	}
	scheduleClick(t, tt, "编辑 Bot 模型配置")
	scheduleClick(t, tt, "使用模型 "+longName+" · local/one")
	store, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	unchanged, err := store.Bot(context.Background(), bot.Team, bot.ID)
	if err != nil || unchanged.Revision != bot.Revision {
		t.Fatal("selecting current model created a revision")
	}
	scheduleClick(t, tt, "编辑 Bot 模型配置")
	scheduleClick(t, tt, "使用模型 Two · local/two")
	updated, err := store.Bot(context.Background(), bot.Team, bot.ID)
	if err != nil || updated.Model != "local/two" || updated.Name != bot.Name || updated.Revision != bot.Revision+1 {
		t.Fatalf("model selection failed: %+v %v", updated, err)
	}
	if _, ok := tt.Find("session-details-panel"); !ok {
		t.Fatal("model selection left details")
	}
	// A concurrent revision is rejected, leaving the choice recoverable in the editor.
	scheduleClick(t, tt, "编辑 Bot 模型配置")
	external := updated
	external.Name = "External"
	if err := store.UpdateBot(context.Background(), bot.ID, external); err != nil {
		t.Fatal(err)
	}
	scheduleClick(t, tt, "使用模型 "+longName+" · local/one")
	if _, ok := tt.Find("Bot 模型配置错误"); !ok {
		t.Fatal("conflict was not shown in details")
	}
	scheduleClick(t, tt, "编辑 Bot 模型配置")
	if _, ok := tt.Find("Bot 配置未保存"); ok {
		t.Fatal("error should take precedence over draft notice")
	}
	if _, ok := tt.Find("Bot 配置错误"); !ok {
		t.Fatal("conflict draft was not retained in editor")
	}
	scheduleClick(t, tt, "取消 Bot 配置")
	after, err := store.Bot(context.Background(), bot.Team, bot.ID)
	if err != nil || after.Name != "External" || after.Model != "local/two" {
		t.Fatalf("conflict overwrote newer Bot: %+v %v", after, err)
	}
}

func TestBotDetailModelLookupDoesNotOpenAfterPanelCloses(t *testing.T) {
	a := teamTestApp(t)
	a.newTeamBot(true)
	a.teamUI.teamName = "Team"
	a.saveTeamBot()
	bot := a.teamUI.bots[0]
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	a.projectChats = map[string]*chat.Chat{}
	a.openTeamBot(bot)
	ch := a.chat
	tt := ui.NewTester(func(c *ui.Context) { a.pal = theme.PaletteFor(c.Theme()); ch.ViewInShell(c, true) }, 1200, 900)
	scheduleClick(t, tt, "会话详情")
	var pending []func()
	a.teamUI.work = func(fn func()) { pending = append(pending, fn) }
	scheduleClick(t, tt, "编辑 Bot 模型配置")
	if len(pending) != 1 {
		t.Fatal("model lookup not queued")
	}
	scheduleClick(t, tt, "关闭详情")
	pending[0]()
	tt.Frame()
	scheduleClick(t, tt, "会话详情")
	if _, ok := tt.Find("Bot 模型选择器"); ok {
		t.Fatal("late lookup opened a menu in closed details")
	}
}

func TestBotDetailModelKeyboardSearchAndSelection(t *testing.T) {
	a := teamTestApp(t)
	a.channelModels = []protocol.ModelInfo{{ID: "a/one", Name: "First", Provider: "a"}, {ID: "b/two", Name: "Second", Provider: "b"}, {ID: "a/three", Name: "Third", Provider: "a"}}
	a.channelLoading, a.channelModelsError = false, ""
	grouped := a.teamModelChoices(a.channelModels, "")
	if len(grouped) != 4 || grouped[0].id != "" || grouped[1].id != "a/one" || grouped[2].id != "a/three" || grouped[3].id != "b/two" {
		t.Fatalf("provider groups lost catalog order: %+v", grouped)
	}
	a.newTeamBot(true)
	a.teamUI.teamName, a.teamUI.draft.Model = "Team", "a/one"
	a.saveTeamBot()
	bot := a.teamUI.bots[0]
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	a.projectChats = map[string]*chat.Chat{}
	a.openTeamBot(bot)
	ch := a.chat
	tt := ui.NewTester(func(c *ui.Context) { a.pal = theme.PaletteFor(c.Theme()); ch.ViewInShell(c, true) }, 1200, 900)
	scheduleClick(t, tt, "会话详情")
	scheduleClick(t, tt, "编辑 Bot 模型配置")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	store, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	initial, err := store.Bot(context.Background(), bot.Team, bot.ID)
	if err != nil || initial.Model != bot.Model || initial.Revision != bot.Revision {
		t.Fatal("empty-search Enter changed the model")
	}
	scheduleClick(t, tt, "编辑 Bot 模型配置")
	tt.Type("no-such-model")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if _, ok := tt.Find("Bot 模型选择器"); !ok {
		t.Fatal("no-result Enter closed menu")
	}
	unchanged, _ := store.Bot(context.Background(), bot.Team, bot.ID)
	if unchanged.Revision != bot.Revision || unchanged.Model != bot.Model {
		t.Fatal("no-result Enter changed model")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	scheduleClick(t, tt, "编辑 Bot 模型配置")
	tt.Type("second")
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	chosen, err := store.Bot(context.Background(), bot.Team, bot.ID)
	if err != nil || chosen.Model != "b/two" {
		t.Fatalf("keyboard model selection: %+v %v", chosen, err)
	}
	if !tt.Focused("编辑 Bot 模型配置") {
		t.Fatal("keyboard selection did not restore trigger focus")
	}
	scheduleClick(t, tt, "编辑 Bot 模型配置")
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	def, err := store.Bot(context.Background(), bot.Team, bot.ID)
	if err != nil || def.Model != "" {
		t.Fatalf("keyboard default model selection: %+v %v", def, err)
	}
}

func TestBotSettingsEntranceKeepsEditingAvailable(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		t.Run(map[bool]string{false: "animated", true: "reduced"}[reduced], func(t *testing.T) {
			a := &App{}
			ch := chat.New("")
			s := &botSessionSettings{}
			tt := foundationTester(a, 500, 1400, func(c *ui.Context) { a.botSessionSettingsView(c, ch, s) })
			tt.SetPreferences(ui.Preferences{ReduceMotion: reduced})
			tt.Frame()
			s.loaded = true
			s.form.draft.Name = "Original"
			tt.Frame()
			if err := tt.Click("编辑Bot 名称"); err != nil {
				t.Fatal(err)
			}
			tt.Type(" edited")
			tt.Advance(theme.MotionSlow + 4*theme.DetailStaggerStep)
			tt.Frame()
			if s.form.draft.Name != "Original edited" {
				t.Fatalf("editing during entrance lost input: %q", s.form.draft.Name)
			}
			if !tt.Focused("编辑Bot 名称") {
				t.Fatal("entrance stole focus")
			}
		})
	}
}

func TestBotSettingsEntranceMotionPreference(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		t.Run(map[bool]string{false: "animated", true: "reduced"}[reduced], func(t *testing.T) {
			a := &App{}
			s := &botSessionSettings{}
			ch := chat.New("")
			tt := foundationTester(a, 500, 1400, func(c *ui.Context) { a.botSessionSettingsView(c, ch, s) })
			tt.SetPreferences(ui.Preferences{ReduceMotion: reduced})
			tt.Frame()
			s.loaded = true
			s.form.draft.Name = "Bot"
			tt.Frame()
			initial := append([]byte(nil), tt.Image().Pix...)
			tt.Advance(theme.MotionBase)
			tt.Frame()
			changed := !bytes.Equal(initial, tt.Image().Pix)
			if changed == reduced {
				t.Fatalf("visual change = %v with reduced motion = %v", changed, reduced)
			}
		})
	}
}

func TestBotSettingsProjectRootShowsFixedState(t *testing.T) {
	for _, locked := range []bool{false, true} {
		t.Run(map[bool]string{false: "new bot", true: "has session"}[locked], func(t *testing.T) {
			a := &App{}
			s := &botSessionSettings{loaded: true}
			s.form.draft.ProjectRoot = "/initial"
			if locked {
				s.original.Contexts = 1
			}
			tt := foundationTester(a, 500, 1400, func(c *ui.Context) { a.botSessionSettingsView(c, chat.New(""), s) })
			tt.Frame()
			_, note := tt.Find("Bot 工作目录已固定")
			if note != locked {
				t.Fatalf("fixed notice = %v, want %v", note, locked)
			}
			if err := tt.Click("编辑Bot 工作目录"); err != nil {
				t.Fatal(err)
			}
			if focused := tt.Focused("编辑Bot 工作目录"); focused == locked {
				t.Fatalf("focus = %v, locked = %v", focused, locked)
			}
			if !locked {
				tt.Type("-new")
				if s.form.draft.ProjectRoot != "/initial-new" {
					t.Fatalf("unlocked directory did not accept input: %q", s.form.draft.ProjectRoot)
				}
			}
		})
	}
}

func TestBotDetailsSideQuestionReturnsToOrigin(t *testing.T) {
	a := teamTestApp(t)
	a.newTeamBot(true)
	a.teamUI.teamName = "Team"
	a.saveTeamBot()
	bot := a.teamUI.bots[0]
	dispatched := make(chan func(), 1)
	a.sessionManager = chat.NewManager(nil, a.newChat, func(fn func()) { dispatched <- fn })
	a.projectChats = map[string]*chat.Chat{}
	a.openTeamBot(bot)
	ch := a.chat
	t.Cleanup(a.closeConversationDocks)
	tt := ui.NewTester(func(c *ui.Context) {
		a.pal = theme.PaletteFor(c.Theme())
		if d := a.currentDock(); d != nil {
			a.conversationDockView(c, d)
		} else {
			ch.ViewInShell(c, true)
		}
	}, 1400, 1200)
	scheduleClick(t, tt, "会话详情")
	scheduleClick(t, tt, "会话更多操作")
	scheduleClick(t, tt, "打开右侧侧边问答")
	(<-dispatched)()
	d := a.currentDock()
	if d == nil || !d.returnToDetails || len(d.tabs) != 1 || d.tabs[0].kind != "side" {
		t.Fatal("side question did not retain its details origin")
	}
	scheduleClick(t, tt, "返回 Bot 详情")
	if !ch.BotDetailsVisible() || a.currentDock() != nil || !tt.Focused("编辑 Bot 配置") {
		t.Fatal("side question did not return to the owning Bot details")
	}
}
