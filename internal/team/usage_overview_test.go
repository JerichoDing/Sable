package team

import (
	"context"
	"errors"
	"fmt"
	"math"
	"mygo-pilot/internal/protocol"
	"testing"
)

func TestUsageOverviewFullRangeACLAndSources(t *testing.T) {
	s, _ := fixture(t)
	ctx := context.Background()
	h := NewHost(s, &testRuntime{})
	defer h.Disconnect()
	for i := 0; i < 61; i++ {
		id := fmt.Sprintf("overview-%d", i)
		if _, err := h.Submit(ctx, "t", "worker", "c", id, id, Prompt{Text: "fixture"}); err != nil {
			t.Fatal(err)
		}
		b, _ := s.ContextBinding(ctx, "t", "worker", "c")
		event := protocol.Event{Type: protocol.EventSessionEnd, SessionID: b.SessionID, RunID: id, Outcome: "succeeded"}
		if i < 60 {
			event.Messages = []protocol.RunMessageRef{{EntryID: id, Role: "assistant", Usage: &protocol.UsageEvidence{Model: "model-a", Status: "sdk", Input: 2, Output: 3, TotalTokens: 5}}}
		}
		if err := h.HandleEvent(event); err != nil {
			t.Fatal(err)
		}
	}
	b, _ := s.ContextBinding(ctx, "t", "worker", "c")
	if _, err := s.CreateSideChat(ctx, "t", "main", "c", "side"); err != nil {
		t.Fatal(err)
	}
	q, _, _, err := s.acceptSideQuestion(ctx, b, "main", "side", "question", "hi")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.finishSideQuestion(ctx, q, protocol.SideQuestionResponse{QuestionID: q.ID, SessionID: q.SessionID, State: "done", Answer: "answer", Attempts: []protocol.UsageEvidence{{Model: "model-b", Status: "sdk", Input: 4, Output: 3, TotalTokens: 7}, {Model: "model-b", Status: "unknown"}}}, nil); err != nil {
		t.Fatal(err)
	}
	got, err := s.UsageOverview(ctx, "t", "main")
	if err != nil {
		t.Fatal(err)
	}
	if got.Main.Records != 61 || got.Main.Tokens != 300 || got.Main.Known != 60 || got.Main.Unknown != 1 || got.Side.Tokens != 7 || got.Side.Unknown != 1 || got.Side.Records != 1 {
		t.Fatalf("incorrect totals: %+v", got)
	}
	if len(got.Bots) != 1 || got.Bots[0].ID != "worker" || got.Bots[0].Main.Tokens != 300 || got.Bots[0].Side.Tokens != 7 || len(got.Models) != 3 {
		t.Fatalf("groups: %+v", got)
	}
	if _, err = s.UsageOverview(ctx, "t", "worker"); !errors.Is(err, ErrForbidden) {
		t.Fatal("non-Main allowed", err)
	}
	if _, err = s.UsageOverview(ctx, "other", "main"); !errors.Is(err, ErrForbidden) {
		t.Fatal("cross-team allowed", err)
	}
	again, err := s.UsageOverview(ctx, "t", "main")
	if err != nil || again.Main.Tokens != 300 {
		t.Fatal("refresh double counted", again, err)
	}
}

func TestUsageOverviewEmpty(t *testing.T) {
	s, _ := fixture(t)
	got, err := s.UsageOverview(context.Background(), "t", "main")
	if err != nil || got.Main.Records != 0 || got.Side.Records != 0 || len(got.Bots) != 0 {
		t.Fatal(got, err)
	}
}

func TestUsageOverviewPartialUnknownOverflowAndPersistence(t *testing.T) {
	s, path := fixture(t)
	ctx := context.Background()
	h := NewHost(s, &testRuntime{})
	if _, err := h.Submit(ctx, "t", "worker", "c", "partial", "partial", Prompt{Text: "fixture"}); err != nil {
		t.Fatal(err)
	}
	b, _ := s.ContextBinding(ctx, "t", "worker", "c")
	if err := h.HandleEvent(protocol.Event{Type: protocol.EventSessionEnd, SessionID: b.SessionID, RunID: "partial", Outcome: "failed", Messages: []protocol.RunMessageRef{
		{EntryID: "known", Role: "assistant", Usage: &protocol.UsageEvidence{Status: "sdk", Model: "m", Input: 10, Output: 2, CacheRead: 3, CacheWrite: 4, TotalTokens: 19}},
		{EntryID: "unknown", Role: "assistant"},
	}}); err != nil {
		t.Fatal(err)
	}
	// An unrelated team's identity must not make its runs visible in this scope.
	if err := s.Bootstrap(ctx, "other", "Other", "main", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	other, err := s.UsageOverview(ctx, "other", "main")
	if err != nil || other.Main.Records != 0 {
		t.Fatal(other, err)
	}
	if err = h.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	got, err := reopened.UsageOverview(ctx, "t", "main")
	if err != nil || got.Main.Known != 1 || got.Main.Unknown != 1 || got.Main.Tokens != 19 || got.Main.CacheRead != 3 || got.Main.CacheWrite != 4 {
		t.Fatal(got, err)
	}
	total := UsageTotals{Tokens: math.MaxInt64}
	if err = total.evidence(&protocol.UsageEvidence{Status: "sdk", TotalTokens: 1}); err == nil {
		t.Fatal("overflow accepted")
	}
	total = UsageTotals{}
	if err = total.evidence(&protocol.UsageEvidence{Status: "sdk", Input: 7}); err != nil || total.Unknown != 1 || total.Known != 0 {
		t.Fatal("incomplete total treated as zero", total, err)
	}
}
