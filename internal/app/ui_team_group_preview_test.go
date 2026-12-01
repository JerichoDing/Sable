package app

import (
	"context"
	"testing"

	"sable/internal/team"
)

func TestGroupInlinePreviewUsesStoredMessagesAndGoal(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := groupConversationTestApp(t)
		u := &a.teamUI
		u.groupOpen, u.groupExpanded, u.tab = "", "", 1
		s, err := a.teamRuntime.Repository(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.PostGroup(context.Background(), u.teamID, u.actor, "messages", "preview-post", "真实群消息"); err != nil {
			t.Fatal(err)
		}
		createHistoryGoal(t, a, "preview-goal", false)
		tt := foundationTester(a, 1000, 1100, a.teamView)
		tt.SetDark(dark)
		tt.Frame()
		scheduleClick(t, tt, "查看群聊 Message group")
		if !tt.HasText("真实群消息") {
			t.Fatal("inline preview did not load the stored message")
		}
		scheduleClick(t, tt, "群预览 群目标")
		if !tt.HasText("Saved objective for preview-goal") {
			t.Fatal("inline preview did not load the stored goal")
		}
		scheduleClick(t, tt, "群预览 协作交接")
		if !tt.HasText("暂无协作交接。") {
			t.Fatal("empty handoff state missing")
		}
		if _, err := s.PostGroup(context.Background(), u.teamID, u.actor, "messages", "preview-post-2", "更新后的消息"); err != nil {
			t.Fatal(err)
		}
		scheduleClick(t, tt, "刷新群聊预览")
		scheduleClick(t, tt, "群预览 消息")
		if !tt.HasText("更新后的消息") {
			t.Fatal("refresh did not read the new message")
		}
		scheduleClick(t, tt, "team-group-open-messages")
		if u.groupOpen != "messages" {
			t.Fatal("full group actions became inaccessible")
		}
	}
}

func TestGroupInlinePreviewIgnoresLateOtherGroup(t *testing.T) {
	a := groupConversationTestApp(t)
	u := &a.teamUI
	u.groupOpen, u.groupExpanded, u.tab = "", "", 1
	s, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	g := u.groups[0]
	second := team.Group{Team: g.Team, ID: "second", Name: "Second group", Admin: g.Admin, Members: g.Members, Mode: "admin"}
	if err := s.CreateGroup(context.Background(), u.actor, second); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PostGroup(context.Background(), u.teamID, u.actor, second.ID, "second-post", "第二个群的消息"); err != nil {
		t.Fatal(err)
	}
	a.refreshTeam()
	var jobs []func()
	u.work = func(job func()) { jobs = append(jobs, job) }
	tt := foundationTester(a, 1000, 1100, a.teamView)
	tt.Frame()
	scheduleClick(t, tt, "查看群聊 Message group")
	scheduleClick(t, tt, "查看群聊 Second group")
	if len(jobs) != 2 {
		t.Fatalf("expected two pending reads, got %d", len(jobs))
	}
	jobs[1]()
	jobs[0]()
	tt.Frame()
	if u.groupExpanded != second.ID || u.groupPreview.group != second.ID || !tt.HasText("第二个群的消息") {
		t.Fatal("late preview replaced the selected group")
	}
}

func TestGroupInlinePreviewRefreshesAfterTeamChanges(t *testing.T) {
	a := groupConversationTestApp(t)
	u := &a.teamUI
	u.groupOpen, u.groupExpanded, u.tab = "", "", 1
	store, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	tt := foundationTester(a, 1000, 1100, a.teamView)
	tt.Frame()
	scheduleClick(t, tt, "查看群聊 Message group")
	scheduleClick(t, tt, "群预览 群目标")
	if _, err := store.PostGroup(context.Background(), u.teamID, u.actor, "messages", "updated-post", "新群消息"); err != nil {
		t.Fatal(err)
	}
	a.refreshTeamAfterRun()
	tt.Frame()
	if u.groupPreview.tab != "goal" || u.groupPreview.stale || u.groupPreview.loading {
		t.Fatal("team refresh lost the selected preview tab or did not refresh")
	}
	scheduleClick(t, tt, "群预览 消息")
	if !tt.HasText("新群消息") {
		t.Fatal("updated group content required manual refresh")
	}
}

func TestGroupInlinePreviewReloadsAfterChangeDuringRead(t *testing.T) {
	a := groupConversationTestApp(t)
	u := &a.teamUI
	u.groupOpen, u.groupExpanded, u.tab = "", "", 1
	var jobs []func()
	u.work = func(job func()) { jobs = append(jobs, job) }
	tt := foundationTester(a, 1000, 1100, a.teamView)
	tt.Frame()
	scheduleClick(t, tt, "查看群聊 Message group")
	if len(jobs) != 1 || !u.groupPreview.loading {
		t.Fatal("preview read did not start")
	}
	store, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.PostGroup(context.Background(), u.teamID, u.actor, "messages", "new-post", "后台新消息"); err != nil {
		t.Fatal(err)
	}
	a.refreshTeamAfterRun()
	if len(jobs) != 2 {
		t.Fatal("team refresh did not start")
	}
	jobs[0]()
	jobs[1]()
	tt.Frame()
	if len(jobs) != 3 || !u.groupPreview.loading {
		t.Fatalf("change during preview read did not request a new snapshot: %d", len(jobs))
	}
	jobs[2]()
	tt.Frame()
	if !tt.HasText("后台新消息") || u.groupPreview.stale || u.groupPreview.loading {
		t.Fatal("fresh preview did not reflect the background message")
	}
}

func TestGroupInlinePreviewRejectsReplacedService(t *testing.T) {
	a := groupConversationTestApp(t)
	u, service := &a.teamUI, a.teamRuntime
	defer func() { a.teamRuntime = service }()
	u.groupOpen, u.groupExpanded, u.tab = "", "", 1
	var jobs []func()
	u.work = func(job func()) { jobs = append(jobs, job) }
	tt := foundationTester(a, 1000, 1100, a.teamView)
	tt.Frame()
	scheduleClick(t, tt, "查看群聊 Message group")
	if len(jobs) != 1 {
		t.Fatal("preview read did not start")
	}
	a.teamRuntime = nil
	jobs[0]()
	tt.Frame()
	if len(jobs) != 2 || !u.groupPreview.loading {
		t.Fatal("service change did not start a fresh read")
	}
	jobs[1]()
	tt.Frame()
	if u.groupPreview.loading || u.groupPreview.err == "" {
		t.Fatal("unavailable service was not reported")
	}
	a.teamRuntime = service
	scheduleClick(t, tt, "重试群聊预览")
	if len(jobs) != 3 {
		t.Fatal("retry did not start a fresh read")
	}
	jobs[2]()
	tt.Frame()
	if u.groupPreview.loading || u.groupPreview.err != "" {
		t.Fatal("preview did not recover after service restoration")
	}
}

func TestGroupInlinePreviewFailureRetryAndNarrowLayout(t *testing.T) {
	a := groupConversationTestApp(t)
	u := &a.teamUI
	u.groupOpen, u.groupExpanded, u.tab = "", "", 1
	runtime := a.teamRuntime
	a.teamRuntime = nil
	tt := foundationTester(a, 320, 580, a.teamView)
	tt.Frame()
	scheduleClick(t, tt, "查看群聊 Message group")
	if _, ok := tt.Find("重试群聊预览"); !ok {
		t.Fatal("failed preview did not offer retry")
	}
	a.teamRuntime = runtime
	scheduleClick(t, tt, "重试群聊预览")
	if u.groupPreview.loading || u.groupPreview.err != "" || !tt.HasText("暂无群消息。") {
		t.Fatal("retry did not recover the preview")
	}
	if !tt.Focused("群预览 消息") {
		t.Fatal("retry did not restore a usable focus target")
	}
	for _, label := range []string{"群预览 消息", "群预览 群目标", "群预览 协作交接"} {
		r := foundationRect(t, tt, label)
		if r.X < 0 || r.X+r.W > 320 {
			t.Fatalf("preview tab outside narrow window: %s %+v", label, r)
		}
	}
}
