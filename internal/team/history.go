package team

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"sort"
	"strings"
	"time"

	"mygo-pilot/internal/protocol"
)

type historyRuntime interface {
	ListSessions(context.Context, protocol.ListSessionsRequest) (protocol.ListSessionsResponse, error)
	SearchSessions(context.Context, protocol.SearchSessionsRequest) (protocol.SearchSessionsResponse, error)
	ReadSession(context.Context, protocol.ReadSessionRequest) (protocol.ReadSessionResponse, error)
	SetSessionArchived(context.Context, protocol.SetSessionArchivedRequest) error
}

func (h *Host) historyBinding(ctx context.Context, team, actor, id string) (Context, historyRuntime, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return Context{}, nil, errors.New("team runtime disconnected")
	}
	binding, err := h.store.ContextBinding(ctx, team, actor, id)
	if err != nil {
		return Context{}, nil, err
	}
	runtime, ok := h.runtime.(historyRuntime)
	if !ok {
		return Context{}, nil, errors.New("runtime does not support scoped history")
	}
	return binding, runtime, nil
}

func (c Context) scope() *protocol.SessionScope {
	return &protocol.SessionScope{TeamID: c.Team, BotID: c.Bot, ContextID: c.ID}
}

// Keep current team vault values on the Host. Older transcripts may predate
// persistence-time redaction or belong to a Bot whose grant was revoked.
func (s *Store) historyRedactor(team string) (func(string) string, error) {
	s.vaultMu.Lock()
	defer s.vaultMu.Unlock()
	values, err := s.credentialValues(context.Background(), s.db, team, "")
	if err != nil {
		return nil, err
	}
	type pair struct{ value, tag string }
	var pairs []pair
	for _, secret := range values {
		name, value := secret.Name, secret.Value
		if value == "" {
			continue
		}
		escaped, _ := json.Marshal(value)
		for _, v := range []string{value, string(escaped[1 : len(escaped)-1]), url.PathEscape(value), url.QueryEscape(value), strings.ReplaceAll(url.QueryEscape(value), "+", "%20")} {
			if v != "" {
				pairs = append(pairs, pair{v, "[secret:" + name + "]"})
			}
		}
	}
	sort.SliceStable(pairs, func(i, j int) bool { return len(pairs[i].value) > len(pairs[j].value) })
	var replacements []string
	for _, p := range pairs {
		replacements = append(replacements, p.value, p.tag)
	}
	return strings.NewReplacer(replacements...).Replace, nil
}

func redactSessionRows(rows []protocol.SessionInfo, redact func(string) string) {
	for i := range rows {
		rows[i].Name = redact(rows[i].Name)
		rows[i].FirstMessage = redact(rows[i].FirstMessage)
	}
}

// History requests expose no client-supplied project, scope or SDK session ID.
// Product callers choose an authorized context; the repository supplies those.
func (h *Host) ListHistory(ctx context.Context, team, actor, id, archive string) (protocol.ListSessionsResponse, error) {
	b, r, err := h.historyBinding(ctx, team, actor, id)
	if err != nil {
		return protocol.ListSessionsResponse{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	res, err := r.ListSessions(ctx, protocol.ListSessionsRequest{ProjectRoot: b.ProjectRoot, Scope: b.scope(), Archive: archive})
	if err != nil {
		return protocol.ListSessionsResponse{}, err
	}
	redact, err := h.store.historyRedactor(team)
	if err != nil {
		return protocol.ListSessionsResponse{}, err
	}
	redactSessionRows(res.Sessions, redact)
	return res, nil
}

func (h *Host) SearchHistory(ctx context.Context, team, actor, id, query, archive string, offset, limit int, revision ...string) (protocol.SearchSessionsResponse, error) {
	b, r, err := h.historyBinding(ctx, team, actor, id)
	if err != nil {
		return protocol.SearchSessionsResponse{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var rev string
	if len(revision) > 0 {
		rev = revision[0]
	}
	res, err := r.SearchSessions(ctx, protocol.SearchSessionsRequest{Revision: rev, ProjectRoots: []string{b.ProjectRoot}, Scope: b.scope(), Query: query, Archive: archive, Offset: offset, Limit: limit})
	if err != nil {
		return protocol.SearchSessionsResponse{}, err
	}
	redact, err := h.store.historyRedactor(team)
	if err != nil {
		return protocol.SearchSessionsResponse{}, err
	}
	redactSessionRows(res.Sessions, redact)
	return res, nil
}

func (h *Host) ReadHistory(ctx context.Context, team, actor, id, revision string, offset, limit int) (protocol.ReadSessionResponse, error) {
	b, r, err := h.historyBinding(ctx, team, actor, id)
	if err != nil {
		return protocol.ReadSessionResponse{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	res, err := r.ReadSession(ctx, protocol.ReadSessionRequest{ProjectRoot: b.ProjectRoot, Scope: b.scope(), SessionID: b.SessionID, Revision: revision, Offset: offset, Limit: limit})
	if err != nil {
		return protocol.ReadSessionResponse{}, err
	}
	redact, err := h.store.historyRedactor(team)
	if err != nil {
		return protocol.ReadSessionResponse{}, err
	}
	for i := range res.Events {
		e := &res.Events[i]
		e.Text = redact(e.Text)
		e.ToolInput = redact(e.ToolInput)
		e.ToolResult = redact(e.ToolResult)
		e.Error = redact(e.Error)
	}
	return res, nil
}

func (h *Host) SetArchived(ctx context.Context, team, actor, id string, archived bool) error {
	b, r, err := h.historyBinding(ctx, team, actor, id)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return r.SetSessionArchived(ctx, protocol.SetSessionArchivedRequest{ProjectRoot: b.ProjectRoot, Scope: b.scope(), SessionID: b.SessionID, Archived: archived})
}
