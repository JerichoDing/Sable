package reminderlist

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestReminderListActions(t *testing.T) {
	var addedOffset = -1
	var snoozedID string
	var snoozedMins int
	var ackedID string
	var deletedID string

	m := Model{
		Items: []Item{
			{ID: "r1", Title: "站会", TimeLabel: "09:45", Status: "fired"},
		},
	}

	tester := ui.NewTester(func(c *ui.Context) {
		View(c, Props{
			Model:       m,
			OnAddPreset: func(mins int) { addedOffset = mins },
			OnSnooze:    func(id string, mins int) { snoozedID, snoozedMins = id, mins },
			OnAck:       func(id string) { ackedID = id },
			OnDelete:    func(id string) { deletedID = id },
		})
	}, 1024, 768)
	tester.Frame()

	if err := tester.Click("添加提醒 提前 15 分钟"); err != nil {
		t.Fatalf("%s: %v", "failed to add 15m preset", err)
	}
	if addedOffset != 15 {
		t.Fatalf("addedOffset = %d, want 15", addedOffset)
	}

	if err := tester.Click("推迟提醒 r1"); err != nil {
		t.Fatalf("%s: %v", "failed to snooze r1", err)
	}
	if snoozedID != "r1" || snoozedMins != 10 {
		t.Fatalf("snooze = (%q, %d), want (r1, 10)", snoozedID, snoozedMins)
	}

	if err := tester.Click("确认提醒 r1"); err != nil {
		t.Fatalf("%s: %v", "failed to ack r1", err)
	}
	if ackedID != "r1" {
		t.Fatalf("ackedID = %q, want r1", ackedID)
	}

	if err := tester.Click("删除提醒 r1"); err != nil {
		t.Fatalf("%s: %v", "failed to delete r1", err)
	}
	if deletedID != "r1" {
		t.Fatalf("deletedID = %q, want r1", deletedID)
	}
}
