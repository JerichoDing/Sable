package automation

import (
	"testing"
	"time"
)

// PP-05 Task 1：新调度形态的 nextTrigger 表驱动验证。
func TestNextTriggerExtended(t *testing.T) {
	now := time.Date(2026, 11, 10, 10, 0, 0, 0, time.Local) // 周二

	t.Run("weekly 指定周几", func(t *testing.T) {
		// 周五 09:00（本周五 = 11-13）。
		if d := nextTrigger(Task{Sched: Weekly, At: "09:00", DayOfWeek: 5}, now); !d.Equal(time.Date(2026, 11, 13, 9, 0, 0, 0, time.Local)) {
			t.Fatalf("weekly fri: %v", d)
		}
		// 周二 09:00 已过（现在 10:00）→ 下周二。
		if d := nextTrigger(Task{Sched: Weekly, At: "09:00", DayOfWeek: 2}, now); !d.Equal(time.Date(2026, 11, 17, 9, 0, 0, 0, time.Local)) {
			t.Fatalf("weekly same-day-past: %v", d)
		}
		// 周二 11:00 未到 → 今天。
		if d := nextTrigger(Task{Sched: Weekly, At: "11:00", DayOfWeek: 2}, now); !d.Equal(time.Date(2026, 11, 10, 11, 0, 0, 0, time.Local)) {
			t.Fatalf("weekly same-day-future: %v", d)
		}
	})

	t.Run("monthly 短月钳制到月末", func(t *testing.T) {
		// 11-10 起、每月 31 号 → 11 月没有 31 → 钳到 11-30。
		if d := nextTrigger(Task{Sched: Monthly, At: "09:00", DayOfMonth: 31}, now); !d.Equal(time.Date(2026, 11, 30, 9, 0, 0, 0, time.Local)) {
			t.Fatalf("monthly clamp: %v", d)
		}
		// 每月 5 号 → 下月 12-05。
		if d := nextTrigger(Task{Sched: Monthly, At: "09:00", DayOfMonth: 5}, now); !d.Equal(time.Date(2026, 12, 5, 9, 0, 0, 0, time.Local)) {
			t.Fatalf("monthly next: %v", d)
		}
	})

	t.Run("interval 活跃窗口", func(t *testing.T) {
		task := Task{Sched: Interval, Minutes: 30, ActiveStart: "09:00", ActiveEnd: "17:00"}
		// now=10:00 在窗口内 → 常规 +30m。
		if d := nextTrigger(task, now); !d.Equal(now.Add(30 * time.Minute)) {
			t.Fatalf("in-window: %v", d)
		}
		// now=16:50 → +30m=17:20 出窗 → 顺延次日 09:00。
		late := time.Date(2026, 11, 10, 16, 50, 0, 0, time.Local)
		if d := nextTrigger(task, late); !d.Equal(time.Date(2026, 11, 11, 9, 0, 0, 0, time.Local)) {
			t.Fatalf("defered to next window: %v", d)
		}
		// now=18:00（窗外）→ 次日 09:00。
		evening := time.Date(2026, 11, 10, 18, 0, 0, 0, time.Local)
		if d := nextTrigger(task, evening); !d.Equal(time.Date(2026, 11, 11, 9, 0, 0, 0, time.Local)) {
			t.Fatalf("outside window: %v", d)
		}
		// 跨午夜窗口（22:00–02:00）：now=23:00 在窗内 → +30m。
		night := Task{Sched: Interval, Minutes: 30, ActiveStart: "22:00", ActiveEnd: "02:00"}
		n := time.Date(2026, 11, 10, 23, 0, 0, 0, time.Local)
		if d := nextTrigger(night, n); !d.Equal(n.Add(30 * time.Minute)) {
			t.Fatalf("overnight in-window: %v", d)
		}
		// now=01:50 → +30m=02:20 出窗（窗尾=02:00）→ 当天 22:00。
		m2 := time.Date(2026, 11, 11, 1, 50, 0, 0, time.Local)
		if d := nextTrigger(night, m2); !d.Equal(time.Date(2026, 11, 11, 22, 0, 0, 0, time.Local)) {
			t.Fatalf("overnight defer: %v", d)
		}
	})

	t.Run("interval 周内运行日", func(t *testing.T) {
		task := Task{Sched: Interval, Minutes: 30, Weekdays: []int{1, 2, 3, 4, 5}} // 工作日
		// now=周二 10:00 → 常规推进。
		if d := nextTrigger(task, now); !d.Equal(now.Add(30 * time.Minute)) {
			t.Fatalf("weekday ok: %v", d)
		}
		// now=周六 10:00 → 顺延周一 00:00 后首个窗口起点语义 = 周一 00:00。
		sat := time.Date(2026, 11, 14, 10, 0, 0, 0, time.Local)
		d := nextTrigger(task, sat)
		if d.Weekday() != time.Monday || d.Before(time.Date(2026, 11, 16, 0, 0, 0, 0, time.Local)) {
			t.Fatalf("weekend skip: %v", d)
		}
	})

	t.Run("maxRuns 到达后 nextTrigger 零值", func(t *testing.T) {
		task := Task{Sched: Interval, Minutes: 30, MaxRuns: 3, RunCount: 3}
		if d := nextTrigger(task, now); !d.IsZero() {
			t.Fatalf("maxed task must return zero: %v", d)
		}
	})
}

// 旧格式（无新字段）解析等价全周全天。
func TestLegacyTaskCompat(t *testing.T) {
	now := time.Date(2026, 11, 10, 10, 0, 0, 0, time.Local)
	legacy := Task{Sched: Interval, Minutes: 30, Enabled: true} // 无窗口/周内/上限
	if d := nextTrigger(legacy, now); !d.Equal(now.Add(30 * time.Minute)) {
		t.Fatalf("legacy interval semantics changed: %v", d)
	}
}

func TestTaskTimeZoneSkipsGapsAndFiresOnceDuringFolds(t *testing.T) {
	zone := "America/New_York"
	loc, err := time.LoadLocation(zone)
	if err != nil {
		t.Fatal(err)
	}
	task := Task{Sched: Daily, At: "02:30", TimeZone: zone}
	before := time.Date(2026, 3, 7, 8, 0, 0, 0, time.UTC)
	want := time.Date(2026, 3, 9, 2, 30, 0, 0, loc)
	if got := NextTrigger(task, before); !got.Equal(want) {
		t.Fatalf("gap: got %v want %v", got, want)
	}
	task.At = "01:30"
	first := time.Date(2026, 11, 1, 5, 30, 0, 0, time.UTC)
	if got := NextTrigger(task, first.Add(-time.Minute)); !got.Equal(first) {
		t.Fatalf("fold first occurrence: %v", got)
	}
	if got := NextTrigger(task, first); got.In(loc).Day() != 2 {
		t.Fatalf("second occurrence scheduled: %v", got)
	}
}
