package app

import (
	"context"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"sable/internal/team"
)

func TestGroupSiblingNavigationReturnsToMessages(t *testing.T) {
	a := groupConversationTestApp(t)
	a.nav = "team"
	tt := foundationTester(a, 880, 700, a.teamView)
	selectTeamGroupAction(t, a, tt, "messages", "team-group-open-")
	scheduleClick(t, tt, "群消息输入")
	tt.Type("keep group draft")
	scheduleClick(t, tt, "group-goal")
	scheduleClick(t, tt, "group-handoffs")
	scheduleClick(t, tt, "group-goal")
	scheduleClick(t, tt, "group-handoffs")
	scheduleClick(t, tt, "group-back")
	if a.teamUI.groupOpen != "messages" || a.teamUI.goalOpen || a.teamUI.handoffOpen || a.groupComposer().text != "keep group draft" {
		t.Fatal("return from sibling page did not restore group messages and draft")
	}
	tt.Frame()
	if !tt.Focused("group-handoffs") {
		t.Fatal("return lost the initiating tab focus")
	}
	scheduleClick(t, tt, "group-back")
	if a.teamUI.groupOpen != "" {
		t.Fatal("second back did not reach the group list")
	}
}

func TestGroupEscapeClosesConfirmationBeforePage(t *testing.T) {
	a := groupConversationTestApp(t)
	a.nav = "team"
	tt := foundationTester(a, 880, 700, a.teamView)
	selectTeamGroupAction(t, a, tt, "messages", "team-group-open-")
	scheduleClick(t, tt, "group-goal")
	a.teamUI.goal = team.Goal{ID: "goal", State: "active", Plan: team.GoalPlan{Title: "发布检查", Objective: "保留审核证据"}}
	tt.Frame()
	scheduleClick(t, tt, "goal-cancel")
	scheduleClick(t, tt, "编辑取消目标理由")
	tt.Type("keep reason")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.groupComposer().goalCancel || !a.teamUI.goalOpen || a.groupComposer().goalReason != "keep reason" {
		t.Fatal("Escape skipped the confirmation or discarded its draft")
	}
	tt.Frame()
	if !tt.Focused("goal-cancel") {
		t.Fatal("Escape lost confirmation trigger focus")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.teamUI.goalOpen || a.teamUI.groupOpen != "messages" {
		t.Fatal("second Escape did not return to messages")
	}
}

func TestAutomationHeaderStaysVisibleAndBackKeepsDraft(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := groupTestApp(t)
		a.nav = "team"
		a.openBotAutomations(a.teamUI.bots[0])
		tt := foundationTester(a, 320, 580, a.teamView)
		tt.SetDark(dark)
		scheduleClick(t, tt, "新建定时任务")
		scheduleClick(t, tt, "编辑定时任务名称")
		tt.Type("retained task")
		tt.Scroll(270, 480, 0, 1200)
		tt.Frame()
		foundationInside(t, foundationRect(t, tt, "返回任务列表"), 320, 580)
		deepNavigationPreview(t, tt, fmt.Sprintf("automation-scrolled-%v.png", dark))
		scheduleClick(t, tt, "返回任务列表")
		if a.teamUI.automationBot == "" || a.botAutomationPage().creating || a.botAutomationPage().draft.name != "retained task" {
			t.Fatal("header back skipped the task list or lost the draft")
		}
		tt.Frame()
		if !tt.Focused("继续编辑任务") {
			t.Fatal("back did not restore the task editor trigger")
		}
		scheduleClick(t, tt, "继续编辑任务")
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		if a.teamUI.automationBot == "" || a.botAutomationPage().creating {
			t.Fatal("Escape skipped the task list")
		}
	}
}

func TestCapabilityHeaderStaysVisibleAndEscapeKeepsSelection(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := groupTestApp(t)
		a.nav = "team"
		bot := a.teamUI.bots[0]
		a.openBotCapabilities(bot, false)
		p := a.capabilityPage(bot.Team)
		for i := 0; i < 40; i++ {
			p.items = append(p.items, team.CapabilitySummary{Name: fmt.Sprintf("skill-%02d", i), Kind: "skill"})
		}
		tt := foundationTester(a, 320, 580, a.teamView)
		tt.SetDark(dark)
		scheduleClick(t, tt, "分配能力 skill-00")
		tt.Scroll(290, 480, 0, 1800)
		tt.Frame()
		foundationInside(t, foundationRect(t, tt, "返回团队"), 320, 580)
		foundationInside(t, foundationRect(t, tt, "bot-capability-reload"), 320, 580)
		deepNavigationPreview(t, tt, fmt.Sprintf("capability-scrolled-%v.png", dark))
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		if a.teamUI.capabilityBot != "" || !p.assignments[bot.ID].picked["skill-00"] {
			t.Fatal("Escape lost the unsaved assignment or failed to leave the page")
		}
	}
}

func TestGroupSubpagesFitNarrowWindow(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := groupConversationTestApp(t)
		a.nav = "team"
		a.openTeamGroup(a.teamUI.groups[0])
		tt := foundationTester(a, 320, 580, a.teamView)
		tt.SetDark(dark)
		for _, page := range []string{"group-goal", "group-handoffs", "group-messages"} {
			scheduleClick(t, tt, page)
			keys := []string{"group-back", "group-refresh", "group-messages", "group-goal", "group-handoffs"}
			for i, key := range keys {
				r := foundationRect(t, tt, key)
				foundationInside(t, r, 320, 580)
				for _, other := range keys[:i] {
					foundationSeparate(t, r, foundationRect(t, tt, other))
				}
			}
			deepNavigationPreview(t, tt, fmt.Sprintf("%s-%v.png", page, dark))
		}
	}
}

func deepNavigationPreview(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	if dir := os.Getenv("TEAM_NAV_AUDIT_DIR"); dir != "" {
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		err = png.Encode(f, tt.Image())
		closeErr := f.Close()
		if err != nil {
			t.Fatal(err)
		}
		if closeErr != nil {
			t.Fatal(closeErr)
		}
	}
}

func TestCapabilityLateLoadDoesNotReopenPage(t *testing.T) {
	a := groupTestApp(t)
	a.nav = "team"
	var jobs []func()
	a.teamUI.work = func(fn func()) { jobs = append(jobs, fn) }
	a.openBotCapabilities(a.teamUI.bots[0], false)
	if len(jobs) != 1 {
		t.Fatal("capability read did not start")
	}
	a.openTeamHub()
	jobs[0]()
	if a.teamUI.capabilityBot != "" || a.nav != "team" || a.teamUI.routes.Len() != 0 {
		t.Fatal("late read reopened capabilities after explicit team navigation")
	}
}

func TestGroupBackReloadsSourceRecords(t *testing.T) {
	a := groupConversationTestApp(t)
	a.nav = "team"
	first := a.teamUI.groups[0]
	second := first
	second.ID, second.Name = "second-group", "Second group"
	s, err := a.teamRuntime.Repository(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CreateGroup(context.Background(), a.teamUI.actor, second); err != nil {
		t.Fatal(err)
	}
	for _, g := range []team.Group{first, second} {
		if _, err := s.PostGroup(context.Background(), g.Team, a.teamUI.actor, g.ID, "post-"+g.ID, "message-"+g.ID); err != nil {
			t.Fatal(err)
		}
	}
	a.refreshTeam()
	a.openTeamGroup(first)
	a.groupComposer().text = "source draft"
	a.openTeamGroup(second)
	tt := foundationTester(a, 880, 700, a.teamView)
	var jobs []func()
	a.teamUI.work = func(fn func()) { jobs = append(jobs, fn) }
	scheduleClick(t, tt, "group-back")
	if a.teamUI.groupOpen != first.ID || len(a.teamUI.groupPosts) != 0 || !a.teamUI.busy || len(jobs) != 1 {
		t.Fatal("return exposed the other group's records while loading")
	}
	jobs[0]()
	tt.Frame()
	if len(a.teamUI.groupPosts) != 1 || a.teamUI.groupPosts[0].Text != "message-"+first.ID || a.groupComposer().text != "source draft" {
		t.Fatal("return failed to restore the source group's records and draft")
	}
}
