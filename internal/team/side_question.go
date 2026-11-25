package team

import (
	"context"
	"errors"
	"slices"
	"time"

	"mygo-pilot/internal/protocol"
)

type sideQuestionRuntime interface {
	SideQuestion(context.Context, protocol.SideQuestionRequest) (protocol.SideQuestionResponse, error)
}

// askSideQuestion never accepts a project/scope/session from a caller. Repository
// ownership chooses the source. No main Run, outbox item or Agent is started.
func (h *Host) askSideQuestion(ctx context.Context, team, actor, id, questionID, question string, history []protocol.SideQuestionPair) (protocol.SideQuestionResponse, error) {
	return h.callSideQuestion(ctx, team, actor, id, questionID, question, history, false, nil)
}
func (h *Host) callSideQuestion(ctx context.Context, team, actor, id, questionID, question string, history []protocol.SideQuestionPair, truncated bool, expected *Context) (protocol.SideQuestionResponse, error) {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return protocol.SideQuestionResponse{}, errors.New("team runtime disconnected")
	}
	b, err := h.store.ContextBinding(ctx, team, actor, id)
	runtime, supported := h.runtime.(sideQuestionRuntime)
	h.mu.Unlock()
	if err != nil {
		return protocol.SideQuestionResponse{}, err
	}
	if expected != nil && (b.SessionID != expected.SessionID || b.Generation != expected.Generation || b.BotRevision != expected.BotRevision || b.Bot != expected.Bot) {
		return protocol.SideQuestionResponse{}, ErrConflict
	}
	if b.Kind != "direct" || b.AutomationTask != "" {
		return protocol.SideQuestionResponse{}, errors.New("side questions require a Bot's direct chat")
	}
	if !supported {
		return protocol.SideQuestionResponse{}, errors.New("runtime does not support zero-tool side questions")
	}
	ctx, cancel := context.WithTimeout(ctx, 125*time.Second)
	defer cancel()
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-h.queueStop:
			cancel()
		case <-done:
		case <-ctx.Done():
		}
	}()
	result, err := runtime.SideQuestion(ctx, protocol.SideQuestionRequest{ProjectRoot: b.ProjectRoot, Scope: b.scope(), SessionID: b.SessionID, QuestionID: questionID, Question: question, History: slices.Clone(history), HistoryTruncated: truncated})
	if err != nil {
		return protocol.SideQuestionResponse{}, err
	}
	if err := ctx.Err(); err != nil {
		return protocol.SideQuestionResponse{}, err
	}
	// A role/context change while the model answers must not expose stale access.
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return protocol.SideQuestionResponse{}, errors.New("team runtime disconnected")
	}
	current, err := h.store.ContextBinding(ctx, team, actor, id)
	if err != nil {
		return protocol.SideQuestionResponse{}, err
	}
	if current.Bot != b.Bot || current.SessionID != b.SessionID || current.Generation != b.Generation || current.BotRevision != b.BotRevision {
		return protocol.SideQuestionResponse{}, ErrConflict
	}
	if result.SessionID != b.SessionID || result.QuestionID != questionID || !slices.Contains([]string{"done", "failed", "cancelled"}, result.State) {
		return protocol.SideQuestionResponse{}, errors.New("side question response identity/state mismatch")
	}
	return result, nil
}
