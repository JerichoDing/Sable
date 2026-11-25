package team

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"mygo-pilot/internal/protocol"
)

// HandleTeamCall is reached only through the authenticated reverse RPC. It
// derives the caller from the active Run, never identity fields in tool JSON.
func (h *Host) HandleTeamCall(ctx context.Context, sessionID, runID, action string, args any) (any, error) {
	h.mu.Lock()
	var binding Context
	if !h.closed {
		for _, a := range h.active {
			if a.run.ID == runID && a.binding.SessionID == sessionID && a.dispatched && a.run.State == "running" {
				binding = a.binding
				break
			}
		}
	}
	h.mu.Unlock()
	if binding.ID == "" {
		return nil, ErrForbidden
	}
	switch action {
	case "roster", "models", "bot", "message_bot", "group_manage", "secret":
		return h.handleRosterAndTeamToolCall(ctx, binding, runID, action, args)
	}
	if binding.Kind != "group" {
		return nil, ErrForbidden
	}
	if action == "handoff" {
		return h.handleHandoffCall(ctx, binding, runID, args)
	}
	if action != "goal" {
		return nil, errors.New("unknown team action")
	}
	data, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	var cmd protocol.GroupGoalCommand
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&cmd); err != nil {
		return nil, err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return nil, ErrGoalConfig
	}
	if cmd.Action == "results" {
		return h.goalResults(ctx, binding)
	}
	if cmd.Action != "show" {
		if !scopeID.MatchString(cmd.RequestID) {
			return nil, ErrGoalConfig
		}
		cmd.RequestID = goalKey(binding.Team, runID, cmd.RequestID)
	}
	g, err := h.store.ApplyGoal(ctx, binding.Team, binding.Bot, binding.Conversation, cmd, runID, false)
	if err != nil {
		return nil, err
	}
	if cmd.Action == "cancel" {
		err = h.CancelGoalRuns(ctx, binding.Team, binding.Bot, g.ID, runID)
	}
	h.WakeDeliveries()
	room, readErr := h.store.Group(ctx, binding.Team, binding.Bot, binding.Conversation)
	if readErr != nil {
		return nil, readErr
	}
	bots, readErr := h.store.Bots(ctx, binding.Team)
	if readErr != nil {
		return nil, readErr
	}
	type member struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Admin bool   `json:"admin"`
	}
	var members []member
	for _, b := range bots {
		for _, id := range room.Members {
			if b.ID == id {
				members = append(members, member{b.ID, b.Name, b.ID == room.Admin})
			}
		}
	}
	return struct {
		Goal    Goal     `json:"goal"`
		Members []member `json:"members"`
	}{g, members}, err
}

// Cancellation records product intent first. Attached work receives Abort;
// detached/unknown results stay unresolved and must be reconciled explicitly.
func (h *Host) CancelGoalRuns(ctx context.Context, team, actor, goal, except string) error {
	var ids []string
	err := h.store.transaction(ctx, func(tx *sql.Tx) error {
		g, err := loadGoal(ctx, tx, team, goal)
		if err != nil {
			return err
		}
		if err := groupAuthority(ctx, tx, team, actor, g.Group, true); err != nil {
			return err
		}
		if g.State != "cancelled" {
			return ErrGoalState
		}
		rows, err := tx.QueryContext(ctx, `SELECT r.id FROM runs r JOIN group_deliveries d ON d.team_id=r.team_id AND d.run_id=r.id JOIN goal_posts p ON p.team_id=d.team_id AND p.post_id=d.post_id WHERE p.team_id=? AND p.goal_id=? AND r.state IN ('accepted','running','cancelling','interrupted','needs_attention')`, team, goal)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return err
			}
			ids = append(ids, id)
		}
		return rows.Err()
	})
	if err != nil {
		return err
	}
	var result error
	for _, id := range ids {
		if id == except {
			continue
		}
		result = errors.Join(result, h.Cancel(ctx, team, actor, id))
	}
	return result
}
