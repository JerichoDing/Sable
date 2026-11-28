package app

import (
	"context"
	"errors"
	"testing"

	"github.com/egoist/mygo/ui"

	"sable/internal/protocol"
)

type memoryPrefsFake struct {
	prefs protocol.MemoryPreferences
	err   error
	saves []protocol.MemoryPreferences
}

func (f *memoryPrefsFake) GetMemoryPreferences(context.Context) (protocol.MemoryPreferences, error) {
	return f.prefs, f.err
}
func (f *memoryPrefsFake) SetMemoryPreferences(_ context.Context, p protocol.MemoryPreferences) (protocol.MemoryPreferences, error) {
	f.saves = append(f.saves, p)
	if f.err == nil {
		f.prefs = p
	}
	return f.prefs, f.err
}

func TestMemoryPreferencesReadSaveAndFailureRetainsDraft(t *testing.T) {
	a := newDialogTestApp()
	f := &memoryPrefsFake{prefs: protocol.MemoryPreferences{AutoUpdateProject: true, AutoRecall: true, GlobalLimit: 5000, ProjectLimit: 3500}}
	q := &memoryAsyncQueue{}
	oldClient := memoryPreferencesClientFor
	memoryPreferencesClientFor = func(*App) memoryPreferencesAPI { return f }
	a.workspaceIOLaunch = q.launch
	t.Cleanup(func() { memoryPreferencesClientFor = oldClient })
	tt := foundationTester(a, 600, 430, a.memoryPreferencesRows)
	tt.Frame()
	if err := tt.Click("memory-prefs-load"); err != nil {
		t.Fatal(err)
	}
	if !a.memoryPrefs.busy || a.memoryPrefs.loaded {
		t.Fatal("load state not represented")
	}
	q.complete(t)()
	tt.Frame()
	if err := tt.Click("切换自动更新项目记忆"); err != nil {
		t.Fatal(err)
	}
	if a.memoryPrefs.draft.AutoUpdateProject || !a.memoryPrefs.draft.AutoRecall {
		t.Fatal("saving decisions and recalling related notes must be independent")
	}
	if err := tt.Click("切换自动召回"); err != nil {
		t.Fatal(err)
	}
	if a.memoryPrefs.draft.AutoRecall || !a.memoryPrefs.current.AutoRecall || len(f.saves) != 0 {
		t.Fatal("draft should remain unsaved")
	}
	if err := tt.Click("memory-prefs-save"); err != nil {
		t.Fatal(err)
	}
	if !a.memoryPrefs.busy {
		t.Fatal("save did not start")
	}
	f.err = errors.New("write failed")
	q.complete(t)()
	tt.Frame()
	if a.memoryPrefs.err == "" || a.memoryPrefs.draft.AutoRecall || !a.memoryPrefs.current.AutoRecall {
		t.Fatal("failed save lost draft or changed applied prefs")
	}
	f.err = nil
	if err := tt.Click("memory-prefs-save"); err != nil {
		t.Fatal(err)
	}
	q.complete(t)()
	tt.Frame()
	if a.memoryPrefs.current.AutoRecall || a.memoryPrefs.current != a.memoryPrefs.draft || a.memoryPrefs.err != "" {
		t.Fatal("successful save not applied")
	}
	if err := tt.Click("调整全局画像容量"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("7000")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if err := tt.Click("memory-prefs-save"); err != nil {
		t.Fatal(err)
	}
	q.complete(t)()
	tt.Frame()
	if f.prefs.GlobalLimit != 7000 {
		t.Fatalf("numeric preference did not reach RPC: %+v", f.prefs)
	}
	f.prefs.ProjectLimit = 8000
	if err := tt.Click("memory-prefs-refresh"); err != nil {
		t.Fatal(err)
	}
	q.complete(t)()
	tt.Frame()
	if a.memoryPrefs.draft.ProjectLimit != 8000 {
		t.Fatal("refresh didn't replace stale draft")
	}
}
