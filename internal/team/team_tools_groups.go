package team

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strings"

	"sable/internal/protocol"
)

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
