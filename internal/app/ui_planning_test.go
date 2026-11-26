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
	a, _ := newPlanningSQLiteApp(t)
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
	if err := tt.Click("quick-todo-save"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.planQuickOpen {
		t.Fatalf("保存后未关闭快速记录弹窗: err=%q", a.planQuickErr)
	}
	svc, _, _ := a.planningHost()
	got, err := svc.ListTodos(context.Background(), planning.TodoFilter{IncludeCompleted: true})
	if err != nil || len(got) != 1 || got[0].Title != "快捷新建任务" {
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
