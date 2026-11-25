package team

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"mygo-pilot/internal/protocol"
	"path/filepath"
	"testing"
)

func goalDraft(t *testing.T, s *Store) Goal {
	t.Helper()
	g, e := s.ApplyGoal(context.Background(), "t", "main", "group", protocol.GroupGoalCommand{Action: "draft", RequestID: "draft", GoalID: "goal", Title: "Release", Objective: "Deliver checked work"}, "", true)
	if e != nil {
		t.Fatal(e)
	}
	return g
}

func TestGoalUnknownRunNeverReviewsOrReplays(t *testing.T) {
	s, _ := groupFixture(t)
	ctx := context.Background()
	g := goalStart(t, s, goalDraft(t, s))
	rt := &testRuntime{}
	h := NewHost(s, rt)
	if _, err := h.DrainDeliveries(ctx); err != nil {
		t.Fatal(err)
	}
	if err := h.Disconnect(); err != nil {
		t.Fatal(err)
	}
	next := NewHost(s, rt)
	defer next.Disconnect()
	if _, err := next.DrainDeliveries(ctx); err != nil || len(rt.prompts) != 1 {
		t.Fatal("unknown replayed", err)
	}
	if _, err := goalCommand(s, g, "rework", true); !errors.Is(err, ErrGoalWork) {
		t.Fatal("unknown reworked", err)
	}
	if _, err := goalCommand(s, g, "pass", true); !errors.Is(err, ErrGoalWork) {
		t.Fatal("unknown passed", err)
	}
	var reviews int
	if err := s.db.QueryRow("SELECT count(*) FROM goal_posts WHERE kind='review'").Scan(&reviews); err != nil || reviews != 0 {
		t.Fatal("unknown automatically reviewed", err)
	}
}

func TestGoalV5MigrationBackupAndPausedRestart(t *testing.T) {
	ctx := context.Background()
	path := versionOneFixture(t)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("PRAGMA foreign_keys=OFF;" + migrationV2 + ";" + migrationV3 + ";" + migrationV4 + ";" + migrationV5 + ";PRAGMA user_version=5"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.CreateGroup(ctx, "main", Group{Team: "t", ID: "group", Name: "Group", Admin: "main", Members: []string{"main", "worker"}}); err != nil {
		t.Fatal(err)
	}
	g := goalDraft(t, s)
	g, err = s.ApplyGoal(ctx, "t", "main", "group", protocol.GroupGoalCommand{Action: "start", RequestID: "start", GoalID: g.ID, Revision: g.Revision, Title: "check", Objective: "test", Acceptance: "done", Stages: []protocol.GroupGoalStageSpec{{Title: "check", Acceptance: "done", Tasks: []protocol.GroupGoalTaskSpec{{Bot: "worker", Task: "inspect"}}}}}, "", true)
	if err != nil {
		t.Fatal(err)
	}
	g, err = goalCommand(s, g, "pause", true)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	loaded, err := s.LatestGoal(ctx, "t", "main", "group")
	if err != nil || loaded.State != "paused" || !loaded.Plan.PausedByUser {
		t.Fatal(loaded, err)
	}
	rt := &testRuntime{}
	h := NewHost(s, rt)
	defer h.Disconnect()
	if _, err = h.DrainDeliveries(ctx); err != nil || len(rt.prompts) != 0 {
		t.Fatal("paused restart dispatch", err)
	}
	backups, _ := filepath.Glob(path + ".backups/v5-*.db")
	if len(backups) != 1 {
		t.Fatal(backups)
	}
	backup, err := inspectBackup(ctx, backups[0])
	if err != nil {
		t.Fatal(err)
	}
	defer backup.Close()
	var version int
	backup.db.QueryRow("PRAGMA user_version").Scan(&version)
	if version != 5 {
		t.Fatal(version)
	}
}
func goalStart(t *testing.T, s *Store, g Goal) Goal {
	t.Helper()
	g, e := s.ApplyGoal(context.Background(), "t", "admin", "group", protocol.GroupGoalCommand{Action: "start", RequestID: "start", GoalID: g.ID, Revision: g.Revision, Title: "Release", Objective: "Deliver checked work", Acceptance: "two checks", Stages: []protocol.GroupGoalStageSpec{
		{Title: "Research", Acceptance: "source checked", Tasks: []protocol.GroupGoalTaskSpec{{Bot: "worker", Task: "check source"}}},
		{Title: "Review", Acceptance: "artifact checked", Tasks: []protocol.GroupGoalTaskSpec{{Bot: "worker", Task: "check artifact"}}},
	}}, "", false)
	if e != nil {
		t.Fatal(e)
	}
	return g
}
func goalCommand(s *Store, g Goal, action string, user bool) (Goal, error) {
	return s.ApplyGoal(context.Background(), g.Team, "main", g.Group, protocol.GroupGoalCommand{Action: action, GoalID: g.ID, Revision: g.Revision, RequestID: fmt.Sprintf("%s-%d", action, g.Revision), Evidence: "checked artifact", Summary: "delivered", Reason: "needs revision"}, "", user)
}
func finishGoalRun(t *testing.T, h *Host, p protocol.PromptRequest, outcome string) {
	t.Helper()
	if err := h.HandleEvent(protocol.Event{Type: protocol.EventSessionEnd, SessionID: p.SessionID, RunID: p.RunID, Outcome: outcome}); err != nil {
		t.Fatal(err)
	}
}

func TestGoalStagesPauseReviewReworkAndComplete(t *testing.T) {
	s, _ := groupFixture(t)
	ctx := context.Background()
	g := goalStart(t, s, goalDraft(t, s))
	rt := &testRuntime{}
	h := NewHost(s, rt)
	defer h.Disconnect()
	if _, err := goalCommand(s, g, "pass", true); !errors.Is(err, ErrGoalWork) {
		t.Fatal("passed pending work", err)
	}
	paused, err := goalCommand(s, g, "pause", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.DrainDeliveries(ctx); err != nil || len(rt.prompts) != 0 {
		t.Fatal("paused work dispatched", err)
	}
	if _, err := goalCommand(s, paused, "resume", false); !errors.Is(err, ErrGoalState) {
		t.Fatal("agent resumed user pause", err)
	}
	g, err = goalCommand(s, paused, "resume", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.DrainDeliveries(ctx); err != nil || len(rt.prompts) != 1 {
		t.Fatal(err, rt.prompts)
	}
	if !rt.creates[0].GroupConversation {
		t.Fatal("missing group capability")
	}
	if _, err := goalCommand(s, g, "rework", true); !errors.Is(err, ErrGoalWork) {
		t.Fatal("reworked active task", err)
	}
	finishGoalRun(t, h, rt.prompts[0], "failed")
	if _, err = h.DrainDeliveries(ctx); err != nil || len(rt.prompts) != 2 {
		t.Fatal("review missing", err)
	}
	if _, err = h.DrainDeliveries(ctx); err != nil || len(rt.prompts) != 2 {
		t.Fatal("duplicate review", err)
	}
	if _, err := goalCommand(s, g, "pass", true); !errors.Is(err, ErrGoalWork) {
		t.Fatal("passed failed task", err)
	}
	finishGoalRun(t, h, rt.prompts[1], "succeeded")
	g, err = goalCommand(s, g, "rework", true)
	if err != nil {
		t.Fatal(err)
	}
	if g.Plan.Stages[0].Attempt != 2 {
		t.Fatal(g)
	}
	manifest, err := s.GoalDeliveries(ctx, "t", "admin", g.ID)
	if err != nil || manifest[g.Plan.Stages[0].Tasks[0].Delivery].State != "pending" {
		t.Fatal(manifest, err)
	}
	if _, err := s.GoalDeliveries(ctx, "t", "outsider", g.ID); !errors.Is(err, ErrForbidden) {
		t.Fatal("foreign goal access", err)
	}
	if _, err = h.DrainDeliveries(ctx); err != nil || len(rt.prompts) != 3 {
		t.Fatal(err)
	}
	finishGoalRun(t, h, rt.prompts[2], "succeeded")
	g, err = goalCommand(s, g, "pass", true)
	if err != nil || g.Plan.Current != 1 {
		t.Fatal(g, err)
	}
	if _, err = h.DrainDeliveries(ctx); err != nil || len(rt.prompts) != 4 {
		t.Fatal(err)
	}
	finishGoalRun(t, h, rt.prompts[3], "succeeded")
	g, err = goalCommand(s, g, "pass", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.DrainDeliveries(ctx); err != nil || len(rt.prompts) != 5 {
		t.Fatal("final review missing", err)
	}
	finishGoalRun(t, h, rt.prompts[4], "succeeded")
	g, err = goalCommand(s, g, "complete", true)
	if err != nil || g.State != "completed" {
		t.Fatal(g, err)
	}
	if _, err = h.DrainDeliveries(ctx); err != nil || len(rt.prompts) != 5 {
		t.Fatal("replayed completed goal", err)
	}
}

func TestGoalAtomicCommandsACLAndEvidence(t *testing.T) {
	s, _ := groupFixture(t)
	ctx := context.Background()
	g := goalDraft(t, s)
	cmd := protocol.GroupGoalCommand{Action: "cancel", RequestID: "cancel", GoalID: g.ID, Revision: g.Revision, Reason: "stop"}
	if _, err := s.ApplyGoal(ctx, "t", "worker", "group", cmd, "", true); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	if _, err := s.ApplyGoal(ctx, "t", "admin", "group", cmd, "unknown-run", false); !errors.Is(err, ErrForbidden) {
		t.Fatal("unbound tool accepted", err)
	}
	for range 2 {
		if _, err := s.ApplyGoal(ctx, "t", "main", "group", cmd, "", true); err != nil {
			t.Fatal(err)
		}
	}
	cmd.Reason = "changed"
	if _, err := s.ApplyGoal(ctx, "t", "main", "group", cmd, "", true); !errors.Is(err, ErrConflict) {
		t.Fatal("retry changed payload", err)
	}
	posts, err := s.GroupPosts(ctx, "t", "main", "group", 0)
	if err != nil || len(posts) != 1 || posts[0].Deliveries[0].State != "cancelled" {
		t.Fatal(posts, err)
	}
	s2, _ := groupFixture(t)
	g = goalStart(t, s2, goalDraft(t, s2))
	cmd = protocol.GroupGoalCommand{Action: "pass", RequestID: "pass", GoalID: g.ID, Revision: g.Revision}
	if _, err := s2.ApplyGoal(ctx, "t", "main", "group", cmd, "", true); !errors.Is(err, ErrGoalConfig) {
		t.Fatal("no evidence accepted", err)
	}
	cmd.Action = "pause"
	cmd.Revision--
	if _, err := s2.ApplyGoal(ctx, "t", "main", "group", cmd, "", true); !errors.Is(err, ErrConflict) {
		t.Fatal("stale revision", err)
	}
	current, _ := s2.LatestGoal(ctx, "t", "main", "group")
	if current.Revision != g.Revision {
		t.Fatal("failed mutation changed goal")
	}
}

func TestGoalNativeAuthorityAndCancelAccepted(t *testing.T) {
	s, _ := groupFixture(t)
	g := goalDraft(t, s)
	rt := &testRuntime{}
	h := NewHost(s, rt)
	defer h.Disconnect()
	ctx := context.Background()
	if _, err := h.DrainDeliveries(ctx); err != nil {
		t.Fatal(err)
	}
	p := rt.prompts[0]
	if _, err := h.HandleTeamCall(ctx, p.SessionID, "wrong", "goal", map[string]any{"action": "show"}); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	if _, err := h.HandleTeamCall(ctx, p.SessionID, p.RunID, "goal", map[string]any{"action": "show", "actor": "main"}); err == nil {
		t.Fatal("tool accepted actor")
	}
	if _, err := h.HandleTeamCall(ctx, p.SessionID, p.RunID, "goal", map[string]any{"action": "show"}); err != nil {
		t.Fatal(err)
	}
	g, err := goalCommand(s, g, "cancel", true)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.CancelGoalRuns(ctx, "t", "main", g.ID, ""); err != nil || len(rt.aborts) != 1 {
		t.Fatal(err)
	}
	r, _ := s.Run(ctx, "t", p.RunID)
	if r.State != "cancelling" {
		t.Fatal("fabricated terminal", r)
	}
	finishGoalRun(t, h, p, "cancelled")
	if _, err := h.HandleTeamCall(ctx, p.SessionID, p.RunID, "goal", map[string]any{"action": "show"}); !errors.Is(err, ErrForbidden) {
		t.Fatal("late tool", err)
	}
}
