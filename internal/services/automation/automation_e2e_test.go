package automation

import (
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// TestE2ERunHistoryRecords（PP-05 Task 6）：服务层全链路——once 任务到期
// → runner 执行 → 历史落一条 done（含摘要）→ 任务停用；error 路径记录
// 错误。真实 spawn 会话链路需模型渠道（当前阻塞），此处覆盖调度器→
// 存储→历史的完整真实路径（无 fake transport，直接文件系统）。
func TestE2ERunHistoryRecords(t *testing.T) {
	dir := t.TempDir()
	store := &Store{path: filepath.Join(dir, "automations.json"), tasks: map[string]*Task{}}
	hist := NewHistory(filepath.Join(dir, "runs"))

	runs := map[string]int{}
	var runsMu sync.Mutex
	s := NewScheduler(store, func(tk Task) error {
		runsMu.Lock()
		runs[tk.ID]++
		runsMu.Unlock()
		if tk.Prompt == "FAIL" {
			return errBoom
		}
		return nil
	})
	s.SetHistory(hist)

	// done 路径：once 任务立即到期。
	if err := store.Upsert(Task{
		ID: "e2e-ok", Name: "成功", Prompt: "回复 OK", Sched: Once,
		At:      time.Now().Add(-time.Second).Format(time.RFC3339),
		Enabled: true, NextDue: time.Now().Add(-time.Second),
	}); err != nil {
		t.Fatal(err)
	}
	// error 路径：interval 任务（Prompt=FAIL）。
	if err := store.Upsert(Task{
		ID: "e2e-err", Name: "失败", Prompt: "FAIL", Sched: Interval, Minutes: 60,
		Enabled: true, NextDue: time.Now().Add(-time.Second),
	}); err != nil {
		t.Fatal(err)
	}

	s.tick(time.Now())

	okRuns := hist.List("e2e-ok")
	if len(okRuns) != 1 || okRuns[0].Status != "done" {
		t.Fatalf("done record: %+v", okRuns)
	}
	errRuns := hist.List("e2e-err")
	if len(errRuns) != 1 || errRuns[0].Status != "error" || errRuns[0].Error != "boom" {
		t.Fatalf("error record: %+v", errRuns)
	}
	if runs["e2e-ok"] != 1 || runs["e2e-err"] != 1 {
		t.Fatalf("runner calls: %v", runs)
	}
	// once 停用：再 tick 不跑。
	s.tick(time.Now().Add(time.Minute))
	if runs["e2e-ok"] != 1 {
		t.Fatal("once task re-ran")
	}

	// RunNow 也进历史（摘要=手动运行）。
	if err := s.RunNow("e2e-err"); err != errBoom {
		t.Fatalf("runner error not returned: %v", err)
	}
	errRuns = hist.List("e2e-err")
	if len(errRuns) != 2 || errRuns[0].Summary != "手动运行" {
		t.Fatalf("RunNow history: %+v", errRuns)
	}
}

var errBoom = &boomErr{}

type boomErr struct{}

func (*boomErr) Error() string { return "boom" }
