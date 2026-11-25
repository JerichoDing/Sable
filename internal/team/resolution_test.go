package team

import (
	"context"
	"errors"
	"testing"
)

func TestExplicitResolutionAndResumePreserveUncertainOutcome(t *testing.T) {
	s, _ := fixture(t)
	ctx := context.Background()
	runtime := &testRuntime{}
	h := NewHost(s, runtime)
	defer h.Disconnect()
	if _, err := h.Submit(ctx, "t", "worker", "c", "old", "old-request", Prompt{Text: "old payload"}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Abandon(ctx, "t", "main", "old", "resolve", "external outcome reviewed"); err == nil {
		t.Fatal("attached work released")
	}
	if err := h.Disconnect(); err != nil {
		t.Fatal(err)
	}
	next := NewHost(s, runtime)
	defer next.Disconnect()
	if _, err := next.Resume(ctx, "t", "main", "c", "new", "new-request", "old", Prompt{Text: "explicit follow-up"}); err == nil {
		t.Fatal("unresolved run resumed")
	}
	if _, err := next.Abandon(ctx, "t", "worker", "old", "resolve", "reviewed"); !errors.Is(err, ErrForbidden) {
		t.Fatal("member resolved unknown side effects", err)
	}
	for i := 0; i < 2; i++ {
		r, err := next.Abandon(ctx, "t", "main", "old", "resolve", "external outcome reviewed")
		if err != nil || r.State != "abandoned" {
			t.Fatal(r, err)
		}
	}
	if _, err := next.Abandon(ctx, "t", "main", "old", "resolve", "changed explanation"); !errors.Is(err, ErrConflict) {
		t.Fatal("resolution overwritten", err)
	}
	var count int
	if err := s.db.QueryRow("SELECT count(*) FROM audit WHERE action='abandon_run' AND json_extract(detail,'$.outcome')='unknown'").Scan(&count); err != nil || count != 1 {
		t.Fatal("unknown outcome not retained", count, err)
	}
	if len(runtime.prompts) != 1 {
		t.Fatal("resolution started model work")
	}
	for i := 0; i < 2; i++ {
		r, err := next.Resume(ctx, "t", "main", "c", "new", "new-request", "old", Prompt{Text: "explicit follow-up"})
		if err != nil || r.ResumeOf != "old" || r.ID != "new" {
			t.Fatal(r, err)
		}
	}
	if len(runtime.prompts) != 2 || runtime.prompts[1].Text != "explicit follow-up" {
		t.Fatal("resume replayed old payload", runtime.prompts)
	}
	if _, err := next.Submit(ctx, "t", "main", "c", "collision", "new-request", Prompt{Text: "explicit follow-up"}); !errors.Is(err, ErrConflict) {
		t.Fatal("request identity lost resume source", err)
	}
	old, err := s.Run(ctx, "t", "old")
	if err != nil || old.State != "abandoned" {
		t.Fatal("old run reopened", old, err)
	}
}

func TestResolutionRollbackAndCrossContextResume(t *testing.T) {
	s, _ := fixture(t)
	ctx := context.Background()
	if _, _, err := s.AcceptRun(ctx, request("run", "request")); err != nil {
		t.Fatal(err)
	}
	if err := s.RecoverInterrupted(ctx, "t"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("CREATE TRIGGER resolution_fail BEFORE INSERT ON audit WHEN NEW.action='abandon_run' BEGIN SELECT RAISE(ABORT,'fixture'); END"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.abandonRun(ctx, "t", "main", "run", "resolve", "reviewed"); err == nil {
		t.Fatal("failed audit accepted")
	}
	r, err := s.Run(ctx, "t", "run")
	if err != nil || r.State != "interrupted" {
		t.Fatal("resolution partially committed", r, err)
	}
	if _, err := s.db.Exec("DROP TRIGGER resolution_fail"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.abandonRun(ctx, "t", "main", "run", "resolve", "reviewed"); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateContext(ctx, "t", "main", "worker", "another"); err != nil {
		t.Fatal(err)
	}
	req := request("new", "new-request")
	req.Context = "another"
	req.ResumeOf = "run"
	if _, _, err := s.AcceptRun(ctx, req); !errors.Is(err, ErrConflict) {
		t.Fatal("cross-context resume accepted", err)
	}
}
