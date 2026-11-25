package team

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"mygo-pilot/internal/protocol"
)

func TestGoalHistoryKeepsExactIdentityAndStablePages(t *testing.T) {
	s, group := groupFixture(t)
	ctx := context.Background()
	create := func(id string) Goal {
		t.Helper()
		g, err := s.ApplyGoal(ctx, "t", "main", group.ID, protocol.GroupGoalCommand{Action: "draft", RequestID: "draft-" + id, GoalID: id, Title: id, Objective: "Keep evidence"}, "", true)
		if err != nil {
			t.Fatal(err)
		}
		g, err = s.ApplyGoal(ctx, "t", "main", group.ID, protocol.GroupGoalCommand{Action: "cancel", RequestID: "cancel-" + id, GoalID: id, Revision: g.Revision, Reason: "Finished review"}, "", true)
		if err != nil {
			t.Fatal(err)
		}
		return g
	}
	for i := 0; i < 5; i++ {
		create(fmt.Sprintf("goal-%d", i))
	}
	first, err := s.GoalHistory(ctx, "t", "main", group.ID, 0, 2)
	if err != nil || len(first) != 2 || first[0].ID != "goal-4" {
		t.Fatal(first, err)
	}
	create("new-goal")
	second, err := s.GoalHistory(ctx, "t", "main", group.ID, first[1].Sequence, 2)
	if err != nil || len(second) != 2 || second[0].ID != "goal-2" || second[1].ID != "goal-1" {
		t.Fatal("new insertion shifted history", second, err)
	}
	old, err := s.Goal(ctx, "t", "main", group.ID, "goal-0")
	if err != nil || old.ID != "goal-0" || old.State != "cancelled" || old.Plan.Reason != "Finished review" {
		t.Fatal(old, err)
	}
	posts, err := s.GroupPosts(ctx, "t", "main", group.ID, 50)
	if err != nil || len(posts) != 6 || posts[0].Goal != "goal-0" {
		t.Fatal("post lost original goal", posts, err)
	}
	other := group
	other.ID, other.Name = "other-group", "Other group"
	if err := s.CreateGroup(ctx, "main", other); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Goal(ctx, "t", "main", other.ID, "goal-0"); !errors.Is(err, ErrForbidden) {
		t.Fatal("cross-group goal disclosed", err)
	}
	if rows, err := s.GoalHistory(ctx, "t", "outsider", group.ID, 0, 20); !errors.Is(err, ErrForbidden) || len(rows) != 0 {
		t.Fatal("unauthorized history disclosed", rows, err)
	}
	if g, err := s.Goal(ctx, "t", "outsider", group.ID, "goal-0"); !errors.Is(err, ErrForbidden) || g.ID != "" {
		t.Fatal("unauthorized goal disclosed", g, err)
	}
}
