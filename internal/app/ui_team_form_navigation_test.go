package app

import (
	"context"
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/chat"
	"mygo-pilot/internal/team"
)

func TestTeamBotFormEscapeKeepsDraftAndCopyParent(t *testing.T) {
	a := groupTestApp(t)
	a.nav = "team"
	bot := a.teamUI.bots[0]
	a.editTeamBot(bot)
	tt := foundationTester(a, 1000, 1200, a.teamView)
	scheduleClick(t, tt, "编辑Bot 名称")
	tt.Type(" draft")
	want := a.teamUI.draft.Name
	scheduleClick(t, tt, "编辑 Bot 形象")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.teamUI.mode != "edit" || a.teamUI.avatarOpen {
		t.Fatal("picker Escape skipped the form")
	}
	scheduleClick(t, tt, "team-delete")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	if a.teamUI.deleteID != "" || a.teamUI.mode != "edit" || !tt.Focused("team-delete") {
		t.Fatal("confirmation Escape skipped the form or lost focus")
	}
	scheduleClick(t, tt, "team-copy")
	if a.teamUI.mode != "copy" {
		t.Fatal("copy did not open")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	if a.teamUI.mode != "edit" || a.teamUI.draft.Name != want || !tt.Focused("team-copy") {
		t.Fatal("copy replaced the unsaved parent")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	if a.teamUI.mode != "" || !tt.Focused("team-resume-bot") {
		t.Fatal("form Escape did not expose its retained draft")
	}
	scheduleClick(t, tt, "team-resume-bot")
	if a.teamUI.draft.Name != want {
		t.Fatal("resume lost Bot draft")
	}
	scheduleClick(t, tt, "team-form-cancel")
	s, _ := a.teamRuntime.Repository(context.Background())
	got, err := s.Bot(context.Background(), bot.Team, bot.ID)
	if err != nil || got.Name != bot.Name || a.hasTeamDraft("bot") {
		t.Fatal("cancel persisted or retained a discarded draft")
	}
}

func TestTeamGroupFormEscapeKeepsMembershipDraft(t *testing.T) {
	a := groupTestApp(t)
	a.nav, a.teamUI.tab = "team", 1
	tt := foundationTester(a, 800, 1000, a.teamView)
	scheduleClick(t, tt, "team-group-new")
	scheduleClick(t, tt, "编辑群名称")
	tt.Type("New group")
	member := a.teamUI.bots[1]
	scheduleClick(t, tt, "群成员 "+member.Name)
	want := len(a.teamUI.groupDraft.Members)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	if a.teamUI.groupMode != "" || !tt.Focused("team-resume-group") {
		t.Fatal("group form did not return to its resume action")
	}
	scheduleClick(t, tt, "team-resume-group")
	if a.teamUI.groupDraft.Name != "New group" || len(a.teamUI.groupDraft.Members) != want {
		t.Fatal("group draft changed on Back")
	}
}

func TestTeamManagementHeadersStayReachable(t *testing.T) {
	for _, kind := range []string{"bot", "group", "capability"} {
		for _, dark := range []bool{false, true} {
			a := groupTestApp(t)
			a.nav = "team"
			label := "返回 Bot 列表"
			switch kind {
			case "bot":
				a.editTeamBot(a.teamUI.bots[0])
			case "group":
				a.teamUI.tab = 1
				a.newTeamGroup()
				label = "返回群聊列表"
			case "capability":
				a.teamUI.tab = 2
				p := a.capabilityPage(a.teamUI.teamID)
				p.editor, p.mode, p.draft = true, "edit", newCapabilityDraft(team.Capability{CapabilitySummary: team.CapabilitySummary{Team: a.teamUI.teamID, Kind: "mcp"}})
				label = "返回能力库"
			}
			tt := foundationTester(a, 320, 580, a.teamView)
			tt.SetDark(dark)
			tt.Scroll(280, 480, 0, 2000)
			tt.Frame()
			foundationInside(t, foundationRect(t, tt, label), 320, 580)
			deepNavigationPreview(t, tt, fmt.Sprintf("form-%s-%v.png", kind, dark))
			scheduleClick(t, tt, label)
			if a.teamUI.mode != "" || a.teamUI.groupMode != "" || a.capabilityPage(a.teamUI.teamID).editor {
				t.Fatal("fixed Back did not leave form")
			}
		}
	}
}

func TestCapabilityEditorEscapeAndLateRead(t *testing.T) {
	a := groupTestApp(t)
	a.nav, a.teamUI.tab = "team", 2
	tt := foundationTester(a, 1000, 1100, a.teamView)
	enterCapabilitySkill(t, tt, "summary")
	scheduleClick(t, tt, "capability-edit-summary")
	p := a.capabilityPage(a.teamUI.teamID)
	want := p.draft
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	if p.editor || p.draft != want || !tt.Focused("capability-new") {
		t.Fatal("editor Escape lost the capability draft")
	}
	scheduleClick(t, tt, "capability-new")
	if !p.editor || p.draft != want {
		t.Fatal("capability resume replaced draft")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	scheduleClick(t, tt, "capability-discard")
	scheduleClick(t, tt, "capability-archive-summary")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	if p.archiveID != "" || !tt.Focused("capability-archive-summary") {
		t.Fatal("archive Escape lost trigger focus")
	}
	var jobs []func()
	a.teamUI.work = func(job func()) { jobs = append(jobs, job) }
	scheduleClick(t, tt, "capability-edit-summary")
	a.openTeamHub()
	if len(jobs) != 1 {
		t.Fatal("missing capability read")
	}
	jobs[0]()
	tt.Frame()
	if p.editor || p.draft != nil || a.teamUI.tab != 0 {
		t.Fatal("late read reopened an abandoned editor")
	}
}

func TestSettingsManagementReturnsAfterFormEscape(t *testing.T) {
	a := groupTestApp(t)
	a.nav = "chat"
	a.chat = chat.New("")
	a.chats = [2]*chat.Chat{a.chat, chat.New("")}
	a.split = true
	primary, secondary := a.chat, a.chats[1]
	a.settingsOpen, a.settingsTab = true, "group-chats"
	tt := foundationTester(a, 1000, 1100, func(c *ui.Context) {
		if a.nav == "team" {
			a.teamView(c)
		} else {
			ui.Text(c, "source conversation")
		}
		a.settingsDialog(c)
	})
	scheduleClick(t, tt, "打开群聊管理")
	scheduleClick(t, tt, "创建群聊")
	scheduleClick(t, tt, "编辑群名称")
	tt.Type("retained group")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.settingsOpen || a.teamUI.groupMode != "" {
		t.Fatal("first Escape skipped management list")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	if !a.settingsOpen || a.settingsTab != "group-chats" || a.nav != "chat" || a.chat != primary || a.chats[1] != secondary || !a.split {
		t.Fatal("settings return lost its source tab or split")
	}
	if !tt.Focused("打开群聊管理") {
		t.Fatal("settings return lost launcher focus")
	}
	scheduleClick(t, tt, "打开群聊管理")
	scheduleClick(t, tt, "team-resume-group")
	if a.teamUI.groupDraft.Name != "retained group" {
		t.Fatal("settings round trip lost the group draft")
	}
}

func TestSettingsReturnRestoresOriginalManagementForm(t *testing.T) {
	a := groupTestApp(t)
	a.nav = "team"
	a.editTeamBot(a.teamUI.bots[0])
	a.teamUI.draft.Name = "original draft"
	a.settingsOpen, a.settingsTab = true, "group-chats"
	tt := foundationTester(a, 1000, 1100, func(c *ui.Context) { a.teamView(c); a.settingsDialog(c) })
	scheduleClick(t, tt, "打开群聊管理")
	if a.teamUI.mode != "" {
		t.Fatal("settings destination reopened old Bot form")
	}
	scheduleClick(t, tt, "返回设置")
	if !a.settingsOpen || a.teamUI.mode != "edit" || a.teamUI.draft.Name != "original draft" || a.hasTeamDraft("bot") {
		t.Fatal("settings return lost or duplicated original draft")
	}
}

func TestFirstTeamProvisionDraftRemainsReachable(t *testing.T) {
	a := teamTestApp(t)
	a.nav = "team"
	a.newTeamBot(true)
	a.teamUI.teamName = "First team"
	tt := foundationTester(a, 800, 1000, a.teamView)
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	if !tt.Focused("team-resume-bot") {
		t.Fatal("first-team draft became unreachable from empty state")
	}
	scheduleClick(t, tt, "team-resume-bot")
	if a.teamUI.mode != "provision" || a.teamUI.teamName != "First team" {
		t.Fatal("first team resume lost the draft")
	}
}

func TestSettingsComputerReturnRestoresTabAndFocus(t *testing.T) {
	a := newDialogTestApp()
	a.settingsOpen, a.settingsTab = true, "computer"
	tt := ui.NewTester(a.view, 1000, 800)
	tt.Frame()
	scheduleClick(t, tt, "打开电脑操控")
	if a.nav != "computer" {
		t.Fatal("computer destination did not open")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	if !a.settingsOpen || a.settingsTab != "computer" || a.nav != "chat" || !tt.Focused("打开电脑操控") {
		t.Fatalf("computer Escape lost settings source: open=%v tab=%s nav=%s focus=%v origin=%+v", a.settingsOpen, a.settingsTab, a.nav, tt.Focused("打开电脑操控"), a.settingsOrigins.Parents())
	}
}

func TestSettingsReturnDoesNotReviveDiscardedSourceDraft(t *testing.T) {
	for _, kind := range []string{"bot", "capability"} {
		a := groupTestApp(t)
		a.nav = "team"
		a.settingsTab, a.settingsOpen = "bots", true
		if kind == "bot" {
			a.editTeamBot(a.teamUI.bots[0])
		} else {
			a.teamUI.tab = 2
			p := a.capabilityPage(a.teamUI.teamID)
			p.editor, p.mode, p.draft = true, "edit", newCapabilityDraft(team.Capability{CapabilitySummary: team.CapabilitySummary{Team: a.teamUI.teamID, Kind: "skill"}})
		}
		tt := foundationTester(a, 1000, 1100, func(c *ui.Context) { a.teamView(c); a.settingsDialog(c) })
		scheduleClick(t, tt, "打开 Bot 管理")
		if kind == "bot" {
			scheduleClick(t, tt, "team-resume-bot")
			scheduleClick(t, tt, "team-form-cancel")
		} else {
			a.teamUI.tab = 2
			tt.Frame()
			scheduleClick(t, tt, "capability-discard")
		}
		scheduleClick(t, tt, "返回设置")
		p := a.capabilityPage(a.teamUI.teamID)
		if a.teamUI.mode != "" || p.editor || p.draft != nil || a.hasTeamDraft("bot") {
			t.Fatal("settings return revived explicitly discarded source draft")
		}
	}
}
