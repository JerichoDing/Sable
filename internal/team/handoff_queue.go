package team

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// All handoff advancement shares the group consumer. A child settles only
// after its last continuation ends, and one return waits for all siblings.
func (s *Store) progressHandoffs(ctx context.Context) (bool, error) {
	changed := false
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, "SELECT team_id,id FROM handoffs WHERE state='open' ORDER BY rowid DESC")
		if err != nil {
			return err
		}
		var keys [][2]string
		for rows.Next() {
			var k [2]string
			if err := rows.Scan(&k[0], &k[1]); err != nil {
				rows.Close()
				return err
			}
			keys = append(keys, k)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		for _, key := range keys {
			h, err := loadHandoff(ctx, tx, key[0], key[1])
			if err != nil {
				return err
			}
			if h.State != "open" {
				continue
			}
			var root, deliveryState, reason string
			if err := tx.QueryRowContext(ctx, `SELECT b.root_run,d.state,d.reason FROM handoff_batches b JOIN group_deliveries d ON d.team_id=b.team_id AND d.id=? WHERE b.team_id=? AND b.source_run=?`, h.Delivery, h.Team, h.SourceRun).Scan(&root, &deliveryState, &reason); err != nil {
				return err
			}
			if authErr := authorizeHandoffRoot(ctx, tx, h.Team, root, true); authErr != nil {
				if !errors.Is(authErr, ErrForbidden) {
					return authErr
				}
				reason = "所属目标已结束。"
				deliveryState = "cancelled"
			}
			if deliveryState == "cancelled" {
				if err := cancelHandoffTree(ctx, tx, h.Team, h.ID, reason); err != nil {
					return err
				}
				changed = true
				continue
			}
			var run, outcome string
			err = tx.QueryRowContext(ctx, `SELECT r.id,r.state FROM handoff_turns t JOIN runs r ON r.team_id=t.team_id AND r.id=t.run_id WHERE t.team_id=? AND t.work_id=? ORDER BY t.sequence DESC LIMIT 1`, h.Team, h.ID).Scan(&run, &outcome)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			if !terminal(outcome) {
				continue
			}
			var batchState, returnState string
			err = tx.QueryRowContext(ctx, `SELECT b.state,coalesce(d.state,'') FROM handoff_batches b LEFT JOIN group_deliveries d ON d.team_id=b.team_id AND d.id=b.return_delivery WHERE b.team_id=? AND b.source_run=?`, h.Team, run).Scan(&batchState, &returnState)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if returnState == "cancelled" {
				if err := cancelHandoffTree(ctx, tx, h.Team, h.ID, "子任务结果未能回传。"); err != nil {
					return err
				}
				changed = true
				continue
			}
			if err == nil && batchState != "cancelled" {
				continue
			}
			if _, err = tx.ExecContext(ctx, "UPDATE handoffs SET state='settled',result_run=? WHERE team_id=? AND id=? AND state='open'", run, h.Team, h.ID); err != nil {
				return err
			}
			if err = audit(ctx, tx, h.Team, "host", "handoff_settle", h.ID, run); err != nil {
				return err
			}
			changed = true
		}
		rows, err = tx.QueryContext(ctx, "SELECT team_id,source_run FROM handoff_batches WHERE state='waiting'")
		if err != nil {
			return err
		}
		keys = nil
		for rows.Next() {
			var k [2]string
			if err := rows.Scan(&k[0], &k[1]); err != nil {
				rows.Close()
				return err
			}
			keys = append(keys, k)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		for _, k := range keys {
			team, source := k[0], k[1]
			var group, bot, root, parent, outcome string
			if err := tx.QueryRowContext(ctx, `SELECT b.group_id,b.source_bot,b.root_run,coalesce(b.parent_work,''),r.state FROM handoff_batches b JOIN runs r ON r.team_id=b.team_id AND r.id=b.source_run WHERE b.team_id=? AND b.source_run=?`, team, source).Scan(&group, &bot, &root, &parent, &outcome); err != nil {
				return err
			}
			var open int
			if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM handoffs WHERE team_id=? AND source_run=? AND state='open'", team, source).Scan(&open); err != nil {
				return err
			}
			if !terminal(outcome) {
				continue
			}
			if outcome == "cancelled" || outcome == "abandoned" {
				if err := cancelHandoffBatch(ctx, tx, team, source, "来源运行已停止或人工结束。"); err != nil {
					return err
				}
				changed = true
				continue
			}
			if open != 0 {
				continue
			}
			authErr := authorizeHandoffRoot(ctx, tx, team, root, false)
			if errors.Is(authErr, ErrGoalPaused) {
				continue
			}
			if authErr == nil && parent != "" {
				p, err := loadHandoff(ctx, tx, team, parent)
				if err != nil {
					return err
				}
				if p.State != "open" {
					authErr = ErrForbidden
				}
			}
			room, err := loadGroup(ctx, tx, team, group)
			if err != nil {
				return err
			}
			target, err := goalMember(ctx, tx, room, bot)
			if authErr != nil || err != nil {
				if authErr != nil && !errors.Is(authErr, ErrForbidden) {
					return authErr
				}
				if err := cancelHandoffBatch(ctx, tx, team, source, "来源成员或目标权限已变化，未回传。"); err != nil {
					return err
				}
				changed = true
				continue
			}
			post := goalKey("handoff-return", team, source)
			text := fmt.Sprintf("[协作结果回传]\nBatch ID: %s\n你在该来源回合交出的任务均已结算。调用 group_handoff show 并提供 batchId 查看每项状态；对 settled 的交接调用 results，按 nextOffset 分页读取全部原始结果。取消、失败或缺失结果须明确说明，不能当作成功。综合结果继续原任务；所有子任务完成后再回复上游。", source)
			wakeParent := source
			var child string
			err = tx.QueryRowContext(ctx, `SELECT h.request_delivery FROM handoffs h JOIN bot_wakes w ON w.team_id=h.team_id AND w.run_id=h.request_delivery WHERE h.team_id=? AND h.source_run=? ORDER BY w.depth DESC,h.id LIMIT 1`, team, source).Scan(&child)
			if err == nil {
				wakeParent = child
			} else if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if err := queueAuthorizedGroupPost(ctx, tx, room, bot, post, text, "result", []Bot{target}, wakeParent); err != nil {
				if errors.Is(err, ErrWakeBudget) {
					if err := cancelHandoffBatch(ctx, tx, team, source, err.Error()); err != nil {
						return err
					}
					changed = true
					continue
				}
				return err
			}
			delivery := groupDeliveryID(team, post, bot)
			if _, err := tx.ExecContext(ctx, "UPDATE handoff_batches SET state='queued',return_delivery=? WHERE team_id=? AND source_run=?", delivery, team, source); err != nil {
				return err
			}
			if err := audit(ctx, tx, team, "host", "handoff_return", source, delivery); err != nil {
				return err
			}
			changed = true
		}
		return nil
	})
	return changed, err
}

func goalTaskOutcome(ctx context.Context, tx *sql.Tx, team, delivery string) (run, deliveryState, outcome string, ready bool, err error) {
	err = tx.QueryRowContext(ctx, `SELECT coalesce(d.run_id,''),d.state,coalesce(r.state,'') FROM group_deliveries d LEFT JOIN runs r ON r.team_id=d.team_id AND r.id=d.run_id WHERE d.team_id=? AND d.id=?`, team, delivery).Scan(&run, &deliveryState, &outcome)
	if err != nil {
		return
	}
	if deliveryState == "cancelled" {
		ready = true
		return
	}
	if run != "" {
		run, outcome, ready, err = effectiveTaskRun(ctx, tx, team, run)
	}
	return
}

func cancelHandoffTree(ctx context.Context, tx *sql.Tx, team, id, reason string) error {
	rows, err := tx.QueryContext(ctx, `WITH RECURSIVE branch(id) AS (SELECT id FROM handoffs WHERE team_id=? AND id=? UNION SELECT h.id FROM handoffs h JOIN branch b ON h.parent_id=b.id WHERE h.team_id=?) SELECT id FROM branch`, team, id, team)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, "UPDATE handoffs SET state='cancelled',reason=? WHERE team_id=? AND id=? AND state='open'", reason, team, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE group_deliveries SET state='cancelled',reason=? WHERE team_id=? AND state='pending' AND (id IN (SELECT request_delivery FROM handoffs WHERE team_id=? AND id=?) OR id IN (SELECT return_delivery FROM handoff_batches WHERE team_id=? AND parent_work=?))`, reason, team, team, id, team, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE handoff_batches SET state='cancelled' WHERE team_id=? AND parent_work=? AND state='waiting'", team, id); err != nil {
			return err
		}
	}
	return nil
}

func cancelHandoffBatch(ctx context.Context, tx *sql.Tx, team, source, reason string) error {
	rows, err := tx.QueryContext(ctx, "SELECT id FROM handoffs WHERE team_id=? AND source_run=? AND state='open'", team, source)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := cancelHandoffTree(ctx, tx, team, id, reason); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, "UPDATE handoff_batches SET state='cancelled' WHERE team_id=? AND source_run=? AND state='waiting'", team, source)
	return err
}

// A goal task can have several continuation turns. Until the latest turn has
// no waiting child batch, the initial succeeded Run is not task completion.
func effectiveTaskRun(ctx context.Context, tx *sql.Tx, team, root string) (string, string, bool, error) {
	run := root
	var continued string
	err := tx.QueryRowContext(ctx, "SELECT run_id FROM handoff_turns WHERE team_id=? AND root_run=? AND work_id IS NULL ORDER BY sequence DESC LIMIT 1", team, root).Scan(&continued)
	if err == nil {
		run = continued
	} else if !errors.Is(err, sql.ErrNoRows) {
		return "", "", false, err
	}
	var outcome string
	if err := tx.QueryRowContext(ctx, "SELECT state FROM runs WHERE team_id=? AND id=?", team, run).Scan(&outcome); err != nil {
		return "", "", false, err
	}
	var state, deliveryState string
	err = tx.QueryRowContext(ctx, `SELECT b.state,coalesce(d.state,'') FROM handoff_batches b LEFT JOIN group_deliveries d ON d.team_id=b.team_id AND d.id=b.return_delivery WHERE b.team_id=? AND b.source_run=?`, team, run).Scan(&state, &deliveryState)
	if errors.Is(err, sql.ErrNoRows) {
		return run, outcome, terminal(outcome), nil
	}
	if err != nil {
		return "", "", false, err
	}
	if state == "cancelled" || deliveryState == "cancelled" {
		return run, "cancelled", true, nil
	}
	return run, outcome, false, nil
}
