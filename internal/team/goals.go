package team

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"mygo-pilot/internal/protocol"
	"slices"
	"strings"
	"unicode/utf8"
)

var (
	ErrGoalConfig = errors.New("goal requires an objective, acceptance checks and member tasks")
	ErrGoalState  = errors.New("goal action is not valid in this state")
	ErrGoalPaused = errors.New("goal is paused")
	ErrGoalWork   = errors.New("goal work is incomplete or has unresolved outcomes")
)

type GoalTask struct {
	Bot      string `json:"bot"`
	Task     string `json:"task"`
	Delivery string `json:"delivery,omitempty"`
}
type GoalStage struct {
	ID         string     `json:"id"`
	Title      string     `json:"title"`
	Acceptance string     `json:"acceptance"`
	Tasks      []GoalTask `json:"tasks"`
	State      string     `json:"state"`
	Attempt    int64      `json:"attempt"`
	Evidence   string     `json:"evidence,omitempty"`
	Feedback   string     `json:"feedback,omitempty"`
}
type GoalPlan struct {
	WakeSource   string      `json:"wakeSource,omitempty"`
	Title        string      `json:"title"`
	Objective    string      `json:"objective"`
	Acceptance   string      `json:"acceptance"`
	Constraints  []string    `json:"constraints"`
	Stages       []GoalStage `json:"stages"`
	Current      int         `json:"current"`
	Counter      int         `json:"counter"`
	Evidence     string      `json:"evidence,omitempty"`
	Summary      string      `json:"summary,omitempty"`
	Reason       string      `json:"reason,omitempty"`
	PausedByUser bool        `json:"pausedByUser,omitempty"`
}
type Goal struct {
	Team     string   `json:"team"`
	ID       string   `json:"id"`
	Group    string   `json:"group"`
	State    string   `json:"state"`
	Revision int64    `json:"revision"`
	Plan     GoalPlan `json:"plan"`
}

func validGoalText(s string, max int) bool {
	return strings.TrimSpace(s) != "" && utf8.RuneCountInString(s) <= max
}
func goalKey(parts ...string) string {
	return fmt.Sprintf("goal-%x", sha256.Sum256([]byte(strings.Join(parts, "\x00"))))
}

func loadGoal(ctx context.Context, tx *sql.Tx, team, id string) (Goal, error) {
	g := Goal{Team: team, ID: id}
	var plan string
	err := tx.QueryRowContext(ctx, "SELECT group_id,state,revision,plan FROM goals WHERE team_id=? AND id=?", team, id).Scan(&g.Group, &g.State, &g.Revision, &plan)
	if err == nil {
		err = json.Unmarshal([]byte(plan), &g.Plan)
	}
	return g, err
}
func saveGoal(ctx context.Context, tx *sql.Tx, g Goal) error {
	plan, err := json.Marshal(g.Plan)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE goals SET state=?,revision=?,plan=? WHERE team_id=? AND id=?", g.State, g.Revision, string(plan), g.Team, g.ID)
	return err
}

// LatestGoal preserves finished goals rather than clearing/reusing their IDs.
func (s *Store) LatestGoal(ctx context.Context, team, actor, group string) (Goal, error) {
	var out Goal
	err := s.readSnapshot(ctx, func(tx *sql.Tx) error {
		if err := groupAuthority(ctx, tx, team, actor, group, false); err != nil {
			return err
		}
		var id string
		err := tx.QueryRowContext(ctx, "SELECT id FROM goals WHERE team_id=? AND group_id=? ORDER BY rowid DESC LIMIT 1", team, group).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		out, err = loadGoal(ctx, tx, team, id)
		return err
	})
	return out, err
}

// Goal reads the selected goal, including finished goals, within its group.
func (s *Store) Goal(ctx context.Context, team, actor, group, id string) (Goal, error) {
	var out Goal
	err := s.readSnapshot(ctx, func(tx *sql.Tx) error {
		if err := groupAuthority(ctx, tx, team, actor, group, false); err != nil {
			return err
		}
		var err error
		out, err = loadGoal(ctx, tx, team, id)
		if err == nil && out.Group != group {
			return ErrForbidden
		}
		return err
	})
	if err != nil {
		return Goal{}, err
	}
	return out, nil
}

type GoalSummary struct {
	ID, Title, State string
	Sequence         int64
}

// GoalHistory uses a stable creation cursor so new goals cannot shift pages.
func (s *Store) GoalHistory(ctx context.Context, team, actor, group string, before int64, limit int) ([]GoalSummary, error) {
	if before < 0 || limit < 1 || limit > 100 {
		return nil, ErrGoalConfig
	}
	var out []GoalSummary
	err := s.readSnapshot(ctx, func(tx *sql.Tx) error {
		if err := groupAuthority(ctx, tx, team, actor, group, false); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT rowid,id,state,json_extract(plan,'$.title') FROM goals WHERE team_id=? AND group_id=? AND (?=0 OR rowid<?) ORDER BY rowid DESC LIMIT ?`, team, group, before, before, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var g GoalSummary
			if err := rows.Scan(&g.Sequence, &g.ID, &g.State, &g.Title); err != nil {
				return err
			}
			out = append(out, g)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func goalMember(ctx context.Context, tx *sql.Tx, g Group, ref string) (Bot, error) {
	b := Bot{Team: g.Team}
	err := tx.QueryRowContext(ctx, `SELECT b.id,b.name FROM bots b JOIN group_members m ON m.team_id=b.team_id AND m.bot_id=b.id WHERE m.team_id=? AND m.group_id=? AND (b.id=? OR b.name=? COLLATE NOCASE) ORDER BY CASE WHEN b.id=? THEN 0 ELSE 1 END LIMIT 1`, g.Team, g.ID, ref, ref, ref).Scan(&b.ID, &b.Name)
	if errors.Is(err, sql.ErrNoRows) {
		return b, ErrGoalConfig
	}
	return b, err
}

func goalStages(ctx context.Context, tx *sql.Tx, group Group, g *Goal, specs []protocol.GroupGoalStageSpec) ([]GoalStage, error) {
	if len(specs) < 1 || len(specs) > 20 {
		return nil, ErrGoalConfig
	}
	var stages []GoalStage
	for _, spec := range specs {
		if !validGoalText(spec.Title, 80) || !validGoalText(spec.Acceptance, 2000) || len(spec.Tasks) < 1 || len(spec.Tasks) > 12 {
			return nil, ErrGoalConfig
		}
		g.Plan.Counter++
		st := GoalStage{ID: fmt.Sprintf("stage-%d", g.Plan.Counter), Title: strings.TrimSpace(spec.Title), Acceptance: strings.TrimSpace(spec.Acceptance), State: "pending", Attempt: 1}
		seen := map[string]bool{}
		for _, task := range spec.Tasks {
			if !validGoalText(task.Task, 4000) {
				return nil, ErrGoalConfig
			}
			b, err := goalMember(ctx, tx, group, task.Bot)
			if err != nil {
				return nil, err
			}
			if seen[b.ID] {
				return nil, ErrGoalConfig
			}
			seen[b.ID] = true
			st.Tasks = append(st.Tasks, GoalTask{Bot: b.ID, Task: strings.TrimSpace(task.Task)})
		}
		stages = append(stages, st)
	}
	return stages, nil
}

func goalPlanValid(cmd protocol.GroupGoalCommand) bool {
	if !validGoalText(cmd.Title, 80) || !validGoalText(cmd.Objective, 8000) || !validGoalText(cmd.Acceptance, 4000) || len(cmd.Constraints) > 20 {
		return false
	}
	for _, rule := range cmd.Constraints {
		if !validGoalText(rule, 1000) {
			return false
		}
	}
	return true
}

// ApplyGoal accepts only trusted product identities. sourceRun is supplied by
// the native bridge, user by the UI; neither can come from model arguments.
// Every mutation and generated post shares one transaction and retry receipt.
func (s *Store) ApplyGoal(ctx context.Context, team, actor, group string, cmd protocol.GroupGoalCommand, sourceRun string, user bool) (Goal, error) {
	if cmd.Action == "show" {
		return s.LatestGoal(ctx, team, actor, group)
	}
	var out Goal
	if !scopeID.MatchString(cmd.GoalID) || !scopeID.MatchString(cmd.RequestID) {
		return out, ErrGoalConfig
	}
	raw, _ := json.Marshal(struct {
		Command       protocol.GroupGoalCommand
		Actor, Source string
		User          bool
	}{cmd, actor, sourceRun, user})
	_, hash, err := canonicalPayload(raw)
	if err != nil {
		return out, err
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		if err := groupAuthority(ctx, tx, team, actor, group, true); err != nil {
			return err
		}
		if sourceRun != "" {
			var authorized int
			if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM runs r JOIN contexts c ON c.team_id=r.team_id AND c.id=r.context_id WHERE r.team_id=? AND r.id=? AND r.state='running' AND c.bot_id=? AND c.conversation_id=?`, team, sourceRun, actor, group).Scan(&authorized); err != nil {
				return err
			}
			if authorized != 1 {
				return ErrForbidden
			}
		}
		var oldHash, oldActor, receipt string
		err := tx.QueryRowContext(ctx, "SELECT payload_hash,actor,result FROM goal_commands WHERE team_id=? AND request_id=?", team, cmd.RequestID).Scan(&oldHash, &oldActor, &receipt)
		if err == nil {
			if oldHash != hash || oldActor != actor {
				return ErrConflict
			}
			return json.Unmarshal([]byte(receipt), &out)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		room, err := loadGroup(ctx, tx, team, group)
		if err != nil {
			return err
		}
		g, err := loadGoal(ctx, tx, team, cmd.GoalID)
		if cmd.Action == "draft" {
			if !errors.Is(err, sql.ErrNoRows) {
				if err != nil {
					return err
				}
				return ErrConflict
			}
			if !validGoalText(cmd.Objective, 8000) || !validGoalText(cmd.Title, 80) {
				return ErrGoalConfig
			}
			var live int
			if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM goals WHERE team_id=? AND group_id=? AND state IN ('draft','active','paused')", team, group).Scan(&live); err != nil {
				return err
			}
			if live != 0 {
				return ErrGoalState
			}
			g = Goal{Team: team, ID: cmd.GoalID, Group: group, State: "draft", Revision: 1, Plan: GoalPlan{Title: strings.TrimSpace(cmd.Title), Objective: strings.TrimSpace(cmd.Objective), Constraints: []string{}, Stages: []GoalStage{}}}
			data, _ := json.Marshal(g.Plan)
			if _, err := tx.ExecContext(ctx, "INSERT INTO goals(team_id,id,group_id,state,revision,plan) VALUES (?,?,?,'draft',1,?)", team, g.ID, group, string(data)); err != nil {
				return err
			}
			admin, err := goalMember(ctx, tx, room, room.Admin)
			if err != nil {
				return err
			}
			text := fmt.Sprintf("[目标草案]\nGoal ID: %s\nRevision: %d\n标题：%s\n目标：%s\n请核对目标与验收条件。需要用户决定时使用 ask_user；确定后调用 group_goal start，提供目标、总验收条件、约束和按顺序的阶段（每阶段验收条件及当前群成员任务）。不要用正文声明已建立目标。", g.ID, g.Revision, g.Plan.Title, g.Plan.Objective)
			if err := queueGoalPost(ctx, tx, room, actor, &g, "", "draft", 0, text, []Bot{admin}, sourceRun); err != nil {
				return err
			}
		} else {
			if err != nil {
				return err
			}
			if g.Group != group {
				return ErrForbidden
			}
			if g.Revision != cmd.Revision {
				return ErrConflict
			}
			switch cmd.Action {
			case "start":
				if g.State != "draft" {
					return ErrGoalState
				}
				if !goalPlanValid(cmd) {
					return ErrGoalConfig
				}
				if err := cancelGoalPending(ctx, tx, g, "目标计划已建立。"); err != nil {
					return err
				}
				stages, err := goalStages(ctx, tx, room, &g, cmd.Stages)
				if err != nil {
					return err
				}
				g.Plan.Title, g.Plan.Objective, g.Plan.Acceptance = cmd.Title, cmd.Objective, cmd.Acceptance
				g.Plan.Constraints, g.Plan.Stages, g.Plan.Current = slices.Clone(cmd.Constraints), stages, 0
				g.State = "active"
			case "pause":
				if g.State != "active" {
					return ErrGoalState
				}
				g.State = "paused"
				g.Plan.PausedByUser = user
			case "resume":
				if g.State != "paused" || g.Plan.PausedByUser && !user {
					return ErrGoalState
				}
				g.State = "active"
				g.Plan.PausedByUser = false
			case "cancel":
				if g.State != "draft" && g.State != "active" && g.State != "paused" {
					return ErrGoalState
				}
				if !validGoalText(cmd.Reason, 2000) {
					return ErrGoalConfig
				}
				g.State, g.Plan.Reason = "cancelled", cmd.Reason
				if err := cancelGoalPending(ctx, tx, g, "目标已取消："+cmd.Reason); err != nil {
					return err
				}
			case "pass":
				if g.State != "active" || g.Plan.Current >= len(g.Plan.Stages) {
					return ErrGoalState
				}
				if !validGoalText(cmd.Evidence, 8000) {
					return ErrGoalConfig
				}
				stage := &g.Plan.Stages[g.Plan.Current]
				if err := goalStageSettled(ctx, tx, g, *stage, true); err != nil {
					return err
				}
				if err := cancelGoalPending(ctx, tx, g, "阶段已验收。"); err != nil {
					return err
				}
				stage.State, stage.Evidence = "passed", cmd.Evidence
				g.Plan.Current++
			case "rework":
				if g.State != "active" || g.Plan.Current >= len(g.Plan.Stages) {
					return ErrGoalState
				}
				if !validGoalText(cmd.Reason, 4000) {
					return ErrGoalConfig
				}
				stage := &g.Plan.Stages[g.Plan.Current]
				if err := goalStageSettled(ctx, tx, g, *stage, false); err != nil {
					return err
				}
				if err := cancelGoalPending(ctx, tx, g, "阶段进入新的返工批次。"); err != nil {
					return err
				}
				stage.Attempt++
				stage.Feedback = cmd.Reason
				for i := range stage.Tasks {
					stage.Tasks[i].Delivery = ""
				}
			case "revise":
				if g.State != "active" && g.State != "paused" {
					return ErrGoalState
				}
				if !goalPlanValid(cmd) || !validGoalText(cmd.Reason, 4000) {
					return ErrGoalConfig
				}
				if g.Plan.Current < len(g.Plan.Stages) {
					if err := goalStageSettled(ctx, tx, g, g.Plan.Stages[g.Plan.Current], false); err != nil {
						return err
					}
				}
				if err := cancelGoalPending(ctx, tx, g, "目标计划已修订。"); err != nil {
					return err
				}
				stages, err := goalStages(ctx, tx, room, &g, cmd.Stages)
				if err != nil {
					return err
				}
				g.Plan.Stages = append(slices.Clone(g.Plan.Stages[:g.Plan.Current]), stages...)
				g.Plan.Title, g.Plan.Objective, g.Plan.Acceptance, g.Plan.Reason = cmd.Title, cmd.Objective, cmd.Acceptance, cmd.Reason
				g.Plan.Constraints = slices.Clone(cmd.Constraints)
			case "complete":
				if g.State != "active" || g.Plan.Current != len(g.Plan.Stages) || len(g.Plan.Stages) == 0 {
					return ErrGoalState
				}
				if !validGoalText(cmd.Evidence, 8000) || !validGoalText(cmd.Summary, 8000) {
					return ErrGoalConfig
				}
				for _, stage := range g.Plan.Stages {
					if stage.State != "passed" {
						return ErrGoalWork
					}
				}
				g.State, g.Plan.Evidence, g.Plan.Summary = "completed", cmd.Evidence, cmd.Summary
				if err := cancelGoalPending(ctx, tx, g, "目标已验收完成。"); err != nil {
					return err
				}
			default:
				return ErrGoalState
			}
			g.Revision++
			if g.State == "active" && (cmd.Action == "start" || cmd.Action == "pass" || cmd.Action == "rework" || cmd.Action == "revise" || cmd.Action == "resume") {
				if err := queueGoalStage(ctx, tx, room, actor, &g, sourceRun); err != nil {
					return err
				}
			}
			g.Plan.WakeSource = sourceRun
			if err := saveGoal(ctx, tx, g); err != nil {
				return err
			}
		}
		result, err := json.Marshal(g)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO goal_commands(team_id,request_id,actor,goal_id,payload_hash,result) VALUES (?,?,?,?,?,?)", team, cmd.RequestID, actor, g.ID, hash, string(result)); err != nil {
			return err
		}
		if err := audit(ctx, tx, team, actor, "goal_"+cmd.Action, g.ID, cmd.RequestID); err != nil {
			return err
		}
		out = g
		return nil
	})
	if err != nil {
		return Goal{}, err
	}
	return out, nil
}

func queueGoalPost(ctx context.Context, tx *sql.Tx, room Group, actor string, g *Goal, stage, kind string, attempt int64, text string, targets []Bot, source ...string) error {
	ids := []string{g.Team, g.ID, stage, kind, fmt.Sprint(attempt)}
	for _, b := range targets {
		ids = append(ids, b.ID)
	}
	id := goalKey(ids...)
	if err := queueGroupPost(ctx, tx, room, actor, id, text, "goal", targets, source...); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "INSERT INTO goal_posts(team_id,goal_id,group_id,post_id,stage_id,attempt,kind) VALUES (?,?,?,?,?,?,?)", g.Team, g.ID, g.Group, id, stage, attempt, kind)
	return err
}

func queueGoalStage(ctx context.Context, tx *sql.Tx, room Group, actor string, g *Goal, source string) error {
	if g.Plan.Current >= len(g.Plan.Stages) {
		return nil
	}
	stage := &g.Plan.Stages[g.Plan.Current]
	stage.State = "active"
	for i := range stage.Tasks {
		task := &stage.Tasks[i]
		if task.Delivery != "" {
			continue
		}
		b, err := goalMember(ctx, tx, room, task.Bot)
		if err != nil {
			return err
		}
		text := fmt.Sprintf("[目标阶段任务]\nGoal ID: %s\n目标：%s\n总验收：%s\n约束：%s\n阶段 %d：%s\n阶段验收：%s\n你的任务：%s\n返工反馈：%s\n完成后报告结果和证据；由群 Admin 核对阶段验收。", g.ID, g.Plan.Objective, g.Plan.Acceptance, strings.Join(g.Plan.Constraints, "；"), g.Plan.Current+1, stage.Title, stage.Acceptance, task.Task, stage.Feedback)
		if err := queueGoalPost(ctx, tx, room, actor, g, stage.ID, "task", stage.Attempt, text, []Bot{b}, source); err != nil {
			return err
		}
		post := goalKey(g.Team, g.ID, stage.ID, "task", fmt.Sprint(stage.Attempt), b.ID)
		task.Delivery = groupDeliveryID(g.Team, post, b.ID)
	}
	return nil
}

func goalStageSettled(ctx context.Context, tx *sql.Tx, g Goal, stage GoalStage, success bool) error {
	for _, task := range stage.Tasks {
		if task.Delivery == "" && !success {
			continue
		}
		_, state, outcome, ready, err := goalTaskOutcome(ctx, tx, g.Team, task.Delivery)
		if err != nil {
			return ErrGoalWork
		}
		if success && (!ready || outcome != "succeeded") || !success && state != "cancelled" && state != "pending" && (!ready || !terminal(outcome)) {
			return ErrGoalWork
		}
	}
	return nil
}

func cancelGoalPending(ctx context.Context, tx *sql.Tx, g Goal, reason string) error {
	_, err := tx.ExecContext(ctx, `UPDATE group_deliveries SET state='cancelled',reason=? WHERE team_id=? AND state='pending' AND post_id IN (SELECT post_id FROM goal_posts WHERE team_id=? AND goal_id=?)`, reason, g.Team, g.Team, g.ID)
	return err
}

func authorizeGoalDelivery(ctx context.Context, tx *sql.Tx, team, delivery string) error {
	var state, kind string
	err := tx.QueryRowContext(ctx, `SELECT g.state,p.kind FROM group_deliveries d JOIN goal_posts p ON p.team_id=d.team_id AND p.post_id=d.post_id JOIN goals g ON g.team_id=p.team_id AND g.id=p.goal_id WHERE d.team_id=? AND d.id=?`, team, delivery).Scan(&state, &kind)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if state == "paused" {
		return ErrGoalPaused
	}
	if state == "active" || state == "draft" && kind == "draft" {
		return nil
	}
	return ErrDeliveryStale
}
