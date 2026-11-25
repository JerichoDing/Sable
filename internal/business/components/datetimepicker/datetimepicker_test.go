package datetimepicker

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestDateTimePickerPresetsAndDaySelection(t *testing.T) {
	now := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC) // Wednesday
	var picked *time.Time
	var monthChanged time.Time
	var toggledTime bool

	m := Model{
		Now:   now,
		Month: now,
	}

	tester := ui.NewTester(func(c *ui.Context) {
		View(c, Props{
			Model:         m,
			OnChange:      func(v *time.Time) { picked = v },
			OnMonthChange: func(next time.Time) { monthChanged = next },
			OnToggleTime:  func(on bool) { toggledTime = on },
		})
	}, 1024, 768)
	tester.Frame()

	if err := tester.Click("今天"); err != nil {
		t.Fatalf("%s: %v", "failed to click 今天", err)
	}
	if picked == nil || picked.Day() != 25 || picked.Hour() != 23 || picked.Minute() != 59 {
		t.Fatalf("picked today = %v, want 2026-11-25 23:59", picked)
	}

	if err := tester.Click("2026-11-28"); err != nil {
		t.Fatalf("%s: %v", "failed to click day 28", err)
	}
	if picked == nil || picked.Day() != 28 {
		t.Fatalf("picked day = %v, want 28", picked)
	}

	if err := tester.Click("无日期"); err != nil {
		t.Fatalf("%s: %v", "failed to click 无日期", err)
	}
	if picked != nil {
		t.Fatalf("expected nil after clear, got %v", picked)
	}

	if err := tester.Click("下个月"); err != nil {
		t.Fatalf("%s: %v", "failed to click next month", err)
	}
	if monthChanged.Month() != time.December {
		t.Fatalf("monthChanged = %v, want December", monthChanged)
	}

	if err := tester.Click("指定具体时间"); err != nil {
		t.Fatalf("%s: %v", "failed to toggle time switch", err)
	}
	if !toggledTime {
		t.Fatal("expected toggledTime=true")
	}
}

func TestNextMonday(t *testing.T) {
	wed := time.Date(2026, 11, 25, 14, 0, 0, 0, time.UTC)
	got := NextMonday(wed)
	if got.Weekday() != time.Monday || got.Day() != 30 || got.Hour() != 23 || got.Minute() != 59 {
		t.Fatalf("NextMonday(%v) = %v, want 2026-11-30 23:59", wed, got)
	}
}
