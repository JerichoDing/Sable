package team

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
)

func TestBotCRUDPermissionsCopyAndRestart(t *testing.T) {
	ctx := context.Background()
	s, path := fixture(t)
	b := Bot{Team: "t", ID: "writer", Name: "Writer", Role: "member", Model: "local/model", Instructions: "Write concise reports", ProjectRoot: t.TempDir(), AvatarShape: "star", AvatarColor: "cyan"}
	if err := s.CreateBot(ctx, "worker", b); !errors.Is(err, ErrForbidden) {
		t.Fatalf("member create: %v", err)
	}
	if err := s.CreateBot(ctx, "main", b); err != nil {
		t.Fatal(err)
	}
	b, err := s.Bot(ctx, "t", "writer")
	if err != nil {
		t.Fatal(err)
	}
	if b.Revision != 1 || b.Contexts != 0 || b.RunState != "" {
		t.Fatalf("created: %+v", b)
	}
	b.Name = "Reports"
	b.AvatarShape, b.AvatarColor = "heart", "#123456"
	b.ProjectRoot = t.TempDir()
	if err := s.UpdateBot(ctx, "worker", b); !errors.Is(err, ErrForbidden) {
		t.Fatalf("member update: %v", err)
	}
	if err := s.UpdateBot(ctx, "main", b); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateBot(ctx, "main", b); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale update: %v", err)
	}
	b, err = s.Bot(ctx, "t", "writer")
	if err != nil {
		t.Fatal(err)
	}
	if b.Revision != 2 || b.Name != "Reports" {
		t.Fatalf("updated: %+v", b)
	}
	if err := s.CreateContext(ctx, "t", "main", b.ID, "writer-context"); err != nil {
		t.Fatal(err)
	}
	if err := s.CopyBot(ctx, "t", "worker", b.ID, b.Revision, "copy", "Copy"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("member copy: %v", err)
	}
	if err := s.CopyBot(ctx, "t", "main", b.ID, b.Revision, "copy", "Copy"); err != nil {
		t.Fatal(err)
	}
	copy, err := s.Bot(ctx, "t", "copy")
	if err != nil {
		t.Fatal(err)
	}
	if copy.Role != "member" || copy.Contexts != 0 || copy.Revision != 1 || copy.Instructions != b.Instructions || copy.ProjectRoot != b.ProjectRoot {
		t.Fatalf("copy shares identity: %+v", copy)
	}
	if copy.AvatarShape != b.AvatarShape || copy.AvatarColor != b.AvatarColor {
		t.Fatalf("copy lost appearance: %+v", copy)
	}
	binding, err := s.ContextBinding(ctx, "t", "writer", "writer-context")
	if err != nil || binding.AvatarShape != b.AvatarShape || binding.AvatarColor != b.AvatarColor {
		t.Fatalf("binding lost appearance: %+v %v", binding, err)
	}
	if err := s.DeleteBot(ctx, "t", "main", b.ID, b.Revision); !errors.Is(err, ErrBotHistory) {
		t.Fatalf("history deletion: %v", err)
	}
	b.ProjectRoot = t.TempDir()
	if err := s.UpdateBot(ctx, "main", b); !errors.Is(err, ErrBotHistory) {
		t.Fatalf("history workspace: %v", err)
	}
	if err := s.DeleteBot(ctx, "t", "worker", copy.ID, 1); !errors.Is(err, ErrForbidden) {
		t.Fatalf("member delete: %v", err)
	}
	if err := s.DeleteBot(ctx, "t", "main", copy.ID, 1); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got, err := s.Bot(ctx, "t", b.ID)
	if err != nil || got.Instructions != b.Instructions || got.Contexts != 1 || got.Revision != 2 || got.AvatarShape != b.AvatarShape || got.AvatarColor != b.AvatarColor {
		t.Fatalf("restart: %+v %v", got, err)
	}
	if _, err := s.Bot(ctx, "t", "copy"); err == nil {
		t.Fatal("deleted identity returned")
	}
}

func TestBotMainGuardsAndWorkspaceIsolation(t *testing.T) {
	ctx := context.Background()
	s, _ := fixture(t)
	main, _ := s.Bot(ctx, "t", "main")
	worker, _ := s.Bot(ctx, "t", "worker")
	main.Role = "member"
	if err := s.UpdateBot(ctx, "main", main); !errors.Is(err, ErrLastMain) {
		t.Fatalf("last Main demoted: %v", err)
	}
	if err := s.DeleteBot(ctx, "t", "main", main.ID, main.Revision); !errors.Is(err, ErrLastMain) {
		t.Fatalf("last Main deleted: %v", err)
	}
	worker.Role = "main"
	if err := s.UpdateBot(ctx, "main", worker); err != nil {
		t.Fatal(err)
	}
	main.ProjectRoot = t.TempDir()
	if err := s.UpdateBot(ctx, "worker", main); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Bot(ctx, "t", "worker")
	if got.ProjectRoot != worker.ProjectRoot {
		t.Fatal("editing shared default workspace moved another Bot")
	}
	if err := s.CopyBot(ctx, "t", "worker", "worker", got.Revision, "copy-main", "Main copy"); err != nil {
		t.Fatal(err)
	}
	copy, _ := s.Bot(ctx, "t", "copy-main")
	if copy.Role != "member" {
		t.Fatal("copy inherited Main")
	}
	if err := s.DeleteBot(ctx, "t", "main", copy.ID, copy.Revision); !errors.Is(err, ErrForbidden) {
		t.Fatalf("demoted actor retained privileges: %v", err)
	}
	other := Bot{Team: "other", ID: "foreign", Name: "Other", ProjectRoot: t.TempDir()}
	if err := s.Provision(ctx, "Other team", other); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteBot(ctx, "t", "foreign", copy.ID, copy.Revision); !errors.Is(err, ErrForbidden) {
		t.Fatalf("cross team Main: %v", err)
	}
}

func TestBotConcurrentEditsAndRunConfigurationFence(t *testing.T) {
	ctx := context.Background()
	s, path := fixture(t)
	other, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	b, _ := s.Bot(ctx, "t", "worker")
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for i, store := range []*Store{s, other} {
		wg.Add(1)
		go func(i int, s *Store) {
			defer wg.Done()
			draft := b
			draft.Name = []string{"A", "B"}[i]
			results <- s.UpdateBot(ctx, "main", draft)
		}(i, store)
	}
	wg.Wait()
	close(results)
	successes := 0
	for err := range results {
		if err == nil {
			successes++
		} else if !errors.Is(err, ErrConflict) {
			t.Fatal(err)
		}
	}
	if successes != 1 {
		t.Fatalf("concurrent updates=%d", successes)
	}
	req := request("run", "request")
	req.ExpectedBotRevision = b.Revision
	if _, _, err := s.AcceptRun(ctx, req); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale configuration ran: %v", err)
	}
	b, _ = s.Bot(ctx, "t", "worker")
	req.ExpectedBotRevision = b.Revision
	if _, _, err := s.AcceptRun(ctx, req); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateBot(ctx, "main", b); !errors.Is(err, ErrBotBusy) {
		t.Fatalf("running update: %v", err)
	}
	if err := s.RecoverInterrupted(ctx, "t"); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateBot(ctx, "main", b); !errors.Is(err, ErrBotBusy) {
		t.Fatalf("uncertain update: %v", err)
	}
	if err := s.RecordEvent(ctx, RunEvent{Team: "t", Run: "run", Generation: 1, Sequence: 1, State: "failed"}); err != nil {
		t.Fatal(err)
	}
	b.Instructions = "new instructions"
	if err := s.UpdateBot(ctx, "main", b); err != nil {
		t.Fatal(err)
	}
	if _, reused, err := s.AcceptRun(ctx, req); err != nil || !reused {
		t.Fatalf("repeat: %v %v", reused, err)
	}
}

func TestBotRunStatusPrioritizesUnresolvedContext(t *testing.T) {
	ctx := context.Background()
	s, _ := fixture(t)
	if err := s.CreateContext(ctx, "t", "main", "worker", "other"); err != nil {
		t.Fatal(err)
	}
	old := request("old", "old-request")
	if _, _, err := s.AcceptRun(ctx, old); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordEvent(ctx, RunEvent{Team: "t", Run: old.ID, Generation: 1, Sequence: 1, State: "interrupted"}); err != nil {
		t.Fatal(err)
	}
	newer := request("new", "new-request")
	newer.Context = "other"
	if _, _, err := s.AcceptRun(ctx, newer); err != nil {
		t.Fatal(err)
	}
	b, err := s.Bot(ctx, "t", "worker")
	if err != nil || b.RunState != "interrupted" || b.RunContext != "c" {
		t.Fatalf("unresolved run hidden: %+v, %v", b, err)
	}
	if err := s.RecordEvent(ctx, RunEvent{Team: "t", Run: old.ID, Generation: 1, Sequence: 2, State: "cancelled"}); err != nil {
		t.Fatal(err)
	}
	b, err = s.Bot(ctx, "t", "worker")
	if err != nil || b.RunState != "accepted" || b.RunContext != "other" {
		t.Fatalf("active run not restored: %+v, %v", b, err)
	}
}

func TestBotProvisionValidationRollsBackAndOfflineService(t *testing.T) {
	ctx := context.Background()
	service := NewService(filepath.Join(t.TempDir(), "team.db"))
	defer service.Close()
	s, err := service.Repository(ctx)
	if err != nil {
		t.Fatal(err)
	}
	b := Bot{Team: "team", ID: "main", Name: "Main", ProjectRoot: "relative"}
	if err := s.Provision(ctx, "Team", b); err == nil {
		t.Fatal("relative workspace accepted")
	}
	if teams, err := s.Teams(ctx); err != nil || len(teams) != 0 {
		t.Fatalf("failed provisioning left identity: %+v %v", teams, err)
	}
	b.ProjectRoot = t.TempDir()
	if err := s.Provision(ctx, "Team", b); err != nil {
		t.Fatal(err)
	}
	b.ID, b.Role, b.Name = "worker", "member", "mAiN"
	if err := s.CreateBot(ctx, "main", b); err == nil {
		t.Fatal("duplicate name accepted")
	}
	var workspaces int
	if err := s.db.QueryRow("SELECT count(*) FROM workspaces").Scan(&workspaces); err != nil || workspaces != 1 {
		t.Fatalf("failed create leaked workspace: %d %v", workspaces, err)
	}
}
