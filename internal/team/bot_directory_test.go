package team

import (
	"context"
	"errors"
	"testing"
)

func TestCopyBotToDirectoryPreservesSourceAndCapabilities(t *testing.T) {
	s, _ := fixture(t)
	ctx := context.Background()
	saveTestCapability(t, s, "main", testSkill("summary"))
	assignTestCapabilities(t, s, "worker", "summary")
	source, err := s.Bot(ctx, "t", "worker")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CreateContext(ctx, "t", "main", source.ID, "original-context"); err != nil {
		t.Fatal(err)
	}
	source, _ = s.Bot(ctx, "t", source.ID)
	root := t.TempDir()
	for _, tc := range []struct {
		actor, root string
		revision    int64
		want        error
	}{
		{"worker", root, source.Revision, ErrForbidden},
		{"main", "relative/path", source.Revision, ErrBotConfig},
		{"main", root, source.Revision - 1, ErrConflict},
	} {
		if err := s.CopyBotToDirectory(ctx, "t", tc.actor, source.ID, tc.revision, "new-workspace", "New workspace", tc.root); !errors.Is(err, tc.want) {
			t.Fatalf("copy validation: %v", err)
		}
		if _, err := s.Bot(ctx, "t", "new-workspace"); err == nil {
			t.Fatal("failed copy left a partial Bot")
		}
	}
	if err := s.CopyBotToDirectory(ctx, "t", "main", source.ID, source.Revision, "new-workspace", "New workspace", root); err != nil {
		t.Fatal(err)
	}
	got, err := s.Bot(ctx, "t", "new-workspace")
	if err != nil {
		t.Fatal(err)
	}
	if got.ProjectRoot != root || got.Contexts != 0 || got.Role != "member" || got.Model != source.Model || got.Instructions != source.Instructions {
		t.Fatalf("wrong independent Bot: %+v", got)
	}
	old, _ := s.Bot(ctx, "t", source.ID)
	if old.ProjectRoot != source.ProjectRoot || old.Contexts != source.Contexts || old.Revision != source.Revision {
		t.Fatal("source context changed")
	}
	snapshot, err := s.BotCapabilitySnapshot(ctx, "t", "main", got.ID, got.Revision)
	if err != nil || len(snapshot.Selected) != 1 || snapshot.Selected[0].Name != "summary" {
		t.Fatalf("capability references not copied atomically: %+v %v", snapshot, err)
	}
}
