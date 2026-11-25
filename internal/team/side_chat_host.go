package team

import (
	"context"
	"errors"
	"time"

	"mygo-pilot/internal/protocol"
)

type sideFlight struct {
	cancel   context.CancelFunc
	question SideQuestion
}

// SendSideQuestion persists acceptance before invoking the independent model
// request. Only this winner dispatches; retries read the durable product row.
func (h *Host) SendSideQuestion(ctx context.Context, team, actor, contextID, chat, id, text string) (SideQuestion, error) {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return SideQuestion{}, errors.New("团队连接已断开")
	}
	if _, ok := h.runtime.(sideQuestionRuntime); !ok {
		h.mu.Unlock()
		return SideQuestion{}, errors.New("侧边问答运行能力不可用")
	}
	binding, err := h.store.ContextBinding(ctx, team, actor, contextID)
	if err != nil {
		h.mu.Unlock()
		return SideQuestion{}, err
	}
	accepted, history, created, err := h.store.acceptSideQuestion(ctx, binding, actor, chat, id, text)
	if err != nil || !created {
		h.mu.Unlock()
		return accepted, err
	}
	callCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	if h.sideFlights == nil {
		h.sideFlights = make(map[string]sideFlight)
	}
	key := runKey(team, id)
	h.sideFlights[key] = sideFlight{cancel: cancel, question: accepted}
	h.mu.Unlock()
	response, callErr := h.callSideQuestion(callCtx, team, actor, contextID, id, text, history, accepted.HistoryTruncated, &binding)
	// Persistence must survive cancellation of the UI wait. A disconnect has
	// already settled the same row; the immutable terminal state wins.
	saveCtx, saveCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer saveCancel()
	h.mu.Lock()
	delete(h.sideFlights, key)
	result, saveErr := h.store.finishSideQuestion(saveCtx, accepted, response, callErr)
	closed := h.closed
	h.mu.Unlock()
	if saveErr != nil {
		return SideQuestion{}, saveErr
	}
	if ack, ok := h.runtime.(interface {
		AcknowledgeSideQuestion(context.Context, protocol.AcknowledgeSideQuestionRequest) error
	}); ok {
		ackCtx, ackCancel := context.WithTimeout(context.Background(), 3*time.Second)
		// The durable result is authoritative even if acknowledgement is lost.
		_ = ack.AcknowledgeSideQuestion(ackCtx, protocol.AcknowledgeSideQuestionRequest{ProjectRoot: binding.ProjectRoot, Scope: binding.scope(), SessionID: binding.SessionID, QuestionID: id})
		ackCancel()
	}
	if closed {
		return SideQuestion{}, errors.New("连接已中断，请重新读取问答记录")
	}
	if _, err := h.store.SideQuestions(saveCtx, team, actor, contextID, chat); err != nil {
		return SideQuestion{}, err
	}
	return result, nil
}

func (h *Host) CancelSideQuestion(ctx context.Context, team, actor, contextID, id string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return errors.New("团队连接已断开")
	}
	if err := h.store.cancelSideQuestion(ctx, team, actor, contextID, id); err != nil {
		return err
	}
	if flight, ok := h.sideFlights[runKey(team, id)]; ok {
		flight.cancel()
	}
	return nil
}

func (h *Host) SetSideChatClosed(ctx context.Context, team, actor, contextID, id string, closed bool) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return errors.New("团队连接已断开")
	}
	if err := h.store.setSideChatClosed(ctx, team, actor, contextID, id, closed); err != nil {
		return err
	}
	if closed {
		for _, flight := range h.sideFlights {
			if flight.question.Team == team && flight.question.Chat == id {
				flight.cancel()
			}
		}
	}
	return nil
}
