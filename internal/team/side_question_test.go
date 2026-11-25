package team

import (
	"context"
	"errors"
	"testing"

	"mygo-pilot/internal/protocol"
)

type sideRuntime struct {
	testRuntime
	ask func(context.Context, protocol.SideQuestionRequest) (protocol.SideQuestionResponse, error)
}

func (r *sideRuntime) SideQuestion(ctx context.Context, req protocol.SideQuestionRequest) (protocol.SideQuestionResponse, error) {
	return r.ask(ctx, req)
}
func TestSideQuestionHostResolvesIdentityAndRechecksAccess(t *testing.T) {
	s, _ := fixture(t)
	ctx := context.Background()
	var request protocol.SideQuestionRequest
	rt := &sideRuntime{ask: func(_ context.Context, p protocol.SideQuestionRequest) (protocol.SideQuestionResponse, error) {
		request = p
		return protocol.SideQuestionResponse{SessionID: p.SessionID, QuestionID: p.QuestionID, State: "done", Answer: "progress"}, nil
	}}
	h := NewHost(s, rt)
	defer h.Disconnect()
	answer, err := h.askSideQuestion(ctx, "t", "worker", "c", "question", "progress?", nil)
	if err != nil || answer.Answer != "progress" || request.Scope == nil || request.Scope.BotID != "worker" || request.Scope.ContextID != "c" || request.ProjectRoot == "" || request.SessionID == "" {
		t.Fatal(answer, request, err)
	}
	var runs int
	if err := s.db.QueryRow("SELECT count(*) FROM runs").Scan(&runs); err != nil || runs != 0 || len(rt.prompts) != 0 || len(rt.creates) != 0 {
		t.Fatal("side question started main work", runs, err)
	}
	if err := s.AddBot(ctx, "t", "main", "other", "Other"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.askSideQuestion(ctx, "t", "other", "c", "foreign", "progress?", nil); !errors.Is(err, ErrForbidden) {
		t.Fatal("foreign Bot read source", err)
	}
	worker, _ := s.Bot(ctx, "t", "worker")
	worker.Role = "main"
	if err := s.UpdateBot(ctx, "main", worker); err != nil {
		t.Fatal(err)
	}
	rt.ask = func(_ context.Context, p protocol.SideQuestionRequest) (protocol.SideQuestionResponse, error) {
		main, err := s.Bot(ctx, "t", "main")
		if err != nil {
			t.Fatal(err)
		}
		main.Role = "member"
		if err := s.UpdateBot(ctx, "worker", main); err != nil {
			t.Fatal(err)
		}
		return protocol.SideQuestionResponse{SessionID: p.SessionID, QuestionID: p.QuestionID, State: "done", Answer: "must not leak"}, nil
	}
	answer, err = h.askSideQuestion(ctx, "t", "main", "c", "revoked", "progress?", nil)
	if !errors.Is(err, ErrForbidden) || answer.Answer != "" {
		t.Fatal("revoked answer leaked", answer, err)
	}
}

func TestSideQuestionDisconnectCancelsIndependentRequest(t *testing.T) {
	s, _ := fixture(t)
	entered := make(chan struct{})
	rt := &sideRuntime{ask: func(ctx context.Context, _ protocol.SideQuestionRequest) (protocol.SideQuestionResponse, error) {
		close(entered)
		<-ctx.Done()
		return protocol.SideQuestionResponse{}, ctx.Err()
	}}
	h := NewHost(s, rt)
	done := make(chan error, 1)
	go func() {
		_, err := h.askSideQuestion(context.Background(), "t", "worker", "c", "cancel", "progress?", nil)
		done <- err
	}()
	<-entered
	if err := h.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if len(rt.aborts) != 0 {
		t.Fatal("cancelled source Agent", rt.aborts)
	}
}

func TestSideQuestionRejectsGroupAndAutomationContexts(t *testing.T) {
	s, group := groupFixture(t)
	ctx := context.Background()
	rt := &sideRuntime{ask: func(context.Context, protocol.SideQuestionRequest) (protocol.SideQuestionResponse, error) {
		t.Fatal("non-direct source reached side runtime")
		return protocol.SideQuestionResponse{}, nil
	}}
	h := NewHost(s, rt)
	defer h.Disconnect()
	binding, err := s.GroupContext(ctx, "t", "main", group.ID, "worker")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.askSideQuestion(ctx, "t", "main", binding.ID, "group", "progress?", nil); err == nil {
		t.Fatal("group side query allowed")
	}
	autoStore, _, _, task := automationFixture(t)
	delivery := queueAutomationTest(t, autoStore, task, "side-boundary")
	autoHost := NewHost(autoStore, &sideRuntime{ask: rt.ask})
	defer autoHost.Disconnect()
	if _, err := autoHost.askSideQuestion(ctx, "t", "main", delivery.Context, "automation", "progress?", nil); err == nil {
		t.Fatal("automation side query allowed")
	}
}
