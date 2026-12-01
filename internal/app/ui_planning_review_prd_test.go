package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"sable/internal/planning"
	"sable/internal/review"
)

func TestPlanningListDistinguishesLoadingFailureAndEmptyFilters(t *testing.T) {
	a, q := newPlanningSQLiteApp(t)
	a.nav = "planning"
	a.planTodos.Invalidate()
	a.planTodos.EnsureScope(a.projectRoot)
	ticket, ok := a.planTodos.StartLoad(a.projectRoot)
	if !ok {
		t.Fatal("could not start task loading")
	}
	tt := ui.NewTester(a.view, 1000, 800)
	assertStatus := func(want string) {
		t.Helper()
		tt.Frame()
		if item, ok := tt.Access("任务列表状态"); !ok || item.Description != want {
			t.Fatalf("task status = %+v, want %q", item, want)
		}
	}
	assertStatus("正在加载任务…")
	a.planTodos.FinishError(ticket, "读取失败")
	assertStatus("任务加载失败，请点击刷新重试。")
	seedWorkspaceResult(t, &a.planTodos, a.projectRoot, []planning.Todo{})
	assertStatus("还没有任务，可点击“新建任务”添加。")
	a.planQuery = "不存在"
	assertStatus("暂无匹配的任务，请调整搜索或筛选条件。")
	a.planQuery = ""
	a.planErr = "之前的错误"
	a.refreshPlanning()
	if a.planErr != "" || len(q.jobs) == 0 {
		t.Fatal("retry retained a stale error or did not reload")
	}
}

func TestReviewListDistinguishesLoadingFailureAndDateFilter(t *testing.T) {
	a := newDialogTestApp()
	a.projectRoot, a.nav = t.TempDir(), "review"
	p := a.reviewFor()
	ticket, ok := p.result.StartLoad(p.root)
	if !ok {
		t.Fatal("could not start review loading")
	}
	tt := ui.NewTester(a.view, 1000, 800)
	assertStatus := func(want string) {
		t.Helper()
		tt.Frame()
		if item, ok := tt.Access("回顾列表状态"); !ok || item.Description != want {
			t.Fatalf("review status = %+v, want %q", item, want)
		}
	}
	assertStatus("正在加载会话…")
	p.result.FinishError(ticket, "读取失败")
	assertStatus("会话加载失败，请点击加载/重置重试。")
	seedWorkspaceResult(t, &p.result, p.root, reviewResult{})
	assertStatus("还没有会话记录。")
	seedWorkspaceResult(t, &p.result, p.root, reviewResult{query: review.Query{Start: time.Date(2026, 11, 1, 0, 0, 0, 0, time.Local)}})
	assertStatus("所选日期范围内没有会话，请调整日期。")
	seedWorkspaceResult(t, &p.result, p.root, reviewResult{query: review.Query{Offset: review.PageSize}, list: review.ListPage{Total: 1}})
	assertStatus("当前页没有会话，请返回上一页。")
}

func TestPlanningNarrowFiltersAndInlineTaskDetails(t *testing.T) {
	a := newDialogTestApp()
	a.nav = "planning"
	seedWorkspaceResult(t, &a.planTodos, a.projectRoot, []planning.Todo{
		{ID: "open", Title: "进行中的任务", Notes: "真实任务说明", Status: planning.TodoStatusOpen},
		{ID: "done", Title: "已完成的任务", Status: planning.TodoStatusCompleted},
	})
	tt := ui.NewTester(a.view, 680, 1200)
	tt.Frame()
	if _, ok := tt.Find("已完成的任务"); !ok {
		t.Fatal("all filter omitted completed task")
	}
	if err := tt.Click("进行中的任务"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find("planning-detail-edit"); !ok || !tt.HasText("真实任务说明") {
		t.Fatal("task details inaccessible at narrow width")
	}
	if err := tt.Click("planning-detail-edit"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.Focused("planning-edit-title") {
		t.Fatal("task editor did not focus its title")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	if a.planEdit != nil || !tt.Focused("planning-detail-edit") {
		t.Fatal("closing the task editor did not return to its entry")
	}
	if err := tt.Click("planning-detail-edit"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("planning-edit-cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if a.planEdit != nil || !tt.Focused("planning-detail-edit") {
		t.Fatal("cancelling the task editor did not return to its entry")
	}
	if err := tt.Click("设置任务截止时间 进行中的任务"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("下个月"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.planDueMonth.IsZero() {
		t.Fatal("date picker did not change month")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.planDueOpenID != "" || !tt.Focused("设置任务截止时间 进行中的任务") {
		t.Fatal("date picker Escape did not return to its trigger")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !tt.Focused("进行中的任务") || a.planSelectedTodoID != "" {
		t.Fatal("closing details did not restore task focus")
	}
	if err := tt.Click("已完成"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find("进行中的任务"); ok {
		t.Fatal("completed filter showed an unfinished task")
	}
	if _, ok := tt.Find("已完成的任务"); !ok {
		t.Fatal("completed filter omitted completed task")
	}
	if err := tt.Click("规划筛选与分组"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("今天"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.planNavOpen || !tt.Focused("规划筛选与分组") {
		t.Fatal("compact filter did not close and restore its trigger")
	}
	if err := tt.Click("规划筛选与分组"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("新建分组"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.planEdit == nil || a.planEdit.entity != "group" {
		t.Fatal("compact group creation was discarded")
	}
}

func TestReviewLoadsOnEntryAndExpandsRealEvidence(t *testing.T) {
	a := newDialogTestApp()
	a.projectRoot = t.TempDir()
	peer := &reviewFake{}
	a.reviewOverride = peer
	a.reviewLaunch = func(work func() func()) { work()() }
	a.navigate("review")
	if len(peer.lists) != 1 || !a.review.result.Current().Loaded {
		t.Fatal("review did not load on entry")
	}
	tt := ui.NewTester(a.view, 1000, 1400)
	tt.Frame()
	if err := tt.Click("查看会话 s1"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(peer.reads) != 1 || !tt.HasText("page offset 0") {
		t.Fatal("row did not display real evidence")
	}
	if err := tt.Click("review-evidence-close"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.Focused("查看会话 s1") || a.review.expanded != "" {
		t.Fatal("closing evidence did not restore row focus")
	}
}
