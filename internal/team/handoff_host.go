package team

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mygo-pilot/internal/protocol"
)

func (h *Host) handleHandoffCall(ctx context.Context, b Context, source string, args any) (any, error) {
	data, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	var cmd protocol.GroupHandoffCommand
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&cmd); err != nil {
		return nil, err
	}
	if decoder.Decode(new(any)) != io.EOF {
		return nil, ErrHandoff
	}
	switch cmd.Action {
	case "members":
		room, err := h.store.Group(ctx, b.Team, b.Bot, b.Conversation)
		if err != nil {
			return nil, err
		}
		bots, err := h.store.Bots(ctx, b.Team)
		if err != nil {
			return nil, err
		}
		members := []map[string]string{}
		for _, bot := range bots {
			for _, id := range room.Members {
				if bot.ID == id {
					members = append(members, map[string]string{"id": id, "name": bot.Name})
				}
			}
		}
		return members, nil
	case "send":
		work, err := h.store.SendHandoff(ctx, b.Team, b.Bot, source, cmd)
		if err == nil {
			h.WakeDeliveries()
		}
		return work, err
	case "show":
		return h.store.Handoffs(ctx, b.Team, b.Bot, b.Conversation, cmd.BatchID)
	case "results":
		return h.ReadHandoffResult(ctx, b.Team, b.Bot, b.Conversation, cmd.HandoffID, cmd.Offset, cmd.Limit)
	case "cancel":
		if err := h.store.cancelHandoff(ctx, b.Team, b.Bot, b.Conversation, cmd.HandoffID, cmd.Reason, source); err != nil {
			return nil, err
		}
		h.WakeDeliveries()
		err := h.cancelAttachedHandoffs(ctx)
		return map[string]string{"state": "cancelled"}, err
	default:
		return nil, ErrHandoff
	}
}
