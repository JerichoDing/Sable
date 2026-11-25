package calendargrid

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestComputeLanesHandlesOverlaps(t *testing.T) {
	base := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	entries := []Entry{
		{ID: "a", Start: base, End: base.Add(2 * time.Hour)},
		{ID: "b", Start: base.Add(30 * time.Minute), End: base.Add(90 * time.Minute)},
		{ID: "c", Start: base.Add(2 * time.Hour), End: base.Add(3 * time.Hour)},
	}
	lanes := ComputeLanes(entries)
	if lanes["a"] != 0 || lanes["b"] != 1 || lanes["c"] != 0 {
		t.Fatalf("unexpected lanes: %+v", lanes)
	}
}

func TestCalendarGridWeekAndMonthInteractions(t *testing.T) {
	anchor := time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC)
	var selected Entry
	var createdStart time.Time
	var nextAnchor time.Time
	mode := ModeWeek

	tester := ui.NewTester(func(c *ui.Context) {
		View(c, Props{
			Model: Model{
				Mode:       mode,
				AnchorDate: anchor,
				Entries: []Entry{
					{ID: "e1", Title: "架构评审", Start: anchor.Add(10 * time.Hour), End: anchor.Add(11 * time.Hour), Kind: KindEvent},
				},
			},
			OnModeChange:   func(m Mode) { mode = m },
			OnNavigate:     func(next time.Time) { nextAnchor = next },
			OnSelectEntry:  func(e Entry) { selected = e },
			OnCreateAtSlot: func(s, _ time.Time) { createdStart = s },
		})
	}, 1024, 768)
	tester.Frame()

	if err := tester.Click("架构评审"); err != nil {
		t.Fatalf("%s: %v", "failed to click calendar entry", err)
	}
	if selected.ID != "e1" {
		t.Fatalf("selected.ID = %q, want e1", selected.ID)
	}

	if err := tester.Click("在 2026-11-25 新建日程"); err != nil {
		t.Fatalf("%s: %v", "failed to click create slot", err)
	}
	if createdStart.Day() != 25 {
		t.Fatalf("createdStart = %v, want day 25", createdStart)
	}

	if err := tester.Click("下一周期"); err != nil {
		t.Fatalf("%s: %v", "failed to click next period", err)
	}
	if !nextAnchor.Equal(anchor.AddDate(0, 0, 7)) {
		t.Fatalf("nextAnchor = %v, want +7d", nextAnchor)
	}

	if err := tester.Click("月视图"); err != nil {
		t.Fatalf("%s: %v", "failed to switch to month view", err)
	}
	if mode != ModeMonth {
		t.Fatalf("mode = %v, want ModeMonth", mode)
	}
}
