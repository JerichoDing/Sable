package team

import (
	"context"
	"database/sql"
	"errors"
	"mygo-pilot/internal/protocol"
)

func authorizeHandoffRead(ctx context.Context, tx *sql.Tx, team, actor, id string) (Handoff, error) {
	h, err := loadHandoff(ctx, tx, team, id)
	if err != nil {
		return h, err
	}
	if err := groupAuthority(ctx, tx, team, actor, h.Group, false); err != nil {
		return h, err
	}
	if err := groupAuthority(ctx, tx, team, actor, h.Group, true); err == nil {
		return h, nil
	}
	seen := map[string]bool{}
	for p := h; ; {
		if seen[p.ID] || len(seen) >= 32 {
			return h, ErrHandoffCycle
		}
		seen[p.ID] = true
		if p.From == actor || p.Target == actor {
			return h, nil
		}
		if p.Parent == "" {
			return h, ErrForbidden
		}
		p, err = loadHandoff(ctx, tx, team, p.Parent)
		if err != nil {
			return h, err
		}
	}
}

func (s *Store) Handoffs(ctx context.Context, team, actor, group, batch string) ([]Handoff, error) {
	out := []Handoff{}
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		if err := groupAuthority(ctx, tx, team, actor, group, false); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, "SELECT id FROM handoffs WHERE team_id=? AND group_id=? AND (?='' OR source_run=?) ORDER BY rowid", team, group, batch, batch)
		if err != nil {
			return err
		}
		var ids []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, id)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		for _, id := range ids {
			h, err := authorizeHandoffRead(ctx, tx, team, actor, id)
			if errors.Is(err, ErrForbidden) {
				continue
			}
			if err != nil {
				return err
			}
			err = tx.QueryRowContext(ctx, `SELECT r.id,r.state FROM handoff_turns t JOIN runs r ON r.team_id=t.team_id AND r.id=t.run_id WHERE t.team_id=? AND t.work_id=? ORDER BY t.sequence DESC LIMIT 1`, team, id).Scan(&h.Run, &h.Outcome)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if err := tx.QueryRowContext(ctx, `SELECT b.source_context,coalesce(d.run_id,''),CASE WHEN d.state='accepted' THEN r.state ELSE coalesce(d.state,b.state) END FROM handoff_batches b LEFT JOIN group_deliveries d ON d.team_id=b.team_id AND d.id=b.return_delivery LEFT JOIN runs r ON r.team_id=d.team_id AND r.id=d.run_id WHERE b.team_id=? AND b.source_run=?`, team, h.SourceRun).Scan(&h.ReturnContext, &h.ReturnRun, &h.ReturnState); err != nil {
				return err
			}
			out = append(out, h)
		}
		return nil
	})
	return out, err
}

func (s *Store) CancelHandoff(ctx context.Context, team, actor, group, id, reason string) error {
	return s.cancelHandoff(ctx, team, actor, group, id, reason, "")
}

func (s *Store) cancelHandoff(ctx context.Context, team, actor, group, id, reason, source string) error {
	if !validGoalText(reason, 2000) {
		return ErrHandoff
	}
	return s.transaction(ctx, func(tx *sql.Tx) error {
		if source != "" {
			b, err := liveGroupSource(ctx, tx, team, actor, source)
			if err != nil {
				return err
			}
			if b.Conversation != group {
				return ErrForbidden
			}
		}
		h, err := authorizeHandoffRead(ctx, tx, team, actor, id)
		if err != nil {
			return err
		}
		if h.Group != group {
			return ErrForbidden
		}
		if h.State == "cancelled" {
			if h.Reason != reason {
				return ErrConflict
			}
			return nil
		}
		if h.State != "open" {
			return ErrConflict
		}
		if err := cancelHandoffTree(ctx, tx, team, id, reason); err != nil {
			return err
		}
		return audit(ctx, tx, team, actor, "handoff_cancel", id, "")
	})
}

type HandoffResult struct {
	Work    Handoff                        `json:"work"`
	Outcome string                         `json:"outcome"`
	Result  protocol.ReadRunResultResponse `json:"result"`
}

func (h *Host) ReadHandoffResult(ctx context.Context, team, actor, group, id string, offset, limit int) (HandoffResult, error) {
	out := HandoffResult{}
	if offset < 0 || limit < 0 || limit > 100 {
		return out, ErrHandoff
	}
	authorize := func() error {
		return h.store.transaction(ctx, func(tx *sql.Tx) error {
			work, err := authorizeHandoffRead(ctx, tx, team, actor, id)
			if err != nil {
				return err
			}
			if work.Group != group {
				return ErrForbidden
			}
			if work.State != "settled" {
				return ErrConflict
			}
			out.Work = work
			return nil
		})
	}
	if err := authorize(); err != nil {
		return out, err
	}
	r, err := h.store.Run(ctx, team, out.Work.ResultRun)
	if err != nil {
		return HandoffResult{}, err
	}
	out.Outcome = r.State
	var refs int
	if err = h.store.db.QueryRowContext(ctx, "SELECT count(*) FROM message_ledger WHERE team_id=? AND run_id=? AND role='assistant'", team, r.ID).Scan(&refs); err != nil {
		return HandoffResult{}, err
	}
	if refs > 0 && r.State != "abandoned" {
		// The durable handoff grants this exact result, never the peer's transcript.
		// The target identity only resolves its SDK scope after the grant check.
		out.Result, err = h.ReadRunResult(ctx, team, out.Work.Target, r.ID, offset, limit)
		if err != nil {
			return HandoffResult{}, err
		}
	} else {
		out.Result = protocol.ReadRunResultResponse{RunID: r.ID, State: r.State, Messages: []protocol.RunResultMessage{}, NextOffset: -1}
	}
	if err := authorize(); err != nil {
		return HandoffResult{}, err
	}
	return out, nil
}

func (h *Host) cancelAttachedHandoffs(ctx context.Context) error {
	rows, err := h.store.db.QueryContext(ctx, `SELECT r.team_id,r.id,c.bot_id FROM handoff_turns t LEFT JOIN handoffs w ON w.team_id=t.team_id AND w.id=t.work_id JOIN runs r ON r.team_id=t.team_id AND r.id=t.run_id JOIN contexts c ON c.team_id=r.team_id AND c.id=r.context_id LEFT JOIN group_deliveries d ON d.team_id=t.team_id AND d.run_id=t.root_run LEFT JOIN goal_posts p ON p.team_id=d.team_id AND p.post_id=d.post_id LEFT JOIN goals g ON g.team_id=p.team_id AND g.id=p.goal_id WHERE (w.state='cancelled' OR g.state='cancelled') AND r.state IN ('accepted','running')`)
	if err != nil {
		return err
	}
	var runs [][3]string
	for rows.Next() {
		var key [3]string
		if err := rows.Scan(&key[0], &key[1], &key[2]); err != nil {
			rows.Close()
			return err
		}
		runs = append(runs, key)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	var result error
	for _, key := range runs {
		h.mu.Lock()
		attached := h.active[runKey(key[0], key[1])] != nil
		h.mu.Unlock()
		if attached {
			result = errors.Join(result, h.Cancel(ctx, key[0], key[2], key[1]))
		}
	}
	return result
}
