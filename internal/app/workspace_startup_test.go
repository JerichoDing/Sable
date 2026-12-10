package app

import (
	"os"
	"path/filepath"
	"testing"

	"sable/internal/services/settings"
)

func TestStartupWorkspaceRequiresAnExistingSelection(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Chdir(root)
	file := filepath.Join(root, "file")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"", ".", home, file, filepath.Join(root, "missing")} {
		if got := startupWorkspace(path); got != "" {
			t.Fatalf("unexpected startup workspace %q for %q", got, path)
		}
	}
	if got := startupWorkspace(root); got != root {
		t.Fatalf("saved workspace was not restored: %q", got)
	}
}

func TestSelectingExistingWorkspacePersistsSelectionWithoutDuplicating(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	path := filepath.Join(t.TempDir(), "settings.json")
	store := settings.NewStore(path)
	if err := store.Save(settings.Settings{ProjectRoots: []string{first, second}, ActiveProjectRoot: first, DefaultModel: "keep/model"}); err != nil {
		t.Fatal(err)
	}
	a := &App{settingsStore: store, projectRoots: []string{first, second}}
	if err := a.ensureProjectRoot(second); err != nil {
		t.Fatal(err)
	}
	s, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if s.ActiveProjectRoot != second || len(s.ProjectRoots) != 2 || s.DefaultModel != "keep/model" {
		t.Fatalf("selection corrupted preferences: %+v", s)
	}
	if got := startupWorkspace(s.ActiveProjectRoot); got != second {
		t.Fatalf("restart selected %q", got)
	}
	if err := os.WriteFile(path, []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.ensureProjectRoot(t.TempDir()); err == nil {
		t.Fatal("corrupt settings must reject selection")
	}
	if len(a.projectRoots) != 2 {
		t.Fatal("failed selection changed runtime list")
	}
}
