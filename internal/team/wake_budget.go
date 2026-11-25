package team

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
)

const maxWakeDepth, maxTaskWakes = 4, 16

var ErrWakeBudget = errors.New("本次任务已达到 Bot 自动唤醒上限（最多 4 跳，累计 16 次），请人工核对后发起新任务")

// The child key is the subsequent durable Run ID. Reserving outbox entries
// and their budgets in one transaction keeps retries and fan-out consistent.
func reserveWakes(ctx context.Context, tx *sql.Tx, team, parent string, children []string) error {
	if len(children) == 0 {
		return nil
	}
	if parent == "" {
		return errors.New("missing source run for an automatic wake")
	}
	root := parent
	var depth int
	err := tx.QueryRowContext(ctx, "SELECT root_id,depth FROM bot_wakes WHERE team_id=? AND run_id=?", team, parent).Scan(&root, &depth)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	var used int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM bot_wakes WHERE team_id=? AND root_id=? AND depth>0", team, root).Scan(&used); err != nil {
		return err
	}
	var fresh []string
	for _, id := range children {
		if slices.Contains(fresh, id) {
			continue
		}
		var prior string
		err := tx.QueryRowContext(ctx, "SELECT parent_id FROM bot_wakes WHERE team_id=? AND run_id=?", team, id).Scan(&prior)
		if err == nil {
			if prior != parent {
				return ErrConflict
			}
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		fresh = append(fresh, id)
	}
	if len(fresh) == 0 {
		return nil
	}
	if depth >= maxWakeDepth || used+len(fresh) > maxTaskWakes {
		return fmt.Errorf("%w：当前已分配 %d 次", ErrWakeBudget, used)
	}
	for _, id := range fresh {
		if _, err := tx.ExecContext(ctx, "INSERT INTO bot_wakes(team_id,run_id,root_id,parent_id,depth) VALUES (?,?,?,?,?)", team, id, root, parent, depth+1); err != nil {
			return err
		}
	}
	if depth+1 == maxWakeDepth || used+len(fresh) == maxTaskWakes {
		_, err := tx.ExecContext(ctx, `INSERT INTO wake_alerts(team_id,root_id,depth,total) VALUES(?,?,?,?)
			ON CONFLICT(team_id,root_id) DO UPDATE SET depth=max(depth,excluded.depth),total=max(total,excluded.total),seen=0 WHERE excluded.total>total`, team, root, depth+1, used+len(fresh))
		return err
	}
	return nil
}

func recordGroupWakes(ctx context.Context, tx *sql.Tx, g Group, post, parent string, targets []Bot) error {
	children := make([]string, 0, len(targets))
	for _, bot := range targets {
		children = append(children, groupDeliveryID(g.Team, post, bot.ID))
	}
	if parent != "" {
		return reserveWakes(ctx, tx, g.Team, parent, children)
	}
	// All recipients of one user post share a single task budget.
	for _, id := range children {
		if _, err := tx.ExecContext(ctx, "INSERT INTO bot_wakes(team_id,run_id,root_id,parent_id,depth) VALUES (?,?,?,'',0)", g.Team, id, "post:"+g.ID+":"+post); err != nil {
			return err
		}
	}
	return nil
}

type WakeAlert struct {
	Root         string
	Depth, Total int
}

func (s *Store) WakeAlerts(ctx context.Context, team string) ([]WakeAlert, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT root_id,depth,total FROM wake_alerts WHERE team_id=? AND seen=0 ORDER BY rowid DESC LIMIT 20", team)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []WakeAlert
	for rows.Next() {
		var item WakeAlert
		if err := rows.Scan(&item.Root, &item.Depth, &item.Total); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
func (s *Store) AcknowledgeWakeAlert(ctx context.Context, team, root string) error {
	_, err := s.db.ExecContext(ctx, "UPDATE wake_alerts SET seen=1 WHERE team_id=? AND root_id=?", team, root)
	return err
}
