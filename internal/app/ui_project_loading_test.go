package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"sable/internal/chat"
	"sable/internal/team"
	"sable/internal/testutil"
	"sable/internal/theme"
)

func TestProtectedProjectExplainsHowToChooseAnotherFolder(t *testing.T) {
	a := groupTestApp(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.MkdirAll(filepath.Join(home, ".sable-test"), 0700); err != nil {
		t.Fatal(err)
	}
	a.projectRoot, a.projectRoots = home, []string{home}
	selected := t.TempDir()
	a.workspacePicker = func(mygo.OpenDialogOptions) ([]string, error) { return []string{selected}, nil }
	tt := ui.NewTester(func(c *ui.Context) { ui.Column(c).Fill().Children(func() { a.sidebarProjectBotSessions(c, home) }) }, 320, 580)
	tt.Frame()
	if !tt.HasText(protectedProjectMessage) {
		t.Fatal("protected project did not explain the directory restriction")
	}
	if err := tt.Click("选择其他项目文件夹"); err != nil {
		t.Fatal(err)
	}
	if a.projectRoot != selected {
		t.Fatal("recovery action did not switch to the chosen project")
	}
}

func TestProjectStatusErrorKeepsRetryCompact(t *testing.T) {
	for _, width := range []int{700, 1000} {
		a := groupTestApp(t)
		root := a.projectRoot
		a.projectRoots = []string{root}
		a.openProject(root)
		a.projectPage = projectPageState{root: root, teamID: a.teamUI.teamID, actor: a.teamUI.actor, loaded: true}
		a.projectSidebar = map[string]*projectSidebarState{root: {
			teamID: a.teamUI.teamID, actor: a.teamUI.actor, loaded: true, previewLoaded: true,
			statusErr: "归档状态暂不可用",
		}}
		tt := ui.NewTester(a.view, width, 700)
		tt.Frame()
		message := foundationRect(t, tt, "项目会话状态错误")
		button := foundationRect(t, tt, "retry-project-status")
		if button.W > theme.ComposerMenuWidth || button.X+button.W > float32(width) || message.X+message.W > button.X && message.Y < button.Y+button.H && button.Y < message.Y+message.H {
			t.Fatalf("error and retry overlap or stretch at %d: message=%+v button=%+v", width, message, button)
		}
	}
}

func TestProjectWithoutTeamOffersTeamCreation(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := teamTestApp(t)
		a.openProject(a.projectRoot)
		tt := ui.NewTester(a.view, 800, 700)
		tt.SetDark(dark)
		tt.Frame()
		if status, ok := tt.Access("项目团队状态"); !ok || status.Description != "先创建团队和 Bot，再将 Bot 引用到项目。" {
			t.Fatal("empty project did not explain why Bot actions are unavailable")
		}
		for _, label := range []string{"引用项目 Bot", "新建项目会话"} {
			item, ok := tt.Access(label)
			if !ok || !item.Disabled {
				t.Fatalf("%s is actionable without a team: %+v", label, item)
			}
		}
		if err := tt.Click("为项目创建团队"); err != nil {
			t.Fatal(err)
		}
		if a.nav != "team" || a.teamUI.mode != "provision" {
			t.Fatal("project creation action did not open the team creation form")
		}
		tt.Frame()
		scheduleClick(t, tt, "编辑团队名称")
		tt.Type("Project Team")
		scheduleClick(t, tt, "team-form-save")
		if a.teamUI.actor == "" || len(a.teamUI.bots) != 1 {
			t.Fatal("team creation did not create a usable Main Bot")
		}
		a.openProject(a.projectRoot)
		tt.Frame()
		if err := tt.Click("引用项目 Bot"); err != nil {
			t.Fatal(err)
		}
		if err := tt.Click("选择项目 Bot Main"); err != nil {
			t.Fatal(err)
		}
		if err := tt.Click("应用项目 Bot"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if len(a.projectPage.bots) != 1 || a.projectPage.bots[0].ID != a.teamUI.actor {
			t.Fatal("new team's Main Bot could not be referenced by the project")
		}
	}
}

func TestProjectTeamReadErrorCanRetry(t *testing.T) {
	a := teamTestApp(t)
	a.teamUI.loaded, a.teamUI.err = false, "团队读取失败"
	a.openProject(a.projectRoot)
	tt := ui.NewTester(a.view, 800, 700)
	tt.Frame()
	if status, ok := tt.Access("项目团队状态"); !ok || status.Description != "无法读取团队：团队读取失败" {
		t.Fatal("project hid the team load failure")
	}
	if err := tt.Click("重试读取项目团队"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.teamUI.loaded || a.teamUI.err != "" {
		t.Fatal("team load could not be retried")
	}
	if _, ok := tt.Find("为项目创建团队"); !ok {
		t.Fatal("successful retry did not reveal the empty-team action")
	}
}

func TestProjectTeamEntryPreservesExistingCreationDraft(t *testing.T) {
	a := teamTestApp(t)
	a.newTeamBot(true)
	a.teamUI.teamName = "未完成的团队"
	a.openProject(a.projectRoot)
	tt := ui.NewTester(a.view, 800, 700)
	tt.Frame()
	if !tt.HasText("返回团队草稿") {
		t.Fatal("existing team draft was not offered")
	}
	if err := tt.Click("为项目创建团队"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.nav != "team" || a.teamUI.mode != "" || !a.hasTeamDraft("bot") {
		t.Fatal("project entry replaced the existing team draft")
	}
	if err := tt.Click("team-resume-bot"); err != nil {
		t.Fatal(err)
	}
	if a.teamUI.mode != "provision" || a.teamUI.teamName != "未完成的团队" {
		t.Fatal("resuming the team draft lost its contents")
	}
}

func TestProjectTeamUnavailableClearsStaleReferencesAndRecovers(t *testing.T) {
	a := groupTestApp(t)
	root, bot := a.projectRoot, a.teamUI.bots[1]
	store, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetProjectBots(context.Background(), bot.Team, a.teamUI.actor, root, nil, []string{bot.ID}); err != nil {
		t.Fatal(err)
	}
	a.openProject(root)
	tt := ui.NewTester(a.view, 900, 700)
	tt.Frame()
	if len(a.projectPage.bots) != 1 {
		t.Fatal("fixture project was not loaded")
	}
	service := a.teamRuntime
	a.teamRuntime = nil
	defer func() { a.teamRuntime = service }()
	tt.Frame()
	status, ok := tt.Access("项目团队状态")
	if a.projectPage.loaded || len(a.projectPage.bots) != 0 || !ok || status.Description != "团队服务尚未就绪，暂时无法引用 Bot。" {
		t.Fatal("unavailable team service left stale Bot references actionable")
	}
	item, ok := tt.Access("引用项目 Bot")
	if !ok || !item.Disabled {
		t.Fatal("reference action stayed enabled while team service was unavailable")
	}
	a.teamRuntime = service
	tt.Frame()
	if !a.projectPage.loaded || len(a.projectPage.bots) != 1 || a.projectPage.bots[0].ID != bot.ID {
		t.Fatal("restored team service did not reload project references")
	}
}

func TestProjectReadRejectsReplacedTeamService(t *testing.T) {
	a := groupTestApp(t)
	root := a.projectRoot
	service := a.teamRuntime
	defer func() { a.teamRuntime = service }()
	var jobs []func()
	a.teamUI.work = func(fn func()) { jobs = append(jobs, fn) }
	a.ensureProjectPage(root)
	if len(jobs) != 1 || !a.projectPage.loading {
		t.Fatal("project read did not start")
	}
	a.teamRuntime = nil
	jobs[0]()
	if a.projectPage.loading || a.projectPage.loaded || len(a.projectPage.bots) != 0 {
		t.Fatal("result from an unavailable service became current")
	}
	a.teamRuntime = service
	a.ensureProjectPage(root)
	if len(jobs) != 2 {
		t.Fatal("restoring the service did not start a fresh read")
	}
	jobs[1]()
	if !a.projectPage.loaded || a.projectPage.loading {
		t.Fatal("fresh project read did not complete")
	}
}

func TestProjectSaveSettlesWhenTeamServiceChanges(t *testing.T) {
	a := groupTestApp(t)
	root, bot, service := a.projectRoot, a.teamUI.bots[1], a.teamRuntime
	defer func() { a.teamRuntime = service }()
	a.ensureProjectPage(root)
	if !a.projectPage.loaded {
		t.Fatal("project did not load")
	}
	var jobs []func()
	a.teamUI.work = func(fn func()) { jobs = append(jobs, fn) }
	a.projectPage.draft = map[string]bool{bot.ID: true}
	a.saveProjectBots()
	if len(jobs) != 1 || !a.projectPage.saving {
		t.Fatal("save did not start")
	}
	a.teamRuntime = nil
	jobs[0]()
	if a.projectPage.saving || a.projectPage.loaded || len(a.projectPage.bots) != 0 {
		t.Fatal("old service published into the new project view")
	}
	store, err := service.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	bots, err := store.ProjectBots(context.Background(), bot.Team, a.teamUI.actor, root)
	if err != nil || len(bots) != 1 || bots[0].ID != bot.ID {
		t.Fatalf("authorized save did not use its originating service: %+v, %v", bots, err)
	}
	a.teamRuntime = service
	a.ensureProjectPage(root)
	jobs[1]()
	if !a.projectPage.loaded || len(a.projectPage.bots) != 1 || a.projectPage.bots[0].ID != bot.ID {
		t.Fatal("restored service did not reload the saved selection")
	}
}

func TestProjectSidebarRejectsReplacedTeamService(t *testing.T) {
	a := groupTestApp(t)
	root, service := a.projectRoot, a.teamRuntime
	defer func() { a.teamRuntime = service }()
	var jobs []func()
	a.teamUI.work = func(fn func()) { jobs = append(jobs, fn) }
	state := a.ensureProjectSidebar(root)
	if state == nil || !state.loading || len(jobs) != 1 {
		t.Fatal("sidebar read did not start")
	}
	a.teamRuntime = nil
	jobs[0]()
	if a.projectSidebar[root] != nil {
		t.Fatal("sidebar retained the replaced service's result")
	}
	a.teamRuntime = service
	state = a.ensureProjectSidebar(root)
	if state == nil || !state.loading || len(jobs) != 2 {
		t.Fatal("sidebar did not request fresh data")
	}
	jobs[1]()
	if !state.loaded || state.loading {
		t.Fatal("sidebar did not recover")
	}
}

func TestProjectSessionFailureAfterNavigationIsVisible(t *testing.T) {
	for _, fromSidebar := range []bool{false, true} {
		a := groupTestApp(t)
		root, bot := a.projectRoot, a.teamUI.bots[1]
		store, err := a.teamRuntime.Repository(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if err := store.SetProjectBots(context.Background(), bot.Team, a.teamUI.actor, root, nil, []string{bot.ID}); err != nil {
			t.Fatal(err)
		}
		binding, err := store.CreateProjectContext(context.Background(), bot.Team, a.teamUI.actor, root, bot.ID)
		if err != nil {
			t.Fatal(err)
		}
		a.sessionManager = chat.NewManager(nil, a.newChat, nil)
		t.Cleanup(a.sessionManager.Close)
		a.openProject(root)
		a.ensureProjectPage(root)
		var jobs []func()
		a.teamUI.work = func(fn func()) { jobs = append(jobs, fn) }
		if fromSidebar {
			a.openSidebarProjectContext(binding, root, a.teamUI.actor, false, false)
		} else {
			a.openProjectContext(team.Context{Bot: bot.ID}, true)
		}
		if len(jobs) != 1 {
			t.Fatal("project session operation did not start")
		}
		a.navigate("planning")
		if err := a.teamRuntime.Close(); err != nil {
			t.Fatal(err)
		}
		jobs[0]()
		if !strings.Contains(a.actionError, "项目会话失败") || a.chat.ConnErr() != "" || a.nav != "planning" {
			t.Fatalf("sidebar=%v: failure was hidden, mislabeled, or stole navigation: %q", fromSidebar, a.actionError)
		}
	}
}

func TestProjectActionsDisabledDuringTeamChange(t *testing.T) {
	a := groupTestApp(t)
	root, bot := a.projectRoot, a.teamUI.bots[1]
	store, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetProjectBots(context.Background(), bot.Team, a.teamUI.actor, root, nil, []string{bot.ID}); err != nil {
		t.Fatal(err)
	}
	a.openProject(root)
	tt := ui.NewTester(a.view, 900, 700)
	tt.Frame()
	a.teamUI.busy = true
	tt.Frame()
	for _, label := range []string{"引用项目 Bot", "新建项目会话", "开始会话 " + bot.Name} {
		item, ok := tt.Access(label)
		if !ok || !item.Disabled {
			t.Fatalf("%s remained active during team change: %+v", label, item)
		}
	}
	if status, ok := tt.Access("项目团队状态"); !ok || status.Description != "正在读取团队，完成后即可使用项目 Bot。" {
		t.Fatal("team transition has no explanation")
	}
	a.teamUI.busy = false
	tt.Frame()
	if item, ok := tt.Access("引用项目 Bot"); !ok || item.Disabled {
		t.Fatal("project actions did not recover after team change")
	}
}

func TestProjectPickerKeepsDraftWhileTeamIsRefreshing(t *testing.T) {
	a := groupTestApp(t)
	a.openProject(a.projectRoot)
	tt := ui.NewTester(a.view, 900, 700)
	tt.Frame()
	if err := tt.Click("引用项目 Bot"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("选择项目 Bot Research"); err != nil {
		t.Fatal(err)
	}
	a.teamUI.busy = true
	tt.Frame()
	for _, label := range []string{"选择项目 Bot Research", "应用项目 Bot"} {
		item, ok := tt.Access(label)
		if !ok || !item.Disabled {
			t.Fatalf("%s stayed actionable during team refresh", label)
		}
	}
	a.teamUI.busy = false
	tt.Frame()
	item, ok := tt.Access("选择项目 Bot Research")
	if !ok || !item.Checked || item.Disabled {
		t.Fatal("team refresh discarded the uncommitted reference selection")
	}
}

func TestProjectSidebarReportsFailureAndRetries(t *testing.T) {
	a := groupTestApp(t)
	root := a.projectRoot
	working := a.teamRuntime
	failed := team.NewServiceWithCredentials(filepath.Join(t.TempDir(), "failed.db"), &testutil.Credentials{})
	if err := failed.Close(); err != nil {
		t.Fatal(err)
	}
	a.teamRuntime = failed
	var jobs []func()
	a.teamUI.work = func(fn func()) { jobs = append(jobs, fn) }
	tt := ui.NewTester(func(c *ui.Context) { ui.Column(c).Fill().Children(func() { a.sidebarProjectBotSessions(c, root) }) }, 320, 580)
	tt.Frame()
	if !tt.HasText("正在读取项目会话…") || len(jobs) != 1 {
		t.Fatal("loading was not shown")
	}
	jobs[0]()
	tt.Frame()
	state := a.projectSidebar[root]
	if state.loaded || state.err == "" || tt.HasText("暂无会话") {
		t.Fatal("failed read appeared as an empty project")
	}
	jobs = nil
	a.teamRuntime = working
	if err := tt.Click("重试项目会话 " + root); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !state.loading || len(jobs) != 1 {
		t.Fatal("retry did not start a new read")
	}
	jobs[0]()
	tt.Frame()
	if !state.loaded || state.err != "" || state.loading {
		t.Fatal("successful retry did not clear the error")
	}
}

func TestOpenProjectSessionUsesCachedGroupWhenStatusUnknown(t *testing.T) {
	for _, independent := range []bool{false, true} {
		a := groupTestApp(t)
		a.sessionManager = chat.NewManager(nil, a.newChat, nil)
		t.Cleanup(a.sessionManager.Close)
		store, err := a.teamRuntime.Repository(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		bot := a.teamUI.bots[1]
		root, destination := a.projectRoot, t.TempDir()
		if independent {
			destination = ""
		}
		if err := store.SetProjectBots(context.Background(), bot.Team, a.teamUI.actor, root, nil, []string{bot.ID}); err != nil {
			t.Fatal(err)
		}
		binding, err := store.CreateProjectContext(context.Background(), bot.Team, a.teamUI.actor, root, bot.ID)
		if err != nil {
			t.Fatal(err)
		}
		a.projectSidebar = map[string]*projectSidebarState{root: {teamID: bot.Team, actor: a.teamUI.actor, loaded: true,
			contexts: []team.Context{binding}, known: map[string]bool{}, groups: map[string]string{binding.ID: destination}, names: map[string]string{binding.ID: "缓存标题"}}}
		a.teamUI.work = func(fn func()) { fn() }
		a.openSidebarProjectContext(binding, root, a.teamUI.actor, false, false)
		if a.chat.TeamContextID() != binding.ID || a.chat.ActiveSessionGroup() != destination || a.chat.CurrentTitle() != "缓存标题" {
			t.Fatalf("cached context lost: group=%q title=%q", a.chat.ActiveSessionGroup(), a.chat.CurrentTitle())
		}
		if a.projectSidebar[root].known[binding.ID] {
			t.Fatal("cached group incorrectly made archive status known")
		}
		opened := ""
		a.chat.OnProjectOpen = func(path string) { opened = path }
		tt := ui.NewTester(func(c *ui.Context) { a.chat.ViewInShell(c, true) }, 800, 700)
		tt.Frame()
		if independent {
			if _, ok := tt.Find("返回所属项目 " + root); ok {
				t.Fatal("independent session linked back to its original project")
			}
		} else {
			if err := tt.Click("返回所属项目 " + destination); err != nil {
				t.Fatal(err)
			}
			if opened != destination {
				t.Fatalf("opened %q, want %q", opened, destination)
			}
		}
	}
}

func TestProjectSidebarReportsUnknownArchiveState(t *testing.T) {
	a := groupTestApp(t)
	a.projectRoots = []string{a.projectRoot}
	store, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	bot := a.teamUI.bots[1]
	if err := store.SetProjectBots(context.Background(), bot.Team, a.teamUI.actor, a.projectRoot, nil, []string{bot.ID}); err != nil {
		t.Fatal(err)
	}
	binding, err := store.CreateProjectContext(context.Background(), bot.Team, a.teamUI.actor, a.projectRoot, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	a.sidebarSessionStatus = "archived"
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { a.sidebarProjectBotSessions(c, a.projectRoot) })
	}, 320, 580)
	tt.Frame()
	if !tt.HasText("归档状态暂不可用") {
		t.Fatal("offline archive filter hid unknown status")
	}
	if _, ok := tt.Find("重试项目会话 " + a.projectRoot); !ok {
		t.Fatal("unknown archive status has no retry")
	}
	a.sidebarSessionStatus = "active"
	tt.Frame()
	if _, ok := tt.Find("项目侧栏 Bot 会话 " + binding.ID); !ok {
		t.Fatal("unknown archive state hid the existing conversation")
	}
	failed := team.NewServiceWithCredentials(filepath.Join(t.TempDir(), "failed.db"), &testutil.Credentials{})
	if err := failed.Close(); err != nil {
		t.Fatal(err)
	}
	working := a.teamRuntime
	a.teamRuntime = failed
	if err := tt.Click("重试项目会话 " + a.projectRoot); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	a.teamRuntime = working
	if _, ok := tt.Find("项目侧栏 Bot 会话 " + binding.ID); !ok || a.projectSidebar[a.projectRoot].err == "" {
		t.Fatal("failed refresh discarded an existing conversation")
	}
}

func TestProjectSidebarDisconnectInvalidatesOldStatusReads(t *testing.T) {
	a := groupTestApp(t)
	var jobs []func()
	a.teamUI.work = func(fn func()) { jobs = append(jobs, fn) }
	old := a.ensureProjectSidebar(a.projectRoot)
	if len(jobs) != 1 {
		t.Fatal("initial read did not start")
	}
	old.loaded = true
	old.contexts = []team.Context{{ID: "context", Team: a.teamUI.teamID, Name: "Research"}}
	old.known = map[string]bool{"context": true}
	old.archived = map[string]bool{"context": true}
	a.disconnectProjectSidebar()
	current := a.projectSidebar[a.projectRoot]
	if current == old || !current.loaded || len(current.contexts) != 1 || current.known["context"] || current.statusErr == "" {
		t.Fatal("disconnect discarded contexts or retained a known archive state")
	}
	jobs[0]()
	if a.projectSidebar[a.projectRoot] != current || current.known["context"] || current.statusErr == "" {
		t.Fatal("late old connection read overwrote disconnected state")
	}
}
