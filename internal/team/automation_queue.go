package team

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"sable/internal/orchestration/automation"
)

func authorizeAutomationDelivery(ctx context.Context, tx *sql.Tx, d AutomationDelivery, accepted bool) error {
	a, err := loadAutomation(ctx, tx, d.Team, d.Task)
	if err != nil {
		return err
	}
	if err = mainActor(ctx, tx, d.Team, d.Actor); err != nil {
		return err
	}
	var revision int64
	var bot string
	if err = tx.QueryRowContext(ctx, `SELECT b.id,b.revision FROM contexts c JOIN bots b ON b.team_id=c.team_id AND b.id=c.bot_id WHERE c.team_id=? AND c.id=?`, d.Team, d.Context).Scan(&bot, &revision); err != nil {
		return err
	}
	if bot != a.Bot || revision != d.BotRevision || d.CancelRequested {
		return ErrForbidden
	}
	if accepted {
		if d.State != "accepted" {
			return ErrForbidden
		}
		return nil // Configuration edits/pause affect future acceptance only.
	}
	if d.State != "pending" || a.Archived || a.ConfigRevision != d.TaskRevision || a.Actor != d.Actor {
		return ErrDeliveryStale
	}
	if a.Paused && !d.Manual {
		return ErrAutomationPaused
	}
	return nil
}

func acceptAutomationDelivery(ctx context.Context, tx *sql.Tx, req RunRequest, payload string) error {
	d, err := scanAutomationDelivery(tx.QueryRowContext(ctx, "SELECT "+automationDeliveryColumns+automationDeliveryFrom+" WHERE d.team_id=? AND d.id=?", req.Team, req.automationDelivery))
	if err != nil {
		return err
	}
	if req.delivery != "" || req.ID != d.ID || req.Request != d.ID || req.Actor != d.Actor || req.Context != d.Context || req.ExpectedBotRevision != d.BotRevision {
		return ErrForbidden
	}
	want, _, err := canonicalPayload([]byte(d.Payload))
	if err != nil {
		return err
	}
	if payload != want {
		return ErrConflict
	}
	if err = authorizeAutomationDelivery(ctx, tx, d, false); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE automation_deliveries SET state='accepted',run_id=?,accepted_at=? WHERE team_id=? AND id=? AND state='pending'", req.ID, time.Now().UnixMilli(), req.Team, d.ID)
	return err
}

func authorizeAutomationRun(ctx context.Context, tx *sql.Tx, team, actor, run string) error {
	d, err := scanAutomationDelivery(tx.QueryRowContext(ctx, "SELECT "+automationDeliveryColumns+automationDeliveryFrom+" WHERE d.team_id=? AND d.run_id=?", team, run))
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if actor != d.Actor {
		return ErrForbidden
	}
	return authorizeAutomationDelivery(ctx, tx, d, true)
}

// Called only under Host.deliveryMu, alongside group/Goal/Handoff dispatch.
func (h *Host) drainAutomationDeliveries(ctx context.Context) (bool, error) {
	changed := false
	rows, err := h.store.db.QueryContext(ctx, "SELECT "+automationDeliveryColumns+automationDeliveryFrom+" WHERE d.state='pending' ORDER BY d.sequence")
	if err != nil {
		return false, err
	}
	var pending []AutomationDelivery
	for rows.Next() {
		d, err := scanAutomationDelivery(rows)
		if err != nil {
			rows.Close()
			return false, err
		}
		pending = append(pending, d)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return false, err
	}
	var result error
	blocked := map[string]bool{}
	for _, d := range pending {
		if ctx.Err() != nil {
			return changed, errors.Join(result, ctx.Err())
		}
		select {
		case <-h.queueStop:
			return changed, result
		default:
		}
		key := runKey(d.Team, d.Context)
		if blocked[key] {
			continue
		}
		err := h.store.transaction(ctx, func(tx *sql.Tx) error { return authorizeAutomationDelivery(ctx, tx, d, false) })
		if err == nil {
			var prompt Prompt
			err = json.Unmarshal([]byte(d.Payload), &prompt)
			if err == nil {
				var r Run
				r, err = h.submitIntent(ctx, d.Team, d.Actor, d.Context, d.ID, d.ID, "", prompt, "", d.ID, true)
				err = errors.Join(err, h.notifyQueuedResult(ctx, d.Team, d.Context, r))
			}
		}
		if errors.Is(err, ErrAutomationPaused) {
			blocked[key] = true
			continue
		}
		if errors.Is(err, ErrContextBusy) {
			blocked[key] = true
			continue
		}
		if errors.Is(err, ErrForbidden) || errors.Is(err, ErrDeliveryStale) || errors.Is(err, ErrConflict) {
			err = h.store.transaction(ctx, func(tx *sql.Tx) error {
				_, err := tx.ExecContext(ctx, `UPDATE automation_deliveries SET state='cancelled',cancel_requested=1,reason='任务权限或 Bot 配置已变化，请核对后重新运行。' WHERE team_id=? AND id=? AND state='pending'`, d.Team, d.ID)
				if err != nil {
					return err
				}
				_, err = tx.ExecContext(ctx, `UPDATE bot_automations SET enabled=0,attention='任务权限或 Bot 配置已变化，请核对后保存。' WHERE team_id=? AND id=? AND archived=0`, d.Team, d.Task)
				return err
			})
		}
		changed = true
		if err != nil {
			blocked[key] = true
			result = errors.Join(result, err)
		}
	}
	return changed, result
}

func (h *Host) cancelAttachedAutomations(ctx context.Context) error {
	rows, err := h.store.db.QueryContext(ctx, `SELECT d.team_id,d.run_id,c.bot_id FROM automation_deliveries d JOIN runs r ON r.team_id=d.team_id AND r.id=d.run_id JOIN contexts c ON c.team_id=d.team_id AND c.id=d.context_id WHERE d.cancel_requested=1 AND r.state IN ('accepted','running','cancelling')`)
	if err != nil {
		return err
	}
	var keys [][3]string
	for rows.Next() {
		var key [3]string
		if err := rows.Scan(&key[0], &key[1], &key[2]); err != nil {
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
	var result error
	for _, key := range keys {
		h.mu.Lock()
		attached := h.active[runKey(key[0], key[1])] != nil
		h.mu.Unlock()
		if attached {
			result = errors.Join(result, h.Cancel(ctx, key[0], key[2], key[1]))
		}
	}
	return result
}

// On reconnect, retain already durable occurrences; skip missed timer slots.
// A missed one-shot needs explicit action, never an invented successful run.
func (s *Store) RecoverAutomationSchedules(ctx context.Context, now time.Time) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, "SELECT "+automationColumns+" FROM bot_automations WHERE archived=0 AND enabled=1 AND next_due>0 AND next_due<=?", now.UnixMilli())
		if err != nil {
			return err
		}
		var tasks []BotAutomation
		for rows.Next() {
			a, err := scanAutomation(rows)
			if err != nil {
				rows.Close()
				return err
			}
			tasks = append(tasks, a)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		for _, a := range tasks {
			if a.Spec.Sched == automation.Once {
				_, err = tx.ExecContext(ctx, "UPDATE bot_automations SET enabled=0,attention='一次性任务已过期，请核对后手动运行。' WHERE team_id=? AND id=?", a.Team, a.ID)
			} else {
				_, err = tx.ExecContext(ctx, "UPDATE bot_automations SET missed_since=CASE WHEN missed_since=0 THEN next_due ELSE missed_since END,next_due=? WHERE team_id=? AND id=?", timeMillis(automation.NextTrigger(a.Spec, now)), a.Team, a.ID)
				if err == nil {
					err = audit(ctx, tx, a.Team, "host", "skip_missed_automation", a.ID, a.NextDue.UTC().Format(time.RFC3339Nano))
				}
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
}

// Persist timeout intent against the acceptance timestamp, so restarting the
// host never gives an already accepted occurrence a fresh two-hour allowance.
func (s *Store) expireAutomationRuns(ctx context.Context, now time.Time) (bool, error) {
	changed := false
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT d.team_id,d.id FROM automation_deliveries d JOIN runs r ON r.team_id=d.team_id AND r.id=d.run_id WHERE d.cancel_requested=0 AND d.accepted_at>0 AND d.accepted_at<=? AND r.state IN ('accepted','running')`, now.Add(-2*time.Hour).UnixMilli())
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
			if _, err = tx.ExecContext(ctx, `UPDATE automation_deliveries SET cancel_requested=1,reason='本次运行超过两小时，已请求停止。' WHERE team_id=? AND id=?`, key[0], key[1]); err != nil {
				return err
			}
			if err = audit(ctx, tx, key[0], "host", "timeout_bot_automation", key[1], ""); err != nil {
				return err
			}
			changed = true
		}
		return nil
	})
	return changed, err
}

func (s *Store) holdFailedAutomations(ctx context.Context) (bool, error) {
	changed := false
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, "SELECT "+automationColumns+" FROM bot_automations WHERE enabled=1 AND archived=0")
		if err != nil {
			return err
		}
		var tasks []BotAutomation
		for rows.Next() {
			a, err := scanAutomation(rows)
			if err != nil {
				rows.Close()
				return err
			}
			tasks = append(tasks, a)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		for _, a := range tasks {
			results, err := tx.QueryContext(ctx, `SELECT r.state FROM automation_deliveries d JOIN runs r ON r.team_id=d.team_id AND r.id=d.run_id WHERE d.team_id=? AND d.task_id=? AND d.sequence>? ORDER BY d.sequence DESC LIMIT 5`, a.Team, a.ID, a.FailureReset)
			if err != nil {
				return err
			}
			count, all := 0, true
			for results.Next() {
				var state string
				if err := results.Scan(&state); err != nil {
					results.Close()
					return err
				}
				count++
				all = all && state == "failed"
			}
			err = results.Err()
			results.Close()
			if err != nil {
				return err
			}
			if count != 5 || !all {
				continue
			}
			if _, err = tx.ExecContext(ctx, `UPDATE bot_automations SET enabled=0,paused=1,revision=revision+1,attention='任务已连续失败五次，请检查原因后明确启用。' WHERE team_id=? AND id=?`, a.Team, a.ID); err != nil {
				return err
			}
			if err = audit(ctx, tx, a.Team, "host", "hold_failed_automation", a.ID, ""); err != nil {
				return err
			}
			changed = true
		}
		return nil
	})
	return changed, err
}
