package team

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"mygo-pilot/internal/protocol"
	"slices"
	"strings"
)

var ErrHandoff = errors.New("handoff requires a live group run, another member and a stable request key")
var ErrHandoffCycle = errors.New("target is already waiting upstream; finish this work and its result will return automatically")

type Handoff struct {
	Team          string `json:"team"`
	ID            string `json:"id"`
	SourceRun     string `json:"sourceRun"`
	Group         string `json:"group"`
	From          string `json:"from"`
	Target        string `json:"target"`
	Context       string `json:"context"`
	Parent        string `json:"parent,omitempty"`
	Request       string `json:"requestId"`
	Message       string `json:"message"`
	Delivery      string `json:"delivery"`
	State         string `json:"state"`
	ResultRun     string `json:"resultRun,omitempty"`
	Reason        string `json:"reason,omitempty"`
	Run           string `json:"runId,omitempty"`
	Outcome       string `json:"outcome,omitempty"`
	ReturnRun     string `json:"returnRun,omitempty"`
	ReturnState   string `json:"returnState,omitempty"`
	ReturnContext string `json:"returnContext,omitempty"`
}

func loadHandoff(ctx context.Context, tx *sql.Tx, team, id string) (Handoff, error) {
	h := Handoff{Team: team, ID: id}
	err := tx.QueryRowContext(ctx, `SELECT source_run,group_id,from_bot,target_bot,target_context,coalesce(parent_id,''),request_key,message,request_delivery,state,coalesce(result_run,''),reason FROM handoffs WHERE team_id=? AND id=?`, team, id).Scan(&h.SourceRun, &h.Group, &h.From, &h.Target, &h.Context, &h.Parent, &h.Request, &h.Message, &h.Delivery, &h.State, &h.ResultRun, &h.Reason)
	return h, err
}

func liveGroupSource(ctx context.Context, tx *sql.Tx, team, actor, source string) (Context, error) {
	b := Context{Team: team, Bot: actor}
	err := tx.QueryRowContext(ctx, `SELECT c.id,c.conversation_id FROM runs r JOIN contexts c ON c.team_id=r.team_id AND c.id=r.context_id JOIN conversations v ON v.team_id=c.team_id AND v.id=c.conversation_id WHERE r.team_id=? AND r.id=? AND r.state='running' AND c.bot_id=? AND v.kind='group'`, team, source, actor).Scan(&b.ID, &b.Conversation)
	if errors.Is(err, sql.ErrNoRows) {
		return b, ErrForbidden
	}
	if err != nil {
		return b, err
	}
	err = groupAuthority(ctx, tx, team, actor, b.Conversation, false)
	return b, err
}

// A member may hand its own live group work to a peer. This scoped capability
// is distinct from posting as Admin, changing membership or reading peer chat.
func (s *Store) SendHandoff(ctx context.Context, team, actor, source string, cmd protocol.GroupHandoffCommand) (Handoff, error) {
	var out Handoff
	if !scopeID.MatchString(cmd.RequestID) || !validGoalText(cmd.Message, 16000) || cmd.Target == "" {
		return out, ErrHandoff
	}
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		b, err := liveGroupSource(ctx, tx, team, actor, source)
		if err != nil {
			return err
		}
		room, err := loadGroup(ctx, tx, team, b.Conversation)
		if err != nil {
			return err
		}
		target, err := goalMember(ctx, tx, room, cmd.Target)
		if err != nil {
			return err
		}
		if target.ID == actor {
			return ErrHandoffCycle
		}
		message := strings.TrimSpace(strings.ReplaceAll(cmd.Message, "\r\n", "\n"))
		raw, _ := json.Marshal(map[string]string{"target": target.ID, "message": message})
		_, hash, _ := canonicalPayload(raw)
		id := goalKey("handoff", team, b.Conversation, actor, cmd.RequestID)
		var oldHash string
		err = tx.QueryRowContext(ctx, "SELECT payload_hash FROM handoffs WHERE team_id=? AND id=?", team, id).Scan(&oldHash)
		if err == nil {
			if oldHash != hash {
				return ErrConflict
			}
			out, err = loadHandoff(ctx, tx, team, id)
			return err
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		parent, root := "", source
		err = tx.QueryRowContext(ctx, "SELECT coalesce(work_id,''),root_run FROM handoff_turns WHERE team_id=? AND run_id=?", team, source).Scan(&parent, &root)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		seen := map[string]bool{}
		for up := parent; up != ""; {
			if seen[up] || len(seen) >= 32 {
				return ErrHandoffCycle
			}
			seen[up] = true
			ancestor, err := loadHandoff(ctx, tx, team, up)
			if err != nil {
				return err
			}
			if ancestor.Group != room.ID || ancestor.State != "open" {
				return ErrForbidden
			}
			if ancestor.From == target.ID || ancestor.Target == target.ID {
				return ErrHandoffCycle
			}
			up = ancestor.Parent
		}
		if err := authorizeHandoffRoot(ctx, tx, team, root, false); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO handoff_batches(team_id,source_run,group_id,source_context,source_bot,root_run,parent_work) VALUES(?,?,?,?,?,?,NULLIF(?,'')) ON CONFLICT(team_id,source_run) DO NOTHING`, team, source, room.ID, b.ID, actor, root, parent); err != nil {
			return err
		}
		var batchState string
		if err = tx.QueryRowContext(ctx, "SELECT state FROM handoff_batches WHERE team_id=? AND source_run=?", team, source).Scan(&batchState); err != nil {
			return err
		}
		if batchState != "waiting" {
			return ErrConflict
		}
		text := fmt.Sprintf("[协作交接]\nHandoff ID: %s\n来源成员：%s\n任务：%s\n这是独立协作任务。完成后报告结果与证据；如需其他群成员协作，使用 group_handoff send 并结束当前回合。所有子任务完成后会收到回传；不要向等待你的上游重复发送。", id, actor, message)
		postID := goalKey("handoff-request", team, id)
		if err = queueAuthorizedGroupPost(ctx, tx, room, actor, postID, text, "handoff", []Bot{target}, source); err != nil {
			return err
		}
		delivery := groupDeliveryID(team, postID, target.ID)
		if _, err = tx.ExecContext(ctx, `INSERT INTO handoffs(team_id,id,source_run,group_id,from_bot,target_bot,target_context,parent_id,request_key,payload_hash,message,request_delivery) VALUES(?,?,?,?,?,?,?,NULLIF(?,''),?,?,?,?)`, team, id, source, room.ID, actor, target.ID, groupContextID(team, room.ID, target.ID), parent, cmd.RequestID, hash, message, delivery); err != nil {
			return err
		}
		if err = audit(ctx, tx, team, actor, "handoff_send", id, cmd.RequestID); err != nil {
			return err
		}
		out, err = loadHandoff(ctx, tx, team, id)
		return err
	})
	if err != nil {
		return Handoff{}, err
	}
	return out, nil
}

// Goal-derived work inherits pause/cancel intent through its original task Run.
func authorizeHandoffRoot(ctx context.Context, tx *sql.Tx, team, root string, accepted bool) error {
	var state string
	err := tx.QueryRowContext(ctx, `SELECT g.state FROM group_deliveries d JOIN goal_posts p ON p.team_id=d.team_id AND p.post_id=d.post_id JOIN goals g ON g.team_id=p.team_id AND g.id=p.goal_id WHERE d.team_id=? AND d.run_id=?`, team, root).Scan(&state)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if state == "cancelled" || state == "completed" {
		return ErrForbidden
	}
	if state == "paused" && !accepted {
		return ErrGoalPaused
	}
	return nil
}

// Checked by the queue, acceptance transaction and final dispatch transition.
// A caller cannot obtain this authority by supplying a context or Bot ID.
func authorizeHandoffDelivery(ctx context.Context, tx *sql.Tx, team, actor, contextID, delivery string, accepted bool) (bool, error) {
	var id, source, group, from, target, state, root string
	err := tx.QueryRowContext(ctx, `SELECT h.id,h.source_run,h.group_id,h.from_bot,h.target_bot,h.state,b.root_run FROM handoffs h JOIN handoff_batches b ON b.team_id=h.team_id AND b.source_run=h.source_run WHERE h.team_id=? AND h.request_delivery=?`, team, delivery).Scan(&id, &source, &group, &from, &target, &state, &root)
	if err == nil {
		if actor != from || contextID != groupContextID(team, group, target) || state != "open" {
			return true, ErrForbidden
		}
		seen := map[string]bool{}
		for up := id; up != ""; {
			if seen[up] || len(seen) >= 32 {
				return true, ErrHandoffCycle
			}
			seen[up] = true
			h, err := loadHandoff(ctx, tx, team, up)
			if err != nil {
				return true, err
			}
			if h.State != "open" {
				return true, ErrForbidden
			}
			up = h.Parent
		}
	} else if errors.Is(err, sql.ErrNoRows) {
		var parent string
		err = tx.QueryRowContext(ctx, `SELECT source_run,group_id,source_bot,state,root_run,coalesce(parent_work,'') FROM handoff_batches WHERE team_id=? AND return_delivery=?`, team, delivery).Scan(&source, &group, &target, &state, &root, &parent)
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return true, err
		}
		// Return posts are authored by the requesting Bot for its own context.
		from = target
		if actor != from || contextID != groupContextID(team, group, target) || state != "queued" {
			return true, ErrForbidden
		}
		if parent != "" {
			h, err := loadHandoff(ctx, tx, team, parent)
			if err != nil {
				return true, err
			}
			if h.State != "open" {
				return true, ErrForbidden
			}
		}
	} else {
		return true, err
	}
	room, err := loadGroup(ctx, tx, team, group)
	if err != nil {
		return true, err
	}
	if !slices.Contains(room.Members, from) || !slices.Contains(room.Members, target) {
		return true, ErrForbidden
	}
	return true, authorizeHandoffRoot(ctx, tx, team, root, accepted)
}

func authorizeDeliveryContext(ctx context.Context, tx *sql.Tx, team, actor, contextID, delivery string, accepted bool) error {
	if delivery != "" {
		if handled, err := authorizeHandoffDelivery(ctx, tx, team, actor, contextID, delivery, accepted); handled || err != nil {
			return err
		}
	}
	return authorizeContext(ctx, tx, team, actor, contextID, true)
}

func attachHandoffTurn(ctx context.Context, tx *sql.Tx, team, delivery, run string) error {
	var work, root string
	err := tx.QueryRowContext(ctx, `SELECT h.id,b.root_run FROM handoffs h JOIN handoff_batches b ON b.team_id=h.team_id AND b.source_run=h.source_run WHERE h.team_id=? AND h.request_delivery=?`, team, delivery).Scan(&work, &root)
	if errors.Is(err, sql.ErrNoRows) {
		err = tx.QueryRowContext(ctx, "SELECT coalesce(parent_work,''),root_run FROM handoff_batches WHERE team_id=? AND return_delivery=?", team, delivery).Scan(&work, &root)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO handoff_turns(team_id,run_id,work_id,root_run) VALUES(?,?,NULLIF(?,''),?)", team, run, work, root)
	return err
}
