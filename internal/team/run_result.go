package team

import (
	"context"
	"errors"
	"sable/internal/protocol"
	"time"
	"unicode/utf16"
)

// ReadRunResult authorizes a product Run and resolves its exact SDK entries.
// It never substitutes a newer answer from the same conversation.
func (h *Host) ReadRunResult(ctx context.Context, team, actor, runID string, offset, limit int) (protocol.ReadRunResultResponse, error) {
	return h.ReadRunResultPage(ctx, team, actor, runID, RunResultCursor{Offset: offset}, limit, false)
}

// RunResultCursor addresses a page start: an assistant entry index and, for
// a chunked read, the UTF-16 position inside that entry.
type RunResultCursor struct{ Offset, Text int }

// ReadRunResultPage reads one bounded page. Pages may be shorter than limit
// when the byte budget ends early; with chunked, an entry larger than the
// whole budget arrives in parts so the reader still reaches the last entry.
func (h *Host) ReadRunResultPage(ctx context.Context, team, actor, runID string, cur RunResultCursor, limit int, chunked bool) (protocol.ReadRunResultResponse, error) {
	offset := cur.Offset
	if limit == 0 {
		limit = 50
	}
	if offset < 0 || cur.Text < 0 || (cur.Text > 0 && !chunked) || limit < 1 || limit > 100 {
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
	result, err := runtime.ReadRunResult(ctx, protocol.ReadRunResultRequest{ProjectRoot: b.ProjectRoot, Scope: *b.scope(), SessionID: b.SessionID, RunID: r.ID, Offset: offset, Limit: limit, TextOffset: cur.Text, Chunked: chunked})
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
	if !validRunResultPage(result, total, offset, cur.Text, limit, chunked) {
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

// validRunResultPage checks the page shape against the ledger count: at least
// one entry while any remain, no more than limit, only the last entry partial
// (and only when chunked), and a cursor that resumes exactly after the page.
func validRunResultPage(r protocol.ReadRunResultResponse, total, offset, text, limit int, chunked bool) bool {
	n, want := len(r.Messages), min(limit, max(0, total-offset))
	if r.Total != total || n > want || (want > 0) != (n > 0) {
		return false
	}
	if n == 0 {
		return r.NextOffset == -1 && r.NextTextOffset == 0
	}
	for i, m := range r.Messages {
		start := 0
		if i == 0 {
			start = text
		}
		if m.TextOffset != start || (m.Partial && (i != n-1 || !chunked || m.Text == "")) {
			return false
		}
	}
	last := r.Messages[n-1]
	if last.Partial {
		return r.NextOffset == offset+n-1 && r.NextTextOffset == last.TextOffset+len(utf16.Encode([]rune(last.Text)))
	}
	next := -1
	if offset+n < total {
		next = offset + n
	}
	return r.NextOffset == next && r.NextTextOffset == 0
}
