package app

import (
	"testing"

	"sable/internal/orchestration/automation"
)

func resetAutoState() {
	autoDraft.sched = 0
	autoDraft.weekdays = [7]bool{}
	autoDraft.activeStart, autoDraft.activeEnd = "", ""
	autoDraft.dayOfMonth, autoDraft.dayOfWeek, autoDraft.maxRuns = 0, 0, 0
	autoDraft.name, autoDraft.prompt, autoDraft.at = "", "", ""
	autoHistoryOpen, autoHistoryCache, autoHistoryLoading = "", nil, false
	autoErr = ""
	autoRunning = map[string]bool{}
}

// TestAutoFormSegments 五段切换与专属字段显隐（PP-05 Task 4）。
func TestAutoFormSegments(t *testing.T) {
	resetAutoState()
	a := newDialogTestApp()
	// Exercise automation independently of the growing connector/skills directory.
	tt := foundationTester(a, 740, 900, a.automationSection)
	tt.Frame()

	if err := tt.Click("auto-new"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// interval 默认：窗口/运行日/限次字段在。
	if !tt.HasText("每日窗口") || !tt.HasText("运行日") || !tt.HasText("限次") {
		t.Fatal("interval 专属字段缺失")
	}
	// 切「每周」：出现星期字段。
	if err := tt.Click("每周"); err != nil {
		t.Fatalf("切每周失败：%v", err)
	}
	tt.Frame()
	if !tt.HasText("星期") {
		t.Fatal("weekly 字段缺失")
	}
	// 切「每月」：日期字段。
	if err := tt.Click("每月"); err != nil {
		t.Fatal("切每月失败")
	}
	tt.Frame()
	if _, ok := tt.Find("auto-dom"); !ok {
		t.Fatal("monthly 字段缺失")
	}
	// 回 interval：运行日 toggle 存在。
	if err := tt.Click("间隔"); err != nil {
		t.Fatal("切回间隔失败")
	}
	tt.Frame()
	if _, ok := tt.Find("auto-weekday-一"); !ok {
		t.Fatal("周内日 toggle 缺失")
	}
	if _, ok := tt.Find("auto-weekday-六"); !ok {
		t.Fatal("周内日 toggle 不全")
	}
}

// TestAutoHistoryExpand 历史按钮展开/收起（PP-05 Task 5）。
func TestAutoHistoryExpand(t *testing.T) {
	resetAutoState()
	a := newDialogTestApp()
	// Exercise automation independently of the growing connector/skills directory.
	tt := foundationTester(a, 740, 900, a.automationSection)
	tt.Frame()

	if _, ok := tt.Find("auto-history-t1"); ok {
		t.Fatal("无任务时不应有历史按钮")
	}

	// 注入任务与历史数据（直接状态注入；RPC 链路由服务层测试覆盖）。
	a.autoTasks = []automation.Task{{ID: "t1", Name: "任务", Prompt: "x", Sched: automation.Interval, Minutes: 5, Enabled: true}}
	tt.Frame()
	if err := tt.Click("auto-history-t1"); err != nil {
		t.Fatalf("历史按钮点击失败：%v", err)
	}
	tt.Frame()
	if autoHistoryOpen != "t1" {
		t.Fatal("未展开")
	}
	// autoSched 为 nil → 加载早退，空态文案渲染。
	if !tt.HasText("暂无运行记录") {
		t.Fatal("空态缺失")
	}
	// 收起。
	if err := tt.Click("auto-history-t1"); err != nil {
		t.Fatal("收起点击失败")
	}
	tt.Frame()
	if autoHistoryOpen != "" {
		t.Fatal("未收起")
	}
}
