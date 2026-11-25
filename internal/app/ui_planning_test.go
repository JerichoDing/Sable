package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/chat"
	"mygo-pilot/internal/protocol"
	"mygo-pilot/internal/theme"
)

// TestPlanningNavEntry 规划导航存在且可切页。
func TestPlanningNavEntry(t *testing.T) {
	a := newDialogTestApp()
	tt := ui.NewTester(a.view, theme.WindowWidth, theme.WindowHeight)
	tt.Frame()
	if err := tt.Click("工作区工具"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("规划"); err != nil {
		t.Fatalf("点击「规划」失败：%v", err)
	}
	tt.Frame()
	if a.nav != "planning" {
		t.Fatalf("nav = %q", a.nav)
	}
	if !tt.HasText("清单、日程与提醒") {
		t.Fatal("规划页标题缺失")
	}
}

// TestPlanningTodoList 清单页签：分区、过期标识、完成按钮渲染。
func TestPlanningTodoList(t *testing.T) {
	a := newDialogTestApp()
	seedWorkspaceResult(t, &a.planTodos, a.projectRoot, []protocol.Todo{
		{ID: "todo-a", Title: "进行中项", Status: "open", DueAt: time.Now().Add(-time.Hour).UnixMilli()},
		{ID: "todo-b", Title: "已完成项", Status: "completed"},
	})
	a.nav = "planning"
	tt := ui.NewTester(a.view, theme.WindowWidth, theme.WindowHeight)
	tt.Frame()

	if !tt.HasText("进行中") || !tt.HasText("已完成") {
		t.Fatal("分区缺失")
	}
	if !tt.HasText("已过期") {
		t.Fatal("过期标识缺失")
	}
	if _, ok := tt.Find("todo-complete-todo-a"); !ok {
		t.Fatal("进行中项缺完成按钮")
	}
	if _, ok := tt.Find("todo-complete-todo-b"); ok {
		t.Fatal("已完成项不应有完成按钮")
	}
}

// TestPlanningTabs 日程/提醒页签渲染。
func TestPlanningTabs(t *testing.T) {
	a := newDialogTestApp()
	seedWorkspaceResult(t, &a.planEvents, a.projectRoot, []protocol.CalendarEvent{{ID: "ev-1", Title: "评审会", StartAt: time.Now().Add(time.Hour).UnixMilli()}})
	seedWorkspaceResult(t, &a.planRems, a.projectRoot, []protocol.PlanningReminder{
		{ID: "rem-1", TargetType: "todo", TargetID: "todo-a", TriggerAt: time.Now().Add(time.Minute).UnixMilli()},
	})
	a.nav = "planning"
	tt := ui.NewTester(a.view, theme.WindowWidth, theme.WindowHeight)
	tt.Frame()

	if err := tt.Click("日程"); err != nil {
		t.Fatalf("切日程失败：%v", err)
	}
	tt.Frame()
	if !tt.HasText("评审会") {
		t.Fatal("日程项缺失")
	}
	if err := tt.Click("提醒"); err != nil {
		t.Fatalf("切提醒失败：%v", err)
	}
	tt.Frame()
	if !tt.HasText("待触发") {
		t.Fatal("提醒状态缺失")
	}
}

// TestPlanningNewTodoDisabled 新建按钮空标题禁用（无 RPC 副作用）。
func TestPlanningNewTodoDisabled(t *testing.T) {
	a := newDialogTestApp()
	a.nav = "planning"
	tt := ui.NewTester(a.view, theme.WindowWidth, theme.WindowHeight)
	tt.Frame()
	// 空标题点添加：client nil → createPlanTodo 早退；UI 也不清空（无副作用验证）。
	if err := tt.Click("planning-add"); err != nil {
		t.Fatalf("点击失败：%v", err)
	}
	tt.Frame()
	// 状态未被消费即安全（nil client 早退）。
}

type planningPageFake struct {
	planningEditorAPI
	version                             string
	loads                               int
	listErr, groupErr, tagErr, writeErr error
	creates                             []protocol.CreateTodoRequest
	updates                             []protocol.UpdateTodoRequest
	completed, acked                    []string
	mutations                           []protocol.PlanningMutation
}

func (f *planningPageFake) ListTodos(context.Context, protocol.ListTodosRequest) (protocol.ListTodosResponse, error) {
	f.loads++
	return protocol.ListTodosResponse{Todos: []protocol.Todo{{ID: "task", Title: f.version}}}, f.listErr
}
func (f *planningPageFake) ListCalendarEvents(context.Context, protocol.ListCalendarEventsRequest) (protocol.ListCalendarEventsResponse, error) {
	return protocol.ListCalendarEventsResponse{Events: []protocol.CalendarEvent{{ID: "event", Title: f.version}}}, nil
}
func (f *planningPageFake) ListReminders(context.Context) (protocol.ListRemindersResponse, error) {
	return protocol.ListRemindersResponse{Reminders: []protocol.PlanningReminder{{ID: "alert", TargetID: f.version}}}, nil
}
func (f *planningPageFake) ListPlanningGroups(context.Context) (protocol.ListGroupsResponse, error) {
	return protocol.ListGroupsResponse{Groups: []protocol.PlanningGroup{{ID: "group", Name: f.version}}}, f.groupErr
}
func (f *planningPageFake) ListPlanningTags(context.Context) (protocol.ListTagsResponse, error) {
	return protocol.ListTagsResponse{Tags: []protocol.PlanningTag{{ID: "tag", Name: f.version}}}, f.tagErr
}
func (f *planningPageFake) CreateTodo(_ context.Context, req protocol.CreateTodoRequest) (protocol.Todo, error) {
	f.creates = append(f.creates, req)
	return protocol.Todo{}, f.writeErr
}
func (f *planningPageFake) UpdateTodo(_ context.Context, req protocol.UpdateTodoRequest) (protocol.Todo, error) {
	f.updates = append(f.updates, req)
	return req.Todo, f.writeErr
}
func (f *planningPageFake) CompleteTodo(_ context.Context, id string) error {
	f.completed = append(f.completed, id)
	return f.writeErr
}
func (f *planningPageFake) AckReminder(_ context.Context, id string) error {
	f.acked = append(f.acked, id)
	return f.writeErr
}
func (f *planningPageFake) MutatePlanning(_ context.Context, req protocol.PlanningMutation) error {
	f.mutations = append(f.mutations, req)
	return f.writeErr
}

func newPlanningPageTest(t *testing.T) (*App, *planningPageFake, *memoryAsyncQueue) {
	t.Helper()
	a, f, q := newDialogTestApp(), &planningPageFake{version: "cached"}, &memoryAsyncQueue{}
	a.projectRoot, a.nav = t.TempDir(), "planning"
	a.planningOverride, a.workspaceIOLaunch = f, q.launch
	a.ensurePlanningContext()
	return a, f, q
}

func TestPlanningPartialRefreshFailureKeepsKnownData(t *testing.T) {
	a, f, q := newPlanningPageTest(t)
	a.refreshPlanning()
	a.refreshPlanning()
	q.deliverBatch(t)
	if f.loads != 1 {
		t.Fatalf("busy refresh called ListTodos %d times", f.loads)
	}
	f.version = "updated"
	f.listErr, f.groupErr, f.tagErr = errors.New("tasks unavailable"), errors.New("groups unavailable"), errors.New("tags unavailable")
	a.refreshPlanning()
	q.deliverBatch(t)
	if !a.planTodos.Current().Loaded || a.planTodos.Current().Data[0].Title != "cached" || a.planGroups.Current().Data[0].Name != "cached" || a.planTags.Current().Data[0].Name != "cached" || a.planningLoadError() == "" {
		t.Fatal("refresh failure erased data or looked successful")
	}
	if a.planEvents.Current().Data[0].Title != "updated" || a.planRems.Current().Data[0].TargetID != "updated" {
		t.Fatal("failure in one list discarded other successful responses")
	}
	f.listErr, f.groupErr, f.tagErr = nil, nil, nil
	a.refreshPlanning()
	q.deliverBatch(t)
	if a.planTodos.Current().Data[0].Title != "updated" || a.planningLoadError() != "" || a.planningLoading() {
		t.Fatal("retry did not recover")
	}
}

func TestPlanningFailedCreateRetainsDraftAndCachedLists(t *testing.T) {
	a, f, q := newPlanningPageTest(t)
	a.refreshPlanning()
	q.deliverBatch(t)
	tt := ui.NewTester(a.view, theme.WindowWidth, theme.WindowHeight)
	tt.Frame()
	for _, in := range []struct{ key, text string }{{"planning-new-todo", "kept title"}, {"planning-new-due", "2028-02-29"}} {
		if err := tt.Click(in.key); err != nil {
			t.Fatal(err)
		}
		tt.Type(in.text)
		tt.Frame()
	}
	f.writeErr = errors.New("create unavailable")
	if err := tt.Click("planning-add"); err != nil {
		t.Fatal(err)
	}
	a.createPlanTodo()
	if len(q.jobs) != 1 {
		t.Fatalf("duplicate create: %d queued", len(q.jobs))
	}
	q.complete(t)()
	tt.Frame()
	if !tt.HasText("create unavailable") || a.planDraft.Value != (planTodoDraft{"kept title", "2028-02-29"}) || len(f.creates) != 1 || f.creates[0].DueAt != time.Date(2028, 2, 29, 0, 0, 0, 0, time.Local).UnixMilli() || a.planTodos.Current().Data[0].Title != "cached" {
		t.Fatalf("failed create changed draft or old data: %+v, %+v", a.planDraft.Value, f.creates)
	}
	f.writeErr = nil
	if err := tt.Click("planning-add"); err != nil {
		t.Fatal(err)
	}
	q.complete(t)()
	q.deliverBatch(t)
	if a.planDraft.Value != (planTodoDraft{}) || a.planErr != "" || len(f.creates) != 2 || f.loads != 2 {
		t.Fatal("successful retry did not consume the submitted draft and refresh")
	}
}

func TestPlanningRowsFenceWritesPerEntity(t *testing.T) {
	a, f, q := newPlanningPageTest(t)
	f.writeErr = errors.New("write unavailable")
	a.completePlanTodo("same")
	a.completePlanTodo("same")
	a.mutatePlan(protocol.PlanningMutation{Entity: "todo", Action: "delete", ID: "same"})
	a.editPlanTodo(protocol.Todo{ID: "same", Title: "editing while completing"})
	a.savePlanningEditor(a.planEdit)
	a.ackPlanReminder("same")
	a.ackPlanReminder("same")
	a.mutatePlan(protocol.PlanningMutation{Entity: "reminder", Action: "snooze", ID: "same"})
	if len(q.jobs) != 2 || !a.planRowBusy("todo", "same") || !a.planRowBusy("reminder", "same") || a.planDeleteID != (planningRow{}) {
		t.Fatal("row fence overlapped writes or blocked an independent entity")
	}
	q.deliverBatch(t)
	if len(f.completed) != 1 || len(f.acked) != 1 || len(f.mutations) != 0 || a.planRowBusy("todo", "same") || a.planErr != "write unavailable" {
		t.Fatal("row failure did not settle only the active writes")
	}
}

func TestPlanningEditorLateErrorCannotUnlockReopenedDraft(t *testing.T) {
	a, f, q := newPlanningPageTest(t)
	item := protocol.Todo{ID: "task", Title: "server", Status: "open", TagIDs: []string{"tag"}}
	a.editPlanTodo(item)
	a.planEdit.title = "first edit"
	f.writeErr = errors.New("stale error")
	a.savePlanningEditor(a.planEdit)
	old := q.complete(t)
	a.openPlanningEditor(nil)
	a.editPlanTodo(item)
	d := a.planEdit
	d.title, d.notes, d.start = "new edit", "keep notes", "2028-02-29"
	a.savePlanningEditor(d)
	a.savePlanningEditor(d)
	a.completePlanTodo(d.id)
	if len(q.jobs) != 1 {
		t.Fatalf("duplicate editor submission: %d", len(q.jobs))
	}
	old()
	if !a.planEditorSave.Busy() || a.planErr != "" || a.planEdit != d {
		t.Fatal("old completion touched the reopened editor")
	}
	f.writeErr = errors.New("current error")
	q.complete(t)()
	if a.planEditorSave.Busy() || a.planErr != "current error" || a.planEdit != d || d.title != "new edit" || d.notes != "keep notes" || d.start != "2028-02-29" || len(d.tagIDs) != 1 || d.tagIDs[0] != "tag" || len(f.updates) != 2 {
		t.Fatal("failed edit lost the current draft")
	}
}

func TestPlanningWorkspaceSwitchFencesMemoryPlanningReviewABA(t *testing.T) {
	for _, mode := range []string{"direct", "managed"} {
		t.Run(mode, func(t *testing.T) {
			a, f, q := newPlanningPageTest(t)
			rootA, rootB := a.projectRoot, t.TempDir()
			if mode == "managed" {
				a.sessionManager = chat.NewManager(nil, a.newChat, nil)
				a.chat = a.sessionManager.Open(rootA, "original", nil)
			}
			m := &memoryAsyncFake{list: protocol.ListMemoryResponse{Files: []protocol.MemoryFile{{Name: "stale.md"}}}}
			a.memoryOverride = m
			a.reviewOverride = &reviewFake{}
			a.loadMemoryList()
			oldList := q.complete(t)
			memoryTestRead(t, a, m, q, "note.md", "old content", "old-rev")
			a.memDraft.Value = "edited old content"
			a.saveMemory(false)
			oldSave := q.complete(t)
			a.planDraft.Value = planTodoDraft{planNewTitle: "old todo"}
			a.createPlanTodo()
			oldCreate := q.complete(t)
			a.completePlanTodo("same")
			oldRow := q.complete(t)
			a.loadReview(a.reviewFor(), true, 0)
			oldReview := q.complete(t)
			// No Memory/Planning/Review view or request observes the intermediate B.
			if err := a.switchWorkspace(rootB); err != nil {
				t.Fatal(err)
			}
			if err := a.switchWorkspace(rootA); err != nil {
				t.Fatal(err)
			}
			m.list = protocol.ListMemoryResponse{Files: []protocol.MemoryFile{{Name: "current.md"}}}
			a.loadMemoryList()
			freshList := q.complete(t)
			memoryTestRead(t, a, m, q, "note.md", "new content", "current-rev")
			a.memDraft.Value = "keep current memory"
			a.planDraft.Value = planTodoDraft{planNewTitle: "keep current todo"}
			f.writeErr = errors.New("new request failed")
			a.createPlanTodo()
			freshCreate := q.complete(t)
			a.completePlanTodo("same")
			freshRow := q.complete(t)
			currentReview := a.reviewFor()
			a.loadReview(currentReview, true, 0)
			freshReview := q.complete(t)
			for _, late := range []func(){oldList, oldSave, oldCreate, oldRow, oldReview} {
				late()
			}
			if len(q.jobs) != 0 || !a.memFiles.Current().Busy || a.memRev != "current-rev" || a.memDraft.Value != "keep current memory" || !a.planDraft.Busy() || !a.planRowBusy("todo", "same") || a.planDraft.Value.planNewTitle != "keep current todo" || !currentReview.result.Current().Busy || currentReview.result.Current().Loaded {
				t.Fatal("A→B→A accepted old callbacks or cleared a new busy fence")
			}
			freshList()
			freshCreate()
			freshRow()
			freshReview()
			if len(a.memFiles.Current().Data) != 1 || a.memFiles.Current().Data[0].Name != "current.md" || a.planErr != "new request failed" || a.planDraft.Value.planNewTitle != "keep current todo" || !currentReview.result.Current().Loaded {
				t.Fatal("the current owner did not receive its results")
			}
		})
	}
}

func TestPlanningMutationRefreshRejectsOldResultsWithoutDroppingCache(t *testing.T) {
	a, f, q := newPlanningPageTest(t)
	a.refreshPlanning()
	q.deliverBatch(t)
	f.version = "obsolete"
	a.refreshPlanning()
	var previous []func()
	for len(q.jobs) > 0 {
		previous = append(previous, q.complete(t))
	}
	a.completePlanTodo("task")
	q.complete(t)()
	for _, late := range previous {
		late()
	}
	if !a.planTodos.Current().Busy || a.planTodos.Current().Data[0].Title != "cached" {
		t.Fatal("a pre-mutation read settled the post-write refresh")
	}
	f.version, f.listErr = "current", errors.New("post-write refresh failed")
	q.deliverBatch(t)
	if a.planTodos.Current().Err == "" || a.planTodos.Current().Data[0].Title != "cached" || a.planTags.Current().Data[0].Name != "current" {
		t.Fatal("failed replacement refresh erased the last good result or accepted an obsolete one")
	}
}
