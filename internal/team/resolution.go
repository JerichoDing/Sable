package team

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"mygo-pilot/internal/protocol"
	"strings"
	"time"
	"unicode/utf8"
)

// ResolveUnknown is the user-facing Main command. A successful session fence
// is necessary before releasing an attached unknown Run. Known durable results
// win over a manual resolution, and no path sends a replacement prompt.
func (h *Host) ResolveUnknown(ctx context.Context, team, actor, id, request, reason string) (Run, error) {
	defer h.WakeDeliveries()
	if request == "" || strings.TrimSpace(reason) == "" || utf8.RuneCountInString(strings.TrimSpace(reason)) > 2048 {
		return Run{}, errors.New("请填写 1–2048 字的处理理由")
	}
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return Run{}, errors.New("team runtime disconnected")
	}
	err := h.store.transaction(ctx, func(tx *sql.Tx) error { return mainActor(ctx, tx, team, actor) })
	if err != nil {
		h.mu.Unlock()
		return Run{}, err
	}
	r, err := h.store.Run(ctx, team, id)
	if err != nil {
		h.mu.Unlock()
		return Run{}, err
	}
	if terminal(r.State) {
		h.mu.Unlock()
		return r, nil
	}
	if r.State != "interrupted" && r.State != "needs_attention" {
		h.mu.Unlock()
		return r, ErrConflict
	}
	b, err := h.store.ContextBinding(ctx, team, actor, r.Context)
	if err != nil {
		h.mu.Unlock()
		return r, err
	}
	key := runKey(team, b.ID)
	if h.resolving[key] {
		h.mu.Unlock()
		return r, errors.New("context resolution is in progress")
	}
	q, ok := h.runtime.(interface {
		QuiesceRun(context.Context, protocol.QuiesceRunRequest) (protocol.QuiesceRunResponse, error)
	})
	if !ok {
		h.mu.Unlock()
		return r, errors.New("runtime does not support scoped run quiescence")
	}
	h.resolving[key] = true
	h.mu.Unlock()
	defer func() { h.mu.Lock(); delete(h.resolving, key); h.mu.Unlock() }()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	res, err := q.QuiesceRun(ctx, protocol.QuiesceRunRequest{ProjectRoot: b.ProjectRoot, Scope: *b.scope(), SessionID: b.SessionID, RunID: id})
	if err != nil {
		return r, err
	}
	if !res.Quiesced || res.SessionID != b.SessionID || res.RunID != id {
		return r, ErrConflict
	}
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return r, errors.New("team runtime disconnected during resolution")
	}
	if active := h.active[runKey(team, id)]; active != nil {
		active.cancel()
		delete(h.active, runKey(team, id))
	}
	h.mu.Unlock()
	r, err = h.Reconcile(ctx, team, actor, id)
	if err != nil || terminal(r.State) {
		return r, err
	}
	// Abandon checks Main again in the transaction: demotion while quiescing
	// cannot authorize an audit entry after the role has been revoked.
	return h.Abandon(ctx, team, actor, id, request, reason)
}

// abandonRun is a host-only command after its previous execution connection
// has ended. Main acknowledges an unknown outcome, not successful cancellation.
// It never sends a prompt or creates a replacement run.
func (s *Store) abandonRun(ctx context.Context, team, actor, id, request, reason string) (Run, error) {
	reason = strings.TrimSpace(reason)
	if request == "" || reason == "" || utf8.RuneCountInString(reason) > 2048 {
		return Run{}, errors.New("resolution requires a request ID and a reason of 1–2048 characters")
	}
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		if err := mainActor(ctx, tx, team, actor); err != nil {
			return err
		}
		var oldActor, oldRequest, oldReason string
		err := tx.QueryRowContext(ctx, "SELECT actor,request_id,reason FROM run_resolutions WHERE team_id=? AND run_id=?", team, id).Scan(&oldActor, &oldRequest, &oldReason)
		if err == nil {
			if oldActor == actor && oldRequest == request && oldReason == reason {
				return nil
			}
			return ErrConflict
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		var state string
		var generation, sequence int64
		if err := tx.QueryRowContext(ctx, "SELECT state,generation FROM runs WHERE team_id=? AND id=?", team, id).Scan(&state, &generation); err != nil {
			return err
		}
		if state != "interrupted" && state != "needs_attention" {
			return ErrConflict
		}
		if err := tx.QueryRowContext(ctx, "SELECT coalesce(max(sequence),0)+1 FROM run_events WHERE team_id=? AND run_id=?", team, id).Scan(&sequence); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO run_resolutions VALUES (?,?,?,?,?)", team, id, actor, request, reason); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE runs SET state='abandoned' WHERE team_id=? AND id=?", team, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO run_events VALUES (?,?,?,?,?,'[]')", team, id, sequence, generation, "abandoned"); err != nil {
			return err
		}
		detail, err := json.Marshal(map[string]string{"reason": reason, "outcome": "unknown"})
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO audit(team_id,actor,action,subject,request_id,detail) VALUES (?,?,'abandon_run',?,?,?)", team, actor, id, request, string(detail))
		return err
	})
	if err != nil {
		return Run{}, err
	}
	return s.Run(ctx, team, id)
}
