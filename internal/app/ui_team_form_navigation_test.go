package app

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"sable/internal/chat"
	"sable/internal/team"
)

func TestTeamBotFormEscapeKeepsDraftAndCopyParent(t *testing.T) {
	a := groupTestApp(t)
	a.nav = "team"
	bot := a.teamUI.bots[0]
	a.editTeamBot(bot)
	tt := foundationTester(a, 1000, 1200, a.teamView)
	if form, ok := tt.Access("Bot 详情表单"); !ok || form.Role != ui.RoleForm {
		t.Fatal("missing accessible bot form")
	}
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
	if !a.teamUI.copyOpen || a.teamUI.mode != "edit" {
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
	scheduleClick(t, tt, "暂存并返回")
	if a.teamUI.mode != "" || !tt.Focused("team-resume-bot") {
		t.Fatal("form Escape did not expose its retained draft")
	}
	scheduleClick(t, tt, "team-resume-bot")
	if a.teamUI.draft.Name != want {
		t.Fatal("resume lost Bot draft")
	}
	scheduleClick(t, tt, "关闭弹窗")
	scheduleClick(t, tt, "放弃团队表单修改")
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
	scheduleClick(t, tt, "创建群聊")
	if form, ok := tt.Access("创建群聊表单"); !ok || form.Role != ui.RoleForm {
		t.Fatal("missing accessible group form")
	}
	scheduleClick(t, tt, "编辑群名称")
	tt.Type("New group")
	member := a.teamUI.bots[1]
	scheduleClick(t, tt, "群成员 "+member.Name)
	want := len(a.teamUI.groupDraft.Members)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	scheduleClick(t, tt, "暂存并返回")
	if a.teamUI.groupMode != "" || !tt.Focused("team-resume-group") {
		t.Fatal("group form did not return to its resume action")
	}
	scheduleClick(t, tt, "team-resume-group")
	if a.teamUI.groupDraft.Name != "New group" || len(a.teamUI.groupDraft.Members) != want {
		t.Fatal("group draft changed on Back")
	}
}

func TestTeamSavedFormClearsOnlyItsSuspendedDraft(t *testing.T) {
	for _, kind := range []string{"bot", "group"} {
		t.Run(kind, func(t *testing.T) {
			a := groupTestApp(t)
			u := &a.teamUI
			var jobs []func()
			u.work = func(job func()) { jobs = append(jobs, job) }
			if kind == "bot" {
				a.newTeamBot(false)
				u.draft.Name = "已保存 Bot"
				a.saveTeamBot()
			} else {
				a.newTeamGroup()
				u.groupDraft.Name = "已保存群聊"
				u.groupDraft.Members = []string{u.actor, u.bots[1].ID}
				a.saveTeamGroup()
			}
			if len(jobs) != 1 || !u.busy {
				t.Fatal("save was not pending")
			}
			a.suspendTeamForms()
			if !a.hasTeamDraft(kind) {
				t.Fatal("navigation did not retain the in-flight draft")
			}
			if kind == "bot" {
				a.newTeamBot(false)
				u.draft.Name = "新的 Bot 草稿"
			}
			jobs[0]()
			if a.hasTeamDraft(kind) || u.err != "" || u.busy {
				t.Fatal("completed save left a duplicate draft or an error")
			}
			if kind == "bot" && (u.mode != "create" || u.draft.Name != "新的 Bot 草稿") {
				t.Fatal("late Bot save replaced the newer form")
			}
			if kind == "group" && u.groupMode != "" {
				t.Fatal("late group save reopened the form")
			}
		})
	}
}

func TestTeamFailedSaveKeepsSuspendedGroupDraft(t *testing.T) {
	a := groupTestApp(t)
	u := &a.teamUI
	var jobs []func()
	u.work = func(job func()) { jobs = append(jobs, job) }
	a.newTeamGroup()
	u.groupDraft.Name = "未完成的群聊"
	a.saveTeamGroup() // A single member is rejected by the store.
	a.suspendTeamForms()
	a.nav = "files"
	jobs[0]()
	if !a.hasTeamDraft("group") || u.err == "" || a.actionError == "" {
		t.Fatal("failed write lost its suspended draft or error")
	}
	draft := u.formDrafts[u.teamID+"\x00group"]
	if draft.group.Name != "未完成的群聊" {
		t.Fatal("failed write changed the draft")
	}
}

func TestTeamSaveAfterSwitchDoesNotReplaceOtherTeamForm(t *testing.T) {
	a := groupTestApp(t)
	u := &a.teamUI
	var jobs []func()
	u.work = func(job func()) { jobs = append(jobs, job) }
	a.newTeamBot(false)
	u.draft.Name = "原团队 Bot"
	bot := u.draft
	originTeam := u.teamID
	a.saveTeamBot()
	a.suspendTeamForms()
	u.teamID = "other-team"
	u.mode = "create"
	u.draft = team.Bot{Team: u.teamID, ID: bot.ID, Name: "其他团队草稿"}
	jobs[0]()
	if u.teamID != "other-team" || u.mode != "create" || u.draft.Name != "其他团队草稿" {
		t.Fatal("late save changed the other team's form")
	}
	if u.formDrafts[originTeam+"\x00bot"] != nil {
		t.Fatal("saved draft was left in its original team")
	}
}

func TestTeamCopyAfterSwitchKeepsNewCopyDraft(t *testing.T) {
	a := groupTestApp(t)
	u := &a.teamUI
	a.editTeamBot(u.bots[1])
	a.startBotCopy()
	var jobs []func()
	u.work = func(job func()) { jobs = append(jobs, job) }
	a.saveBotCopy()
	if len(jobs) != 1 {
		t.Fatal("copy was not submitted")
	}
	u.teamID, u.copyID = "other-team", "new-copy"
	u.copyDraft = &team.Bot{Team: u.teamID, Name: "新的副本草稿"}
	u.copyOpen = true
	jobs[0]()
	if !u.copyOpen || u.copyDraft == nil || u.copyDraft.Name != "新的副本草稿" {
		t.Fatal("late copy closed another team's draft")
	}
}

func TestTeamCommittedWriteAfterSwitchFinishesDespiteRefreshFailure(t *testing.T) {
	a := groupTestApp(t)
	u := &a.teamUI
	var jobs []func()
	u.work = func(job func()) { jobs = append(jobs, job) }
	bot := team.Bot{Team: u.teamID, ID: "committed-after-switch", Name: "Saved", Role: "member", ProjectRoot: a.projectRoot}
	actor, completed := u.actor, 0
	a.teamSavedJob(bot.Team, func(ctx context.Context, s *team.Store) error {
		if err := s.CreateBot(ctx, actor, bot); err != nil {
			return err
		}
		return a.teamRuntime.Close()
	}, func() { completed++ })
	u.teamID = "other-team"
	jobs[0]()
	if completed != 1 || u.teamID != "other-team" || !strings.Contains(a.actionError, "操作已保存，但团队状态刷新失败") {
		t.Fatal("committed write did not finish and report its failed refresh after switching")
	}
}

func TestTeamManagementHeadersStayReachable(t *testing.T) {
	for _, kind := range []string{"bot", "group", "capability"} {
		for _, dark := range []bool{false, true} {
			a := groupTestApp(t)
			a.nav = "team"
			label := "关闭弹窗"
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
				label = "关闭弹窗"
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
		if a.settingsOpen {
			a.settingsDialog(c)
		} else if a.nav == "team" {
			a.teamView(c)
		} else {
			ui.Text(c, "source conversation")
		}
	})
	scheduleClick(t, tt, "打开群聊管理")
	scheduleClick(t, tt, "创建群聊")
	scheduleClick(t, tt, "编辑群名称")
	tt.Type("retained group")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	scheduleClick(t, tt, "暂存并返回")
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
	tt := foundationTester(a, 1000, 1100, func(c *ui.Context) {
		if a.settingsOpen {
			a.settingsDialog(c)
		} else {
			a.teamView(c)
		}
	})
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
		tt := foundationTester(a, 1000, 1100, func(c *ui.Context) {
			if a.settingsOpen {
				a.settingsDialog(c)
			} else {
				a.teamView(c)
			}
		})
		scheduleClick(t, tt, "打开 Bot 管理")
		if kind == "bot" {
			scheduleClick(t, tt, "team-resume-bot")
			scheduleClick(t, tt, "关闭弹窗")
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

func TestTeamBotCopyPopoverValidatesAndUsesSavedConfiguration(t *testing.T) {
	a := groupTestApp(t)
	a.nav = "team"
	bot := a.teamUI.bots[1]
	a.editTeamBot(bot)
	a.teamUI.draft.Instructions = "unsaved parent instructions"
	tt := foundationTester(a, 1000, 1000, a.teamView)
	scheduleClick(t, tt, "team-copy")
	scheduleClick(t, tt, "编辑副本名称")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("   ")
	scheduleClick(t, tt, "team-copy-save")
	if !a.teamUI.copyOpen || a.teamUI.err == "" || len(a.teamUI.bots) != 3 {
		t.Fatal("empty copy name did not keep the popover open")
	}
	scheduleClick(t, tt, "编辑副本名称")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Evidence copy")
	scheduleClick(t, tt, "team-copy-save")
	if a.teamUI.err != "" || a.teamUI.copyOpen || a.teamUI.draft.Instructions != "unsaved parent instructions" {
		t.Fatal("copy did not preserve its parent draft")
	}
	store, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var copied team.Bot
	for _, candidate := range a.teamUI.bots {
		if candidate.Name == "Evidence copy" {
			copied = candidate
		}
	}
	if copied.ID == "" || copied.Instructions != bot.Instructions {
		t.Fatal("copy did not use the saved source configuration")
	}
	original, err := store.Bot(context.Background(), bot.Team, bot.ID)
	if err != nil || original.Instructions != bot.Instructions {
		t.Fatal("copy changed the saved source", err)
	}
}
