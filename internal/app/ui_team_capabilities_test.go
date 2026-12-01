package app

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"sable/internal/chat"
	"sable/internal/team"
)

func capabilityUIFixture(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	a := groupTestApp(t)
	a.teamUI.tab = 2
	tt := foundationTester(a, 1000, 1100, a.teamView)
	tt.Frame()
	return a, tt
}
func enterCapabilitySkill(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	scheduleClick(t, tt, "capability-new")
	scheduleClick(t, tt, "编辑能力名称")
	tt.Type(name)
	scheduleClick(t, tt, "Skill 正文")
	tt.Type("# Assigned skill\nSummarize evidence.")
	scheduleClick(t, tt, "capability-save")
}
func TestCapabilityUICreateReviewPackAssignAndArchive(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(map[bool]string{false: "light", true: "dark"}[dark], func(t *testing.T) {
			a, tt := capabilityUIFixture(t)
			tt.SetDark(dark)
			tt.Frame()
			p := a.capabilityPage(a.teamUI.teamID)
			enterCapabilitySkill(t, tt, "summary")
			if a.teamUI.err != "" || len(p.items) != 1 {
				t.Fatal(a.teamUI.err, p.items)
			}
			scheduleClick(t, tt, "capability-new")
			scheduleClick(t, tt, "编辑能力名称")
			tt.Type("notes")
			scheduleClick(t, tt, "MCP")
			scheduleClick(t, tt, "capability-mcp-command")
			tt.Type("fixture-mcp")
			scheduleClick(t, tt, "capability-add-环境变量")
			scheduleClick(t, tt, "环境变量-0-name")
			tt.Type("TOKEN")
			scheduleClick(t, tt, "环境变量-0-value")
			tt.Type("test-secret")
			scheduleClick(t, tt, "capability-save")
			if a.teamUI.err != "" || len(p.items) != 2 {
				t.Fatal(a.teamUI.err, p.items)
			}
			scheduleClick(t, tt, "capability-review-notes")
			if _, editable := tt.Find("capability-mcp-command"); editable {
				t.Fatal("approval exposed editable configuration")
			}
			scheduleClick(t, tt, "命令：fixture-mcp")
			tt.Type("must-not-edit")
			if p.draft.mcp.command != "fixture-mcp" {
				t.Fatal("approval edited persisted configuration")
			}
			scheduleClick(t, tt, "capability-approve")
			if a.teamUI.err != "" || !p.items[0].Approved {
				t.Fatal(a.teamUI.err, p.items)
			}
			scheduleClick(t, tt, "capability-new")
			scheduleClick(t, tt, "编辑能力名称")
			tt.Type("research")
			scheduleClick(t, tt, "Pack")
			scheduleClick(t, tt, "Pack 成员 notes")
			scheduleClick(t, tt, "Pack 成员 summary")
			scheduleClick(t, tt, "capability-save")
			if a.teamUI.err != "" || len(p.items) != 3 {
				t.Fatal(a.teamUI.err, p.items)
			}
			scheduleClick(t, tt, "Bot")
			bot := a.teamUI.bots[0]
			selectTeamBotAction(t, a, tt, bot.ID, "team-capabilities-")
			scheduleClick(t, tt, "分配能力 research")
			scheduleClick(t, tt, "bot-capability-save")
			if a.teamUI.err != "" || a.teamUI.capabilityBot != "" {
				t.Fatal(a.teamUI.err)
			}
			s, err := a.teamRuntime.Repository(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			current, err := s.Bot(context.Background(), bot.Team, bot.ID)
			if err != nil {
				t.Fatal(err)
			}
			snapshot, err := s.BotCapabilitySnapshot(context.Background(), bot.Team, a.teamUI.actor, bot.ID, current.Revision)
			if err != nil || len(snapshot.Selected) != 1 || len(snapshot.Expanded) != 2 {
				t.Fatal(snapshot, err)
			}
			definition, err := s.CapabilityDefinition(context.Background(), bot.Team, a.teamUI.actor, "notes", 0)
			if err != nil || definition.Spec.MCP.Env["TOKEN"] != "test-secret" {
				t.Fatal("masked value not persisted", err)
			}
			scheduleClick(t, tt, "能力库")
			scheduleClick(t, tt, "capability-archive-research")
			scheduleClick(t, tt, "capability-archive-confirm")
			if !strings.Contains(a.teamUI.err, "使用") {
				t.Fatal("assigned Pack archived", a.teamUI.err)
			}
			scheduleClick(t, tt, "capability-archive-cancel")
			scheduleClick(t, tt, "Bot")
			selectTeamBotAction(t, a, tt, bot.ID, "team-capabilities-")
			scheduleClick(t, tt, "分配能力 research")
			scheduleClick(t, tt, "bot-capability-save")
			scheduleClick(t, tt, "能力库")
			scheduleClick(t, tt, "capability-archive-research")
			scheduleClick(t, tt, "capability-archive-confirm")
			if a.teamUI.err != "" {
				t.Fatal(a.teamUI.err)
			}
			if _, ok := tt.Find("capability-edit-research"); ok {
				t.Fatal("archived item visible by default")
			}
			scheduleClick(t, tt, "显示已归档能力")
			scheduleClick(t, tt, "capability-edit-research")
			if p.mode != "view" {
				t.Fatal("archived item editable")
			}
		})
	}
}

func TestCapabilityUIDraftConflictAndBusyPreventDuplicate(t *testing.T) {
	a, tt := capabilityUIFixture(t)
	p := a.capabilityPage(a.teamUI.teamID)
	enterCapabilitySkill(t, tt, "summary")
	scheduleClick(t, tt, "capability-edit-summary")
	scheduleClick(t, tt, "Skill 正文")
	tt.Type(" retained draft")
	scheduleClick(t, tt, "capability-editor-back")
	scheduleClick(t, tt, "Bot")
	scheduleClick(t, tt, "能力库")
	if p.draft == nil || !strings.Contains(p.draft.input.Spec.Skill, "retained draft") {
		t.Fatal("draft lost")
	}
	scheduleClick(t, tt, "capability-new")
	s, _ := a.teamRuntime.Repository(context.Background())
	d, err := s.CapabilityDefinition(context.Background(), a.teamUI.teamID, a.teamUI.actor, "summary", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveCapability(context.Background(), a.teamUI.actor, team.CapabilityInput{Team: d.Team, Name: d.Name, Kind: d.Kind, Revision: d.Revision, Description: "changed elsewhere", Spec: d.Spec}); err != nil {
		t.Fatal(err)
	}
	scheduleClick(t, tt, "capability-save")
	if a.teamUI.err == "" || p.draft == nil || !p.editor || !strings.Contains(p.draft.input.Spec.Skill, "retained draft") {
		t.Fatal("conflict erased draft")
	}
	scheduleClick(t, tt, "返回能力库")
	scheduleClick(t, tt, "capability-discard")
	scheduleClick(t, tt, "capability-new")
	scheduleClick(t, tt, "编辑能力名称")
	tt.Type("another")
	scheduleClick(t, tt, "Skill 正文")
	tt.Type("Instructions")
	var jobs []func()
	a.teamUI.work = func(fn func()) { jobs = append(jobs, fn) }
	scheduleClick(t, tt, "capability-save")
	scheduleClick(t, tt, "capability-save")
	scheduleClick(t, tt, "返回能力库")
	if len(jobs) != 1 || !p.editor {
		t.Fatal("busy allowed duplicate save/navigation", len(jobs))
	}
	jobs[0]()
	tt.Frame()
	if a.teamUI.err != "" || p.draft != nil {
		t.Fatal(a.teamUI.err)
	}
}

func TestCapabilityUINarrowAssignmentConflictRetainsSelection(t *testing.T) {
	a, tt := capabilityUIFixture(t)
	enterCapabilitySkill(t, tt, "summary")
	bot := a.teamUI.bots[0]
	a.openBotCapabilities(bot, false)
	tt = foundationTester(a, 880, 580, a.teamView)
	tt.Frame()
	scheduleClick(t, tt, "分配能力 summary")
	s, _ := a.teamRuntime.Repository(context.Background())
	bot.Instructions = "changed while selecting"
	if err := s.UpdateBot(context.Background(), a.teamUI.actor, bot); err != nil {
		t.Fatal(err)
	}
	scheduleClick(t, tt, "bot-capability-save")
	p := a.capabilityPage(bot.Team)
	if a.teamUI.err == "" || p.assignments[bot.ID] == nil || !p.assignments[bot.ID].picked["summary"] {
		t.Fatal("assignment conflict lost selection")
	}
	// Refresh metadata without rebasing an unsaved selection, then explicitly reload.
	a.refreshTeam()
	tt.Frame()
	scheduleClick(t, tt, "bot-capability-reload")
	if p.assignments[bot.ID].picked["summary"] || p.assignments[bot.ID].revision != bot.Revision+1 {
		t.Fatal("reload did not read persisted revision")
	}
	scheduleClick(t, tt, "分配能力 summary")
	scheduleClick(t, tt, "bot-capability-save")
	if a.teamUI.err != "" {
		t.Fatal(a.teamUI.err)
	}
}

func TestCapabilitySaveReturnsToSplitOrigin(t *testing.T) {
	a := groupTestApp(t)
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	a.projectChats = map[string]*chat.Chat{}
	firstBot, secondBot := a.teamUI.bots[0], a.teamUI.bots[1]
	a.openTeamBot(firstBot)
	first := a.chat
	a.openTeamBot(secondBot)
	second := a.chat
	a.chat, a.chats[0], a.chats[1], a.split, a.nav = first, first, second, true, "chat"
	a.openBotCapabilitiesFromChat(second, secondBot, nil)
	page := foundationTester(a, 1000, 900, a.teamView)
	scheduleClick(t, page, "bot-capability-save")
	if a.teamUI.err != "" || a.nav != "chat" || !a.split || a.chat != first || a.chats[1] != second {
		t.Fatalf("saving capability assignment changed the split origin: %s", a.teamUI.err)
	}
}

func TestCapabilityBackRestoresOriginAndFocusFromRouteStack(t *testing.T) {
	a := groupTestApp(t)
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	a.projectChats = map[string]*chat.Chat{}
	bot := a.teamUI.bots[0]
	a.openTeamBot(bot)
	origin := a.chat
	a.openBotCapabilitiesFromChat(origin, bot, nil)
	called := false
	a.teamUI.capabilityReturnFocus = func() { called = true }
	if a.teamUI.routes.Len() != 1 || a.nav != "team" {
		t.Fatal("capability route did not retain its chat parent")
	}
	a.returnFromBotCapabilities()
	if !called || a.teamUI.routes.Len() != 0 || a.nav != "chat" || a.chat != origin || a.teamUI.capabilityBot != "" {
		t.Fatal("capability back did not restore its chat origin and focus")
	}
}

func TestCapabilityLateSaveDoesNotChangeConversation(t *testing.T) {
	a := groupTestApp(t)
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	a.projectChats = map[string]*chat.Chat{}
	firstBot, secondBot := a.teamUI.bots[0], a.teamUI.bots[1]
	a.openTeamBot(firstBot)
	first := a.chat
	a.openTeamBot(secondBot)
	second := a.chat
	a.showManagedSession(nil, first)
	a.openBotCapabilitiesFromChat(first, firstBot, nil)
	page := foundationTester(a, 1000, 900, a.teamView)
	var jobs []func()
	a.teamUI.work = func(fn func()) { jobs = append(jobs, fn) }
	scheduleClick(t, page, "bot-capability-save")
	if len(jobs) != 1 {
		t.Fatal("capability save was not scheduled")
	}
	a.showManagedSession(nil, second)
	jobs[0]()
	if a.teamUI.err != "" || a.nav != "chat" || a.chat != second {
		t.Fatalf("late capability save changed the selected conversation: %s", a.teamUI.err)
	}
	if a.teamUI.capabilityBot != "" || a.teamUI.capabilityReturnChat != nil {
		t.Fatal("completed background save left a stale capability route")
	}
}

func TestCapabilityActionsFitNarrowWindow(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := groupTestApp(t)
		bot := a.teamUI.bots[0]
		a.openBotCapabilities(bot, false)
		for i := range a.teamUI.bots {
			if a.teamUI.bots[i].ID == bot.ID {
				a.teamUI.bots[i].Name = "这是一个很长的 Bot 名称用于检查窄窗口布局"
			}
		}
		tt := foundationTester(a, 320, 800, a.teamView)
		tt.SetDark(dark)
		tt.Frame()
		back := foundationRect(t, tt, "返回团队")
		reload := foundationRect(t, tt, "bot-capability-reload")
		avatar := foundationRect(t, tt, "Bot 状态：这是一个很长的 Bot 名称用于检查窄窗口布局，尚未运行")
		foundationInside(t, back, 320, 800)
		foundationInside(t, reload, 320, 800)
		foundationInside(t, avatar, 320, 800)
		foundationSeparate(t, back, reload)
		foundationSeparate(t, back, avatar)
		foundationSeparate(t, reload, avatar)
		scheduleClick(t, tt, "bot-capability-reload")
		if a.teamUI.err != "" || a.teamUI.capabilityBot != bot.ID {
			t.Fatal("narrow reload did not preserve the capability page", a.teamUI.err)
		}
		scheduleClick(t, tt, "返回团队")
		if a.teamUI.capabilityBot != "" {
			t.Fatal("narrow back action did not return to the team")
		}
	}
}

func TestCapabilityRouteRetriesAfterCrossTeamReadFailure(t *testing.T) {
	a := groupTestApp(t)
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	a.projectChats = map[string]*chat.Chat{}
	bot := a.teamUI.bots[0]
	a.openTeamBot(bot)
	ch := a.chat
	service := a.teamRuntime
	a.teamUI.teamID = "other-team"
	a.teamRuntime = nil // Simulate a transient failure after leaving another team.
	a.openBotCapabilitiesFromChat(ch, bot, nil)
	if a.teamUI.err == "" || len(a.teamUI.bots) != 0 || a.nav != "team" {
		t.Fatal("failed read did not leave a recoverable capability page")
	}
	a.teamRuntime = service
	page := foundationTester(a, 320, 800, a.teamView)
	scheduleClick(t, page, "bot-capability-reload")
	if a.teamUI.err != "" || a.teamUI.capabilityBot != bot.ID || a.capabilityPage(bot.Team).assignments[bot.ID] == nil {
		t.Fatalf("retry did not load the originating Bot: %s", a.teamUI.err)
	}
	scheduleClick(t, page, "返回会话")
	if a.nav != "chat" || a.chat != ch {
		t.Fatal("retry lost the originating conversation")
	}
}
