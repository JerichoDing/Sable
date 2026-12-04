package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"sable/internal/chat"
	"sable/internal/orchestration/automation"
	"sable/internal/planning"
	"sable/internal/protocol"
	"sable/internal/team"
)

func TestDesktopReviewCreateAfterCancelledEdit(t *testing.T) {
	a := scheduleTestApp(t)
	ctx := context.Background()
	original, err := a.autoStore.Upsert(ctx, automation.Task{ID: "old", Name: "Original", Prompt: "Read only", Enabled: true, Minutes: 30, Sched: automation.Interval}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	a.reloadAutoTasks()
	tt := foundationTester(a, 740, 880, a.automationSection)
	tt.Frame()
	scheduleClick(t, tt, "auto-edit-old")
	scheduleClick(t, tt, "auto-create-cancel")
	scheduleClick(t, tt, "搜索自动化任务")
	tt.Type("unmatched")
	tt.Frame()
	if _, found := tt.Find("auto-empty-new"); found {
		t.Fatal("filtered empty results invited duplicate creation")
	}
	scheduleClick(t, tt, "clear-auto-search")
	scheduleClick(t, tt, "新建定时任务")
	scheduleClick(t, tt, "auto-prompt")
	tt.Type("Independent")
	scheduleClick(t, tt, "planning-auto-create")
	list, err := a.autoStore.List(ctx, automation.ListFilter{})
	if err != nil || len(list) != 2 {
		t.Fatalf("create: %+v %v", list, err)
	}
	for _, task := range list {
		if task.ID == original.ID && (task.Prompt != original.Prompt || task.Name != original.Name || task.ConfigRevision != original.ConfigRevision) {
			t.Fatalf("modified original: %+v", task)
		}
	}
}

func TestDesktopReviewAttentionAndGrantDifferences(t *testing.T) {
	a := scheduleTestApp(t)
	root := t.TempDir()
	old := &protocol.AutomationGrant{Roots: []string{root}}
	for _, tc := range []struct {
		next  protocol.AutomationGrant
		label string
	}{{protocol.AutomationGrant{Roots: []string{root}, Shell: true}, "执行 Shell 命令（文件、网络和进程）"}, {protocol.AutomationGrant{Roots: []string{root, "/shared"}}, "目录 · /shared"}} {
		a.automationUI.filter = 0
		a.autoTasks = []automation.Task{{ID: "pending", Name: "检查报告", NeedsAttention: true, GrantStatus: automation.GrantPending, Grant: old, PendingGrant: &tc.next}}
		tt := foundationTester(a, 740, 820, a.automationSection)
		tt.Frame()
		scheduleClick(t, tt, "任务筛选：需处理")
		if !tt.HasText(tc.label) || !tt.HasText("批准并启用") || tt.HasText("目录 · "+root) {
			t.Fatalf("incorrect approval disclosure: %v", tt.Texts())
		}
	}
}

func TestDesktopReviewSettingSearchKeyboard(t *testing.T) {
	for _, tc := range []struct{ q, focus string }{{"回车", "切换 Enter 发送"}, {"提醒音量", "任务声音音量"}} {
		a := newDialogTestApp()
		a.settingsOpen = true
		a.settingsTab = "models"
		tt := ui.NewTester(a.view, 1180, 780)
		tt.Frame()
		scheduleClick(t, tt, "搜索设置")
		tt.Type(tc.q)
		tt.Frame()
		if tt.HasText("开机自启") {
			t.Fatal("unrelated setting in search results")
		}
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		tt.Frame()
		if a.settingsTab != "general" || !tt.Focused(tc.focus) {
			t.Fatalf("search %q failed to focus %s, tab=%s query=%q jump=%q", tc.q, tc.focus, a.settingsTab, a.settingsQuery, a.settingsJump)
		}
		if len(a.findSettings("slack")) != 0 || len(a.findSettings("飞书")) == 0 {
			t.Fatal("integration results do not reflect available platform")
		}
	}
}

func TestDesktopReviewFilteredBulkModelSelection(t *testing.T) {
	a := inspectionTestForm(t, false)
	a.providerDraft.apiKey = "fixture"
	a.syncProviderInspection()
	a.finishProviderInspection(a.providerInspection.epoch, "fetch", nil, protocol.InspectProviderResponse{Models: []protocol.PresetModel{{ID: "family-small"}, {ID: "family-large"}, {ID: "other"}}}, nil)
	a.providerInspection.models[2].Enabled = true
	tt := foundationTester(a, 710, 880, a.providerInspectionControls)
	tt.Frame()
	scheduleClick(t, tt, "搜索拉取模型")
	tt.Type("family")
	tt.Frame()
	for _, op := range []struct {
		label string
		on    bool
	}{{"全选", true}, {"取消选择", false}} {
		scheduleClick(t, tt, "bulk-"+op.label)
		ms := a.providerInspection.models
		if ms[0].Enabled != op.on || ms[1].Enabled != op.on || !ms[2].Enabled {
			t.Fatal("batch selection changed unrelated models")
		}
	}
}

func TestDesktopReviewOverflowFileResultAndFolderRefresh(t *testing.T) {
	root := t.TempDir()
	for i := range 10 {
		writeSearchFile(t, root, fmt.Sprintf("one/two/three/note-%02d.md", i), "sample")
	}
	a := newDialogTestApp()
	a.projectRoot = root
	a.projectRoots = []string{root}
	items := a.sidebarSuggestions("note-09.md")
	if len(items) == 0 || items[0].Title != "note-09.md" {
		t.Fatalf("exact result not first: %+v", items)
	}
	tt := ui.NewTester(a.view, 880, 680)
	tt.Frame()
	scheduleClick(t, tt, "搜索会话")
	tt.Type("note-09.md")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if filepath.Base(a.previewPath) != "note-09.md" {
		t.Fatal("Enter did not open exact file")
	}
	for _, item := range a.searchFileItems("note") {
		if strings.HasPrefix(item.ID, "more-files:") {
			item.Run()
		}
	}
	tt.Frame()
	if a.nav != "files" || a.filesQuery != "note" || len(a.filesPageSearch.matches) != 10 {
		t.Fatalf("more results: %s %q %d", a.nav, a.filesQuery, len(a.filesPageSearch.matches))
	}
	n := a.fileRoot
	for i := 0; i < 3; i++ {
		n = &n.children[0]
		a.loadFileChildren(n)
	}
	file := filepath.Join(n.path, "note-09.md")
	a.openPreview(file)
	writeSearchFile(t, root, "one/two/three/added.md", "new")
	a.refreshFileTree(a.fileRoot)
	n = a.fileRoot
	for range 3 {
		n = &n.children[0]
		if !n.loaded {
			t.Fatal("lost expanded folder")
		}
	}
	if len(n.children) != 11 || a.previewPath != file {
		t.Fatal("refresh lost position or omitted added file")
	}
	if err := os.RemoveAll(n.path); err != nil {
		t.Fatal(err)
	}
	a.refreshFileTree(a.fileRoot)
	if a.previewPath != filepath.Dir(n.path) {
		t.Fatalf("missing nearest surviving folder: %q", a.previewPath)
	}
}

func TestDesktopReviewPlanningClassificationAndDates(t *testing.T) {
	a := newDialogTestApp()
	d := &planningEditor{entity: "event", title: "Release", start: "2026-12-10 08:00", end: "2026-12-12 15:00"}
	a.openPlanningEditor(d)
	var groups []planning.Group
	var tags []planning.Tag
	for i := range 30 {
		groups = append(groups, planning.Group{ID: fmt.Sprint(i), Name: fmt.Sprintf("组 %02d", i), Kind: planning.GroupKindCalendar})
	}
	for i := range 50 {
		tags = append(tags, planning.Tag{ID: fmt.Sprint(i), Name: fmt.Sprintf("标签 %02d", i)})
	}
	a.planGroups.load(a, true, func() ([]planning.Group, error) { return groups, nil })
	a.planTags.load(a, true, func() ([]planning.Tag, error) { return tags, nil })
	tt := foundationTester(a, 740, 900, func(c *ui.Context) { a.planningEditorFields(c, d, false) })
	tt.Frame()
	scheduleClick(t, tt, "planning-edit-allday")
	if d.start != "2026-12-10" || d.end != "2026-12-12" || !tt.HasText("全天 · 2026-12-10 至 2026-12-12") {
		t.Fatal("date conversion lost the range")
	}
	if _, ok := tt.Find("planning-group-29"); ok {
		t.Fatal("collapsed editor rendered full roster")
	}
	scheduleClick(t, tt, "plan-classification")
	scheduleClick(t, tt, "筛选分组和标签")
	tt.Type("29")
	tt.Frame()
	for _, target := range []struct {
		label string
		key   ui.Key
	}{{"planning-group-29", ui.KeyEnter}, {"标签 29", ui.KeySpace}} {
		for i := 0; i < 8 && !tt.Focused(target.label); i++ {
			tt.Key(0, ui.KeyTab)
		}
		if !tt.Focused(target.label) {
			t.Fatalf("filtered option unreachable by keyboard: %s", target.label)
		}
		tt.Key(0, target.key)
		tt.Frame()
	}
	scheduleClick(t, tt, "plan-classification")
	if d.groupID != "29" || !slices.Contains(d.tagIDs, "29") || !tt.HasText("组 29 · 标签 29") {
		t.Fatalf("selection mismatch: %+v", d)
	}
}

func TestDesktopReviewHistoryFailureRetryAndOpen(t *testing.T) {
	a := scheduleTestApp(t)
	store := a.autoStore
	closed, err := automation.Open(context.Background(), filepath.Join(t.TempDir(), "closed.db"))
	if err != nil {
		t.Fatal(err)
	}
	closed.Close()
	a.autoStore = closed
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	task, err := store.Upsert(context.Background(), automation.Task{ID: "history-task", Name: "history", Prompt: "test", Minutes: 1, Sched: automation.Interval, Enabled: true}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	tt := foundationTester(a, 720, 850, func(c *ui.Context) { a.autoHistoryRow(c, task) })
	tt.Frame()
	scheduleClick(t, tt, "auto-history-"+task.ID)
	if tt.HasText("暂无运行记录") || a.autoHistory.err == "" {
		t.Fatal("store error shown as empty history")
	}
	a.autoStore = store
	scheduleClick(t, tt, "auto-history-retry")
	if !tt.HasText("暂无运行记录") || a.autoHistory.err != "" {
		t.Fatal("retry did not recover empty history")
	}
	for i, id := range []string{"first", "", "last"} {
		err := store.InsertRun(context.Background(), automation.RunRecord{ID: fmt.Sprint(i), TaskID: task.ID, SessionID: id, ProjectRoot: a.projectRoot, StartAt: int64(i+1) * 1000, Status: "done", Summary: fmt.Sprint(i)})
		if err != nil {
			t.Fatal(err)
		}
	}
	a.loadAutoHistory(task.ID)
	tt.Frame()
	if _, ok := tt.Find("查看运行会话 · " + time.Unix(2, 0).Format("01-02 15:04:05")); ok {
		t.Fatal("session action for missing session")
	}
	for _, i := range []int{2, 0} {
		a.settingsOpen = true
		scheduleClick(t, tt, "查看运行会话 · "+time.Unix(int64(i+1), 0).Format("01-02 15:04:05"))
		if a.chat.SessionID() != map[int]string{0: "first", 2: "last"}[i] || a.settingsOpen {
			t.Fatal("history opened wrong session or left modal covering it")
		}
	}
}

func TestDesktopReviewSecretRequestDraftOwnership(t *testing.T) {
	a := groupTestApp(t)
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	a.projectChats = map[string]*chat.Chat{}
	ctx := context.Background()
	store, err := a.teamRuntime.Repository(ctx)
	if err != nil {
		t.Fatal(err)
	}
	bot := a.teamUI.bots[0]
	direct, err := store.DirectContext(ctx, bot.Team, bot.ID, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SaveSecret(ctx, bot.Team, "WORKSPACE_DEPLOYMENT_CREDENTIAL_SECOND", "existing_value", "", false, []string{bot.ID}); err != nil {
		t.Fatal(err)
	}
	var requests []team.SecretRequest
	for _, suffix := range []string{"FIRST", "SECOND", "THIRD"} {
		name := "WORKSPACE_DEPLOYMENT_CREDENTIAL_" + suffix
		req, err := store.CreateSecretRequest(ctx, bot.Team, bot.ID, direct.ID, name, "配置测试")
		if err != nil {
			t.Fatal(err)
		}
		requests = append(requests, req)
	}

	a.refreshTeam()
	a.openTeamBot(bot)
	tt := ui.NewTester(a.view, 1180, 880)
	tt.Frame()
	choose := func(r team.SecretRequest) {
		t.Helper()
		if a.activeSecretRequest == r.ID {
			return
		}
		scheduleClick(t, tt, "选择待处理密钥请求")
		for i, listed := range a.teamUI.secretRequests {
			if listed.ID == r.ID {
				scheduleClick(t, tt, fmt.Sprintf("%d · %s", i+1, r.Name))
				return
			}
		}
		t.Fatalf("missing request %s, available %+v, active=%s", r.Name, a.teamUI.secretRequests, a.activeSecretRequest)
	}
	for i, r := range requests {
		choose(r)
		if a.activeSecretRequest != r.ID {
			t.Fatal("picker selected a different request")
		}
		if i == 1 && !tt.HasText("授权使用现有密钥") {
			t.Fatal("missing existing-value action")
		}
		scheduleClick(t, tt, "secret-value-"+r.ID)
		tt.Type(fmt.Sprintf("fixture-%d", i))
		tt.Frame()
	}
	choose(requests[1])
	if !tt.HasText("替换密钥并授权") {
		t.Fatal("replacement did not disclose its effect")
	}
	scheduleClick(t, tt, "secret-approve-"+requests[1].ID)
	for _, i := range []int{0, 2} {
		if a.secretDraftFor(requests[i].ID).value != fmt.Sprintf("fixture-%d", i) {
			t.Fatal("resolving one request destroyed another draft")
		}
	}
}

func TestDesktopReviewProviderCredentialAndRequestState(t *testing.T) {
	a := inspectionTestForm(t, true)
	a.modelDraft.baseURL = ""
	tt := foundationTester(a, 720, 900, a.customModelForm)
	tt.Frame()
	key, ok := tt.Access("自定义 API Key")
	if !ok || strings.Contains(key.Placeholder, "保留") || !tt.HasText("填写服务地址以检查连接") {
		t.Fatal("new connection implied a stored credential or hid missing URL")
	}
	a.channelProviders = []protocol.ModelProviderInfo{{ID: a.modelDraft.providerID, HasAPIKey: true}}
	a.modelDraft.baseURL = "https://example.test"
	tt.Frame()
	key, _ = tt.Access("自定义 API Key")
	if !strings.Contains(key.Placeholder, "替换") {
		t.Fatal("stored credential replacement not explained")
	}
	for op, label := range map[string]string{"test": "正在测试连接…", "fetch": "正在拉取模型…"} {
		a.providerInspection.busy = true
		a.providerInspection.operation = op
		tt.Frame()
		if !tt.HasText(label) {
			t.Fatal("missing request-specific progress")
		}
	}
}

func TestDesktopReviewWeekdayAndNextRunInNarrowCard(t *testing.T) {
	a := scheduleTestApp(t)
	tt := foundationTester(a, 375, 880, a.automationSection)
	tt.Frame()
	scheduleClick(t, tt, "auto-empty-new")
	scheduleClick(t, tt, "每周")
	scheduleClick(t, tt, "auto-day-of-week")
	scheduleClick(t, tt, "周六")
	scheduleClick(t, tt, "auto-day-of-week")
	scheduleClick(t, tt, "周日")
	scheduleClick(t, tt, "auto-name")
	tt.Type(strings.Repeat("周报", 20))
	scheduleClick(t, tt, "auto-at")
	tt.Type("09:30")
	scheduleClick(t, tt, "auto-prompt")
	tt.Type("整理周报")
	scheduleClick(t, tt, "planning-auto-create")
	if len(a.autoTasks) != 1 || a.autoTasks[0].DayOfWeek != 0 || a.autoTasks[0].NextDue.IsZero() {
		t.Fatalf("weekly schedule %+v error %s", a.autoTasks, autoErr)
	}
	task := a.autoTasks[0]
	due := "下次运行 " + task.NextDue.Format("2006-01-02 15:04 MST")
	foundationInside(t, foundationRect(t, tt, due), 375, 880)
	scheduleClick(t, tt, "auto-edit-"+task.ID)
	if !tt.HasText("周日") {
		t.Fatal("weekday changed on reopening")
	}
}

func TestDesktopReviewSavedAllDayRange(t *testing.T) {
	a, q := newPlanningSQLiteApp(t)
	svc, _, _ := a.planningHost()
	a.openPlanningEditor(&planningEditor{entity: "event", title: "设计评审", start: "2026-12-10 15:30", end: "2026-12-12 18:00"})
	tt := foundationTester(a, 600, 800, func(c *ui.Context) {
		a.planningEditorFields(c, a.planEdit, false)
		a.planningEditorActions(c, a.planEdit, false)
	})
	tt.Frame()
	scheduleClick(t, tt, "planning-edit-allday")
	if err := tt.Click("planning-edit-save"); err != nil {
		t.Fatal(err)
	}
	q.complete(t)()
	q.deliverBatch(t)
	events, err := svc.ListCalendarEvents(context.Background(), planning.CalendarEventFilter{WorkspaceID: a.projectRoot})
	if err != nil || len(events) != 1 || !events[0].AllDay || events[0].EndAt == nil {
		t.Fatalf("persisted events %+v, %v", events, err)
	}
	a.editPlanEvent(events[0])
	if a.planEdit.start != "2026-12-10" || a.planEdit.end != "2026-12-12" {
		t.Fatalf("stored dates %+v", a.planEdit)
	}
}
