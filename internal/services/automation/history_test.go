package automation

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func testHistory(t *testing.T) *History {
	t.Helper()
	return NewHistory(filepath.Join(t.TempDir(), "runs"))
}

// TestHistoryAppendList 新→旧、截断保留 200。
func TestHistoryAppendList(t *testing.T) {
	h := testHistory(t)
	// 造 205 条（seq 递增）。
	for i := 0; i < 205; i++ {
		if err := h.Append(RunRecord{ID: fmtID("t1", i), TaskID: "t1", StartAt: int64(i), Status: "done"}); err != nil {
			t.Fatal(err)
		}
	}
	got := h.List("t1")
	if len(got) != 200 {
		t.Fatalf("keep 200, got %d", len(got))
	}
	// 最新在前。
	if got[0].StartAt != 204 || got[199].StartAt != 5 {
		t.Fatalf("order wrong: first=%d last=%d", got[0].StartAt, got[199].StartAt)
	}
}

func fmtID(taskID string, seq int) string { return fmt.Sprintf("%s-%06d", taskID, seq) }

// TestHistoryFinish running → done/error 整行改写。
func TestHistoryFinish(t *testing.T) {
	h := testHistory(t)
	r := RunRecord{ID: "t1-run1", TaskID: "t1", StartAt: 1, Status: "running"}
	if err := h.Append(r); err != nil {
		t.Fatal(err)
	}
	if err := h.Append(RunRecord{ID: "t1-run2", TaskID: "t1", StartAt: 2, Status: "running"}); err != nil {
		t.Fatal(err)
	}
	if err := h.Finish("t1-run1", "t1", "error", "boom", "输出前 200 字"); err != nil {
		t.Fatal(err)
	}
	got := h.List("t1")
	if len(got) != 2 {
		t.Fatalf("len: %d", len(got))
	}
	if got[1].Status != "error" || got[1].Error != "boom" || got[1].Summary != "输出前 200 字" {
		t.Fatalf("finished record: %+v", got[1])
	}
	if got[0].Status != "running" {
		t.Fatalf("untouched record changed: %+v", got[0])
	}
}

// TestHistoryCorruptLines 损坏行跳过。
func TestHistoryCorruptLines(t *testing.T) {
	h := testHistory(t)
	dir := h.dir
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "runs-t2.jsonl"), []byte("not json\n{\"id\":\"ok1\",\"taskId\":\"t2\",\"status\":\"done\"}\n{\"broken\":\n"), 0o644)
	got := h.List("t2")
	if len(got) != 1 || got[0].ID != "ok1" {
		t.Fatalf("corrupt tolerance: %+v", got)
	}
}

// TestPauseResumeRunNow 生命周期（PP-05 Task 3）。
func TestPauseResumeRunNow(t *testing.T) {
	store := testStore(t)
	task := Task{ID: "p1", Name: "暂停测试", Prompt: "x", Sched: Interval, Minutes: 60, Enabled: true, NextDue: time.Now().Add(time.Hour)}
	if err := store.Upsert(task); err != nil {
		t.Fatal(err)
	}

	// Pause：调度器跳过且不推进 NextDue。
	if err := store.Pause("p1"); err != nil {
		t.Fatal(err)
	}
	list, _ := store.Load()
	if list[0].Enabled {
		t.Fatal("pause 未停用")
	}
	dueBefore := list[0].NextDue

	// Resume：恢复按原周期续算（NextDue 若已过期则从现在续）。
	if err := store.Resume("p1"); err != nil {
		t.Fatal(err)
	}
	list, _ = store.Load()
	if !list[0].Enabled {
		t.Fatal("resume 未启用")
	}
	if list[0].NextDue.Equal(dueBefore) && dueBefore.Before(time.Now()) {
		t.Fatal("过期 NextDue 未续算")
	}

	// RunNow：立即执行一次（经 Scheduler 钩子）。
	s := NewScheduler(store, func(t Task) error { return nil })
	if err := s.RunNow("p1"); err != nil {
		t.Fatal(err)
	}
	list, _ = store.Load()
	if list[0].RunCount != 1 {
		t.Fatalf("runCount after RunNow: %d", list[0].RunCount)
	}
	if !list[0].NextDue.After(time.Now()) {
		t.Fatal("RunNow 清掉了常规触发")
	}

	// RunNow 未知任务。
	if err := s.RunNow("nope"); err == nil {
		t.Fatal("unknown task should error")
	}
}

// TestMaxRunsAutoStop 达到上限自动停用（含手动运行）。
func TestMaxRunsAutoStop(t *testing.T) {
	store := testStore(t)
	task := Task{ID: "m1", Name: "限次", Prompt: "x", Sched: Interval, Minutes: 60, Enabled: true, MaxRuns: 2, NextDue: time.Now().Add(-time.Minute)}
	store.Upsert(task)
	s := NewScheduler(store, func(t Task) error { return nil })
	now := time.Now()

	// 第一次到期运行。
	s.tick(now)
	list, _ := store.Load()
	if list[0].RunCount != 1 || !list[0].Enabled {
		t.Fatalf("after 1st: count=%d enabled=%v", list[0].RunCount, list[0].Enabled)
	}
	// 模拟第二次到期时刻（NextDue 被 tick 推进到 now+60m）。
	s.tick(now.Add(61 * time.Minute)) // → RunCount=2 达 MaxRuns 停用
	list, _ = store.Load()
	if list[0].Enabled {
		t.Fatal("maxRuns 达到未停用")
	}
	if list[0].RunCount != 2 {
		t.Fatalf("runCount: %d", list[0].RunCount)
	}
	s.tick(now.Add(3 * time.Hour)) // 已停用：不再跑
	list, _ = store.Load()
	if list[0].RunCount != 2 {
		t.Fatalf("stopped task ran again: %d", list[0].RunCount)
	}
}
