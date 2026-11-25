package state

import (
	"errors"
	"slices"
	"testing"
)

func TestAsyncResourceFencesABAAndPreservesLastGoodData(t *testing.T) {
	var r, other AsyncResource[string]
	old, ok := r.StartLoad("A")
	if !ok {
		t.Fatal("first load rejected")
	}
	if _, ok := r.StartLoad("A"); ok {
		t.Fatal("concurrent load accepted")
	}
	if other.FinishSuccess(old, "other window") {
		t.Fatal("foreign ticket accepted")
	}
	r.EnsureScope("B")
	current, ok := r.StartLoad("A")
	if !ok || old.Epoch == current.Epoch || r.FinishError(old, "late") {
		t.Fatal("ABA load accepted")
	}
	if !r.FinishSuccess(current, "list") || r.FinishSuccess(current, "twice") {
		t.Fatal("load did not settle exactly once")
	}
	retry, _ := r.StartLoad("A")
	r.FinishError(retry, "offline")
	if s := r.Current(); s.Busy || !s.Loaded || s.Data != "list" || s.Err != "offline" {
		t.Fatalf("last good data lost: %+v", s)
	}
	r.EnsureScope("B")
	if s := r.Current(); s.Data != "" || s.Loaded || s.Err != "" {
		t.Fatalf("state leaked across scopes: %+v", s)
	}
	// Entire page value replaced at its original address; even an identical
	// scope/epoch must not make the abandoned callback current.
	r = AsyncResource[string]{}
	abandoned, _ := r.StartLoad("A")
	r = AsyncResource[string]{}
	fresh, _ := r.StartLoad("A")
	if r.FinishSuccess(abandoned, "wrong instance") || !r.FinishSuccess(fresh, "ok") {
		t.Fatal("reset revived ticket")
	}
}

func TestMutationAndDraftKeepUnsavedChanges(t *testing.T) {
	var f DraftForm[string]
	f.Open("old")
	f.Value = "edited"
	invalid := errors.New("invalid")
	if _, err := f.Start("A", func(string) error { return invalid }); err != invalid || f.Busy() {
		t.Fatal("validation started a write")
	}
	pending, _ := f.Start("A", nil)
	if _, err := f.Start("A", nil); !errors.Is(err, ErrBusy) {
		t.Fatal("double submit")
	}
	if !f.Finish(pending, errors.New("conflict")) || !f.Dirty() || f.Value != "edited" {
		t.Fatal("failed save lost draft")
	}
	pending, _ = f.Start("A", nil)
	f.Value = "newer"
	if !f.Finish(pending, nil) || !f.Dirty() || f.Value != "newer" {
		t.Fatal("completion consumed newer edits")
	}
	f.Discard()
	if f.Value != "edited" || f.Dirty() {
		t.Fatal("discard did not restore committed snapshot")
	}
	pending, _ = f.Start("A", nil)
	f.Open("reopened")
	if f.Finish(pending, nil) || f.Value != "reopened" {
		t.Fatal("late save applied to replacement form")
	}
}

func TestRouteHistoryBranchesAndDetachedParentSnapshot(t *testing.T) {
	var h RouteHistory[string]
	h.Push("A")
	h.Push("B")
	parents := h.Parents()
	e := h.Epoch()
	if v, ok := h.Back("C"); !ok || v != "B" || h.Epoch() == e {
		t.Fatal("back lost route/epoch")
	}
	if v, ok := h.Forward("B"); !ok || v != "C" {
		t.Fatal("forward lost child")
	}
	h.Back("C")
	h.Push("D")
	if h.CanForward() {
		t.Fatal("abandoned branch survived")
	}
	if !slices.Equal(parents, []string{"A", "B"}) {
		t.Fatal("snapshot aliased host")
	}
	h.Clear()
	h.Restore(parents)
	parents[1] = "mutated"
	if v, _ := h.DiscardTop(); v != "B" || h.CanForward() {
		t.Fatal("parent return kept child or alias")
	}
	if v, _ := h.Peek(); v != "A" {
		t.Fatal(v)
	}
}

func TestHistoryQueueAndGroupedDirectory(t *testing.T) {
	var q HistoryQueue
	stored := []string{" ", "one ", "one", "two", "three"}
	q.Restore(stored, 2)
	stored[1] = "changed after loading"
	if !slices.Equal(q, HistoryQueue{"one", "two"}) {
		t.Fatal("invalid or aliased restored history", q)
	}
	q = nil
	for _, v := range []string{"one", "two", "three", " two ", "four"} {
		q.Remember(v, 3)
	}
	if !slices.Equal(q, HistoryQueue{"four", "two", "three"}) || q.Remember("four", 3) || q.Remember("  ", 3) {
		t.Fatal(q)
	}
	s := SearchCoordinator[string]{Index: NewDirectoryIndex(" Bot ")}
	s.Add("人员", "Other", "secondary", "bot role")
	s.Add("操作", "Bot", "command")
	s.Add("人员", "Main Bot", "contains")
	s.Add("人员", "BOT", "exact")
	s.Add("人员", "Bot Two", "prefix")
	s.AddLazy("人员", "none", func() string { t.Fatal("nonmatching row projected"); return "absent" })
	if got := s.Results(0); !slices.Equal(got, []string{"exact", "prefix", "contains", "secondary", "command"}) {
		t.Fatal(got)
	}
	if got := s.Results(2); !slices.Equal(got, []string{"exact", "prefix"}) {
		t.Fatal(got)
	}
}
