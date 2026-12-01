package team

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"sort"
	"strings"
	"time"

	"sable/internal/protocol"
)

type historyRuntime interface {
	ListSessions(context.Context, protocol.ListSessionsRequest) (protocol.ListSessionsResponse, error)
	SearchSessions(context.Context, protocol.SearchSessionsRequest) (protocol.SearchSessionsResponse, error)
	ReadSession(context.Context, protocol.ReadSessionRequest) (protocol.ReadSessionResponse, error)
	SetSessionArchived(context.Context, protocol.SetSessionArchivedRequest) error
}

type archiveStatusRuntime interface {
	GetSessionArchived(context.Context, protocol.GetSessionArchivedRequest) (protocol.GetSessionArchivedResponse, error)
}

type pinRuntime interface {
	SetSessionPinned(context.Context, protocol.SetSessionPinnedRequest) error
}

type renameRuntime interface {
	RenameSession(context.Context, protocol.RenameSessionRequest) error
}

type moveRuntime interface {
	MoveSession(context.Context, protocol.MoveSessionRequest) error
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
		rows[i].LastMessage = redact(rows[i].LastMessage)
	}
}

func redactHistoryEvents(events []protocol.Event, redact func(string) string) {
	for i := range events {
		e := &events[i]
		e.Text, e.Quote = redact(e.Text), redact(e.Quote)
		e.ToolInput, e.ToolResult, e.Error = redact(e.ToolInput), redact(e.ToolResult), redact(e.Error)
		if e.Presentation != nil {
			e.Presentation.Text = redact(e.Presentation.Text)
			for i := range e.Presentation.ImageNames {
				e.Presentation.ImageNames[i] = redact(e.Presentation.ImageNames[i])
			}
			for i := range e.Presentation.Attachments {
				file := &e.Presentation.Attachments[i]
				file.Name, file.Content = redact(file.Name), redact(file.Content)
			}
		}
		for i := range e.Images {
			e.Images[i].Name = redact(e.Images[i].Name)
		}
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

// ProjectSessionPreview uses the same bounded SDK projection as the ordinary
// session list, scoped and redacted through the team authorization boundary.
func (h *Host) ProjectSessionPreview(ctx context.Context, team, actor, id string) (string, error) {
	b, r, err := h.historyBinding(ctx, team, actor, id)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	res, err := r.ListSessions(ctx, protocol.ListSessionsRequest{ProjectRoot: b.ProjectRoot, Scope: b.scope(), Archive: "all", IncludePreview: true})
	if err != nil {
		return "", err
	}
	redact, err := h.store.historyRedactor(team)
	if err != nil {
		return "", err
	}
	for _, row := range res.Sessions {
		if row.ID == b.SessionID && row.LastMessage != "" {
			return redact(row.LastMessage), nil
		}
	}
	// A newly opened Bot can have only the product welcome and no Pi JSONL yet.
	// Its scoped history still exposes that message as the latest preview.
	page, err := r.ReadSession(ctx, protocol.ReadSessionRequest{ProjectRoot: b.ProjectRoot, Scope: b.scope(), SessionID: b.SessionID, Limit: 1})
	if err == nil && page.Total == 1 {
		for _, event := range page.Events {
			if event.Type == protocol.EventMessageEnd && event.EntryID == "sable-welcome" {
				return redact(event.Text), nil
			}
		}
	}
	return "", nil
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
	redactHistoryEvents(res.Events, redact)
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

func (h *Host) GetArchived(ctx context.Context, team, actor, id string) (bool, error) {
	res, err := h.GetSessionState(ctx, team, actor, id)
	return res.Archived, err
}

func (h *Host) GetSessionState(ctx context.Context, team, actor, id string) (protocol.GetSessionArchivedResponse, error) {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return protocol.GetSessionArchivedResponse{}, errors.New("team runtime disconnected")
	}
	b, err := h.store.ContextBinding(ctx, team, actor, id)
	r, ok := h.runtime.(archiveStatusRuntime)
	h.mu.Unlock()
	if err != nil {
		return protocol.GetSessionArchivedResponse{}, err
	}
	if !ok {
		return protocol.GetSessionArchivedResponse{}, errors.New("runtime does not support archive status")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	res, err := r.GetSessionArchived(ctx, protocol.GetSessionArchivedRequest{ProjectRoot: b.ProjectRoot, Scope: b.scope(), SessionID: b.SessionID})
	if err == nil && res.Name != "" {
		redact, redactErr := h.store.historyRedactor(team)
		if redactErr != nil {
			return protocol.GetSessionArchivedResponse{}, redactErr
		}
		res.Name = redact(res.Name)
	}
	return res, err
}

func (h *Host) RenameSession(ctx context.Context, team, actor, id, name string) error {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return errors.New("team runtime disconnected")
	}
	b, err := h.store.ContextBinding(ctx, team, actor, id)
	r, ok := h.runtime.(renameRuntime)
	h.mu.Unlock()
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("runtime does not support session renaming")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return r.RenameSession(ctx, protocol.RenameSessionRequest{ProjectRoot: b.ProjectRoot, Scope: b.scope(), SessionID: b.SessionID, Name: name})
}

func (h *Host) MoveProjectSession(ctx context.Context, team, actor, id, group string) error {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return errors.New("team runtime disconnected")
	}
	b, err := h.store.ContextBinding(ctx, team, actor, id)
	r, ok := h.runtime.(moveRuntime)
	h.mu.Unlock()
	if err != nil {
		return err
	}
	if !b.ProjectConversation {
		return errors.New("only project conversations can be moved")
	}
	if !ok {
		return errors.New("runtime does not support session moving")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return r.MoveSession(ctx, protocol.MoveSessionRequest{ProjectRoot: b.ProjectRoot, Scope: b.scope(), SessionID: b.SessionID, GroupRoot: group})
}

func (h *Host) SetPinned(ctx context.Context, team, actor, id string, pinned bool) error {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return errors.New("team runtime disconnected")
	}
	b, err := h.store.ContextBinding(ctx, team, actor, id)
	r, ok := h.runtime.(pinRuntime)
	h.mu.Unlock()
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("runtime does not support session pinning")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return r.SetSessionPinned(ctx, protocol.SetSessionPinnedRequest{ProjectRoot: b.ProjectRoot, Scope: b.scope(), SessionID: b.SessionID, Pinned: pinned})
}

type topicRuntime interface {
	ListSessionTopics(context.Context, protocol.SessionTopicsRequest) (protocol.SessionTopicsResponse, error)
	CreateSessionTopic(context.Context, protocol.CreateSessionTopicRequest) (protocol.CreateSessionTopicResponse, error)
	DeleteSessionTopic(context.Context, protocol.DeleteSessionTopicRequest) error
}

func (h *Host) topicBinding(ctx context.Context, team, actor, id string) (Context, topicRuntime, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return Context{}, nil, errors.New("team runtime disconnected")
	}
	binding, err := h.store.ContextBinding(ctx, team, actor, id)
	if err != nil {
		return Context{}, nil, err
	}
	runtime, ok := h.runtime.(topicRuntime)
	if !ok {
		return Context{}, nil, errors.New("runtime does not support session topics")
	}
	return binding, runtime, nil
}

func (h *Host) ListTopics(ctx context.Context, team, actor, id string) (protocol.SessionTopicsResponse, error) {
	b, runtime, err := h.topicBinding(ctx, team, actor, id)
	if err != nil {
		return protocol.SessionTopicsResponse{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	res, err := runtime.ListSessionTopics(ctx, protocol.SessionTopicsRequest{ProjectRoot: b.ProjectRoot, Scope: b.scope(), SessionID: b.SessionID})
	if err != nil {
		return protocol.SessionTopicsResponse{}, err
	}
	redact, err := h.store.historyRedactor(team)
	if err != nil {
		return protocol.SessionTopicsResponse{}, err
	}
	for i := range res.Topics {
		res.Topics[i].Name = redact(res.Topics[i].Name)
		res.Topics[i].Text = redact(res.Topics[i].Text)
	}
	return res, nil
}

func (h *Host) CreateTopic(ctx context.Context, team, actor, id, name, text string) (protocol.CreateSessionTopicResponse, error) {
	b, runtime, err := h.topicBinding(ctx, team, actor, id)
	if err != nil {
		return protocol.CreateSessionTopicResponse{}, err
	}
	redact, err := h.store.historyRedactor(team)
	if err != nil {
		return protocol.CreateSessionTopicResponse{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return runtime.CreateSessionTopic(ctx, protocol.CreateSessionTopicRequest{ProjectRoot: b.ProjectRoot, Scope: b.scope(), SessionID: b.SessionID, Name: redact(name), Text: redact(text)})
}

func (h *Host) DeleteTopic(ctx context.Context, team, actor, id, topicID string) error {
	b, runtime, err := h.topicBinding(ctx, team, actor, id)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return runtime.DeleteSessionTopic(ctx, protocol.DeleteSessionTopicRequest{ProjectRoot: b.ProjectRoot, Scope: b.scope(), SessionID: b.SessionID, TopicID: topicID})
}

type messageDeletionRuntime interface {
	DeleteSessionMessage(context.Context, protocol.DeleteSessionMessageRequest) error
}

type messageEditingRuntime interface {
	EditSessionMessage(context.Context, protocol.EditSessionMessageRequest) error
}

func (h *Host) EditMessage(ctx context.Context, team, actor, id, entryID, expected, text string) error {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return errors.New("team runtime disconnected")
	}
	binding, err := h.store.ContextBinding(ctx, team, actor, id)
	runtime, ok := h.runtime.(messageEditingRuntime)
	h.mu.Unlock()
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("runtime does not support message editing")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return runtime.EditSessionMessage(ctx, protocol.EditSessionMessageRequest{ProjectRoot: binding.ProjectRoot, Scope: binding.scope(), SessionID: binding.SessionID, EntryID: entryID, ExpectedText: expected, Text: text})
}

// The caller names an authorized context, never its SDK session or scope.
func (h *Host) DeleteMessage(ctx context.Context, team, actor, id, entryID string) error {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return errors.New("team runtime disconnected")
	}
	binding, err := h.store.ContextBinding(ctx, team, actor, id)
	runtime, ok := h.runtime.(messageDeletionRuntime)
	h.mu.Unlock()
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("runtime does not support message deletion")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return runtime.DeleteSessionMessage(ctx, protocol.DeleteSessionMessageRequest{ProjectRoot: binding.ProjectRoot, Scope: binding.scope(), SessionID: binding.SessionID, EntryID: entryID})
}
