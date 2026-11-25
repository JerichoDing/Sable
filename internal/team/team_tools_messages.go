package team

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"sable/internal/protocol"
)

func directContextID(teamID, botID string) string {
	return fmt.Sprintf("direct-%x", sha256.Sum256([]byte(teamID+"\x00"+botID)))
}

func ensureDirectContextTx(ctx context.Context, tx *sql.Tx, teamID, botID string) (string, error) {
	id := directContextID(teamID, botID)
	var owner string
	err := tx.QueryRowContext(ctx, "SELECT bot_id FROM contexts WHERE team_id=? AND id=?", teamID, id).Scan(&owner)
	if err == nil {
		if owner != botID {
			return "", ErrConflict
		}
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO conversations VALUES (?,?,'direct') ON CONFLICT(team_id,id) DO NOTHING", teamID, id); err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO contexts(team_id,id,conversation_id,bot_id) VALUES (?,?,?,?) ON CONFLICT(team_id,id) DO NOTHING", teamID, id, id, botID); err != nil {
		return "", err
	}
	return id, nil
}

func (h *Host) handleMessageBotCommand(ctx context.Context, caller Context, runID string, cmd protocol.TeamMessageCommand) (any, error) {
	if caller.Private {
		return nil, errors.New("私密 Bot 禁止向其他 Bot 主动发送外部协作消息")
	}
	body := strings.TrimSpace(cmd.Message)
	if body == "" || len(body) > 16000 {
		return nil, ErrHandoff
	}
	replyTo := cmd.ReplyTo
	if replyTo == "" {
		replyTo = "me"
	}
	if replyTo != "me" && replyTo != "user" {
		return nil, ErrHandoff
	}
	bots, err := h.store.Bots(ctx, caller.Team)
	if err != nil {
		return nil, err
	}
	target, ok := resolveBotTarget(bots, cmd.To)
	if !ok {
		return nil, errors.New("未找到目标 Bot：" + cmd.To)
	}
	if target.ID == caller.Bot {
		return nil, ErrHandoffCycle
	}
	if target.Private {
		return nil, ErrForbidden
	}
	reqKey := strings.TrimSpace(cmd.RequestID)
	if reqKey == "" {
		reqKey = rand.Text()
	} else {
		reqKey = runID + ":" + reqKey
	}
	msgID := fmt.Sprintf("bmsg-%x", sha256.Sum256([]byte(caller.Team+"\x00"+caller.Bot+"\x00"+reqKey)))[:28]
	now := time.Now().UnixMilli()
	err = h.store.transaction(ctx, func(tx *sql.Tx) error {
		var existingID, existingTo, existingBody string
		qErr := tx.QueryRowContext(ctx, "SELECT id,to_bot,body FROM bot_messages WHERE team_id=? AND from_bot=? AND request_key=?",
			caller.Team, caller.Bot, reqKey).Scan(&existingID, &existingTo, &existingBody)
		if qErr == nil {
			if existingTo != target.ID || existingBody != body {
				return ErrConflict
			}
			msgID = existingID
			return nil
		}
		if !errors.Is(qErr, sql.ErrNoRows) {
			return qErr
		}
		if err := reserveWakes(ctx, tx, caller.Team, runID, []string{msgID}); err != nil {
			return err
		}
		if _, err := ensureDirectContextTx(ctx, tx, caller.Team, target.ID); err != nil {
			return err
		}
		if _, err := ensureDirectContextTx(ctx, tx, caller.Team, caller.Bot); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO bot_messages(team_id,id,request_key,from_bot,to_bot,reply_to,body,state,created_at) VALUES (?,?,?,?,?,?,?,'pending',?)`,
			caller.Team, msgID, reqKey, caller.Bot, target.ID, replyTo, body, now); err != nil {
			return err
		}
		return audit(ctx, tx, caller.Team, caller.Bot, "message_bot", target.ID, msgID)
	})
	if err != nil {
		return nil, err
	}
	h.WakeDeliveries()
	return map[string]any{
		"messageId": msgID,
		"to":        target.ID,
		"toName":    target.Name,
		"replyTo":   replyTo,
		"state":     "queued",
	}, nil
}

func (h *Host) drainBotMessages(ctx context.Context) (bool, error) {
	changed := false
	var resultErr error

	// 1. Deliver completed replyTo='me' responses back to sender's direct context.
	replyRows, err := h.store.db.QueryContext(ctx, `SELECT m.team_id,m.id,m.from_bot,m.to_bot,coalesce(m.run_id,''),coalesce(r.state,''),coalesce(tb.name,m.to_bot)
		FROM bot_messages m
		LEFT JOIN runs r ON r.team_id=m.team_id AND r.id=m.run_id
		LEFT JOIN bots tb ON tb.team_id=m.team_id AND tb.id=m.to_bot
		WHERE m.state='accepted' AND m.reply_to='me' AND r.state IN ('succeeded','failed','cancelled','abandoned')
		ORDER BY m.sequence`)
	if err != nil {
		return false, err
	}
	type pendingReply struct {
		team, id, fromBot, toBot, runID, runState, toName string
	}
	var replies []pendingReply
	for replyRows.Next() {
		var pr pendingReply
		if err := replyRows.Scan(&pr.team, &pr.id, &pr.fromBot, &pr.toBot, &pr.runID, &pr.runState, &pr.toName); err != nil {
			replyRows.Close()
			return false, err
		}
		replies = append(replies, pr)
	}
	if err := replyRows.Err(); err != nil {
		replyRows.Close()
		return false, err
	}
	replyRows.Close()

	for _, pr := range replies {
		summary := fmt.Sprintf("任务状态：%s", pr.runState)
		if pr.runState == "succeeded" {
			if res, rErr := h.ReadRunResult(ctx, pr.team, pr.toBot, pr.runID, 0, 10); rErr == nil && len(res.Messages) > 0 {
				var parts []string
				for _, m := range res.Messages {
					if strings.TrimSpace(m.Text) != "" {
						parts = append(parts, m.Text)
					}
				}
				if len(parts) > 0 {
					summary = strings.Join(parts, "\n\n")
				}
			}
		}
		replyRunID := pr.id + "-reply"
		budgetErr := h.store.transaction(ctx, func(tx *sql.Tx) error {
			return reserveWakes(ctx, tx, pr.team, pr.runID, []string{replyRunID})
		})
		if errors.Is(budgetErr, ErrWakeBudget) {
			if _, err := h.store.db.ExecContext(ctx, "UPDATE bot_messages SET state='cancelled',reason=? WHERE team_id=? AND id=? AND state='accepted'", budgetErr.Error(), pr.team, pr.id); err != nil {
				return changed, err
			}
			changed = true
			continue
		}
		if budgetErr != nil {
			return changed, budgetErr
		}
		fromCtx := directContextID(pr.team, pr.fromBot)
		promptText := fmt.Sprintf("[来自团队成员 %s 的协作回复]\n%s", pr.toName, summary)
		r, sErr := h.submitIntent(ctx, pr.team, pr.fromBot, fromCtx, replyRunID, replyRunID, "", Prompt{Text: promptText}, "", "", true)
		if errors.Is(sErr, ErrContextBusy) {
			continue
		}
		if sErr == nil {
			_, _ = h.store.db.ExecContext(ctx, "UPDATE bot_messages SET state='replied',reply_run_id=? WHERE team_id=? AND id=?", r.ID, pr.team, pr.id)
			_ = h.notifyQueuedResult(ctx, pr.team, fromCtx, r)
			changed = true
		} else {
			resultErr = errors.Join(resultErr, sErr)
		}
	}

	// 2. Dispatch pending bot_messages to target Bot's direct context.
	rows, err := h.store.db.QueryContext(ctx, `SELECT m.team_id,m.id,m.from_bot,m.to_bot,m.reply_to,m.body,coalesce(fb.name,m.from_bot),coalesce(tb.is_private,0)
		FROM bot_messages m
		LEFT JOIN bots fb ON fb.team_id=m.team_id AND fb.id=m.from_bot
		LEFT JOIN bots tb ON tb.team_id=m.team_id AND tb.id=m.to_bot
		WHERE m.state='pending' ORDER BY m.sequence`)
	if err != nil {
		return changed, errors.Join(resultErr, err)
	}
	type queuedMsg struct {
		team, id, fromBot, toBot, replyTo, body, fromName string
		targetPrivate                                     int
	}
	var pending []queuedMsg
	for rows.Next() {
		var q queuedMsg
		if err := rows.Scan(&q.team, &q.id, &q.fromBot, &q.toBot, &q.replyTo, &q.body, &q.fromName, &q.targetPrivate); err != nil {
			rows.Close()
			return changed, errors.Join(resultErr, err)
		}
		pending = append(pending, q)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return changed, errors.Join(resultErr, err)
	}
	rows.Close()

	for _, q := range pending {
		if q.targetPrivate == 1 {
			_, _ = h.store.db.ExecContext(ctx, "UPDATE bot_messages SET state='cancelled',reason='目标已设为私密 Bot' WHERE team_id=? AND id=?", q.team, q.id)
			changed = true
			continue
		}
		toCtx := directContextID(q.team, q.toBot)
		header := fmt.Sprintf("[来自团队成员 %s 的协作消息]", q.fromName)
		if q.replyTo == "me" {
			header += "（完成后你的最终回复将自动回传给对方）"
		}
		r, sErr := h.submitIntent(ctx, q.team, q.toBot, toCtx, q.id, q.id, "", Prompt{Text: header + "\n" + q.body}, "", "", true)
		if errors.Is(sErr, ErrContextBusy) {
			continue
		}
		if sErr == nil {
			nextState := "accepted"
			if q.replyTo == "user" {
				nextState = "replied"
			}
			_, _ = h.store.db.ExecContext(ctx, "UPDATE bot_messages SET state=?,run_id=? WHERE team_id=? AND id=?", nextState, r.ID, q.team, q.id)
			_ = h.notifyQueuedResult(ctx, q.team, toCtx, r)
			changed = true
		} else {
			resultErr = errors.Join(resultErr, sErr)
		}
	}
	return changed, resultErr
}
