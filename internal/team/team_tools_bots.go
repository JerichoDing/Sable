package team

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"sable/internal/protocol"
)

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
