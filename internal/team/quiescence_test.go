package team

import (
	"context"
	"errors"
	"mygo-pilot/internal/protocol"
	"testing"
)

type quiesceRuntime struct {
	testRuntime
	quiesce func(protocol.QuiesceRunRequest) (protocol.QuiesceRunResponse, error)
	queries []protocol.QuiesceRunRequest
}

func (r *quiesceRuntime) QuiesceRun(_ context.Context, q protocol.QuiesceRunRequest) (protocol.QuiesceRunResponse, error) {
	r.queries = append(r.queries, q)
	if r.quiesce != nil {
		return r.quiesce(q)
	}
	return protocol.QuiesceRunResponse{RunStatusResponse: protocol.RunStatusResponse{SessionID: q.SessionID, RunID: q.RunID, State: "accepted"}, Quiesced: true}, nil
}
func unknownFixture(t *testing.T) (*Store, *Host, *quiesceRuntime) {
	t.Helper()
	s, _ := fixture(t)
	runtime := &quiesceRuntime{}
	runtime.prompt = func(p protocol.PromptRequest) error {
		if p.RunID == "old" {
			return errors.New("lost prompt acknowledgement")
		}
		return nil
	}
	runtime.status = func(q protocol.RunStatusRequest) (protocol.RunStatusResponse, error) {
		return protocol.RunStatusResponse{SessionID: q.SessionID, RunID: q.RunID, State: "accepted"}, nil
	}
	h := NewHost(s, runtime)
	t.Cleanup(func() { h.Disconnect() })
	r, err := h.Submit(context.Background(), "t", "worker", "c", "old", "old-request", Prompt{Text: "original task"})
	if err == nil || r.State != "interrupted" {
		t.Fatal(r, err)
	}
	return s, h, runtime
}

func TestResolveUnknownFencesOnlyTargetAndKeepsUnknownAudit(t *testing.T) {
	s, h, runtime := unknownFixture(t)
	ctx := context.Background()
	if _, err := h.ResolveUnknown(ctx, "t", "worker", "old", "resolution", "reviewed"); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	if _, err := h.ResolveUnknown(ctx, "t", "main", "old", "resolution", " "); err == nil {
		t.Fatal("empty reason accepted")
	}
	if len(runtime.queries) != 0 {
		t.Fatal("unauthorized quiescence")
	}
	b, err := s.DirectContext(ctx, "t", "main", "main")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Submit(ctx, "t", "main", b.ID, "other", "other-request", Prompt{Text: "keep running"}); err != nil {
		t.Fatal(err)
	}
	runtime.quiesce = func(q protocol.QuiesceRunRequest) (protocol.QuiesceRunResponse, error) {
		return protocol.QuiesceRunResponse{}, errors.New("close failed")
	}
	if _, err := h.ResolveUnknown(ctx, "t", "main", "old", "resolution", "reviewed"); err == nil {
		t.Fatal("close failure ignored")
	}
	if h.active[runKey("t", "old")] == nil {
		t.Fatal("failed close detached old run")
	}
	runtime.quiesce = nil
	for range 2 {
		r, err := h.ResolveUnknown(ctx, "t", "main", "old", "resolution", "reviewed")
		if err != nil || r.State != "abandoned" {
			t.Fatal(r, err)
		}
	}
	if len(runtime.queries) != 2 || h.active[runKey("t", "other")] == nil || h.active[runKey("t", "old")] != nil {
		t.Fatal("wrong run closed or duplicate resolution")
	}
	q := runtime.queries[1]
	if q.Scope.BotID != "worker" || q.Scope.ContextID != "c" || q.Scope.TeamID != "t" || q.RunID != "old" {
		t.Fatal(q)
	}
	var n int
	if err := s.db.QueryRow("SELECT count(*) FROM audit WHERE action='abandon_run' AND json_extract(detail,'$.outcome')='unknown'").Scan(&n); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if len(runtime.prompts) != 2 {
		t.Fatal("resolution replayed prompt")
	}
	r, err := h.Resume(ctx, "t", "worker", "c", "resumed", "resume-request", "old", Prompt{Text: "new explicit task"})
	if err != nil || r.ResumeOf != "old" || runtime.prompts[2].Text != "new explicit task" {
		t.Fatal(r, err)
	}
}

func TestResolveUnknownKnownResultWinsAndContextIsFenced(t *testing.T) {
	s, h, runtime := unknownFixture(t)
	ctx := context.Background()
	runtime.quiesce = func(q protocol.QuiesceRunRequest) (protocol.QuiesceRunResponse, error) {
		if _, err := h.OpenContext(ctx, "t", "worker", "c", true); err == nil {
			t.Error("context reopened during quiescence")
		}
		if _, err := h.Submit(ctx, "t", "worker", "c", "late", "late", Prompt{Text: "late"}); err == nil {
			t.Error("context dispatched during quiescence")
		}
		if err := h.HandleEvent(protocol.Event{Type: protocol.EventSessionEnd, SessionID: q.SessionID, RunID: q.RunID, Outcome: "succeeded"}); err != nil {
			t.Fatal(err)
		}
		return protocol.QuiesceRunResponse{RunStatusResponse: protocol.RunStatusResponse{SessionID: q.SessionID, RunID: q.RunID, State: "succeeded"}, Quiesced: true}, nil
	}
	r, err := h.ResolveUnknown(ctx, "t", "main", "old", "resolution", "reviewed")
	if err != nil || r.State != "succeeded" {
		t.Fatal(r, err)
	}
	var n int
	s.db.QueryRow("SELECT count(*) FROM run_resolutions").Scan(&n)
	if n != 0 {
		t.Fatal("known result replaced by manual outcome")
	}
}

func TestResolveUnknownRequiresMatchingAckAndRechecksMain(t *testing.T) {
	s, h, runtime := unknownFixture(t)
	ctx := context.Background()
	runtime.quiesce = func(q protocol.QuiesceRunRequest) (protocol.QuiesceRunResponse, error) {
		return protocol.QuiesceRunResponse{RunStatusResponse: protocol.RunStatusResponse{SessionID: q.SessionID, RunID: "foreign"}, Quiesced: true}, nil
	}
	if _, err := h.ResolveUnknown(ctx, "t", "main", "old", "resolution", "reviewed"); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if h.active[runKey("t", "old")] == nil {
		t.Fatal("mismatched acknowledgement detached execution")
	}
	if err := s.CreateBot(ctx, "main", Bot{Team: "t", ID: "backup", Name: "Backup", Role: "main", ProjectRoot: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	runtime.quiesce = func(q protocol.QuiesceRunRequest) (protocol.QuiesceRunResponse, error) {
		main, err := s.Bot(ctx, "t", "main")
		if err != nil {
			t.Fatal(err)
		}
		main.Role = "member"
		if err = s.UpdateBot(ctx, "main", main); err != nil {
			t.Fatal(err)
		}
		return protocol.QuiesceRunResponse{RunStatusResponse: protocol.RunStatusResponse{SessionID: q.SessionID, RunID: q.RunID}, Quiesced: true}, nil
	}
	if _, err := h.ResolveUnknown(ctx, "t", "main", "old", "resolution", "reviewed"); !errors.Is(err, ErrForbidden) {
		t.Fatal("revoked Main authorized resolution", err)
	}
	r, err := s.Run(ctx, "t", "old")
	if err != nil || r.State != "interrupted" {
		t.Fatal(r, err)
	}
}
