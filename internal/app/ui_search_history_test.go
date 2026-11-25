package app

import (
	"path/filepath"
	"slices"
	"testing"

	"mygo-pilot/internal/services/settings"
)

func TestSidebarSearchWritesLatestHistoryAfterClear(t *testing.T) {
	a := &App{settingsStore: settings.NewStore(filepath.Join(t.TempDir(), "settings.json"))}
	var pending []func() func()
	a.workspaceIOLaunch = func(job func() func()) { pending = append(pending, job) }
	a.rememberSearch("first")
	a.rememberSearch("second")
	a.clearSearchHistory()
	a.rememberSearch("latest")
	a.rememberSearch("latest")
	if len(pending) != 1 {
		t.Fatal("overlapping search history writes", len(pending))
	}
	pending[0]()()
	if len(pending) != 2 {
		t.Fatal("latest snapshot not scheduled after older write", len(pending))
	}
	pending[1]()()
	s, err := a.settingsStore.Load()
	if err != nil || !slices.Equal(s.SearchHistory, []string{"latest"}) || a.searchSave.Busy() {
		t.Fatalf("persisted=%v err=%v busy=%v", s.SearchHistory, err, a.searchSave.Busy())
	}
}
