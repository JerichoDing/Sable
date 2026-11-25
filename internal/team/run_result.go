package team

import (
	"context"
	"errors"
	"mygo-pilot/internal/protocol"
	"time"
)

// ReadRunResult authorizes a product Run and resolves its exact SDK entries.
// It never substitutes a newer answer from the same conversation.
func (h *Host) ReadRunResult(ctx context.Context, team, actor, runID string, offset, limit int) (protocol.ReadRunResultResponse, error) {
	if limit == 0 {
		limit = 50
	}
	if offset < 0 || limit < 1 || limit > 100 {
		return protocol.ReadRunResultResponse{}, ErrConflict
	}
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return protocol.ReadRunResultResponse{}, errors.New("team runtime disconnected")
	}
	r, err := h.store.Run(ctx, team, runID)
	var b Context
	if err == nil {
		b, err = h.store.ContextBinding(ctx, team, actor, r.Context)
	}
	runtime, ok := h.runtime.(interface {
		ReadRunResult(context.Context, protocol.ReadRunResultRequest) (protocol.ReadRunResultResponse, error)
	})
	h.mu.Unlock()
	if err != nil {
		return protocol.ReadRunResultResponse{}, err
	}
	if !ok {
		return protocol.ReadRunResultResponse{}, errors.New("runtime does not support run result references")
	}
	if r.State != "succeeded" && r.State != "failed" && r.State != "cancelled" {
		return protocol.ReadRunResultResponse{}, ErrConflict
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	result, err := runtime.ReadRunResult(ctx, protocol.ReadRunResultRequest{ProjectRoot: b.ProjectRoot, Scope: *b.scope(), SessionID: b.SessionID, RunID: r.ID, Offset: offset, Limit: limit})
	if err != nil {
		return result, err
	}
	if result.RunID != r.ID || result.SessionID != b.SessionID || result.State != r.State {
		return protocol.ReadRunResultResponse{}, ErrConflict
	}
	// Re-check authority after the RPC; a revoked reader must not receive text.
	if _, err := h.store.ContextBinding(ctx, team, actor, r.Context); err != nil {
		return protocol.ReadRunResultResponse{}, err
	}
	h.mu.Lock()
	closed := h.closed
	h.mu.Unlock()
	if closed {
		return protocol.ReadRunResultResponse{}, errors.New("team runtime disconnected")
	}
	var total int
	if err := h.store.db.QueryRowContext(ctx, "SELECT count(*) FROM message_ledger WHERE team_id=? AND context_id=? AND run_id=? AND role='assistant'", team, r.Context, r.ID).Scan(&total); err != nil {
		return protocol.ReadRunResultResponse{}, err
	}
	want := min(limit, max(0, total-offset))
	next := -1
	if offset+want < total {
		next = offset + want
	}
	if result.Total != total || len(result.Messages) != want || result.NextOffset != next {
		return protocol.ReadRunResultResponse{}, ErrConflict
	}
	seen := map[string]bool{}
	for _, m := range result.Messages {
		if seen[m.EntryID] || m.EntryID == "" {
			return protocol.ReadRunResultResponse{}, ErrConflict
		}
		seen[m.EntryID] = true
		var count int
		if err := h.store.db.QueryRowContext(ctx, "SELECT count(*) FROM message_ledger WHERE team_id=? AND context_id=? AND run_id=? AND role='assistant' AND sdk_entry_id=?", team, r.Context, r.ID, m.EntryID).Scan(&count); err != nil {
			return protocol.ReadRunResultResponse{}, err
		}
		if count != 1 {
			return protocol.ReadRunResultResponse{}, ErrConflict
		}
	}
	redact, err := h.store.historyRedactor(team)
	if err != nil {
		return protocol.ReadRunResultResponse{}, err
	}
	for i := range result.Messages {
		result.Messages[i].Text = redact(result.Messages[i].Text)
	}
	return result, nil
}
