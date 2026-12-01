package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"sable/internal/team"
	"sable/internal/theme"
)

func TestTeamFormMutationRestoresFocus(t *testing.T) {
	for _, fail := range []bool{false, true} {
		for _, kind := range []string{"bot", "group", "capability"} {
			t.Run(fmt.Sprintf("%s/fail-%v", kind, fail), func(t *testing.T) {
				a := groupTestApp(t)
				a.nav = "team"
				key := "team-form-save"
				resultFocus := "team-edit-" + a.teamUI.bots[0].ID
				switch kind {
				case "bot":
					a.editTeamBot(a.teamUI.bots[0])
				case "group":
					a.newTeamGroup()
					a.teamUI.groupDraft.Name = "retained group"
					a.teamUI.groupDraft.Members = append(a.teamUI.groupDraft.Members, a.teamUI.bots[1].ID)
					key = "team-group-save"
					resultFocus = "team-group-edit-" + a.teamUI.groupDraft.ID
				case "capability":
					a.teamUI.tab = 2
					p := a.capabilityPage(a.teamUI.teamID)
					p.editor, p.mode = true, "edit"
					p.draft = newCapabilityDraft(team.Capability{CapabilitySummary: team.CapabilitySummary{Team: a.teamUI.teamID, Name: "keep-skill", Kind: "skill"}, Spec: team.CapabilitySpec{Skill: "keep instructions"}})
					key = "capability-save"
					resultFocus = "capability-edit-keep-skill"
				}
				var jobs []func()
				a.teamUI.work = func(job func()) { jobs = append(jobs, job) }
				tt := foundationTester(a, 800, 1000, a.teamView)
				scheduleClick(t, tt, key)
				tt.Frame()
				if !a.teamUI.busy || !tt.Focused("团队表单处理状态") {
					t.Fatal("busy form has no stable progress/focus target")
				}
				tt.Key(0, ui.KeyEscape)
				tt.Frame()
				if len(jobs) != 1 || !a.teamUI.busy {
					t.Fatal("busy Escape escaped the pending mutation")
				}
				if fail {
					_ = a.teamRuntime.Close()
				}
				jobs[0]()
				tt.Frame()
				if fail {
					if a.teamUI.err == "" || !tt.Focused(key) {
						t.Fatal("failed mutation left focus outside its form action")
					}
					tt.Key(0, ui.KeyEscape)
					tt.Frame()
				} else if a.teamUI.err != "" || !tt.Focused(resultFocus) {
					t.Fatalf("successful mutation lost its list entry focus: %s", a.teamUI.err)
				}
				if a.teamUI.mode != "" || a.teamUI.groupMode != "" || a.capabilityPage(a.teamUI.teamID).editor || a.teamUI.formActionFocus != "" {
					t.Fatal("failure return left a stale form or focus request")
				}
			})
		}
	}
}

func TestLongBotNameCopiesStayWithinRepositoryLimit(t *testing.T) {
	a, ch := folderTestApp(t)
	store, _ := a.teamRuntime.Repository(context.Background())
	bot := a.teamUI.bots[0]
	bot.Name = strings.Repeat("长", team.BotNameMaxRunes)
	if err := store.UpdateBot(context.Background(), bot.ID, bot); err != nil {
		t.Fatal(err)
	}
	a.refreshTeam()
	a.editTeamBot(a.teamUI.bots[0])
	a.teamUI.draft.Name = " " + a.teamUI.draft.Name + " "
	a.saveTeamBot()
	if a.teamUI.err != "" {
		t.Fatalf("name limit counted whitespace the repository discards: %s", a.teamUI.err)
	}
	a.editTeamBot(a.teamUI.bots[0])
	a.teamUI.err = "parent save failed"
	a.startBotCopy()
	if a.teamUI.err != "" {
		t.Fatal("copy form inherited an unrelated parent save error")
	}
	if !utf8.ValidString(a.teamUI.copyDraft.Name) || utf8.RuneCountInString(a.teamUI.copyDraft.Name) > team.BotNameMaxRunes || !strings.HasSuffix(a.teamUI.copyDraft.Name, " 副本") {
		t.Fatal("copy default exceeds the repository name limit")
	}
	a.saveBotCopy()
	if a.teamUI.err != "" || a.teamUI.mode != "edit" || a.teamUI.recordFocus != "team-copy" {
		t.Fatal("maximum-length Bot could not be copied back to its source form")
	}
	s := &workingFolderState{path: t.TempDir()}
	a.openWorkingFolderForm(ch, s)
	if !utf8.ValidString(s.name) || utf8.RuneCountInString(s.name) > team.BotNameMaxRunes || !strings.HasSuffix(s.name, " 新工作区") {
		t.Fatal("new workspace default exceeds the repository name limit")
	}
	a.applyWorkingFolder(ch, s)
	if s.created.ID == "" || s.err != "" {
		t.Fatalf("long-name workspace copy failed: %s", s.err)
	}
	s.name = strings.Repeat("长", team.BotNameMaxRunes+1)
	var calls int
	a.workspaceIOLaunch = func(func() func()) { calls++ }
	a.applyWorkingFolder(ch, s)
	if s.err == "" || calls != 0 {
		t.Fatal("invalid name reached asynchronous creation without useful validation")
	}
}

func TestTeamLongMemberNameKeepsAdminReachable(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := groupTestApp(t)
		a.nav, a.teamUI.tab = "team", 1
		member := &a.teamUI.bots[1]
		member.Name = strings.Repeat("长名称开发负责人LongName", 12)
		a.newTeamGroup()
		tt := foundationTester(a, 320, 580, a.teamView)
		tt.SetDark(dark)
		tt.Frame()
		choice := foundationRect(t, tt, "群成员 "+member.Name)
		if choice.H > 2*theme.ControlHeightRow {
			t.Fatal("long member name expanded into a paragraph")
		}
		scheduleClick(t, tt, "群成员 "+member.Name)
		label := "群 Admin " + member.Name
		foundationInside(t, foundationRect(t, tt, label), 320, 580)
		scheduleClick(t, tt, label)
		if a.teamUI.groupDraft.Admin != member.ID {
			t.Fatal("long member name made Admin selection unreachable")
		}
		deepNavigationPreview(t, tt, fmt.Sprintf("long-member-%v.png", dark))
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		tt.Frame()
		if a.teamUI.groupMode != "" || !tt.Focused("team-resume-group") {
			t.Fatal("long group form lost its return focus")
		}
	}
}

func TestTeamLongNamesKeepListActionsAndSelectionReachable(t *testing.T) {
	a := groupTestApp(t)
	a.nav = "team"
	a.teamUI.teams[0].Name = strings.Repeat("长团队名称LongTeam", 20)
	tt := foundationTester(a, 320, 580, a.teamView)
	tt.Frame()
	foundationInside(t, foundationRect(t, tt, "team-select-"+a.teamUI.teamID), 320, 580)
	foundationInside(t, foundationRect(t, tt, "新建团队"), 320, 580)
	scheduleClick(t, tt, "新建团队")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.teamUI.mode != "" || !a.hasTeamDraft("bot") {
		t.Fatal("long team name blocked the creation/return path")
	}
	bot := a.teamUI.bots[0]
	a.openBotCapabilities(bot, false)
	p := a.capabilityPage(bot.Team)
	for i := 0; i < 20; i++ {
		p.items = append(p.items, team.CapabilitySummary{Name: fmt.Sprintf("%02d-", i) + strings.Repeat("long-skill-", 12), Kind: "skill"})
	}
	tt.Frame()
	first := p.items[0].Name
	scheduleClick(t, tt, "分配能力 "+first)
	if !p.assignments[bot.ID].picked[first] {
		t.Fatal("long capability name lost its checkbox action")
	}
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if p.assignments[bot.ID].picked[first] {
		t.Fatal("named checkbox lost keyboard toggle semantics")
	}
	tt.Scroll(280, 480, 0, 30000)
	tt.Frame()
	foundationInside(t, foundationRect(t, tt, "bot-capability-save"), 320, 580)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.teamUI.capabilityBot != "" {
		t.Fatal("long capability list blocked return")
	}
}

func TestTeamLongErrorKeepsFormScrollable(t *testing.T) {
	for _, kind := range []string{"bot", "group", "capability"} {
		a := groupTestApp(t)
		a.nav = "team"
		save := "team-form-save"
		switch kind {
		case "bot":
			a.editTeamBot(a.teamUI.bots[0])
		case "group":
			a.teamUI.tab = 1
			a.newTeamGroup()
			save = "team-group-save"
		case "capability":
			a.teamUI.tab = 2
			p := a.capabilityPage(a.teamUI.teamID)
			p.editor, p.mode, p.draft = true, "edit", newCapabilityDraft(team.Capability{CapabilitySummary: team.CapabilitySummary{Team: a.teamUI.teamID, Kind: "mcp"}})
			save = "capability-save"
		}
		a.teamUI.err = strings.Repeat("配置保存失败：工作目录不可用，请检查目录权限与连接状态。", 40)
		tt := foundationTester(a, 320, 580, a.teamView)
		tt.Frame()
		tt.Scroll(280, 480, 0, 30000)
		tt.Frame()
		foundationInside(t, foundationRect(t, tt, save), 320, 580)
		deepNavigationPreview(t, tt, "long-error-"+kind+".png")
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		if a.teamUI.mode != "" || a.teamUI.groupMode != "" || a.capabilityPage(a.teamUI.teamID).editor {
			t.Fatal("long failure obscured the form return path")
		}
	}
}

func TestWorkingFolderReloadRestoresFocusAfterBusy(t *testing.T) {
	a, ch := folderTestApp(t)
	tt := folderTester(a, ch, 1400, 900, true)
	scheduleClick(t, tt, "会话详情")
	openFolderForm(t, tt)
	var pending []func() func()
	a.workspaceIOLaunch = func(work func() func()) { pending = append(pending, work) }
	scheduleClick(t, tt, "folder-reload-source")
	tt.Frame()
	if !tt.Focused("返回工作目录菜单") {
		t.Fatal("reload busy state lost its keyboard return target")
	}
	scheduleClick(t, tt, "重新读取原 Bot 配置")
	if len(pending) != 1 {
		t.Fatal("repeated reload scheduled duplicate reads")
	}
	// Disabling the active control can leave native focus on the splitter.
	scheduleClick(t, tt, "调整详情宽度")
	pending[0]()()
	tt.Frame()
	if !tt.Focused("folder-reload-source") {
		t.Fatal("configuration reload left focus outside the form")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	if _, ok := tt.Find("工作目录菜单"); !ok || !ch.PanelOpen() {
		t.Fatal("reload completion broke layered Escape")
	}
}

func TestWorkingFolderAnotherRetryAndLateReadFocus(t *testing.T) {
	a, ch := folderTestApp(t)
	s := &workingFolderState{form: true, loaded: true, created: a.teamUI.bots[0], path: t.TempDir()}
	var pending []func() func()
	a.workspaceIOLaunch = func(work func() func()) { pending = append(pending, work) }
	tt := foundationTester(a, 320, 580, func(c *ui.Context) {
		if s.form {
			a.workingFolderForm(c, ch, s)
		} else {
			ui.Button(c, "来源菜单").AutoFocus()
		}
	})
	scheduleClick(t, tt, "folder-another")
	tt.Frame()
	if !tt.Focused("返回工作目录菜单") || !s.busy {
		t.Fatal("create another lost focus when its result controls disappeared")
	}
	runtime := a.teamRuntime
	a.teamRuntime = nil
	pending[0]()()
	tt.Frame()
	if !tt.Focused("folder-retry") || s.err == "" {
		t.Fatal("read failure did not focus retry")
	}
	a.teamRuntime = runtime
	scheduleClick(t, tt, "folder-retry")
	pending[1]()()
	tt.Frame()
	if !tt.Focused("编辑新 Bot 名称") || !s.loaded || s.path == "" {
		t.Fatal("retry success lost the new form focus or path draft")
	}
	scheduleClick(t, tt, "重新读取原 Bot 配置")
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	pending[2]()()
	tt.Frame()
	if s.form || !s.open || !tt.Focused("来源菜单") || s.formFocus != "" {
		t.Fatal("late read stole focus from the parent menu")
	}
}

func TestDetailBrowserLongFailureKeepsRetryReachable(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a, ch := folderTestApp(t)
		fake := &fakeDockBrowser{closed: make(chan string, 8), createErr: errors.New(strings.Repeat("启动浏览器失败：工作区连接不可用。", 50))}
		a.dockBrowserOverride = fake
		t.Cleanup(a.closeConversationDocks)
		tt := folderTester(a, ch, 700, 580, false)
		tt.SetDark(dark)
		scheduleClick(t, tt, "会话详情")
		scheduleClick(t, tt, "打开会话浏览器")
		tt.Advance(theme.MotionSlow * 2)
		tt.Frame()
		foundationInside(t, foundationRect(t, tt, "重试浏览器"), 700, 580)
		deepNavigationPreview(t, tt, fmt.Sprintf("long-browser-error-%v.png", dark))
		var pending []func() func()
		a.workspaceIOLaunch = func(work func() func()) { pending = append(pending, work) }
		scheduleClick(t, tt, "重试浏览器")
		tt.Frame()
		if !tt.Focused("浏览器操作区") {
			t.Fatal("retry loading lost the browser focus scope")
		}
		pending[0]()()
		tt.Frame()
		if !tt.Focused("重试浏览器") {
			t.Fatal("retry failure did not restore its action focus")
		}
		fake.createErr = nil
		scheduleClick(t, tt, "重试浏览器")
		pending[1]()()
		tt.Frame()
		if a.conversationDocks[ch].detailBrowserTab.browser.id == "" {
			t.Fatal("long failure made retry unreachable")
		}
		if !tt.Focused("面板浏览器地址") {
			t.Fatal("retry success did not hand focus to the address field")
		}
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		tt.Frame()
		if !ch.BotDetailsVisible() || !tt.Focused("打开会话浏览器") {
			t.Fatal("retry completion broke detail return focus")
		}
	}
}

func TestDetailBrowserLateRetryDoesNotStealReturnFocus(t *testing.T) {
	a, ch := folderTestApp(t)
	fake := &fakeDockBrowser{closed: make(chan string, 8), createErr: errors.New("temporarily unavailable")}
	a.dockBrowserOverride = fake
	t.Cleanup(a.closeConversationDocks)
	tt := folderTester(a, ch, 700, 580, false)
	scheduleClick(t, tt, "会话详情")
	scheduleClick(t, tt, "打开会话浏览器")
	var pending func() func()
	a.workspaceIOLaunch = func(work func() func()) { pending = work }
	scheduleClick(t, tt, "重试浏览器")
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	fake.createErr = nil
	pending()()
	tt.Frame()
	if !ch.BotDetailsVisible() || !tt.Focused("打开会话浏览器") {
		t.Fatal("late retry stole focus after returning to details")
	}
	scheduleClick(t, tt, "打开会话浏览器")
	tt.Frame()
	if !tt.Focused("打开会话浏览器") {
		t.Fatal("reopening consumed an abandoned retry's focus handoff")
	}
}

func TestBrowserRetryFocusWaitsForWindowActivation(t *testing.T) {
	p := &dockBrowserPage{retryFocus: true}
	active := false
	draft := ""
	tt := ui.NewTester(func(c *ui.Context) {
		root := ui.Column(c.Key("browser")).Fill().Focusable().Label("retry scope").AutoFocus()
		root.Children(func() {
			input := ui.TextInput(c, &draft).Label("retry address")
			p.restoreRetryFocus(root, input, active)
		})
	}, 320, 580)
	tt.Frame()
	if !p.retryFocus || !tt.Focused("retry scope") {
		t.Fatal("inactive window discarded its pending focus handoff")
	}
	active = true
	tt.Frame()
	if p.retryFocus || !tt.Focused("retry address") {
		t.Fatal("activation did not restore the address focus")
	}
}
