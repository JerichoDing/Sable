package automation

import (
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	return &Store{path: filepath.Join(t.TempDir(), "automations.json"), tasks: map[string]*Task{}}
}

// TestNextDue 三种调度的下次时刻计算。
func TestNextDue(t *testing.T) {
	now := time.Date(2026, 11, 7, 10, 0, 0, 0, time.Local)

	if d := nextDue(Task{Sched: Interval, Minutes: 5}, now); !d.Equal(now.Add(5 * time.Minute)) {
		t.Fatalf("interval: %v", d)
	}
	if d := nextDue(Task{Sched: Interval, Minutes: 0}, now); !d.Equal(now.Add(time.Minute)) {
		t.Fatalf("interval floor: %v", d)
	}
	if d := nextDue(Task{Sched: Daily, At: "09:30"}, now); !d.Equal(now.Add(24 * time.Hour).Add(-30 * time.Minute)) {
		t.Fatalf("daily past: %v", d)
	}
	if d := nextDue(Task{Sched: Daily, At: "10:30"}, now); !d.Equal(now.Add(30 * time.Minute)) {
		t.Fatalf("daily future: %v", d)
	}
	if d := nextDue(Task{Sched: Once, At: "2026-11-07 10:05"}, now); !d.Equal(now.Add(5 * time.Minute)) {
		t.Fatalf("once: %v", d)
	}
}

// TestTickLifecycle 到期触发 → 结果记录 → NextDue 推进；once 触发后停用。
func TestTickLifecycle(t *testing.T) {
	store := testStore(t)
	var ran []string
	var ranMu sync.Mutex
	s := NewScheduler(store, func(t Task) error {
		ranMu.Lock()
		defer ranMu.Unlock()
		ran = append(ran, t.ID)
		return nil
	})

	now := time.Now()
	iv := Task{ID: "a1", Name: "每分钟", Prompt: "汇总", Sched: Interval, Minutes: 1, Enabled: true, NextDue: now.Add(-time.Minute)}
	if err := store.Upsert(iv); err != nil {
		t.Fatal(err)
	}
	once := Task{ID: "a2", Name: "一次", Prompt: "跑完即停", Sched: Once, At: now.Add(-time.Minute).Format(time.RFC3339), Enabled: true, NextDue: now.Add(-time.Minute)}
	if err := store.Upsert(once); err != nil {
		t.Fatal(err)
	}
	disabled := Task{ID: "a3", Name: "停用", Prompt: "x", Sched: Interval, Minutes: 1, Enabled: false, NextDue: now.Add(-time.Minute)}
	if err := store.Upsert(disabled); err != nil {
		t.Fatal(err)
	}

	s.tick(now)
	if len(ran) != 2 {
		t.Fatalf("want 2 runs, got %v", ran)
	}

	list, _ := store.Load()
	byID := map[string]Task{}
	for _, t := range list {
		byID[t.ID] = t
	}
	if byID["a1"].NextDue.Before(now) {
		t.Fatal("interval NextDue not advanced")
	}
	if byID["a2"].Enabled || !byID["a2"].RunOnce {
		t.Fatal("once task not disabled after run")
	}
	if !byID["a3"].NextDue.Before(now) {
		t.Fatal("disabled task must not advance")
	}
}

// TestRunError 记录错误并照常推进。
func TestRunError(t *testing.T) {
	store := testStore(t)
	boom := errors.New("sidecar down")
	s := NewScheduler(store, func(Task) error { return boom })
	now := time.Now()
	store.Upsert(Task{ID: "e1", Sched: Interval, Minutes: 1, Enabled: true, NextDue: now.Add(-time.Minute)})
	s.tick(now)
	list, _ := store.Load()
	if list[0].LastErr != boom.Error() || list[0].NextDue.Before(now) {
		t.Fatalf("error path: %+v", list[0])
	}
}
