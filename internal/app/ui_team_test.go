package app

import (
	"context"
	"errors"
	"path/filepath"
	"sable/internal/testutil"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"sable/internal/chat"
	"sable/internal/team"
)

func TestTeamHubWaitsForRealEmptyState(t *testing.T) {
	a := newDialogTestApp()
	a.projectRoot = t.TempDir()
	a.teamRuntime = team.NewServiceWithCredentials(filepath.Join(t.TempDir(), "team.db"), &testutil.Credentials{})
	t.Cleanup(func() { _ = a.teamRuntime.Close() })
	var jobs []func()
	a.teamUI.work = func(fn func()) { jobs = append(jobs, fn) }
	tt := ui.NewTester(a.teamView, 1000, 800)
	tt.Frame()
	if len(jobs) != 1 || !a.teamUI.busy || tt.HasText("尚未创建团队。新建团队时会同时创建第一个 Main；也可一键初始化 Chief 团队。") {
		t.Fatal("loading roster was presented as an empty team")
	}
	item, ok := tt.Access("新建团队")
	if !ok || !item.Disabled {
		t.Fatal("team creation was available before the roster loaded")
	}
	if _, ok := tt.Find("一键初始化 Chief 团队"); ok {
		t.Fatal("bootstrap was offered before the roster loaded")
	}
	jobs[0]()
	tt.Frame()
	if _, ok := tt.Find("一键初始化 Chief 团队"); !ok {
		t.Fatal("successful empty read did not offer team creation")
	}
}

func TestTeamHubDoesNotPresentReadFailureAsEmpty(t *testing.T) {
	a := newDialogTestApp()
	a.teamRuntime = team.NewServiceWithCredentials(filepath.Join(t.TempDir(), "team.db"), &testutil.Credentials{})
	t.Cleanup(func() { _ = a.teamRuntime.Close() })
	a.teamUI.err = "团队读取失败"
	a.teamUI.work = func(fn func()) { fn() }
	tt := ui.NewTester(a.teamView, 1000, 800)
	tt.Frame()
	if tt.HasText("尚未创建团队。新建团队时会同时创建第一个 Main；也可一键初始化 Chief 团队。") {
		t.Fatal("failed roster was presented as an empty team")
	}
	if item, ok := tt.Access("新建团队"); !ok || !item.Disabled {
		t.Fatal("team creation was available after a failed initial read")
	}
	if err := tt.Click("刷新团队"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.teamUI.loaded || a.teamUI.err != "" {
		t.Fatal("team read could not be retried")
	}
}

func TestTeamPendingRefreshRunsAfterFailureWithoutLosingError(t *testing.T) {
	a := teamTestApp(t)
	a.newTeamBot(true)
	a.teamUI.teamName = "Team"
	a.saveTeamBot()
	bot := a.teamUI.bots[0]
	a.teamUI.mode = "edit"
	a.teamUI.draft = bot
	a.teamUI.draft.Name = "Unsaved draft"
	var jobs []func()
	a.teamUI.work = func(fn func()) { jobs = append(jobs, fn) }
	a.teamJob(bot.Team, func(context.Context, *team.Store) error { return errors.New("operation fixture failed") }, nil)
	a.refreshTeamAfterRun()
	a.refreshTeamAfterRun()
	if len(jobs) != 1 || !a.teamUI.refreshPending {
		t.Fatal("status updates were not coalesced while busy")
	}
	store, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	updated := bot
	updated.Name = "Updated elsewhere"
	if err := store.UpdateBot(context.Background(), bot.ID, updated); err != nil {
		t.Fatal(err)
	}
	jobs[0]()
	if len(jobs) != 2 || !a.teamUI.busy || a.teamUI.refreshPending || !strings.Contains(a.teamUI.err, "operation fixture failed") {
		t.Fatal("failed operation did not schedule a status refresh while preserving its error")
	}
	jobs[1]()
	if a.teamUI.busy || len(jobs) != 2 || len(a.teamUI.bots) != 1 || a.teamUI.bots[0].Name != "Updated elsewhere" || a.teamUI.draft.Name != "Unsaved draft" || !strings.Contains(a.teamUI.err, "operation fixture failed") {
		t.Fatal("status refresh lost the original error, draft, or updated roster")
	}
}

func TestTeamPendingRefreshReportsBothFailures(t *testing.T) {
	a := teamTestApp(t)
	var jobs []func()
	a.teamUI.work = func(fn func()) { jobs = append(jobs, fn) }
	a.teamJob("", func(context.Context, *team.Store) error {
		if err := a.teamRuntime.Close(); err != nil {
			return err
		}
		return errors.New("operation fixture failed")
	}, nil)
	a.refreshTeamAfterRun()
	jobs[0]()
	if len(jobs) != 2 {
		t.Fatal("pending refresh was not started")
	}
	jobs[1]()
	if a.teamUI.busy || a.teamUI.refreshPending || len(jobs) != 2 || !strings.Contains(a.teamUI.err, "operation fixture failed") || !strings.Contains(a.teamUI.err, "状态刷新失败") {
		t.Fatal("refresh failure hid the original error or kept retrying")
	}
}

func TestTeamSavedFormCompletesWhenRosterRefreshFails(t *testing.T) {
	a := teamTestApp(t)
	path := filepath.Join(t.TempDir(), "team.db")
	_ = a.teamRuntime.Close()
	a.teamRuntime = team.NewServiceWithCredentials(path, &testutil.Credentials{})
	t.Cleanup(func() { _ = a.teamRuntime.Close() })
	a.newTeamBot(true)
	u := &a.teamUI
	u.teamName = "Saved Team"
	bot := u.draft
	finished := 0
	a.teamSavedJob(bot.Team, func(ctx context.Context, s *team.Store) error {
		if err := s.Provision(ctx, "Saved Team", bot); err != nil {
			return err
		}
		return a.teamRuntime.Close()
	}, func() {
		finished++
		u.mode = ""
	})
	if finished != 1 || u.mode != "" || !strings.Contains(u.err, "操作已保存，但刷新失败") || u.busy {
		t.Fatalf("committed form did not finish with refresh warning: finished=%d state=%+v", finished, u)
	}
	a.teamRuntime = team.NewServiceWithCredentials(path, &testutil.Credentials{})
	a.refreshTeam()
	if !u.loaded || u.err != "" || len(u.teams) != 1 || u.teams[0].Name != "Saved Team" || finished != 1 {
		t.Fatal("retry did not recover the saved team exactly once")
	}
	a.teamSavedJob(u.teamID, func(context.Context, *team.Store) error { return errors.New("write failed") }, func() { finished++ })
	if finished != 1 || !strings.Contains(u.err, "write failed") {
		t.Fatal("failed write was treated as a completed form")
	}
}

func teamTestApp(t *testing.T) *App {
	t.Helper()
	a := newDialogTestApp()
	a.projectRoot = t.TempDir()
	a.teamRuntime = team.NewServiceWithCredentials(filepath.Join(t.TempDir(), "team.db"), &testutil.Credentials{})
	t.Cleanup(func() { a.teamRuntime.Close() })
	a.teamUI.work = func(fn func()) { fn() }
	a.refreshTeam()
	return a
}

func TestTeamSwitchCommitsOnlyAfterRosterLoads(t *testing.T) {
	a := newDialogTestApp()
	a.projectRoot = t.TempDir()
	path := filepath.Join(t.TempDir(), "team.db")
	a.teamRuntime = team.NewServiceWithCredentials(path, &testutil.Credentials{})
	t.Cleanup(func() { a.teamRuntime.Close() })
	store, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range []team.Bot{
		{Team: "first", ID: "first-main", Name: "First Bot", Role: "main", ProjectRoot: a.projectRoot},
		{Team: "second", ID: "second-main", Name: "Second Bot", Role: "main", ProjectRoot: a.projectRoot},
	} {
		if err := store.Provision(context.Background(), b.Team, b); err != nil {
			t.Fatal(err)
		}
	}
	a.teamUI.teamID = "first"
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	a.teamUI.work = func(fn func()) { fn() }
	a.refreshTeam()
	a.teamUI.selected = "first-main"
	var jobs []func()
	a.teamUI.work = func(fn func()) { jobs = append(jobs, fn) }
	tt := foundationTester(a, 1000, 900, a.teamView)
	scheduleClick(t, tt, "team-select-second")
	if !a.teamUI.busy || a.teamUI.teamID != "first" || a.teamUI.selected != "first-main" || len(jobs) != 1 {
		t.Fatal("team switched before its roster loaded")
	}
	during := a.navigationSearchItems(a.newChat(), "First Bot")
	if len(during) != 1 || !during[0].Disabled {
		t.Fatal("old roster was actionable while switching")
	}
	if err := a.teamRuntime.Close(); err != nil {
		t.Fatal(err)
	}
	jobs[0]()
	tt.Frame()
	if a.teamUI.err == "" || a.teamUI.teamID != "first" || a.teamUI.selected != "first-main" || len(a.teamUI.bots) != 1 || a.teamUI.bots[0].ID != "first-main" {
		t.Fatal("failed switch left mismatched team and roster")
	}
	afterFailure := a.navigationSearchItems(a.newChat(), "First Bot")
	if len(afterFailure) != 1 || afterFailure[0].Disabled {
		t.Fatal("failed switch left the original Bot unavailable")
	}
	a.teamRuntime = team.NewServiceWithCredentials(path, &testutil.Credentials{})
	jobs = nil
	scheduleClick(t, tt, "team-select-second")
	if len(jobs) != 1 {
		t.Fatal("retry did not start")
	}
	jobs[0]()
	tt.Frame()
	if a.teamUI.err != "" || a.teamUI.teamID != "second" || a.teamUI.selected != "" || len(a.teamUI.bots) != 1 || a.teamUI.bots[0].ID != "second-main" {
		t.Fatal("successful switch did not publish the new team and roster")
	}
}

func TestCrossTeamAutomationRouteDoesNotOverwriteInFlightTeam(t *testing.T) {
	a := newDialogTestApp()
	a.projectRoot = t.TempDir()
	path := filepath.Join(t.TempDir(), "team.db")
	a.teamRuntime = team.NewServiceWithCredentials(path, &testutil.Credentials{})
	t.Cleanup(func() { a.teamRuntime.Close() })
	store, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range []team.Bot{
		{Team: "first", ID: "first-main", Name: "First", Role: "main", ProjectRoot: a.projectRoot},
		{Team: "second", ID: "second-main", Name: "Second", Role: "main", ProjectRoot: a.projectRoot},
	} {
		if err := store.Provision(context.Background(), b.Team, b); err != nil {
			t.Fatal(err)
		}
	}
	binding, err := store.DirectContext(context.Background(), "second", "second-main", "second-main")
	if err != nil {
		t.Fatal(err)
	}
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	a.projectChats = map[string]*chat.Chat{}
	view, err := a.sessionManager.OpenTeam(binding, binding.Bot, team.Run{})
	if err != nil {
		t.Fatal(err)
	}
	a.chat, a.chats[0], a.nav = view, view, "chat"
	a.teamUI.teamID = "first"
	a.teamUI.work = func(fn func()) { fn() }
	a.refreshTeam()
	var jobs []func()
	a.teamUI.work = func(fn func()) { jobs = append(jobs, fn) }
	a.refreshTeam()
	a.openBotAutomationsFromChat(binding)
	if a.nav != "chat" || a.teamUI.teamID != "first" || a.teamUI.automationBot != "" || len(jobs) != 1 {
		t.Fatal("context route overwrote an in-flight team operation")
	}
	jobs[0]()
	jobs = nil
	a.openBotAutomationsFromChat(binding)
	if a.nav != "team" || a.teamUI.teamID != "second" || !a.teamUI.busy || len(a.teamUI.bots) != 0 || len(jobs) != 1 {
		t.Fatal("cross-team route exposed the old roster while loading")
	}
	jobs[0]()
	if a.teamUI.err != "" || len(a.teamUI.bots) != 1 || a.teamUI.bots[0].ID != "second-main" || a.teamUI.automationBot != binding.Bot {
		t.Fatal("cross-team route failed to load the correct Bot")
	}
	// A failed later cross-team read must not present the previously loaded Bot.
	a.teamUI.work = func(fn func()) { fn() }
	a.teamUI.automationBot = ""
	a.teamReadJob("first", nil, nil)
	a.nav = "chat"
	jobs = nil
	a.teamUI.work = func(fn func()) { jobs = append(jobs, fn) }
	a.openBotAutomationsFromChat(binding)
	if err := a.teamRuntime.Close(); err != nil {
		t.Fatal(err)
	}
	jobs[0]()
	if a.teamUI.err == "" || a.teamUI.teamID != "second" || len(a.teamUI.bots) != 0 {
		t.Fatal("failed cross-team load exposed an unrelated roster")
	}
	tt := foundationTester(a, 1000, 900, a.teamView)
	scheduleClick(t, tt, "返回会话")
	if a.nav != "chat" || a.chat != view {
		t.Fatal("failed load could not return to its originating conversation")
	}
}

func TestTeamUICreateEditCopySearchAndDelete(t *testing.T) {
	a := teamTestApp(t)
	tt := foundationTester(a, 1000, 1100, a.teamView)
	tt.Frame()
	scheduleClick(t, tt, "新建团队")
	scheduleClick(t, tt, "编辑团队名称")
	tt.Type("Test Team")
	scheduleClick(t, tt, "team-form-save")
	if a.teamUI.mode != "" || len(a.teamUI.bots) != 1 || a.teamUI.actor == "" {
		t.Fatalf("provision: %+v", a.teamUI)
	}
	scheduleClick(t, tt, "team-bot-new")
	scheduleClick(t, tt, "编辑Bot 名称")
	tt.Type("Research")
	panel := foundationRect(t, tt, "团队管理表单")
	tt.Scroll(panel.X+panel.W/2, panel.Y+panel.H/2, 0, 800)
	tt.Frame()
	scheduleClick(t, tt, "Bot 角色说明")
	tt.Type("Check evidence")
	scheduleClick(t, tt, "team-form-save")
	if a.teamUI.err != "" || len(a.teamUI.bots) != 2 {
		t.Fatalf("create: %+v", a.teamUI)
	}
	var bot team.Bot
	for _, b := range a.teamUI.bots {
		if b.Name == "Research" {
			bot = b
		}
	}
	selectTeamBotAction(t, a, tt, bot.ID, "team-edit-")
	scheduleClick(t, tt, "编辑Bot 名称")
	tt.Type(" updated")
	scheduleClick(t, tt, "team-form-save")
	s, _ := a.teamRuntime.Repository(context.Background())
	got, err := s.Bot(context.Background(), bot.Team, bot.ID)
	if err != nil || got.Revision != 2 || got.Name == bot.Name {
		t.Fatalf("edit not persisted: %+v %v", got, err)
	}
	selectTeamBotAction(t, a, tt, bot.ID, "team-edit-")
	scheduleClick(t, tt, "team-copy")
	scheduleClick(t, tt, "team-copy-save")
	if a.teamUI.err != "" || len(a.teamUI.bots) != 3 {
		t.Fatalf("copy: %+v", a.teamUI)
	}
	if a.teamUI.mode != "edit" || a.teamUI.draft.ID != bot.ID {
		t.Fatal("copy did not return to its source configuration")
	}
	scheduleClick(t, tt, "team-form-cancel")
	scheduleClick(t, tt, "搜索团队 Bot")
	tt.Type("副本")
	if _, ok := tt.Find("team-edit-" + bot.ID); ok {
		t.Fatal("search retained nonmatching Bot")
	}
	var copy team.Bot
	for _, b := range a.teamUI.bots {
		if b.ID != bot.ID && b.Role == "member" {
			copy = b
		}
	}
	selectTeamBotAction(t, a, tt, copy.ID, "team-edit-")
	scheduleClick(t, tt, "team-delete")
	if _, err := s.Bot(context.Background(), copy.Team, copy.ID); err != nil {
		t.Fatal("delete before confirmation", err)
	}
	scheduleClick(t, tt, "team-delete-cancel")
	scheduleClick(t, tt, "删除 Bot")
	scheduleClick(t, tt, "team-delete-confirm")
	if _, err := s.Bot(context.Background(), copy.Team, copy.ID); err == nil {
		t.Fatal("confirmed delete ignored")
	}
}

func TestTeamUIBusyFailurePreservesDraftAndMainGuard(t *testing.T) {
	a := teamTestApp(t)
	a.newTeamBot(true)
	a.teamUI.teamName = "Team"
	a.saveTeamBot()
	main := a.teamUI.bots[0]
	a.editTeamBot(main)
	tt := foundationTester(a, 1000, 1100, a.teamView)
	tt.Frame()
	scheduleClick(t, tt, "删除 Bot")
	scheduleClick(t, tt, "team-delete-confirm")
	if a.teamUI.err == "" || a.teamUI.mode != "edit" || a.teamUI.draft.ID != main.ID {
		t.Fatal("last Main failure lost draft")
	}
	a.teamUI.deleteID = ""
	a.teamUI.draft.Name = "Draft retained"
	var pending []func()
	a.teamUI.work = func(fn func()) { pending = append(pending, fn) }
	tt.Frame()
	scheduleClick(t, tt, "team-form-save")
	if !a.teamUI.busy || len(pending) != 1 {
		t.Fatal("write did not enter busy state")
	}
	scheduleClick(t, tt, "team-form-save")
	if len(pending) != 1 {
		t.Fatal("double-click submitted duplicate write")
	}
	// A repository edit from another screen makes this form stale.
	s, _ := a.teamRuntime.Repository(context.Background())
	main.Name = "External edit"
	if err := s.UpdateBot(context.Background(), main.ID, main); err != nil {
		t.Fatal(err)
	}
	pending[0]()
	tt.Frame()
	if a.teamUI.busy || a.teamUI.err == "" || a.teamUI.draft.Name != "Draft retained" || a.teamUI.mode != "edit" {
		t.Fatalf("conflict discarded draft: %+v", a.teamUI)
	}
}

func TestTeamBotSearchByRoleKeepsDetailsAndEdit(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := groupTestApp(t)
		a.teamUI.tab = 0
		var bot team.Bot
		for _, b := range a.teamUI.bots {
			if b.Name == "Research" {
				bot = b
			}
		}
		a.editTeamBot(bot)
		a.teamUI.draft.RoleTitle = "Evidence Analyst"
		a.saveTeamBot()
		a.teamUI.selected = ""
		tt := foundationTester(a, 1000, 1100, a.teamView)
		tt.SetDark(dark)
		tt.Frame()
		scheduleClick(t, tt, "搜索团队 Bot")
		tt.Type("evidence analyst")
		tt.Frame()
		if _, ok := tt.Find("查看 Bot Research"); !ok {
			t.Fatal("role title search hid the matching Bot")
		}
		if _, ok := tt.Find("查看 Bot Writer"); ok {
			t.Fatal("role title search retained a nonmatching Bot")
		}
		scheduleClick(t, tt, "查看 Bot Research")
		if _, ok := tt.Find("team-edit-" + bot.ID); !ok {
			t.Fatal("role title search hid the selected Bot details")
		}
		scheduleClick(t, tt, "team-edit-"+bot.ID)
		scheduleClick(t, tt, "team-form-save")
		if !tt.Focused("team-edit-" + bot.ID) {
			t.Fatal("save did not restore focus to matching Bot")
		}
	}
}
