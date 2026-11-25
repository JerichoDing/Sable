package todorow

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestTodoRowInteractions(t *testing.T) {
	var toggledID string
	var toggledVal bool
	var selectedID string
	var agentID string
	var deletedID string

	m := Model{
		ID:            "todo-1",
		Title:         "修复发布阻塞",
		NotePreview:   "排查超时根因",
		Priority:      PriorityHigh,
		DueLabel:      "今天 18:00",
		Overdue:       true,
		GroupName:     "研发",
		ExternalBadge: "Apple Reminders",
	}

	tester := ui.NewTester(func(c *ui.Context) {
		View(c, Props{
			Model:          m,
			OnToggle:       func(id string, done bool) { toggledID, toggledVal = id, done },
			OnSelect:       func(id string) { selectedID = id },
			OnRunWithAgent: func(id string) { agentID = id },
			OnDelete:       func(id string) { deletedID = id },
		})
	}, 1024, 768)
	tester.Frame()

	if err := tester.Click("完成任务 修复发布阻塞"); err != nil {
		t.Fatalf("%s: %v", "failed to toggle checkbox", err)
	}
	if toggledID != "todo-1" || !toggledVal {
		t.Fatalf("toggle = (%q, %v), want (todo-1, true)", toggledID, toggledVal)
	}

	if err := tester.Click("修复发布阻塞"); err != nil {
		t.Fatalf("%s: %v", "failed to select todo row", err)
	}
	if selectedID != "todo-1" {
		t.Fatalf("selectedID = %q, want todo-1", selectedID)
	}

	if err := tester.Click("用 Agent 完成 修复发布阻塞"); err != nil {
		t.Fatalf("%s: %v", "failed to click run with agent", err)
	}
	if agentID != "todo-1" {
		t.Fatalf("agentID = %q, want todo-1", agentID)
	}

	if err := tester.Click("删除任务 修复发布阻塞"); err != nil {
		t.Fatalf("%s: %v", "failed to click delete", err)
	}
	if deletedID != "todo-1" {
		t.Fatalf("deletedID = %q, want todo-1", deletedID)
	}
}
