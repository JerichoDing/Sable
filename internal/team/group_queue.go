package team

import (
	"context"
	"database/sql"
	"errors"
	"mygo-pilot/internal/protocol"
	"time"
)

type pendingDelivery struct {
	team, id, actor, context, text, group, kind string
	revision                                    int64
}

// StartDeliveries is called only after the transport event consumer is attached.
// One connection owns one consumer; no timer or UI render can replay accepted work.
func (h *Host) StartDeliveries(changed func(error), observer func(context.Context, Context, Run, *protocol.SessionResponse) error) {
	h.queueOnce.Do(func() {
		h.mu.Lock()
		h.deliveryObserver = observer
		h.mu.Unlock()
		go func() {
			// Timer work is only a durable producer. Dispatch stays in this one
			// consumer and the same delivery mutex as group/Goal/Handoff work.
			scheduleReady := false
			recoverSchedule := func() {
				err := h.store.RecoverAutomationSchedules(context.Background(), time.Now())
				scheduleReady = err == nil
				if err != nil && changed != nil {
					changed(err)
				}
			}
			recoverSchedule()
			const schedulePoll = 20 * time.Second
			lastPoll := time.Now().UnixMilli()
			ticker := time.NewTicker(schedulePoll)
			defer ticker.Stop()
			for {
				select {
				case <-h.queueStop:
					return
				case <-ticker.C:
					now := time.Now()
					gap := now.UnixMilli() - lastPoll
					lastPoll = now.UnixMilli()
					if !scheduleReady || gap > 2*schedulePoll.Milliseconds() {
						recoverSchedule()
						if scheduleReady && changed != nil {
							changed(nil)
						}
						continue
					}
					_, err := h.store.QueueDueAutomations(context.Background(), time.Now())
					if err != nil && changed != nil {
						changed(err)
					}
					h.WakeDeliveries() // Also observes durable deadlines/cancellation.
				case <-h.queueWake:
					didChange, err := h.DrainDeliveries(context.Background())
					if changed != nil && (didChange || err != nil) {
						changed(err)
					}
				}
			}
		}()
		h.WakeDeliveries()
	})
}

func (h *Host) WakeDeliveries() {
	select {
	case h.queueWake <- struct{}{}:
	default:
	}
}

// DrainDeliveries serializes acceptance, while independent contexts can execute
// concurrently in Pi. Busy/unknown contexts keep FIFO order until resolved.
// Transport errors after acceptance are never retried by this queue.
func (h *Host) DrainDeliveries(ctx context.Context) (bool, error) {
	h.deliveryMu.Lock()
	defer h.deliveryMu.Unlock()
	select {
	case <-h.queueStop:
		return false, nil
	default:
	}
	changed, autoErr := h.store.holdUnknownAutomations(ctx)
	if autoErr == nil {
		limited, err := h.store.holdFailedAutomations(ctx)
		changed, autoErr = changed || limited, err
	}
	if autoErr == nil {
		expired, err := h.store.expireAutomationRuns(ctx, time.Now())
		changed, autoErr = changed || expired, err
	}
	handoffChanged, handoffErr := h.store.progressHandoffs(ctx)
	changed = changed || handoffChanged
	cancelErr := errors.Join(h.cancelAttachedHandoffs(ctx), h.cancelAttachedAutomations(ctx))
	// Keep a failed automation preflight closed while other queues still drain.
	if autoErr == nil {
		started, err := h.drainAutomationDeliveries(ctx)
		changed, autoErr = changed || started, err
	}
	msgChanged, msgErr := h.drainBotMessages(ctx)
	changed = changed || msgChanged
	if changed {
		h.WakeDeliveries()
	}
	reviewChanged, reviewErr := h.store.queueGoalReviews(ctx)
	changed = changed || reviewChanged
	result := errors.Join(autoErr, handoffErr, cancelErr, msgErr, reviewErr)
	rows, err := h.store.db.QueryContext(ctx, `SELECT d.team_id,d.id,p.actor,d.context_id,p.body,p.group_id,p.group_revision,p.kind FROM group_deliveries d JOIN group_posts p ON p.team_id=d.team_id AND p.id=d.post_id WHERE d.state='pending' ORDER BY p.sequence,d.rowid`)
	if err != nil {
		return changed, errors.Join(result, err)
	}
	var pending []pendingDelivery
	for rows.Next() {
		var d pendingDelivery
		if err := rows.Scan(&d.team, &d.id, &d.actor, &d.context, &d.text, &d.group, &d.revision, &d.kind); err != nil {
			rows.Close()
			return changed, errors.Join(result, err)
		}
		pending = append(pending, d)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return changed, errors.Join(result, err)
	}
	blocked := map[string]bool{}

	for _, d := range pending {
		select {
		case <-h.queueStop:
			return changed, result
		default:
		}
		if ctx.Err() != nil {
			return changed, errors.Join(result, ctx.Err())
		}
		key := runKey(d.team, d.context)
		if blocked[key] {
			continue
		}
		err := h.store.transaction(ctx, func(tx *sql.Tx) error {
			handoff, err := authorizeHandoffDelivery(ctx, tx, d.team, d.actor, d.context, d.id, false)
			if err != nil {
				return err
			}
			if !handoff {
				if err := groupAuthority(ctx, tx, d.team, d.actor, d.group, true); err != nil {
					return err
				}
			}
			var revision int64
			if err := tx.QueryRowContext(ctx, "SELECT delivery_revision FROM groups WHERE team_id=? AND id=?", d.team, d.group).Scan(&revision); err != nil {
				return err
			}
			if revision != d.revision {
				return ErrDeliveryStale
			}
			if err := authorizeGoalDelivery(ctx, tx, d.team, d.id); err != nil {
				return err
			}
			return authorizeDeliveryContext(ctx, tx, d.team, d.actor, d.context, d.id, false)
		})
		if err == nil {
			var r Run
			r, err = h.submit(ctx, d.team, d.actor, d.context, d.id, d.id, "", Prompt{Text: d.text}, d.id)
			err = errors.Join(err, h.notifyQueuedResult(ctx, d.team, d.context, r))
		}
		if errors.Is(err, ErrGoalPaused) {
			continue
		}
		if errors.Is(err, ErrContextBusy) {
			blocked[key] = true
			continue
		}
		if errors.Is(err, ErrDeliveryStale) || errors.Is(err, ErrForbidden) {
			reason := "群配置或发起者权限已变化，请确认后重新发送。"
			if d.kind != "user" {
				reason = "需要处理：群配置或授权已变化，本次协作投递已停止。请在关联目标或交接记录核对成员与后续任务。"
			}
			err = h.store.transaction(ctx, func(tx *sql.Tx) error {
				updated, err := tx.ExecContext(ctx, "UPDATE group_deliveries SET state='cancelled',reason=? WHERE team_id=? AND id=? AND state='pending'", reason, d.team, d.id)
				if err != nil {
					return err
				}
				count, err := updated.RowsAffected()
				if err != nil || count == 0 {
					return err
				}
				return audit(ctx, tx, d.team, "host", "cancel_group_delivery", d.id, d.id)
			})
			// A cancelled task may make its goal ready for an Admin review.
			if err == nil {
				h.WakeDeliveries()
			}
		}
		changed = true
		if err != nil {
			blocked[key] = true
			result = errors.Join(result, err)
		}
	}
	return changed, result
}

// Publish failures that occur before a sidecar event exists, so a registered
// background view never stays in a permanent preparing state.
func (h *Host) notifyQueuedResult(ctx context.Context, team, contextID string, r Run) error {
	h.mu.Lock()
	observer, closed := h.deliveryObserver, h.closed
	h.mu.Unlock()
	if observer == nil || closed || r.ID == "" || r.State == "accepted" {
		return nil
	}
	var owner string
	if err := h.store.db.QueryRowContext(ctx, "SELECT bot_id FROM contexts WHERE team_id=? AND id=?", team, contextID).Scan(&owner); err != nil {
		return err
	}
	b, err := h.store.ContextBinding(ctx, team, owner, contextID)
	if err != nil {
		return err
	}
	return observer(ctx, b, r, nil)
}
