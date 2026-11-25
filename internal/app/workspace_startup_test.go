package app

import (
	"os"
	"path/filepath"
	"testing"

	"mygo-pilot/internal/services/settings"
)

func TestStartupWorkspaceRestoresDesktopButPreservesTerminalDirectory(t *testing.T) {
	home, first, last, terminal := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	file := filepath.Join(home, "file")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, cwd, saved string
		roots            []string
		want             string
	}{
		{"desktop", "/", last, []string{first, "/"}, last},
		{"explicit root", "/", "/", []string{first, "/"}, "/"},
		{"terminal", terminal, last, []string{first}, terminal},
		{"legacy settings", "/", "", []string{"/", first}, first},
		{"removed selection", "/", filepath.Join(home, "missing"), []string{file, first}, first},
		{"no projects", "", "", []string{"/", file}, home},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := startupWorkspace(tc.cwd, home, tc.saved, tc.roots); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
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
	if got := startupWorkspace("/", t.TempDir(), s.ActiveProjectRoot, s.ProjectRoots); got != second {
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
