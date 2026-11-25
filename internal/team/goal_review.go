package team

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"mygo-pilot/internal/protocol"
)

// Stage settlement schedules one review per attempt. Pi decides whether the
// acceptance checks pass; Go only checks durable execution and queues work.
// Review posts contain references, not copies of SDK assistant messages.
func (s *Store) queueGoalReviews(ctx context.Context) (bool, error) {
	changed := false
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, "SELECT team_id,id FROM goals WHERE state='active'")
		if err != nil {
			return err
		}
		var keys [][2]string
		for rows.Next() {
			var key [2]string
			if err := rows.Scan(&key[0], &key[1]); err != nil {
				rows.Close()
				return err
			}
			keys = append(keys, key)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		for _, key := range keys {
			g, err := loadGoal(ctx, tx, key[0], key[1])
			if err != nil {
				return err
			}
			source := g.Plan.WakeSource
			kind, stageID, attempt := "final", "", int64(g.Plan.Counter)
			prompt := "全部阶段已通过。请核对各阶段证据及总验收条件；满足后调用 group_goal complete，提供 evidence 和 summary。"
			if g.Plan.Current < len(g.Plan.Stages) {
				stage := g.Plan.Stages[g.Plan.Current]
				ready := true
				for _, task := range stage.Tasks {
					run, _, _, settled, err := goalTaskOutcome(ctx, tx, g.Team, task.Delivery)
					if err == sql.ErrNoRows {
						ready = false
						break
					}
					if err != nil {
						return err
					}
					if run != "" {
						source = run
					}
					if !settled {
						ready = false
						break
					}
				}
				if !ready {
					continue
				}
				kind, stageID, attempt = "review", stage.ID, stage.Attempt
				prompt = fmt.Sprintf("阶段 %s 的任务已结束。调用 group_goal results 读取本阶段各 Run 的原始结果；根据验收条件核对证据。满足后 pass 并提供 evidence，否则 rework 并说明 reason，或向用户说明阻碍。不得把 failed/cancelled/abandoned 当作成功。", stage.Title)
			}
			var exists int
			if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM goal_posts WHERE team_id=? AND goal_id=? AND stage_id=? AND attempt=? AND kind=?", g.Team, g.ID, stageID, attempt, kind).Scan(&exists); err != nil {
				return err
			}
			if exists != 0 {
				continue
			}
			room, err := loadGroup(ctx, tx, g.Team, g.Group)
			if err != nil {
				return err
			}
			admin, err := goalMember(ctx, tx, room, room.Admin)
			if err != nil {
				return err
			}
			prompt = fmt.Sprintf("[目标评审]\nGoal ID: %s\n先调用 group_goal show 获取最新 revision 和目标。\n%s\n只在工具确认后报告目标状态。", g.ID, prompt)
			if err := queueGoalPost(ctx, tx, room, room.Admin, &g, stageID, kind, attempt, prompt, []Bot{admin}, source); err != nil {
				if errors.Is(err, ErrWakeBudget) {
					g.State = "paused"
					g.Plan.PausedByUser = true
					g.Plan.Reason = err.Error()
					g.Revision++
					if err := saveGoal(ctx, tx, g); err != nil {
						return err
					}
					changed = true
					continue
				}
				return err
			}
			changed = true
		}
		return nil
	})
	return changed, err
}

type GoalTaskResult struct {
	Bot      string                      `json:"bot"`
	Task     string                      `json:"task"`
	Run      string                      `json:"runId,omitempty"`
	State    string                      `json:"state"`
	Reason   string                      `json:"reason,omitempty"`
	Messages []protocol.RunResultMessage `json:"messages"`
}

// Results are resolved only for this goal's current task bindings, and are
// returned directly from the SDK without caching assistant text in SQLite.
func (h *Host) goalResults(ctx context.Context, b Context) ([]GoalTaskResult, error) {
	g, err := h.store.LatestGoal(ctx, b.Team, b.Bot, b.Conversation)
	if err != nil {
		return nil, err
	}
	if g.ID == "" || g.Plan.Current >= len(g.Plan.Stages) {
		return []GoalTaskResult{}, nil
	}
	out := []GoalTaskResult{}
	bytes := 0
	for _, task := range g.Plan.Stages[g.Plan.Current].Tasks {
		item := GoalTaskResult{Bot: task.Bot, Task: task.Task, Messages: []protocol.RunResultMessage{}}
		if task.Delivery == "" {
			item.State = "pending"
			out = append(out, item)
			continue
		}
		err := h.store.db.QueryRowContext(ctx, `SELECT coalesce(d.run_id,''),CASE WHEN d.state='accepted' THEN r.state ELSE d.state END,d.reason FROM group_deliveries d LEFT JOIN runs r ON r.team_id=d.team_id AND r.id=d.run_id WHERE d.team_id=? AND d.id=?`, g.Team, task.Delivery).Scan(&item.Run, &item.State, &item.Reason)
		if err != nil {
			return nil, err
		}
		ready := false
		if item.Run != "" {
			err = h.store.transaction(ctx, func(tx *sql.Tx) error {
				var e error
				item.Run, item.State, ready, e = effectiveTaskRun(ctx, tx, g.Team, item.Run)
				return e
			})
			if err != nil {
				return nil, err
			}
			if !ready {
				item.State = "waiting_handoff"
			}
		}
		if item.Run != "" && (item.State == "succeeded" || item.State == "failed" || item.State == "cancelled") {
			actual, err := h.store.Run(ctx, g.Team, item.Run)
			if err != nil {
				return nil, err
			}
			if actual.State != item.State {
				item.Reason = "交接回传已取消，任务未完成。"
				out = append(out, item)
				continue
			}
			var refs int
			if err := h.store.db.QueryRowContext(ctx, "SELECT count(*) FROM message_ledger WHERE team_id=? AND run_id=? AND role='assistant'", g.Team, item.Run).Scan(&refs); err != nil {
				return nil, err
			}
			seen := map[string]bool{}
			if refs == 0 {
				out = append(out, item)
				continue
			}
			for offset := 0; ; {
				page, err := h.ReadRunResult(ctx, g.Team, b.Bot, item.Run, offset, 1)
				if err != nil {
					return nil, err
				}
				for _, m := range page.Messages {
					if seen[m.EntryID] {
						return nil, ErrConflict
					}
					seen[m.EntryID] = true
					bytes += len(m.Text)
					if bytes > 2*1024*1024 {
						return nil, fmt.Errorf("阶段结果超过 2 MiB，请在成员会话核对后提供验收证据")
					}
					item.Messages = append(item.Messages, m)
				}
				if page.NextOffset < 0 {
					break
				}
				offset = page.NextOffset
			}
		}
		out = append(out, item)
	}
	return out, nil
}
