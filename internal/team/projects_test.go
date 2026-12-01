package team

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func TestProjectBotReuseKeepsContextsAfterUnlinkAndRestart(t *testing.T) {
	ctx := context.Background()
	s, path := fixture(t)
	a, b := t.TempDir(), t.TempDir()
	if err := s.SetProjectBots(ctx, "t", "worker", a, nil, []string{"worker"}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("member changed references: %v", err)
	}
	for _, root := range []string{a, b} {
		if err := s.SetProjectBots(ctx, "t", "main", root, nil, []string{"worker"}); err != nil {
			t.Fatal(err)
		}
	}
	first, err := s.CreateProjectContext(ctx, "t", "main", a, "worker")
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.CreateProjectContext(ctx, "t", "main", b, "worker")
	if err != nil {
		t.Fatal(err)
	}
	direct, err := s.DirectContext(ctx, "t", "worker", "worker")
	if err != nil {
		t.Fatal(err)
	}
	realA, _ := filepath.EvalSymlinks(a)
	realB, _ := filepath.EvalSymlinks(b)
	if first.ID == second.ID || first.SessionID == second.SessionID || first.SessionID == direct.SessionID || first.ProjectRoot != realA || second.ProjectRoot != realB || !first.ProjectConversation {
		t.Fatalf("contexts not isolated: %+v %+v %+v", first, second, direct)
	}
	if _, _, err := s.AcceptRun(ctx, RunRequest{Team: "t", Actor: "worker", Context: first.ID, ID: "first-project-run", Request: "first-project-run", Payload: []byte(`{"text":"项目首条消息"}`)}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetProjectBots(ctx, "t", "main", a, []string{"worker"}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateProjectContext(ctx, "t", "main", a, "worker"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("unlinked bot started new context: %v", err)
	}
	if _, err := s.ContextBinding(ctx, "t", "worker", first.ID); err != nil {
		t.Fatalf("unlink removed history: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	bots, err := s.ProjectBots(ctx, "t", "main", b)
	if err != nil || len(bots) != 1 || bots[0].ID != "worker" {
		t.Fatalf("references after restart: %+v %v", bots, err)
	}
	contexts, err := s.ProjectContexts(ctx, "t", "main", a)
	if err != nil || len(contexts) != 1 || contexts[0].SessionID != first.SessionID || contexts[0].ProjectTitle != "项目首条消息" {
		t.Fatalf("history after restart: %+v %v", contexts, err)
	}
}

func TestProjectBotReferencesAreAtomicAndRespectPrivacy(t *testing.T) {
	ctx := context.Background()
	s, _ := fixture(t)
	root := t.TempDir()
	if err := s.SetProjectBots(ctx, "t", "main", root, nil, []string{"worker"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetProjectBots(ctx, "t", "main", root, []string{"worker"}, []string{"worker", "missing"}); err == nil {
		t.Fatal("unknown bot accepted")
	}
	bots, err := s.ProjectBots(ctx, "t", "main", root)
	if err != nil || len(bots) != 1 || bots[0].ID != "worker" {
		t.Fatal("failed update changed references", err)
	}
	bot, err := s.Bot(ctx, "t", "worker")
	if err != nil {
		t.Fatal(err)
	}
	bot.Private = true
	if err := s.UpdateBot(ctx, "main", bot); !errors.Is(err, ErrPrivateBot) {
		t.Fatalf("linked bot became private: %v", err)
	}
}

func TestProjectBotReferencesRejectStaleReplacement(t *testing.T) {
	ctx := context.Background()
	s, path := fixture(t)
	root := t.TempDir()
	other, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if err := s.SetProjectBots(ctx, "t", "main", root, nil, []string{"worker"}); err != nil {
		t.Fatal(err)
	}
	if err := other.SetProjectBots(ctx, "t", "main", root, nil, []string{"main"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale selection overwrote another window: %v", err)
	}
	if err := other.SetProjectBots(ctx, "t", "main", root, nil, []string{"worker"}); err != nil {
		t.Fatalf("retrying an already applied selection failed: %v", err)
	}
	bots, err := s.ProjectBots(ctx, "t", "main", root)
	if err != nil || len(bots) != 1 || bots[0].ID != "worker" {
		t.Fatalf("stale save changed references: %+v %v", bots, err)
	}
}
