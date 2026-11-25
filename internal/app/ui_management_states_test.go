package app

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/services/automation"
	"mygo-pilot/internal/team"
	"mygo-pilot/internal/theme"
)

func managementStateApp(t *testing.T) (*App, team.Bot) {
	t.Helper()
	a := groupTestApp(t)
	a.nav, a.teamUI.tab = "team", 0
	bot := a.teamUI.bots[0]
	s, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.SaveBotAutomation(context.Background(), a.teamUI.actor, team.BotAutomation{
		Team: bot.Team, Bot: bot.ID, ID: "audit-task", Enabled: false,
		Spec: automation.Task{Name: "Audit task", Prompt: "Keep task draft", Sched: automation.Interval, Minutes: 60},
	}, time.Unix(1800000000, 0))
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.SaveCapability(context.Background(), a.teamUI.actor, team.CapabilityInput{
		Team: bot.Team, Name: "audit-skill", Kind: "skill", Spec: team.CapabilitySpec{Skill: "Keep instructions"},
	})
	if err != nil {
		t.Fatal(err)
	}
	a.refreshTeam()
	return a, bot
}

func TestManagementReadFocusAndLateNavigation(t *testing.T) {
	for _, kind := range []string{"automation", "assignment", "definition"} {
		for _, result := range []string{"success", "failure", "leave"} {
			t.Run(kind+"/"+result, func(t *testing.T) {
				a, bot := managementStateApp(t)
				var jobs []func()
				a.teamUI.work = func(fn func()) { jobs = append(jobs, fn) }
				focus := "刷新 Bot 定时任务"
				switch kind {
				case "automation":
					a.openBotAutomations(bot)
				case "assignment":
					a.openBotCapabilities(bot, false)
					focus = "bot-capability-reload"
				case "definition":
					a.teamUI.tab = 2
					a.openCapability(a.capabilityPage(bot.Team).items[0], "edit")
					focus = "返回能力库"
					if result == "failure" {
						focus = "capability-edit-audit-skill"
					}
				}
				tt := foundationTester(a, 320, 580, a.teamView)
				tt.Frame()
				if len(jobs) != 1 || !tt.Focused("团队页面处理状态") {
					t.Fatal("read lost focus while controls were disabled")
				}
				tt.Key(0, ui.KeyEscape)
				tt.Frame()
				if !a.teamUI.busy {
					t.Fatal("busy Escape changed the operation")
				}
				if result == "failure" {
					_ = a.teamRuntime.Close()
				}
				if result == "leave" {
					a.openTeamHub()
				}
				jobs[0]()
				tt.Frame()
				tt.Frame()
				if result == "leave" {
					if a.teamUI.automationBot != "" || a.teamUI.capabilityBot != "" || a.capabilityPage(bot.Team).editor || a.teamUI.asyncFocus != nil {
						t.Fatal("late read revived its route or focus request")
					}
					return
				}
				if !tt.Focused(focus) {
					t.Fatalf("read completion lost %s focus: %s", focus, a.teamUI.err)
				}
				foundationInside(t, foundationRect(t, tt, focus), 320, 580)
				if result == "failure" && a.teamUI.err == "" {
					t.Fatal("read failure appeared successful")
				}
			})
		}
	}
}

func TestManagementMutationsRestoreActionFocus(t *testing.T) {
	for _, kind := range []string{"task-save", "task-toggle", "task-archive", "capability-archive", "assignment"} {
		for _, fail := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/fail-%v", kind, fail), func(t *testing.T) {
				a, bot := managementStateApp(t)
				trigger, success, errorLabel := "", "", "定时任务操作错误"
				switch kind {
				case "task-save", "task-toggle", "task-archive":
					a.openBotAutomations(bot)
				case "capability-archive":
					a.teamUI.tab = 2
					errorLabel = "团队操作错误"
				case "assignment":
					a.openBotCapabilities(bot, false)
					errorLabel = "能力分配错误"
				}
				tt := foundationTester(a, 320, 580, a.teamView)
				tt.SetDark(fail)
				switch kind {
				case "task-save":
					scheduleClick(t, tt, "编辑定时任务 Audit task")
					tt.Frame()
					if !tt.Focused("编辑定时任务名称") {
						t.Fatal("editor did not receive focus")
					}
					tt.Scroll(280, 480, 0, 20000)
					tt.Frame()
					trigger, success = "保存定时任务", "编辑定时任务 Audit task"
				case "task-toggle":
					trigger, success = "启用定时任务 Audit task", "暂停定时任务 Audit task"
				case "task-archive":
					scheduleClick(t, tt, "归档定时任务 Audit task")
					trigger, success = "确认归档定时任务 Audit task", "查看定时任务运行记录 Audit task"
				case "capability-archive":
					a.teamUI.err = "a different capability failed"
					tt.Frame()
					scheduleClick(t, tt, "capability-archive-audit-skill")
					if a.teamUI.err != "" {
						t.Fatal("confirmation inherited another capability's error")
					}
					trigger, success = "capability-archive-confirm", "capability-new"
				case "assignment":
					trigger, success = "bot-capability-save", "team-capabilities-"+bot.ID
				}
				var jobs []func()
				a.teamUI.work = func(fn func()) { jobs = append(jobs, fn) }
				scheduleClick(t, tt, trigger)
				tt.Frame()
				if len(jobs) != 1 || !tt.Focused("团队页面处理状态") {
					t.Fatal("mutation lacks a readable focus target")
				}
				if fail {
					_ = a.teamRuntime.Close()
				}
				jobs[0]()
				if fail {
					if a.teamUI.err == "" {
						t.Fatal("mutation failure was hidden")
					}
					a.teamUI.err = strings.Repeat("长错误：仍可返回与重试。", 80)
				}
				tt.Frame()
				tt.Frame()
				want := success
				if fail {
					want = trigger
					if foundationRect(t, tt, errorLabel).H > theme.InlineErrorMaxHeight {
						t.Fatal("error consumed the editor")
					}
				} else if a.teamUI.err != "" {
					t.Fatal(a.teamUI.err)
				}
				if !tt.Focused(want) {
					t.Fatalf("mutation lost %s focus", want)
				}
				foundationInside(t, foundationRect(t, tt, want), 320, 580)
				deepNavigationPreview(t, tt, fmt.Sprintf("management-%s-%v.png", kind, fail))
			})
		}
	}
}

func TestAutomationDraftAndConfirmationReturnFocus(t *testing.T) {
	a, bot := managementStateApp(t)
	a.openBotAutomations(bot)
	tt := foundationTester(a, 320, 580, a.teamView)
	a.teamUI.err = "a different task failed"
	tt.Frame()
	scheduleClick(t, tt, "归档定时任务 Audit task")
	if a.teamUI.err != "" {
		t.Fatal("confirmation inherited another task's error")
	}
	scheduleClick(t, tt, "取消归档定时任务 Audit task")
	tt.Frame()
	if !tt.Focused("归档定时任务 Audit task") {
		t.Fatal("confirmation return lost focus")
	}
	scheduleClick(t, tt, "编辑定时任务 Audit task")
	scheduleClick(t, tt, "编辑定时任务名称")
	tt.Type(" retained")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	if !tt.Focused("继续编辑任务") || a.botAutomationPage().draft.name != "Audit task retained" {
		t.Fatal("return discarded task draft or focus")
	}
	scheduleClick(t, tt, "编辑定时任务 Audit task")
	if a.botAutomationPage().creating || a.botAutomationPage().draft.name != "Audit task retained" {
		t.Fatal("saved task can overwrite its unsaved draft")
	}
	scheduleClick(t, tt, "放弃未保存的定时任务草稿")
	tt.Frame()
	if !tt.Focused("新建定时任务") {
		t.Fatal("discard lost the creation entry")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	if !tt.Focused("team-automations-" + bot.ID) {
		t.Fatal("second return lost the directory trigger")
	}
}

func TestManagementLateMutationKeepsNewRoute(t *testing.T) {
	a, bot := managementStateApp(t)
	a.openBotAutomations(bot)
	p := a.botAutomationPage()
	tt := foundationTester(a, 320, 580, a.teamView)
	scheduleClick(t, tt, "归档定时任务 Audit task")
	var jobs []func()
	a.teamUI.work = func(fn func()) { jobs = append(jobs, fn) }
	scheduleClick(t, tt, "确认归档定时任务 Audit task")
	a.openTeamHub()
	other := a.botAutomationPage()
	other.archiveID = "unrelated confirmation"
	jobs[0]()
	tt.Frame()
	tt.Frame()
	if a.nav != "team" || a.teamUI.automationBot != "" || a.teamUI.asyncFocus != nil || p.archiveID != "" || other.archiveID != "unrelated confirmation" {
		t.Fatal("late mutation changed the current route or another page's confirmation")
	}
}

func TestCapabilityNewDraftEntryRestoresFocus(t *testing.T) {
	a, bot := managementStateApp(t)
	a.teamUI.tab = 2
	tt := foundationTester(a, 320, 580, a.teamView)
	scheduleClick(t, tt, "capability-new")
	tt.Frame()
	if !tt.Focused("返回能力库") {
		t.Fatal("new capability lost its disappearing trigger focus")
	}
	scheduleClick(t, tt, "编辑能力名称")
	tt.Type("retained-skill")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	if !tt.Focused("capability-new") {
		t.Fatal("capability return lost its draft entry")
	}
	scheduleClick(t, tt, "capability-new")
	tt.Frame()
	if !tt.Focused("返回能力库") || a.capabilityPage(bot.Team).draft.input.Name != "retained-skill" {
		t.Fatal("resuming capability lost draft or focus")
	}
}
