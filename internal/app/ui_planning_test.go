package app

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	bizcomponents "sable/internal/business/components"
	"sable/internal/chat"
	"sable/internal/planning"
	"sable/internal/protocol"
	"sable/internal/theme"
)

func newPlanningSQLiteApp(t *testing.T) (*App, *memoryAsyncQueue) {
	t.Helper()
	a := newDialogTestApp()
	a.projectRoot = t.TempDir()
	a.planDBPath = filepath.Join(t.TempDir(), "planning.db")
	t.Cleanup(func() { a.closePlanningServices() })
	q := &memoryAsyncQueue{}
	a.workspaceIOLaunch = q.launch
	a.ensurePlanningContext()
	q.deliverBatch(t)
	return a, q
}

// TestPlanningNavEntry 规划导航存在且可切页。
func TestPlanningNavEntry(t *testing.T) {
	a, _ := newPlanningSQLiteApp(t)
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
	if !tt.HasText("任务清单、日历网格、提醒与系统同步") {
		t.Fatal("规划页标题缺失")
	}
}

// TestPlanningTodoListAndQuickCapture 清单页签与快速记录弹窗。
func TestPlanningTodoListAndQuickCapture(t *testing.T) {
	a, q := newPlanningSQLiteApp(t)
	past := time.Now().Add(-time.Hour).UnixMilli()
	seedWorkspaceResult(t, &a.planTodos, a.projectRoot, []planning.Todo{
		{ID: "todo-a", Title: "进行中项", Status: planning.TodoStatusOpen, DueAt: &past},
		{ID: "todo-b", Title: "已完成项", Status: planning.TodoStatusCompleted},
	})
	a.nav = "planning"
	tt := ui.NewTester(a.view, theme.WindowWidth, theme.WindowHeight)
	tt.Frame()

	if !tt.HasText("进行中项") {
		t.Fatal("进行中项缺失")
	}
	// Quick capture dialog opens via button and persists to Go SQLite planning.Service.
	if err := tt.Click("planning-quick-capture"); err != nil {
		t.Fatalf("打开快速记录失败：%v", err)
	}
	tt.Frame()
	if !a.planQuickOpen {
		t.Fatal("快速记录弹窗未打开")
	}
	if err := tt.Click("quick-todo-title"); err != nil {
		t.Fatal(err)
	}
	tt.Type("快捷新建任务")
	tt.Frame()
	if err := tt.Click("quick-todo-notes"); err != nil {
		t.Fatal(err)
	}
	tt.Type("保留任务说明")
	tt.Frame()
	if err := tt.Click("quick-todo-save"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.planningQuickDraft().save.Busy() || len(q.jobs) != 1 {
		t.Fatal("创建任务没有进入异步保存状态")
	}
	_ = tt.Click("quick-todo-save")
	tt.Frame()
	if len(q.jobs) != 1 {
		t.Fatal("重复提交了创建任务")
	}
	q.complete(t)()
	tt.Frame()
	if !tt.Focused("planning-quick-capture") {
		t.Fatal("保存后没有返回新建任务入口")
	}
	if a.planQuickOpen {
		t.Fatalf("保存后未关闭快速记录弹窗: err=%q", a.planningQuickDraft().err)
	}
	svc, _, _ := a.planningHost()
	got, err := svc.ListTodos(context.Background(), planning.TodoFilter{IncludeCompleted: true})
	if err != nil || len(got) != 1 || got[0].Title != "快捷新建任务" || got[0].Notes != "保留任务说明" {
		t.Fatalf("快捷新建任务未持久化到 planning.db: %+v err=%v", got, err)
	}
}

// TestPlanningTabs 日程/提醒/系统同步页签渲染。
func TestPlanningTabs(t *testing.T) {
	a, _ := newPlanningSQLiteApp(t)
	now := time.Now()
	seedWorkspaceResult(t, &a.planEvents, a.projectRoot, []planning.CalendarEvent{
		{ID: "ev-1", Title: "评审会", StartAt: now.Add(time.Hour).UnixMilli()},
	})
	seedWorkspaceResult(t, &a.planRems, a.projectRoot, []planning.Reminder{
		{ID: "rem-1", TargetType: planning.TargetTodo, TargetID: "todo-a", TriggerAt: now.Add(time.Minute).UnixMilli(), Status: planning.ReminderStatusPending, Origin: planning.ReminderOriginManual},
	})
	a.planCalendarAnchor = now
	a.planCalendarMode = bizcomponents.CalendarGridModeMonth
	a.nav = "planning"
	tt := ui.NewTester(a.view, theme.WindowWidth, theme.WindowHeight)
	tt.Frame()

	if err := tt.Click("日历"); err != nil {
		t.Fatalf("切日历失败：%v", err)
	}
	tt.Frame()
	if !tt.HasText("评审会") {
		t.Fatal("日程项缺失")
	}
	if err := tt.Click("提醒"); err != nil {
		t.Fatalf("切提醒失败：%v", err)
	}
	tt.Frame()
	if !tt.HasText("待触发提醒") {
		t.Fatal("提醒列表缺失")
	}
	if err := tt.Click("系统同步"); err != nil {
		t.Fatalf("切系统同步失败：%v", err)
	}
	tt.Frame()
	if a.planTab != 3 {
		t.Fatalf("planTab = %d, want 3", a.planTab)
	}
}

func TestPlanningEditorSaveAndWorkspaceSwitchFences(t *testing.T) {
	for _, mode := range []string{"direct", "managed"} {
		t.Run(mode, func(t *testing.T) {
			a, q := newPlanningSQLiteApp(t)
			svc, _, _ := a.planningHost()
			created, err := svc.CreateTodo(context.Background(), planning.CreateTodoInput{
				Title:       "初始任务",
				WorkspaceID: a.projectRoot,
			})
			if err != nil {
				t.Fatal(err)
			}
			a.editPlanTodo(created)
			a.planEdit.title = "已修改任务"
			a.planEdit.notes = "保留备注"
			a.savePlanningEditor(a.planEdit)
			q.complete(t)()
			q.deliverBatch(t)
			if a.planErr != "" || a.planEdit != nil {
				t.Fatalf("save failed: err=%q edit=%v", a.planErr, a.planEdit)
			}
			updated, err := svc.GetTodo(context.Background(), created.ID)
			if err != nil || updated.Title != "已修改任务" || updated.Notes != "保留备注" {
				t.Fatalf("todo not updated: %+v err=%v", updated, err)
			}

			// Creating a new todo through planningEditor (id == "") also persists cleanly.
			a.openPlanningEditor(&planningEditor{entity: "todo", title: "编辑器新建任务", notes: "创建备注", priority: 3})
			a.savePlanningEditor(a.planEdit)
			q.complete(t)()
			q.deliverBatch(t)
			if a.planErr != "" || a.planEdit != nil {
				t.Fatalf("create todo via editor failed: err=%q edit=%v", a.planErr, a.planEdit)
			}
			todos, err := svc.ListTodos(context.Background(), planning.TodoFilter{IncludeCompleted: true})
			if err != nil || len(todos) != 2 {
				t.Fatalf("expected 2 todos after editor create, got %+v err=%v", todos, err)
			}

			// Verify A->B->A workspace switch fences stale memory/planning/review IO.
			rootA, rootB := a.projectRoot, t.TempDir()
			if mode == "managed" {
				a.sessionManager = chat.NewManager(nil, a.newChat, nil)
				t.Cleanup(a.sessionManager.Close)
				a.chat = a.sessionManager.Open(rootA, "original", nil)
			}
			m := &memoryAsyncFake{list: protocol.ListMemoryResponse{Files: []protocol.MemoryFile{{Name: "stale.md"}}}}
			a.memoryOverride = m
			a.reviewOverride = &reviewFake{}
			a.loadMemoryList()
			oldList := q.complete(t)
			a.loadReview(a.reviewFor(), true, 0)
			oldReview := q.complete(t)

			if err := a.switchWorkspace(rootB); err != nil {
				t.Fatal(err)
			}
			q.deliverBatch(t)
			if err := a.switchWorkspace(rootA); err != nil {
				t.Fatal(err)
			}
			q.deliverBatch(t)

			m.list = protocol.ListMemoryResponse{Files: []protocol.MemoryFile{{Name: "current.md"}}}
			a.loadMemoryList()
			freshList := q.complete(t)
			currentReview := a.reviewFor()
			a.loadReview(currentReview, true, 0)
			freshReview := q.complete(t)

			oldList()
			oldReview()
			if !a.memFiles.Current().Busy || !currentReview.result.Current().Busy || currentReview.result.Current().Loaded {
				t.Fatal("A->B->A accepted stale callbacks")
			}
			freshList()
			freshReview()
			if len(a.memFiles.Current().Data) != 1 || a.memFiles.Current().Data[0].Name != "current.md" || !currentReview.result.Current().Loaded {
				t.Fatal("current owner did not receive results")
			}
		})
	}
}

func TestPlanningEditorsUseAnchoredAndOverlayForms(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a, q := newPlanningSQLiteApp(t)
		a.nav = "planning"
		tt := ui.NewTester(a.view, 1180, 900)
		tt.SetDark(dark)
		tt.Frame()
		scheduleClick(t, tt, "新建分组")
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		if a.planEdit != nil || !tt.Focused("新建分组") {
			t.Fatal("Escape did not close the group editor and restore focus")
		}
		scheduleClick(t, tt, "新建分组")
		scheduleClick(t, tt, "日历")
		tt.Frame()
		if a.planEdit != nil {
			t.Fatal("changing tabs retained an unreachable group form")
		}
		scheduleClick(t, tt, "清单")
		scheduleClick(t, tt, "新建分组")
		anchor := foundationRect(t, tt, "新建分组")
		popover := foundationRect(t, tt, "新建分组表单")
		if popover.X > anchor.X+anchor.W+20 || popover.X+popover.W < anchor.X-20 {
			t.Fatalf("group editor is not near its trigger: anchor=%+v popover=%+v", anchor, popover)
		}
		scheduleClick(t, tt, "planning-edit-title")
		tt.Type("Focus group")
		scheduleClick(t, tt, "planning-edit-save")
		q.deliverBatch(t)
		if a.planEdit != nil || a.planErr != "" {
			t.Fatalf("group save failed: %s", a.planErr)
		}
		svc, _, _ := a.planningHost()
		groups, err := svc.ListGroups(context.Background(), "")
		if err != nil || len(groups) != 1 || groups[0].Name != "Focus group" {
			t.Fatal("group not persisted", groups, err)
		}

		a.openPlanningEditor(&planningEditor{entity: "todo", title: "Task draft"})
		tt.Frame()
		drawer := foundationRect(t, tt, "规划编辑表单")
		if drawer.X+drawer.W < 1160 || drawer.X < 400 {
			t.Fatalf("task editor is not a right drawer: %+v", drawer)
		}
		scheduleClick(t, tt, "planning-edit-cancel")
		if a.planEdit != nil {
			t.Fatal("task cancel did not close drawer")
		}

		a.openPlanningEditor(&planningEditor{entity: "event", title: "Event draft"})
		tt.Frame()
		modal := foundationRect(t, tt, "规划编辑表单")
		if modal.X <= 0 || modal.X+modal.W >= 1180 {
			t.Fatalf("event editor is not centered: %+v", modal)
		}
		scheduleClick(t, tt, "planning-edit-save")
		if a.planEdit == nil || a.planErr == "" {
			t.Fatal("invalid event lost its draft")
		}
		scheduleClick(t, tt, "planning-edit-cancel")
		if a.planEdit != nil {
			t.Fatal("event cancel did not close modal")
		}
	}
}

func TestPlanningEditorsKeepIMECompositionInsideForm(t *testing.T) {
	for _, tc := range []struct{ entity, field string }{
		{"todo", "planning-edit-title"},
		{"todo", "planning-edit-notes"},
		{"todo", "planning-edit-start"},
		{"event", "planning-edit-notes"},
		{"event", "planning-edit-start"},
		{"event", "planning-edit-end"},
	} {
		t.Run(tc.entity+"/"+tc.field, func(t *testing.T) {
			a, _ := newPlanningSQLiteApp(t)
			a.nav = "planning"
			draft := &planningEditor{entity: tc.entity, title: "保留标题", notes: "保留备注", start: "2030-01-02 09:00", end: "2030-01-02 10:00"}
			a.openPlanningEditor(draft)
			tt := ui.NewTester(a.view, 1000, 800)
			tt.Frame()
			if !tt.Focused("planning-edit-title") {
				t.Fatal("opening the editor did not focus its title")
			}
			scheduleClick(t, tt, tc.field)
			tt.Compose("zhongwen", 8)
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if a.planEdit != draft || !tt.Focused(tc.field) {
				t.Fatal("Escape during composition closed the editor or lost focus")
			}
			tt.Compose("", 0)
			if draft.title != "保留标题" || draft.notes != "保留备注" || draft.start != "2030-01-02 09:00" || draft.end != "2030-01-02 10:00" {
				t.Fatalf("composition changed committed draft: %+v", draft)
			}
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if a.planEdit != nil {
				t.Fatal("Escape after composition did not close the editor")
			}
		})
	}
}

func TestQuickCapturePopoverAnchorsAndPreservesDraft(t *testing.T) {
	for _, rail := range []bool{false, true} {
		a, _ := newPlanningSQLiteApp(t)
		a.frame.rail = rail
		tt := ui.NewTester(a.view, 1180, 780)
		tt.Frame()
		tt.Key(ui.Cmd|ui.Shift, ui.KeyT)
		tt.Frame()
		if !a.planQuickOpen || a.planQuickSource != "sidebar" {
			t.Fatal("global shortcut did not open quick capture")
		}
		anchor := foundationRect(t, tt, "规划")
		popover := foundationRect(t, tt, "新建任务")
		if popover.X < anchor.X || popover.X > anchor.X+anchor.W+theme.Space5 {
			t.Fatalf("quick capture is not anchored to planning: %+v %+v", anchor, popover)
		}
		scheduleClick(t, tt, "quick-todo-title")
		tt.Type("Preserved quick task")
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		if a.planQuickOpen || a.planningQuickDraft().title != "Preserved quick task" || !tt.Focused("规划") {
			t.Fatal("Escape did not retain draft and restore focus")
		}
	}
}

func TestPlanningTodoDeleteConfirmationAndBusy(t *testing.T) {
	a, q := newPlanningSQLiteApp(t)
	svc, _, _ := a.planningHost()
	todo, err := svc.CreateTodo(context.Background(), planning.CreateTodoInput{Title: "Delete target", WorkspaceID: a.projectRoot})
	if err != nil {
		t.Fatal(err)
	}
	a.requestPlanning(true)
	q.deliverBatch(t)
	a.nav = "planning"
	tt := ui.NewTester(a.view, 1180, 780)
	tt.Frame()
	scheduleClick(t, tt, "删除任务 Delete target")
	foundationRect(t, tt, "删除任务确认")
	if _, err := svc.GetTodo(context.Background(), todo.ID); err != nil {
		t.Fatal("deleted before confirmation", err)
	}
	scheduleClick(t, tt, "取消删除任务")
	if _, err := svc.GetTodo(context.Background(), todo.ID); err != nil {
		t.Fatal("cancel deleted task", err)
	}
	scheduleClick(t, tt, "删除任务 Delete target")
	scheduleClick(t, tt, "确认删除任务")
	if !a.planRowBusy("todo", todo.ID) {
		t.Fatal("delete did not enter busy state")
	}
	a.deletePlanTodo(todo.ID)
	if len(q.jobs) != 1 {
		t.Fatal("duplicate delete was queued")
	}
	job := q.complete(t)
	job()
	q.deliverBatch(t)
	tt.Frame()
	if _, err := svc.GetTodo(context.Background(), todo.ID); err == nil {
		t.Fatal("confirmed task was not deleted")
	}
	if a.planRowBusy("todo", todo.ID) || a.planErr != "" {
		t.Fatal("delete did not settle", a.planErr)
	}
}

func TestQuickCaptureDismissedSaveFailureKeepsDraftAndShowsError(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a, q := newPlanningSQLiteApp(t)
		a.nav = "planning"
		tt := ui.NewTester(a.view, 320, 580)
		tt.SetDark(dark)
		tt.Frame()
		scheduleClick(t, tt, "planning-quick-capture")
		scheduleClick(t, tt, "quick-todo-title")
		tt.Type("保留的任务")
		scheduleClick(t, tt, "quick-todo-notes")
		tt.Type("保留的说明")
		scheduleClick(t, tt, "quick-todo-save")
		if !a.planningQuickDraft().save.Busy() || len(q.jobs) != 1 {
			t.Fatal("save did not start")
		}
		r := foundationRect(t, tt, "任务保存中")
		if r.X < 0 || r.Y < 0 || r.X+r.W > 320 || r.Y+r.H > 580 {
			t.Fatalf("pending status outside narrow window: %+v", r)
		}
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		if a.planQuickOpen {
			t.Fatal("Escape did not dismiss the pending form")
		}
		if err := a.planStore.Close(); err != nil {
			t.Fatal(err)
		}
		a.planErr = "其他规划错误"
		q.complete(t)()
		tt.Frame()
		_, errorVisible := tt.Find("新建任务错误")
		if a.planningQuickDraft().err == "" || !errorVisible || a.planningQuickDraft().title != "保留的任务" || a.planningQuickDraft().notes != "保留的说明" {
			t.Fatal("dismissed failed save hid its error or lost its draft")
		}
		scheduleClick(t, tt, "planning-quick-capture")
		if a.planningQuickDraft().title != "保留的任务" || a.planningQuickDraft().notes != "保留的说明" || !a.planQuickOpen {
			t.Fatal("reopening did not restore the failed task draft")
		}
	}
}

func TestQuickCaptureDismissedFailureIsReachableFromOtherPages(t *testing.T) {
	for _, rail := range []bool{false, true} {
		for _, dark := range []bool{false, true} {
			a, q := newPlanningSQLiteApp(t)
			a.frame.rail = rail
			tt := ui.NewTester(a.view, 1000, 700)
			tt.SetDark(dark)
			tt.Frame()
			tt.Key(ui.Cmd|ui.Shift, ui.KeyT)
			tt.Frame()
			scheduleClick(t, tt, "quick-todo-title")
			tt.Type("保留侧栏草稿")
			scheduleClick(t, tt, "quick-todo-save")
			if !a.planningQuickDraft().save.Busy() || len(q.jobs) != 1 {
				t.Fatal("save did not start")
			}
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if !rail {
				scheduleClick(t, tt, "搜索会话")
			}
			if err := a.planStore.Close(); err != nil {
				t.Fatal(err)
			}
			q.complete(t)()
			tt.Frame()
			if !rail && !tt.Focused("搜索会话") {
				t.Fatal("failed save stole focus from a newer action")
			}
			item, ok := tt.Access("任务未保存，继续编辑")
			if !ok || item.Description == "" {
				t.Fatal("dismissed error has no accessible sidebar action")
			}
			scheduleClick(t, tt, "任务未保存，继续编辑")
			if !a.planQuickOpen || a.planningQuickDraft().title != "保留侧栏草稿" || !tt.Focused("quick-todo-title") {
				t.Fatal("sidebar recovery did not reopen and focus the saved draft")
			}
			if _, ok := tt.Find("任务未保存，继续编辑"); ok {
				t.Fatal("error action remained after opening the draft")
			}
		}
	}
}

func TestQuickCaptureDraftsAndConcurrentSavesStayInWorkspace(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a, q := newPlanningSQLiteApp(t)
		rootA, rootB := a.projectRoot, t.TempDir()
		a.nav = "planning"
		tt := ui.NewTester(a.view, 1000, 750)
		tt.SetDark(dark)
		tt.Frame()
		scheduleClick(t, tt, "planning-quick-capture")
		scheduleClick(t, tt, "quick-todo-title")
		tt.Type("工作区 A 的任务")
		scheduleClick(t, tt, "quick-todo-notes")
		tt.Type("A 的说明")
		draftA := a.planningQuickDraft()
		scheduleClick(t, tt, "quick-todo-save")
		finishA := q.complete(t) // The write finished, its UI completion is delayed.
		a.projectRoot = rootB
		a.resetWorkspacePages()
		q.deliverBatch(t)
		tt.Frame()
		if a.planQuickOpen || a.planningQuickDraft() == draftA || a.planningQuickDraft().title != "" {
			t.Fatal("switch exposed the first workspace draft")
		}
		scheduleClick(t, tt, "planning-quick-capture")
		scheduleClick(t, tt, "quick-todo-title")
		tt.Type("工作区 B 的任务")
		scheduleClick(t, tt, "quick-todo-save")
		finishB := q.complete(t)
		finishA()
		tt.Frame()
		if !a.planQuickOpen || !a.planningQuickDraft().save.Busy() || a.planningQuickDraft().title != "工作区 B 的任务" || draftA.title != "" {
			t.Fatal("first completion changed the second workspace's open save")
		}
		finishB()
		tt.Frame()
		if a.planQuickOpen || a.planningQuickDraft().title != "" {
			t.Fatal("second save did not complete independently")
		}
		a.projectRoot = rootA
		a.resetWorkspacePages()
		if a.planningQuickDraft() != draftA || draftA.title != "" || draftA.save.Busy() {
			t.Fatal("successful first save revived its old draft")
		}
		svc, _, _ := a.planningHost()
		todos, err := svc.ListTodos(context.Background(), planning.TodoFilter{IncludeCompleted: true, Limit: 20})
		if err != nil {
			t.Fatal(err)
		}
		found := map[string]string{}
		for _, todo := range todos {
			found[todo.Title] = todo.WorkspaceID
		}
		if found["工作区 A 的任务"] != rootA || found["工作区 B 的任务"] != rootB {
			t.Fatalf("tasks saved in the wrong workspaces: %+v", found)
		}
	}
}

func TestQuickCaptureFailureReturnsOnlyToOriginWorkspace(t *testing.T) {
	a, q := newPlanningSQLiteApp(t)
	rootA, rootB := a.projectRoot, t.TempDir()
	a.nav = "planning"
	tt := ui.NewTester(a.view, 1000, 750)
	tt.Frame()
	scheduleClick(t, tt, "planning-quick-capture")
	scheduleClick(t, tt, "quick-todo-title")
	tt.Type("失败草稿 A")
	draftA := a.planningQuickDraft()
	scheduleClick(t, tt, "quick-todo-save")
	if err := a.planStore.Close(); err != nil {
		t.Fatal(err)
	}
	finishA := q.complete(t)
	a.projectRoot = rootB
	a.resetWorkspacePages()
	tt.Frame()
	scheduleClick(t, tt, "planning-quick-capture")
	scheduleClick(t, tt, "quick-todo-title")
	tt.Type("工作区 B 的草稿")
	finishA()
	tt.Frame()
	if a.planningQuickDraft().err != "" || a.planningQuickDraft().title != "工作区 B 的草稿" || draftA.err == "" || !a.planQuickOpen {
		t.Fatal("first workspace's failure leaked into the second")
	}
	a.projectRoot = rootA
	a.resetWorkspacePages()
	tt.Frame()
	if a.planQuickOpen || a.planningQuickDraft() != draftA || draftA.title != "失败草稿 A" || draftA.err == "" {
		t.Fatal("returning to the origin lost the failed draft")
	}
	if _, ok := tt.Find("新建任务错误"); !ok {
		t.Fatal("origin did not show its save error")
	}
}

func TestQuickCaptureUnsentDraftsFollowTheirWorkspaces(t *testing.T) {
	a, q := newPlanningSQLiteApp(t)
	rootA, rootB := a.projectRoot, t.TempDir()
	a.nav = "planning"
	tt := ui.NewTester(a.view, 1000, 750)
	tt.Frame()
	scheduleClick(t, tt, "planning-quick-capture")
	scheduleClick(t, tt, "quick-todo-title")
	tt.Type("草稿 A")
	a.projectRoot = rootB
	a.resetWorkspacePages()
	q.deliverBatch(t)
	tt.Frame()
	scheduleClick(t, tt, "planning-quick-capture")
	scheduleClick(t, tt, "quick-todo-title")
	tt.Type("草稿 B")
	a.projectRoot = rootA
	a.resetWorkspacePages()
	q.deliverBatch(t)
	tt.Frame()
	scheduleClick(t, tt, "planning-quick-capture")
	if a.planningQuickDraft().title != "草稿 A" || !tt.Focused("quick-todo-title") {
		t.Fatal("returning to A did not restore its unsent draft")
	}
	a.projectRoot = rootB
	a.resetWorkspacePages()
	q.deliverBatch(t)
	tt.Frame()
	scheduleClick(t, tt, "planning-quick-capture")
	if a.planningQuickDraft().title != "草稿 B" {
		t.Fatal("returning to B did not restore its draft")
	}
}

func TestQuickCaptureCanInspectSaveAfterReturningToWorkspace(t *testing.T) {
	a, q := newPlanningSQLiteApp(t)
	rootA, rootB := a.projectRoot, t.TempDir()
	a.nav = "planning"
	tt := ui.NewTester(a.view, 1000, 750)
	tt.Frame()
	scheduleClick(t, tt, "planning-quick-capture")
	scheduleClick(t, tt, "quick-todo-title")
	tt.Type("保存中的任务")
	scheduleClick(t, tt, "quick-todo-save")
	finish := q.complete(t)
	a.projectRoot = rootB
	a.resetWorkspacePages()
	q.deliverBatch(t)
	a.projectRoot = rootA
	a.resetWorkspacePages()
	q.deliverBatch(t)
	tt.Frame()
	scheduleClick(t, tt, "planning-quick-capture")
	if !a.planningQuickDraft().save.Busy() {
		t.Fatal("pending save was forgotten")
	}
	if _, ok := tt.Find("任务保存中"); !ok {
		t.Fatal("returning cannot inspect pending save")
	}
	finish()
	tt.Frame()
	if !a.planQuickOpen || a.planningQuickDraft().title != "" || a.planningQuickDraft().save.Busy() {
		t.Fatal("old completion closed the newly reopened form or kept a saved draft")
	}
}
