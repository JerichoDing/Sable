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

	"sable/internal/orchestration/automation"
)

func scheduleTestApp(t *testing.T) *App {
	t.Helper()
	resetAutoState()
	autoDraft = automationDraft{minutes: 60, dayOfMonth: 1}
	t.Cleanup(resetAutoState)
	t.Setenv("HOME", t.TempDir())
	a := newDialogTestApp()
	a.projectRoot = t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "automation.db")
	st, err := automation.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	a.autoStore = st
	return a
}
func scheduleClick(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
}
func TestAutomationCreateCancelAndValidation(t *testing.T) {
	a := scheduleTestApp(t)
	tt := foundationTester(a, 740, 820, a.automationSection)
	tt.Frame()
	if _, ok := tt.Find("auto-prompt"); ok {
		t.Fatal("creation form displayed before opening")
	}
	scheduleClick(t, tt, "新建定时任务")
	scheduleClick(t, tt, "auto-name")
	tt.Type("Morning")
	scheduleClick(t, tt, "auto-prompt")
	tt.Type("Summarize changes\nInclude links")
	scheduleClick(t, tt, "auto-window-start")
	tt.Type("09:00")
	scheduleClick(t, tt, "planning-auto-create")
	list, err := a.autoStore.List(context.Background(), automation.ListFilter{})
	if err != nil || len(list) != 0 || autoErr == "" || !a.automationUI.creating {
		t.Fatalf("incomplete window saved or not reported: %v %s", err, autoErr)
	}
	if autoDraft.name != "Morning" || autoDraft.prompt == "" {
		t.Fatal("validation lost draft")
	}
	scheduleClick(t, tt, "auto-create-cancel")
	if a.automationUI.creating {
		t.Fatal("cancel did not return to list")
	}
	scheduleClick(t, tt, "新建定时任务")
	if autoDraft.name != "Morning" {
		t.Fatal("cancel lost unsaved draft")
	}
	scheduleClick(t, tt, "auto-window-end")
	tt.Type("17:00")
	scheduleClick(t, tt, "planning-auto-create")
	list, err = a.autoStore.List(context.Background(), automation.ListFilter{})
	if err != nil || len(list) != 1 || list[0].ActiveStart != "09:00" || list[0].ActiveEnd != "17:00" {
		t.Fatalf("valid task not saved: %+v %v", list, err)
	}
	if a.automationUI.creating || autoDraft.prompt != "" || autoErr != "" {
		t.Fatal("success did not close/reset form")
	}
	if _, ok := tt.Find("auto-history-" + list[0].ID); !ok {
		t.Fatal("created task missing from list")
	}
}

func TestAutomationFiltersAndDeleteConfirmation(t *testing.T) {
	a := scheduleTestApp(t)
	for _, task := range []automation.Task{
		{ID: "active", Name: "Active", Prompt: "morning brief", Sched: automation.Interval, Minutes: 60, Enabled: true},
		{ID: "paused", Name: "Paused", Prompt: "report", Sched: automation.Interval, Minutes: 60},
		{ID: "finished", Name: "Finished", Prompt: "run once", Sched: automation.Once, At: "2026-11-01 09:00", RunOnce: true},
	} {
		if _, err := a.autoStore.Upsert(context.Background(), task, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	a.reloadAutoTasks()
	tt := foundationTester(a, 740, 820, a.automationSection)
	tt.Frame()
	for _, step := range []struct{ filter, id string }{{"已开启", "active"}, {"已暂停", "paused"}, {"已结束", "finished"}} {
		scheduleClick(t, tt, "任务筛选："+step.filter)
		for _, id := range []string{"active", "paused", "finished"} {
			_, ok := tt.Find("auto-history-" + id)
			if ok != (id == step.id) {
				t.Fatalf("filter %s task %s visible=%v", step.filter, id, ok)
			}
		}
	}
	scheduleClick(t, tt, "任务筛选：全部")
	scheduleClick(t, tt, "搜索自动化任务")
	tt.Type("MORNING")
	if _, ok := tt.Find("auto-history-active"); !ok {
		t.Fatal("search did not match prompt case-insensitively")
	}
	if _, ok := tt.Find("auto-history-paused"); ok {
		t.Fatal("search left unmatched task")
	}
	scheduleClick(t, tt, "auto-details-active")
	if a.automationUI.expandedID != "active" {
		t.Fatal("task details did not expand")
	}
	scheduleClick(t, tt, "auto-details-active")
	if a.automationUI.expandedID != "" {
		t.Fatal("task details did not collapse")
	}
	scheduleClick(t, tt, "auto-delete-active")
	list, _ := a.autoStore.List(context.Background(), automation.ListFilter{})
	if len(list) != 3 {
		t.Fatal("first click deleted task")
	}
	scheduleClick(t, tt, "auto-delete-cancel-active")
	if a.automationUI.deleteID != "" {
		t.Fatal("cancel did not disarm delete")
	}
	scheduleClick(t, tt, "auto-delete-active")
	scheduleClick(t, tt, "auto-delete-active")
	list, _ = a.autoStore.List(context.Background(), automation.ListFilter{})
	if len(list) != 2 {
		t.Fatal("confirmed deletion not persisted")
	}
}

func TestAutomationPauseResumeAndFailedCreate(t *testing.T) {
	a := scheduleTestApp(t)
	task := automation.Task{ID: "task", Name: "Task", Prompt: "check status", Sched: automation.Interval, Minutes: 30, Enabled: true}
	if _, err := a.autoStore.Upsert(context.Background(), task, time.Now()); err != nil {
		t.Fatal(err)
	}
	a.reloadAutoTasks()
	tt := foundationTester(a, 740, 820, a.automationSection)
	scheduleClick(t, tt, "auto-toggle-task")
	scheduleClick(t, tt, "任务筛选：已暂停")
	scheduleClick(t, tt, "auto-toggle-task")
	list, _ := a.autoStore.List(context.Background(), automation.ListFilter{})
	if len(list) != 1 || !list[0].Enabled {
		t.Fatal("resume did not persist")
	}
	scheduleClick(t, tt, "新建定时任务")
	scheduleClick(t, tt, "auto-prompt")
	tt.Type("Keep this draft")
	if err := a.autoStore.Close(); err != nil {
		t.Fatal(err)
	}
	scheduleClick(t, tt, "planning-auto-create")
	if !a.automationUI.creating || autoDraft.prompt != "Keep this draft" || autoErr == "" {
		t.Fatal("failed save lost draft or returned to list")
	}
}

func TestAutomationLayoutAtNarrowWidth(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := scheduleTestApp(t)
		a.settingsOpen, a.settingsTab = true, "schedules"
		a.autoTasks = []automation.Task{{ID: "long", Name: "很长的任务名称仍然需要保留操作按钮并能查看运行结果", Sched: automation.Interval, Minutes: 60, Enabled: true}}
		tt := ui.NewTester(a.view, 880, 580)
		tt.SetDark(dark)
		tt.Frame()
		scheduleClick(t, tt, "auto-delete-long")
		panel := foundationRect(t, tt, "设置面板")
		for _, label := range []string{"auto-run-now-long", "auto-delete-long", "auto-delete-cancel-long"} {
			r := foundationRect(t, tt, label)
			if r.W < 40 || r.X+r.W > panel.X+panel.W {
				t.Fatalf("action clipped: %s %+v", label, r)
			}
		}
		if dir := os.Getenv("AUTOMATION_AUDIT_DIR"); dir != "" {
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			writeBotIdentityPNG(t, filepath.Join(dir, fmt.Sprintf("tasks-%v.png", dark)), tt.Image())
			scheduleClick(t, tt, "新建定时任务")
			writeBotIdentityPNG(t, filepath.Join(dir, fmt.Sprintf("task-form-%v.png", dark)), tt.Image())
		}
	}
}

func TestNarrowAutomationGrantFieldsPreserveLogicalLines(t *testing.T) {
	a := newDialogTestApp()
	root := t.TempDir()
	roots := []string{filepath.Join(root, strings.Repeat("project-", 12)), filepath.Join(root, "资料")}
	names := []string{strings.Repeat("namespace_", 12) + "lookup", "team.list"}
	draft := automationDraft{advanced: true, minutes: 5}
	tt := foundationTester(a, 380, 760, func(c *ui.Context) {
		a.settingsListSection(c, "任务设置", func() { a.automationGrantFields(c, &draft, false) })
	})
	for _, field := range []struct {
		label   string
		entries []string
	}{{"auto-grant-roots", roots}, {"auto-grant-mcp", names}} {
		scheduleClick(t, tt, field.label)
		value := strings.Join(field.entries, "\n")
		tt.Type(value)
		tt.Frame()
		tt.Command("selectAll")
		tt.Command("copy")
		if got := tt.Clipboard(); got != value {
			t.Fatalf("%s copied %q, want %q; rect=%v draft=%q", field.label, got, value, foundationRect(t, tt, field.label), draft.roots)
		}
	}
	task, err := automationTaskFromDraft(draft, root)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(task.Grant.Roots, append([]string{root}, roots...)) || !slices.Equal(task.Grant.MCPTools, names) {
		t.Fatalf("grant entries changed after editing: roots=%q tools=%q", task.Grant.Roots, task.Grant.MCPTools)
	}
}
