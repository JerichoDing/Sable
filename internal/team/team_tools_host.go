package team

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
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
