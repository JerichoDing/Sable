package app

import (
	"context"
	"sable/internal/protocol"
	"strings"
	"testing"
)

func TestTeamGoalUICreatePauseResumeCancelAndDraft(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := groupConversationTestApp(t)
		tt := foundationTester(a, 880, 580, a.teamView)
		tt.SetDark(dark)
		tt.Frame()
		selectTeamGroupAction(t, a, tt, "messages", "team-group-open-")
		scheduleClick(t, tt, "group-goal")
		scheduleClick(t, tt, "编辑目标标题")
		tt.Type("Check release")
		scheduleClick(t, tt, "编辑目标说明")
		tt.Type("Check artifact with evidence")
		scheduleClick(t, tt, "group-goal")
		scheduleClick(t, tt, "group-goal")
		if a.groupComposer().goalObjective != "Check artifact with evidence" {
			t.Fatalf("draft lost: title=%q objective=%q", a.groupComposer().goalTitle, a.groupComposer().goalObjective)
		}
		var pending []func()
		a.teamUI.work = func(f func()) { pending = append(pending, f) }
		scheduleClick(t, tt, "goal-create")
		scheduleClick(t, tt, "交给 Admin 制定计划")
		if len(pending) != 1 {
			t.Fatal("duplicate draft", len(pending))
		}
		pending[0]()
		tt.Frame()
		if a.teamUI.err != "" || a.teamUI.goal.State != "draft" || len(a.teamUI.groupPosts) != 1 {
			t.Fatal(a.teamUI.err, a.teamUI.goal)
		}
		a.teamUI.work = func(f func()) { f() }
		s, _ := a.teamRuntime.Repository(context.Background())
		g := a.teamUI.goal
		_, err := s.ApplyGoal(context.Background(), g.Team, a.teamUI.actor, g.Group, protocol.GroupGoalCommand{Action: "start", RequestID: "start", GoalID: g.ID, Revision: g.Revision, Title: "Check release", Objective: "Check artifact", Acceptance: "Evidence", Stages: []protocol.GroupGoalStageSpec{{Title: "Check", Acceptance: "Artifact exists", Tasks: []protocol.GroupGoalTaskSpec{{Bot: a.teamUI.actor, Task: "Inspect artifact"}}}}}, "", false)
		if err != nil {
			t.Fatal(err)
		}
		scheduleClick(t, tt, "group-refresh")
		scheduleClick(t, tt, "goal-pause")
		if a.teamUI.goal.State != "paused" || !a.teamUI.goal.Plan.PausedByUser {
			t.Fatal(a.teamUI.goal, a.teamUI.err)
		}
		scheduleClick(t, tt, "goal-resume")
		if a.teamUI.goal.State != "active" {
			t.Fatal(a.teamUI.err)
		}
		scheduleClick(t, tt, "goal-cancel")
		scheduleClick(t, tt, "goal-cancel-confirm")
		if a.teamUI.goal.State != "active" {
			t.Fatal("cancel without reason")
		}
		scheduleClick(t, tt, "编辑取消目标理由")
		tt.Type("Changed objective")
		scheduleClick(t, tt, "确认取消目标")
		if a.teamUI.goal.State != "cancelled" || a.teamUI.goal.Plan.Reason != "Changed objective" {
			t.Fatal(a.teamUI.err, a.teamUI.goal)
		}
	}
}

func TestTeamGoalUIFailedDraftRetainsInput(t *testing.T) {
	a := groupConversationTestApp(t)
	tt := foundationTester(a, 880, 580, a.teamView)
	tt.Frame()
	selectTeamGroupAction(t, a, tt, "messages", "team-group-open-")
	scheduleClick(t, tt, "group-goal")
	a.groupComposer().goalTitle = strings.Repeat("x", 81)
	a.groupComposer().goalObjective = "retained"
	tt.Frame()
	scheduleClick(t, tt, "goal-create")
	if a.teamUI.err == "" || a.groupComposer().goalObjective != "retained" || a.teamUI.goal.ID != "" {
		t.Fatal("lost invalid draft")
	}
}
