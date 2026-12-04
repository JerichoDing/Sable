package app

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"sable/internal/business"
	"sable/internal/review"
	"sable/internal/theme"
)

type reviewFake struct {
	err         error
	sessionID   string
	lists       []review.Query
	reads       []review.Cursor
	exported    []review.Session
	exportQuery review.Query
}

func (f *reviewFake) List(_ context.Context, q review.Query) (review.ListPage, error) {
	f.lists = append(f.lists, q)
	if f.err != nil {
		return review.ListPage{}, f.err
	}
	id := f.sessionID
	if id == "" {
		id = "s1"
	}
	if q.Offset > 0 {
		id += "-next"
	}
	return review.ListPage{Sessions: []review.Session{{ID: id, File: id + ".jsonl", ProjectRoot: q.ProjectRoot, Version: "v1", Modified: time.Date(2026, 11, 10, 10, 0, 0, 0, time.Local)}}, Total: 51, HasMore: q.Offset == 0}, nil
}

func TestReviewUsesRealSessionTitleAndAccessibleActions(t *testing.T) {
	a := newDialogTestApp()
	a.projectRoot = t.TempDir()
	a.chat.AttachClient(nil, a.projectRoot, &sidebarFixtureClient{})
	a.reviewOverride = &reviewFake{sessionID: "code"}
	a.reviewLaunch = func(work func() func()) { work()() }
	a.navigate("review")
	tt := ui.NewTester(a.view, 1000, 1200)
	tt.Frame()
	if !tt.HasText("代码审查") {
		t.Fatal("review did not use the actual conversation title")
	}
	if row, ok := tt.Access("查看会话 代码审查"); !ok || row.Description != "会话 ID code" {
		t.Fatalf("review action lacks title or identity: %+v", row)
	}
	if err := tt.Click("选择会话 代码审查"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("查看会话 代码审查"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.review.chosen) != 1 || !tt.HasText("page offset 0") {
		t.Fatal("named row did not select and open the real evidence")
	}
	if err := tt.Click("review-evidence-close"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.Focused("查看会话 代码审查") {
		t.Fatal("closing evidence did not return to the named row")
	}
}
func (f *reviewFake) Read(_ context.Context, _ review.Session, c review.Cursor) (review.ReadPage, error) {
	f.reads = append(f.reads, c)
	if f.err != nil {
		return review.ReadPage{}, f.err
	}
	return review.ReadPage{Entries: []review.Evidence{{Line: c.Line + 1, Role: "assistant", Text: fmt.Sprintf("page offset %d", c.Offset)}}, Next: review.Cursor{Offset: c.Offset + 100, Line: c.Line + 50, Version: "v1"}, HasMore: c.Offset == 0}, nil
}
func (f *reviewFake) Export(_ context.Context, q review.Query, ss []review.Session) (string, error) {
	f.exportQuery = q
	f.exported = ss
	if f.err != nil {
		return "", f.err
	}
	return q.ProjectRoot + "/session-review.md", nil
}

func TestReviewUISelectionPagingAndExport(t *testing.T) {
	a := newDialogTestApp()
	a.projectRoot = t.TempDir()
	a.nav = "review"
	fake := &reviewFake{}
	a.reviewOverride = fake
	a.reviewLaunch = func(work func() func()) { work()() }
	tt := ui.NewTester(a.view, theme.WindowWidth, theme.WindowHeight)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		tt.Frame()
	}
	tt.Frame()
	click("review-export")
	if len(fake.exported) > 0 {
		t.Fatal("empty export enabled")
	}
	click("review-start")
	tt.Type("2026-11-01")
	click("review-end")
	tt.Type("2026-11-10")
	click("review-load")
	if len(fake.lists) != 1 || fake.lists[0].Start.Day() != 1 || fake.lists[0].End.Day() != 11 {
		t.Fatalf("date filter not applied: %+v", fake.lists)
	}
	click("查看会话 s1")
	click("review-evidence-next")
	if len(fake.reads) != 2 || fake.reads[1].Offset != 100 || !tt.HasText("page offset 100") {
		t.Fatalf("evidence page not advanced: %+v", fake.reads)
	}
	click("review-evidence-prev")
	if fake.reads[2].Offset != 0 {
		t.Fatal("previous evidence page")
	}
	click("选择会话 s1")
	click("review-list-next")
	if fake.lists[len(fake.lists)-1].Offset != review.PageSize || len(a.review.chosen) != 1 {
		t.Fatal("list page lost selection")
	}
	click("选择会话 s1-next")
	click("review-load")
	click("review-export")
	if len(fake.exported) != 2 || fake.exported[0].ID == fake.exported[1].ID || fake.exportQuery.ProjectRoot != a.projectRoot {
		t.Fatal("selection export wrong")
	}
	if a.review.result.Current().Data.report == "" {
		t.Fatal("report not surfaced")
	}
	click("review-load")
	if len(a.review.chosen) != 2 || a.review.result.Current().Data.current != nil {
		t.Fatal("reapplying dates should preserve both selections and close the preview")
	}
}

func TestReviewQueryValidationAndStaleCallbacks(t *testing.T) {
	for _, pair := range [][2]string{{"2026-02-30", ""}, {"2026-11-10", "2026-11-01"}} {
		if _, err := business.ParseDateRangeQuery("/project", pair[0], pair[1]); err == nil {
			t.Fatalf("accepted %v", pair)
		}
	}
	a := newDialogTestApp()
	a.projectRoot = "/project-a"
	a.reviewOverride = &reviewFake{}
	var pending func() func()
	a.reviewLaunch = func(work func() func()) { pending = work }
	old := a.reviewFor()
	a.loadReview(old, true, 0)
	if !old.result.Current().Busy {
		t.Fatal("missing loading state")
	}
	apply := pending()
	// Simulate workspace lifecycle; switching back to A must not accept old A IO.
	a.projectRoot = "/project-b"
	a.review = nil
	a.reviewFor()
	a.projectRoot = "/project-a"
	a.review = nil
	current := a.reviewFor()
	apply()
	if a.review != current || a.review.result.Current().Loaded || len(a.review.result.Current().Data.list.Sessions) > 0 {
		t.Fatal("stale result contaminated new workspace")
	}
}

func TestReviewSelectionLimit(t *testing.T) {
	a := newDialogTestApp()
	a.projectRoot = "/project"
	p := a.reviewFor()
	for i := 0; i < 21; i++ {
		a.toggleReviewSelection(p, review.Session{File: fmt.Sprintf("%d.jsonl", i)})
	}
	if len(p.chosen) != 20 || p.err == "" {
		t.Fatal("selection limit missing")
	}
}

func TestReviewFailuresKeepAppliedRangeEvidenceSelectionAndReport(t *testing.T) {
	a := newDialogTestApp()
	a.projectRoot, a.nav = t.TempDir(), "review"
	peer, queue := &reviewFake{}, &memoryAsyncQueue{}
	a.reviewOverride, a.reviewLaunch = peer, queue.launch
	p := a.reviewFor()
	p.start, p.end = "2026-11-01", "2026-11-02"
	a.loadReview(p, true, 0)
	queue.complete(t)()
	meta := p.result.Current().Data.list.Sessions[0]
	a.toggleReviewSelection(p, meta)
	a.readReview(p, meta, review.Cursor{}, nil)
	queue.complete(t)()
	a.exportReview(p)
	queue.complete(t)()
	before := p.result.Current().Data
	p.start = "2026-02-30"
	a.loadReview(p, true, 0)
	if len(queue.jobs) != 0 || p.err == "" || p.start != "2026-02-30" || p.result.Current().Data.query != before.query || len(p.chosen) != 1 {
		t.Fatal("invalid date issued IO or consumed the edited filter and the last good query")
	}
	p.start, p.end = "2026-12-01", "2026-12-02"
	peer.err = errors.New("offline")
	for _, operation := range []func(){func() { a.loadReview(p, true, 0) }, func() { a.readReview(p, meta, before.evidence.Next, []review.Cursor{before.cursor}) }, func() { a.exportReview(p) }} {
		operation()
		a.loadReview(p, true, 0)
		a.readReview(p, meta, review.Cursor{}, nil)
		a.exportReview(p)
		a.toggleReviewSelection(p, meta)
		if len(queue.jobs) != 1 || !p.result.Current().Busy || len(p.chosen) != 1 {
			t.Fatal("review busy fence allowed overlapping operations/selection")
		}
		queue.complete(t)()
		s := p.result.Current()
		d := s.Data
		if s.Busy || !s.Loaded || s.Err != "offline" || d.report != before.report || d.report == "" || d.query != before.query || len(d.list.Sessions) != 1 || d.current != before.current || len(d.evidence.Entries) != 1 || d.evidence.Entries[0].Text != before.evidence.Entries[0].Text || d.cursor != before.cursor || len(d.history) != len(before.history) || len(p.chosen) != 1 || p.start != "2026-12-01" || p.end != "2026-12-02" {
			t.Fatal("failed review operation replaced prior results, selection, report or date draft")
		}
	}
	peer.err = nil
	a.loadReview(p, true, 0)
	queue.complete(t)()
	d := p.result.Current().Data
	if len(p.chosen) != 0 || d.current != nil || d.report != "" || d.query.Start.Month() != time.December {
		t.Fatal("successful reset did not apply the edited date range")
	}
}
