package app

import (
	"context"
	"slices"
	"testing"
	"time"

	"sable/internal/chat"
	"sable/internal/orchestration/automation"
	"sable/internal/team"
	"sable/internal/theme"
)

func TestAutomationReturnPreservesSplitOrigin(t *testing.T) {
	a := groupTestApp(t)
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	a.projectChats = map[string]*chat.Chat{}
	firstBot, secondBot := a.teamUI.bots[0], a.teamUI.bots[1]
	a.openTeamBot(firstBot)
	first := a.chat
	a.openTeamBot(secondBot)
	second := a.chat
	store, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	binding, err := store.DirectContext(context.Background(), secondBot.Team, secondBot.ID, secondBot.ID)
	if err != nil {
		t.Fatal(err)
	}
	a.chat, a.chats[0], a.chats[1], a.split, a.nav = first, first, second, true, "chat"
	a.openBotAutomationsFromChat(binding)
	if a.teamUI.automationReturnChat != second {
		t.Fatal("automation did not retain the secondary conversation")
	}
	tt := foundationTester(a, 1100, 900, a.teamView)
	scheduleClick(t, tt, "返回会话")
	if a.nav != "chat" || !a.split || a.chat != first || a.chats[1] != second {
		t.Fatal("return changed the split conversations")
	}
}

func TestAutomationBackRestoresOriginFocusFromRouteStack(t *testing.T) {
	a := groupTestApp(t)
	a.sessionManager = chat.NewManager(nil, a.newChat, nil)
	t.Cleanup(a.sessionManager.Close)
	a.projectChats = map[string]*chat.Chat{}
	bot := a.teamUI.bots[0]
	a.openTeamBot(bot)
	origin := a.chat
	store, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	binding, err := store.DirectContext(context.Background(), bot.Team, bot.ID, bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	a.openBotAutomationsFromChat(binding)
	called := false
	a.teamUI.automationReturnFocus = func() { called = true }
	tt := foundationTester(a, 1000, 900, a.teamView)
	scheduleClick(t, tt, "返回会话")
	if !called || a.teamUI.routes.Len() != 0 || a.nav != "chat" || a.chat != origin || a.teamUI.automationBot != "" {
		t.Fatal("automation back did not restore its chat origin and focus")
	}
}

func TestBotAutomationInitialReadFailureAndRetry(t *testing.T) {
	a := groupTestApp(t)
	bot := a.teamUI.bots[0]
	service := a.teamRuntime
	a.teamRuntime = nil
	a.openBotAutomations(bot)
	tt := foundationTester(a, 800, 800, a.teamView)
	tt.Frame()
	if a.teamUI.err == "" || !tt.HasText("无法读取 Bot 定时任务，请刷新重试。") || tt.HasText("此 Bot 尚无定时任务。") {
		t.Fatal("failed initial read appeared as an empty list")
	}
	if _, ok := tt.Find("新建定时任务"); ok {
		t.Fatal("creation was offered without a loaded Bot directory")
	}
	a.teamRuntime = service
	var jobs []func()
	a.teamUI.work = func(fn func()) { jobs = append(jobs, fn) }
	scheduleClick(t, tt, "刷新 Bot 定时任务")
	if len(jobs) != 1 || !tt.HasText("正在读取 Bot 定时任务…") || tt.HasText("此 Bot 尚无定时任务。") {
		t.Fatal("pending retry appeared as an empty list or a failure")
	}
	jobs[0]()
	tt.Frame()
	if a.teamUI.err != "" || !tt.HasText("此 Bot 尚无定时任务。") {
		t.Fatalf("successful retry did not show the empty list: %s", a.teamUI.err)
	}
}

func TestBotAutomationHistorySwitchKeepsRecordsScoped(t *testing.T) {
	a := groupTestApp(t)
	bot := a.teamUI.bots[0]
	store, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"first", "second"} {
		_, err := store.SaveBotAutomation(context.Background(), a.teamUI.actor, team.BotAutomation{
			Team: bot.Team, Bot: bot.ID, ID: id, Enabled: true,
			Spec: automation.Task{Name: id, Prompt: "Check", Sched: automation.Interval, Minutes: 60},
		}, time.Now())
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.QueueBotAutomation(context.Background(), bot.Team, a.teamUI.actor, "first", "manual-first", time.Now()); err != nil {
		t.Fatal(err)
	}
	a.openBotAutomations(bot)
	tt := foundationTester(a, 1000, 1200, a.teamView)
	scheduleClick(t, tt, "查看定时任务运行记录 first")
	p := a.botAutomationPage()
	if p.historyOwner != "first" || len(p.history) != 1 {
		t.Fatal("first task history did not load")
	}
	d := p.history[0]
	cancelLabel := "取消" + d.CreatedAt.In(time.Local).Format("01-02 15:04") + " 手动运行"
	if _, ok := tt.Find(cancelLabel); !ok {
		t.Fatal("first task record was not rendered")
	}
	service := a.teamRuntime
	a.teamRuntime = nil
	scheduleClick(t, tt, "查看定时任务运行记录 second")
	if _, ok := tt.Find(cancelLabel); ok || !tt.HasText("无法读取运行记录，请刷新重试。") || tt.HasText("尚无投递或运行记录。") {
		t.Fatal("failed switch exposed another task's history or an empty result")
	}
	a.teamRuntime = service
	var jobs []func()
	a.teamUI.work = func(fn func()) { jobs = append(jobs, fn) }
	scheduleClick(t, tt, "刷新 Bot 定时任务")
	if len(jobs) != 1 || !tt.HasText("正在读取运行记录…") {
		t.Fatal("retry did not show loading state")
	}
	jobs[0]()
	tt.Frame()
	if p.historyOwner != "second" || len(p.history) != 0 || !tt.HasText("尚无投递或运行记录。") {
		t.Fatal("second task did not show its own empty history")
	}
}

func TestBotAutomationNarrowHeaderAndScheduleControls(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := groupTestApp(t)
		bot := a.teamUI.bots[0]
		a.openBotAutomations(bot)
		for i := range a.teamUI.bots {
			if a.teamUI.bots[i].ID == bot.ID {
				a.teamUI.bots[i].Name = "一个很长的 Bot 名称用于窄屏定时任务布局"
			}
		}
		tt := foundationTester(a, 320, 800, a.teamView)
		tt.SetDark(dark)
		tt.Frame()
		back := foundationRect(t, tt, "返回团队")
		refresh := foundationRect(t, tt, "刷新 Bot 定时任务")
		avatar := foundationRect(t, tt, "Bot 状态：一个很长的 Bot 名称用于窄屏定时任务布局，尚未运行")
		foundationInside(t, back, 320, 800)
		foundationInside(t, refresh, 320, 800)
		foundationInside(t, avatar, 320, 800)
		foundationSeparate(t, back, refresh)
		foundationSeparate(t, back, avatar)
		foundationSeparate(t, refresh, avatar)
		scheduleClick(t, tt, "新建定时任务")
		tt.Scroll(290, 650, 0, 200)
		tt.Frame()
		for _, label := range []string{"间隔", "每天", "每周", "每月", "一次"} {
			foundationInside(t, foundationRect(t, tt, label), 320, 800)
		}
		scheduleClick(t, tt, "每周")
		week := foundationRect(t, tt, "auto-day-of-week")
		timeField := foundationRect(t, tt, "auto-at")
		foundationInside(t, week, 320, 800)
		foundationInside(t, timeField, 320, 800)
		foundationSeparate(t, week, timeField)
		if timeField.W < theme.ControlHeightPill*2 {
			t.Fatal("weekly time input was squeezed")
		}
		scheduleClick(t, tt, "每月")
		month := foundationRect(t, tt, "auto-dom")
		timeField = foundationRect(t, tt, "auto-at")
		foundationInside(t, month, 320, 800)
		foundationInside(t, timeField, 320, 800)
		foundationSeparate(t, month, timeField)
		if timeField.W < theme.ControlHeightPill*2 {
			t.Fatal("monthly time input was squeezed")
		}
	}
}

func TestBotAutomationNarrowGrantAndSave(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := groupTestApp(t)
		bot := a.teamUI.bots[0]
		a.openBotAutomations(bot)
		tt := foundationTester(a, 320, 800, a.teamView)
		tt.SetDark(dark)
		scheduleClick(t, tt, "新建定时任务")
		scheduleClick(t, tt, "编辑定时任务名称")
		tt.Type("Narrow task")
		scheduleClick(t, tt, "Bot 定时任务内容")
		tt.Type("Check files")
		tt.Scroll(280, 650, 0, 450)
		tt.Frame()
		foundationInside(t, foundationRect(t, tt, "auto-window-start"), 320, 800)
		foundationInside(t, foundationRect(t, tt, "auto-window-end"), 320, 800)
		scheduleClick(t, tt, "auto-grant-expand")
		tt.Scroll(280, 650, 0, 350)
		tt.Frame()
		for _, label := range []string{"同日复用", "长期复用", "每次新建"} {
			foundationInside(t, foundationRect(t, tt, label), 320, 800)
		}
		scheduleClick(t, tt, "长期复用")
		scheduleClick(t, tt, "auto-grant-write")
		tt.Scroll(280, 650, 0, 1500)
		tt.Frame()
		foundationInside(t, foundationRect(t, tt, "保存定时任务"), 320, 800)
		scheduleClick(t, tt, "保存定时任务")
		p := a.botAutomationPage()
		if a.teamUI.err != "" || len(p.tasks) != 1 || p.tasks[0].Spec.SessionMode != "reuse" || p.tasks[0].Spec.Grant == nil || !slices.Contains(p.tasks[0].Spec.Grant.Tools, "write") {
			t.Fatalf("narrow grant or save failed: %s %+v", a.teamUI.err, p.tasks)
		}
	}
}

func TestTeamAutomationUICreateDraftPauseQueueAndCancel(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := groupTestApp(t)
		a.teamUI.tab = 0
		bot := a.teamUI.bots[0]
		tt := foundationTester(a, 880, 980, a.teamView)
		tt.SetDark(dark)
		tt.Frame()
		selectTeamBotAction(t, a, tt, bot.ID, "team-automations-")
		scheduleClick(t, tt, "新建定时任务")
		scheduleClick(t, tt, "编辑定时任务名称")
		tt.Type("Check workspace")
		scheduleClick(t, tt, "Bot 定时任务内容")
		tt.Type("Review the local changes")
		scheduleClick(t, tt, "返回定时任务列表")
		p := a.botAutomationPage()
		if p.draft.name != "Check workspace" || len(p.tasks) != 0 {
			t.Fatal("draft saved or lost")
		}
		scheduleClick(t, tt, "继续编辑任务")
		var jobs []func()
		a.teamUI.work = func(fn func()) { jobs = append(jobs, fn) }
		scheduleClick(t, tt, "保存定时任务")
		scheduleClick(t, tt, "保存定时任务")
		if len(jobs) != 1 {
			t.Fatal("duplicate save")
		}
		jobs[0]()
		tt.Frame()
		a.teamUI.work = func(fn func()) { fn() }
		if a.teamUI.err != "" || len(p.tasks) != 1 {
			t.Fatal(a.teamUI.err, p.tasks)
		}
		task := p.tasks[0]
		if task.Bot != bot.ID || task.Spec.Grant == nil || task.Spec.Grant.Shell {
			t.Fatal(task)
		}
		scheduleClick(t, tt, "暂停定时任务 "+task.Spec.Name)
		if p.tasks[0].Enabled || !p.tasks[0].Paused {
			t.Fatal("pause failed")
		}
		scheduleClick(t, tt, "立即运行定时任务 "+task.Spec.Name)
		scheduleClick(t, tt, "查看定时任务运行记录 "+task.Spec.Name)
		if len(p.history) != 1 || p.history[0].State != "pending" {
			t.Fatal(p.history, a.teamUI.err)
		}
		d := p.history[0]
		scheduleClick(t, tt, "取消"+d.CreatedAt.In(time.Local).Format("01-02 15:04")+" 手动运行")
		scheduleClick(t, tt, "确认取消本次定时任务")
		if p.history[0].State != "pending" {
			t.Fatal("cancelled without reason")
		}
		scheduleClick(t, tt, "编辑取消定时任务理由")
		tt.Type("No longer needed")
		scheduleClick(t, tt, "确认取消本次定时任务")
		if p.history[0].State != "cancelled" || p.history[0].Reason != "No longer needed" {
			t.Fatal(p.history)
		}
		scheduleClick(t, tt, "返回团队")
		selectTeamBotAction(t, a, tt, bot.ID, "team-automations-")
		if len(p.history) != 1 || p.history[0].State != "cancelled" {
			t.Fatal("history did not reload")
		}
	}
}

func TestTeamAutomationUINarrowScrollConflictRetainsDraft(t *testing.T) {
	a := groupTestApp(t)
	bot := a.teamUI.bots[0]
	a.openBotAutomations(bot)
	p := a.botAutomationPage()
	p.editing = team.BotAutomation{Team: bot.Team, Bot: bot.ID, ID: "narrow", Enabled: true}
	p.creating = true
	p.draft = automationDraft{name: "Task", prompt: "Check files", minutes: 60, dayOfMonth: 1}
	tt := foundationTester(a, 880, 580, a.teamView)
	tt.Frame()
	tt.Scroll(850, 540, 0, 2000)
	tt.Frame()
	scheduleClick(t, tt, "保存定时任务")
	if len(p.tasks) != 1 || a.teamUI.err != "" {
		t.Fatal("narrow save inaccessible", a.teamUI.err)
	}
	task := p.tasks[0]
	tt.Scroll(850, 540, 0, -2000)
	tt.Frame()
	scheduleClick(t, tt, "编辑定时任务 "+task.Spec.Name)
	p.draft.prompt = "Retained new prompt"
	s, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SetBotAutomationState(context.Background(), task.Team, a.teamUI.actor, task.ID, task.Revision, "pause", time.Now()); err != nil {
		t.Fatal(err)
	}
	tt.Scroll(850, 540, 0, 2000)
	tt.Frame()
	scheduleClick(t, tt, "保存定时任务")
	if a.teamUI.err == "" || !p.creating || p.draft.prompt != "Retained new prompt" {
		t.Fatal("conflict lost draft")
	}
}
