package team

import (
	"context"
	"database/sql"
)

// Goal task navigation does not depend on the group's recent-message window.
func (s *Store) GoalDeliveries(ctx context.Context, team, actor, goal string) (map[string]GroupDelivery, error) {
	out := map[string]GroupDelivery{}
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		g, err := loadGoal(ctx, tx, team, goal)
		if err != nil {
			return err
		}
		if err := groupAuthority(ctx, tx, team, actor, g.Group, false); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT d.id,d.post_id,d.context_id,c.bot_id,d.bot_name,d.state,coalesce(d.run_id,''),coalesce(r.state,''),d.reason FROM goal_posts p JOIN group_deliveries d ON d.team_id=p.team_id AND d.post_id=p.post_id JOIN contexts c ON c.team_id=d.team_id AND c.id=d.context_id LEFT JOIN runs r ON r.team_id=d.team_id AND r.id=d.run_id WHERE p.team_id=? AND p.goal_id=?`, team, goal)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			d := GroupDelivery{Team: team}
			if err := rows.Scan(&d.ID, &d.Post, &d.Context, &d.Bot, &d.Name, &d.State, &d.Run, &d.Outcome, &d.Reason); err != nil {
				return err
			}
			out[d.ID] = d
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		for id, d := range out {
			if d.Run != "" {
				run, outcome, ready, err := effectiveTaskRun(ctx, tx, team, d.Run)
				if err != nil {
					return err
				}
				d.Run, d.Outcome = run, outcome
				if !ready && terminal(outcome) {
					d.Outcome = "waiting_handoff"
				}
				out[id] = d
			}
		}
		return nil
	})
	return out, err
}
