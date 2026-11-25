package team

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"sable/internal/protocol"
)

func decodeStrictCommand[T any](args any, dst *T) error {
	data, err := json.Marshal(args)
	if err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return ErrConflict
	}
	return nil
}

func (h *Host) handleRosterAndTeamToolCall(ctx context.Context, b Context, runID, action string, args any) (any, error) {
	switch action {
	case "roster":
		return h.teamRosterView(ctx, b)
	case "models":
		return h.teamModelsView(ctx)
	case "bot":
		var cmd protocol.TeamBotCommand
		if err := decodeStrictCommand(args, &cmd); err != nil {
			return nil, err
		}
		return h.handleTeamBotCommand(ctx, b, runID, cmd)
	case "message_bot":
		var cmd protocol.TeamMessageCommand
		if err := decodeStrictCommand(args, &cmd); err != nil {
			return nil, err
		}
		return h.handleMessageBotCommand(ctx, b, runID, cmd)
	case "group_manage":
		var cmd protocol.TeamGroupCommand
		if err := decodeStrictCommand(args, &cmd); err != nil {
			return nil, err
		}
		return h.handleGroupManageCommand(ctx, b, runID, cmd)
	case "secret":
		var cmd protocol.TeamSecretCommand
		if err := decodeStrictCommand(args, &cmd); err != nil {
			return nil, err
		}
		return h.handleSecretToolCommand(ctx, b, cmd)
	default:
		return nil, errors.New("unknown team action")
	}
}

func (h *Host) teamRosterView(ctx context.Context, caller Context) (any, error) {
	bots, err := h.store.Bots(ctx, caller.Team)
	if err != nil {
		return nil, err
	}
	sections, err := h.store.Sections(ctx, caller.Team)
	if err != nil {
		return nil, err
	}
	groups, err := h.store.Groups(ctx, caller.Team, caller.Bot)
	if err != nil {
		return nil, err
	}
	type botItem struct {
		ID           string `json:"id"`
		Name         string `json:"name"`
		Role         string `json:"role"`
		RoleTitle    string `json:"roleTitle,omitempty"`
		Instructions string `json:"instructions,omitempty"`
		Model        string `json:"model,omitempty"`
		SectionID    string `json:"sectionId,omitempty"`
		State        string `json:"state"`
		Private      bool   `json:"private,omitempty"`
		Self         bool   `json:"self,omitempty"`
	}
	var roster []botItem
	for _, m := range bots {
		if m.Hidden && m.ID != caller.Bot {
			continue
		}
		if m.Private && m.ID != caller.Bot {
			// Mask private Bot instructions, model and run details from other Bots.
			roster = append(roster, botItem{
				ID:      m.ID,
				Name:    m.Name,
				Role:    m.Role,
				Private: true,
				State:   "private",
			})
			continue
		}
		state := m.RunState
		if state == "" {
			state = "idle"
		}
		roster = append(roster, botItem{
			ID:           m.ID,
			Name:         m.Name,
			Role:         m.Role,
			RoleTitle:    m.RoleTitle,
			Instructions: m.Instructions,
			Model:        m.Model,
			SectionID:    m.SectionID,
			State:        state,
			Private:      m.Private,
			Self:         m.ID == caller.Bot,
		})
	}
	type groupItem struct {
		ID      string   `json:"id"`
		Name    string   `json:"name"`
		Admin   string   `json:"admin"`
		Mode    string   `json:"mode"`
		Notice  string   `json:"notice,omitempty"`
		Members []string `json:"members"`
	}
	var visibleGroups []groupItem
	for _, g := range groups {
		if g.Hidden {
			continue
		}
		visibleGroups = append(visibleGroups, groupItem{
			ID:      g.ID,
			Name:    g.Name,
			Admin:   g.Admin,
			Mode:    g.Mode,
			Notice:  g.Notice,
			Members: g.Members,
		})
	}
	return map[string]any{
		"self":     caller.Bot,
		"role":     caller.Role,
		"bots":     roster,
		"groups":   visibleGroups,
		"sections": sections,
	}, nil
}

func (h *Host) teamModelsView(ctx context.Context) (any, error) {
	lister, ok := h.runtime.(interface {
		ListModels(context.Context) (protocol.ListModelsResponse, error)
	})
	if !ok {
		return map[string]any{"models": []protocol.ModelInfo{}}, nil
	}
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	resp, err := lister.ListModels(cctx)
	if err != nil {
		return nil, err
	}
	return map[string]any{"models": resp.Models}, nil
}

func resolveBotTarget(bots []Bot, ref string) (Bot, bool) {
	ref = strings.TrimSpace(ref)
	for _, b := range bots {
		if b.ID == ref {
			return b, true
		}
	}
	for _, b := range bots {
		if strings.EqualFold(b.Name, ref) {
			return b, true
		}
	}
	return Bot{}, false
}

// Reserve the request and create its entity in the same transaction. A retry
// with different arguments must never mutate the first entity.
func reserveCreate(ctx context.Context, tx *sql.Tx, teamID, entity, digest string) (bool, error) {
	if digest == "" {
		return false, nil
	}
	r, err := tx.ExecContext(ctx, "INSERT INTO tool_create_receipts VALUES (?,?,?) ON CONFLICT DO NOTHING", teamID, entity, digest)
	if err != nil {
		return false, err
	}
	count, err := r.RowsAffected()
	if err != nil || count == 1 {
		return false, err
	}
	var old string
	if err := tx.QueryRowContext(ctx, "SELECT payload_hash FROM tool_create_receipts WHERE team_id=? AND entity_id=?", teamID, entity).Scan(&old); err != nil {
		return false, err
	}
	if old != digest {
		return false, ErrConflict
	}
	return true, nil
}

func createReceipt(id string, cmd any) (string, error) {
	if id == "" {
		return "", nil
	}
	if !scopeID.MatchString(id) {
		return "", ErrConflict
	}
	payload, err := json.Marshal(cmd)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(payload)), nil
}

func derefTrim(p *string) string {
	if p == nil {
		return ""
	}
	return strings.TrimSpace(*p)
}

func derefRaw(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func (h *Host) handleTeamBotCommand(ctx context.Context, caller Context, runID string, cmd protocol.TeamBotCommand) (any, error) {
	switch cmd.Action {
	case "create":
		if caller.Role != "main" {
			return nil, ErrForbidden
		}
		owner, err := h.store.Bot(ctx, caller.Team, caller.Bot)
		if err != nil {
			return nil, err
		}
		root, err := h.store.safeTeamDirectory(owner.ProjectRoot)
		if err != nil {
			return nil, err
		}
		model := derefTrim(cmd.Model)
		if model == "" {
			model = caller.Model
		}
		id := "bot-" + rand.Text()[:12]
		if cmd.RequestID != "" && scopeID.MatchString(cmd.RequestID) {
			id = fmt.Sprintf("bot-%x", sha256.Sum256([]byte(caller.Team+"\x00"+runID+"\x00"+cmd.RequestID)))[:20]
		}
		nb := Bot{
			Team:         caller.Team,
			ID:           id,
			Name:         strings.TrimSpace(cmd.Name),
			Role:         "member",
			RoleTitle:    derefTrim(cmd.RoleTitle),
			Instructions: derefRaw(cmd.Instructions),
			Model:        model,
			ProjectRoot:  filepath.Clean(root),
			AvatarShape:  derefTrim(cmd.AvatarShape),
			AvatarColor:  derefTrim(cmd.AvatarColor),
			SectionID:    derefTrim(cmd.SectionID),
		}
		receipt, err := createReceipt(cmd.RequestID, cmd)
		if err != nil {
			return nil, err
		}
		if err := h.store.createBot(ctx, caller.Bot, nb, receipt); err != nil {
			return nil, err
		}
		created, err := h.store.Bot(ctx, caller.Team, nb.ID)
		if err != nil {
			return nil, err
		}
		return map[string]any{"id": created.ID, "name": created.Name, "model": created.Model, "projectRoot": created.ProjectRoot}, nil

	case "update":
		bots, err := h.store.Bots(ctx, caller.Team)
		if err != nil {
			return nil, err
		}
		targetID := strings.TrimSpace(cmd.BotID)
		if targetID == "" {
			targetID = caller.Bot
		}
		target, ok := resolveBotTarget(bots, targetID)
		if !ok {
			return nil, ErrBotConfig
		}
		if target.ID != caller.Bot {
			if caller.Role != "main" || target.Private {
				return nil, ErrForbidden
			}
		}
		if cmd.Name != "" {
			target.Name = strings.TrimSpace(cmd.Name)
		}
		if cmd.RoleTitle != nil {
			target.RoleTitle = strings.TrimSpace(*cmd.RoleTitle)
		}
		if cmd.Instructions != nil {
			target.Instructions = *cmd.Instructions
		}
		if cmd.Model != nil {
			target.Model = strings.TrimSpace(*cmd.Model)
		}
		if cmd.AvatarShape != nil {
			target.AvatarShape = strings.TrimSpace(*cmd.AvatarShape)
		}
		if cmd.AvatarColor != nil {
			target.AvatarColor = strings.TrimSpace(*cmd.AvatarColor)
		}
		if cmd.SectionID != nil {
			target.SectionID = strings.TrimSpace(*cmd.SectionID)
		}
		if target.ID == caller.Bot {
			// Self-update while executing: update profile fields directly without requiring idle RunState.
			if err := target.validate(); err != nil {
				return nil, err
			}
			err = h.store.transaction(ctx, func(tx *sql.Tx) error {
				if err := uniqueBotName(ctx, tx, target); err != nil {
					return err
				}
				if _, err := tx.ExecContext(ctx, "UPDATE bots SET name=?,role_title=?,instructions=?,model=?,avatar_shape=?,avatar_color=?,section_id=?,revision=revision+1 WHERE team_id=? AND id=?",
					target.Name, target.RoleTitle, target.Instructions, target.Model, target.AvatarShape, target.AvatarColor, target.SectionID, target.Team, target.ID); err != nil {
					return err
				}
				return audit(ctx, tx, target.Team, caller.Bot, "self_update_bot", target.ID, "")
			})
		} else {
			err = h.store.UpdateBot(ctx, caller.Bot, target)
		}
		if err != nil {
			return nil, err
		}
		return map[string]any{"id": target.ID, "name": target.Name, "updated": true}, nil

	case "stop":
		owner, err := h.store.Bot(ctx, caller.Team, caller.Bot)
		if err != nil {
			return nil, err
		}
		if owner.Role != "main" {
			return nil, ErrForbidden
		}
		bots, err := h.store.Bots(ctx, caller.Team)
		if err != nil {
			return nil, err
		}
		target, ok := resolveBotTarget(bots, cmd.BotID)
		if !ok {
			return nil, ErrBotConfig
		}
		if target.ID == caller.Bot || target.Private {
			return nil, ErrForbidden
		}
		var ids []string
		h.mu.Lock()
		for _, a := range h.active {
			if a.binding.Team == caller.Team && a.binding.Bot == target.ID {
				ids = append(ids, a.run.ID)
			}
		}
		h.mu.Unlock()
		slices.Sort(ids)
		if len(ids) == 0 {
			return map[string]any{"id": target.ID, "stopped": false, "message": "目标 Bot 当前没有正在执行的任务"}, nil
		}
		var failures []error
		for _, id := range ids {
			if err := h.Cancel(ctx, caller.Team, caller.Bot, id); err != nil {
				failures = append(failures, fmt.Errorf("run %s: %w", id, err))
			}
		}
		if err := errors.Join(failures...); err != nil {
			return nil, err
		}
		return map[string]any{"id": target.ID, "runId": ids[0], "runIds": ids, "stopped": true}, nil
	default:
		return nil, ErrBotConfig
	}
}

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

func (h *Host) handleGroupManageCommand(ctx context.Context, caller Context, runID string, cmd protocol.TeamGroupCommand) (any, error) {
	bots, err := h.store.Bots(ctx, caller.Team)
	if err != nil {
		return nil, err
	}
	resolveMemberIDs := func(refs []string) ([]string, error) {
		var ids []string
		for _, ref := range refs {
			b, ok := resolveBotTarget(bots, ref)
			if !ok {
				return nil, ErrGroupConfig
			}
			if !slices.Contains(ids, b.ID) {
				ids = append(ids, b.ID)
			}
		}
		return ids, nil
	}

	switch cmd.Action {
	case "create":
		if caller.Role != "main" {
			return nil, ErrForbidden
		}
		adminBot, ok := resolveBotTarget(bots, derefTrim(cmd.Admin))
		if !ok {
			return nil, ErrGroupConfig
		}
		members, err := resolveMemberIDs(cmd.Members)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(members, adminBot.ID) {
			members = append([]string{adminBot.ID}, members...)
		}
		gid := "grp-" + rand.Text()[:12]
		if cmd.RequestID != "" && scopeID.MatchString(cmd.RequestID) {
			gid = fmt.Sprintf("grp-%x", sha256.Sum256([]byte(caller.Team+"\x00"+runID+"\x00"+cmd.RequestID)))[:20]
		}
		g := Group{
			Team:    caller.Team,
			ID:      gid,
			Name:    derefTrim(cmd.Name),
			Admin:   adminBot.ID,
			Members: members,
			Mode:    derefTrim(cmd.Mode),
			Notice:  derefRaw(cmd.Notice),
		}
		receipt, err := createReceipt(cmd.RequestID, cmd)
		if err != nil {
			return nil, err
		}
		if err := h.store.createGroup(ctx, caller.Bot, g, receipt); err != nil {
			return nil, err
		}
		return map[string]any{"id": g.ID, "name": g.Name, "mode": g.Mode, "members": g.Members}, nil

	case "update":
		groups, err := h.store.Groups(ctx, caller.Team, caller.Bot)
		if err != nil {
			return nil, err
		}
		var current Group
		found := false
		for _, g := range groups {
			if g.ID == cmd.GroupID || strings.EqualFold(g.Name, cmd.GroupID) {
				current = g
				found = true
				break
			}
		}
		if !found {
			return nil, ErrGroupConfig
		}
		if cmd.Name != nil {
			current.Name = strings.TrimSpace(*cmd.Name)
		}
		if cmd.Admin != nil {
			adminBot, ok := resolveBotTarget(bots, *cmd.Admin)
			if !ok {
				return nil, ErrGroupConfig
			}
			current.Admin = adminBot.ID
		}
		if len(cmd.Members) > 0 {
			members, err := resolveMemberIDs(cmd.Members)
			if err != nil {
				return nil, err
			}
			current.Members = members
		}
		if cmd.Mode != nil {
			current.Mode = strings.TrimSpace(*cmd.Mode)
		}
		if cmd.Notice != nil {
			current.Notice = *cmd.Notice
		}
		if err := h.store.UpdateGroup(ctx, caller.Bot, current); err != nil {
			return nil, err
		}
		return map[string]any{"id": current.ID, "name": current.Name, "updated": true}, nil

	case "delete":
		if caller.Role != "main" {
			return nil, ErrForbidden
		}
		outcome, err := h.store.DeleteGroup(ctx, caller.Team, caller.Bot, cmd.GroupID)
		if errors.Is(err, ErrGroupBusy) {
			return nil, fmt.Errorf("群内仍有运行中、待投递或结果待确认的任务，群聊未改动: %w", err)
		}
		if err != nil {
			return nil, err
		}
		receipt := map[string]any{"id": cmd.GroupID, "outcome": string(outcome), "deleted": outcome == GroupDeleted, "archived": outcome == GroupArchived}
		if outcome == GroupArchived {
			receipt["note"] = "群聊有历史消息或成员会话，已归档并保留记录，可在已归档列表恢复。"
		}
		return receipt, nil

	case "post":
		groups, err := h.store.Groups(ctx, caller.Team, caller.Bot)
		if err != nil {
			return nil, err
		}
		var target Group
		for _, g := range groups {
			if g.ID == cmd.GroupID || strings.EqualFold(g.Name, cmd.GroupID) {
				target = g
				break
			}
		}
		if target.ID == "" {
			return nil, ErrForbidden
		}
		postID := "gpost-" + rand.Text()[:12]
		if cmd.RequestID != "" && scopeID.MatchString(cmd.RequestID) {
			postID = fmt.Sprintf("gpost-%x", sha256.Sum256([]byte(caller.Team+"\x00"+runID+"\x00"+cmd.RequestID)))[:24]
		}
		p, err := h.store.postGroupFromRun(ctx, caller.Team, caller.Bot, target.ID, postID, cmd.Message, runID)
		if err == nil && len(p.Deliveries) > 0 {
			h.WakeDeliveries()
		}
		return p, err

	case "read":
		limit := cmd.Limit
		if limit <= 0 || limit > 50 {
			limit = 20
		}
		groups, err := h.store.Groups(ctx, caller.Team, caller.Bot)
		if err != nil {
			return nil, err
		}
		groupID := cmd.GroupID
		for _, g := range groups {
			if g.ID == cmd.GroupID || strings.EqualFold(g.Name, cmd.GroupID) {
				groupID = g.ID
				break
			}
		}
		posts, err := h.store.GroupPosts(ctx, caller.Team, caller.Bot, groupID, limit)
		if err != nil {
			return nil, err
		}
		return map[string]any{"groupId": groupID, "posts": posts}, nil
	default:
		return nil, ErrGroupConfig
	}
}

func (h *Host) handleSecretToolCommand(ctx context.Context, caller Context, cmd protocol.TeamSecretCommand) (any, error) {
	switch cmd.Action {
	case "list":
		list, err := h.store.Secrets(ctx, caller.Team)
		if err != nil {
			return nil, err
		}
		type item struct {
			Name      string `json:"name"`
			EnvVar    string `json:"envVar"`
			Purpose   string `json:"purpose,omitempty"`
			Available bool   `json:"available"`
		}
		out := make([]item, 0, len(list))
		for _, s := range list {
			avail := s.ScopeAll || slices.Contains(s.BotIDs, caller.Bot)
			out = append(out, item{
				Name:      s.Name,
				EnvVar:    "$PILOT_SECRET_" + s.Name,
				Purpose:   s.Purpose,
				Available: avail,
			})
		}
		return map[string]any{"secrets": out}, nil

	case "request":
		ctxID := caller.ID
		if caller.Kind != "direct" || ctxID == "" {
			return nil, errors.New("请在 Bot 私聊中请求密钥授权")
		}
		req, err := h.store.CreateSecretRequest(ctx, caller.Team, caller.Bot, ctxID, cmd.Name, cmd.Purpose)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"requestId": req.ID,
			"name":      req.Name,
			"envVar":    "$PILOT_SECRET_" + req.Name,
			"status":    "已在当前对话展示安全密钥填写卡片，等待用户填写授权；切勿要求用户在消息里直接粘贴明文密钥。",
		}, nil
	default:
		return nil, ErrSecretConfig
	}
}
