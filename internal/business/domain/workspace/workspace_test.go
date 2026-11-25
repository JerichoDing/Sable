package workspace

import (
	"slices"
	"testing"
	"time"

	"sable/internal/planning"
	"sable/internal/protocol"
)

func TestMemoryBudgetAndLayerProjection(t *testing.T) {
	files := []protocol.MemoryFile{
		{Scope: "global", Name: "user_profile.md", Chars: 5000},
		{Scope: "project", Name: "MEMORY.md", Chars: 3501},
		{Scope: "global", Name: "user_profile.md", Chars: 21, Budget: 20},
		{Scope: "project", Name: "topic.md", Chars: 6000},
		{Scope: "archived", Name: "MEMORY.md", Chars: 5001},
	}
	for i, want := range []int{5000, 3500, 20, 0, 0} {
		if got := BudgetLimit(files[i]); got != want || IsBudgetOver(files[i]) != (i == 1 || i == 2) {
			t.Fatalf("file %d: budget=%d, over=%t", i, got, IsBudgetOver(files[i]))
		}
	}
	if got := SummarizeMemory(files); got != (MemorySummary{Global: 2, Project: 2, Archived: 1, TotalChars: 19523, OverBudget: 2}) {
		t.Fatalf("wrong layer/budget projection: %+v", got)
	}
	if got := SummarizeMemory([]protocol.MemoryFile{{Scope: "other"}}); got.Project != 0 {
		t.Fatal("unknown layer counted as a project")
	}
	if n := MemoryChars("ab中\U00020000"); n != 5 {
		t.Fatalf("editor budget disagrees with wire UTF-16 units: %d", n)
	}
}

func TestMemoryIdentityAndOptimisticRevision(t *testing.T) {
	for _, p := range []MemoryPolicy{{Root: "/a", Scope: "project", Name: "same.md"}, {Root: "/a", Scope: "global", Name: "same.md"}} {
		wantRoot := ""
		if p.Scope == "project" {
			wantRoot = "/a"
		}
		for _, test := range []struct {
			conflict, overwrite bool
			wantRev             string
		}{{false, false, "rev1"}, {false, true, "rev1"}, {true, false, "rev1"}, {true, true, ""}} {
			r, err := p.WriteRequest("draft", "rev1", test.conflict, test.overwrite)
			if err != nil || r.ProjectRoot != wantRoot || r.Name != p.Name || r.Content != "draft" || r.Rev != test.wantRev {
				t.Fatalf("%+v: %+v %v", test, r, err)
			}
		}
		if _, err := p.WriteRequest("draft", "", false, true); err == nil {
			t.Fatal("missing revision became a blind write")
		}
	}
	for _, p := range []MemoryPolicy{{Scope: "project", Name: "note.md"}, {Root: "/a", Scope: "archived", Name: "note.md"}, {Scope: "global"}} {
		if _, err := p.WriteRequest("draft", "rev", true, true); err == nil {
			t.Fatalf("unaddressable identity issued a write: %+v", p)
		}
	}
}

func TestBuildCreateTodoRequestStrictDate(t *testing.T) {
	for input, want := range map[string]time.Time{
		" 2028-02-29 ":                  time.Date(2028, 2, 29, 0, 0, 0, 0, time.Local),
		"2026-11-24 09:07":              time.Date(2026, 11, 24, 9, 7, 0, 0, time.Local),
		"2026-11-24T10:00:02.345+02:30": time.Date(2026, 11, 24, 7, 30, 2, 345000000, time.UTC),
		"2026-11-24T07:30:02Z":          time.Date(2026, 11, 24, 7, 30, 2, 0, time.UTC),
	} {
		r, err := BuildCreateTodoRequest("  事项  ", input)
		if err != nil || r.Title != "事项" || r.DueAt == nil || *r.DueAt != want.UnixMilli() {
			t.Errorf("%q: %+v, %v", input, r, err)
		}
	}
	if r, err := BuildCreateTodoRequest("事项", "   "); err != nil || r.DueAt != nil {
		t.Fatalf("empty due must stay optional: %+v %v", r, err)
	}
	if _, err := BuildCreateTodoRequest("  ", ""); err == nil {
		t.Fatal("accepted blank title")
	}
	for _, input := range []string{"2026-02-29", "2026-2-03", "2026-02-03 7:15", "2026-02-03 24:00", "2026-02-03 12:34:00", "2026-02-03T10:00:00", "2026-02-03T1:00:00Z", "2026-02-03T12:30:00+24:00", "2026-02-03T12:30:00+00:60", "2026-02-03T12:30:00,5Z", "tomorrow"} {
		if _, err := BuildCreateTodoRequest("事项", input); err == nil {
			t.Errorf("accepted invalid deadline %q", input)
		}
	}
}

func TestSplitTodosPreservesOrder(t *testing.T) {
	ts := []planning.Todo{{ID: "a", Status: "completed"}, {ID: "b", Status: "open"}, {ID: "c", Status: "completed"}, {ID: "d", Status: ""}}
	open, done := SplitTodos(ts)
	ids := func(in []planning.Todo) []string {
		var out []string
		for _, item := range in {
			out = append(out, item.ID)
		}
		return out
	}
	if !slices.Equal(ids(open), []string{"b", "d"}) || !slices.Equal(ids(done), []string{"a", "c"}) || !slices.Equal(ids(ts), []string{"a", "b", "c", "d"}) {
		t.Fatalf("input/partitions: %v, %v, %v", ts, open, done)
	}
}

func TestParseDateRangeQueryUsesInclusiveLocalDates(t *testing.T) {
	q, err := ParseDateRangeQuery("/root", " 2028-02-29 ", "2028-02-29")
	start := time.Date(2028, 2, 29, 0, 0, 0, 0, time.Local)
	if err != nil || q.ProjectRoot != "/root" || !q.Start.Equal(start) || !q.End.Equal(start.AddDate(0, 0, 1)) {
		t.Fatalf("same-day range: %+v %v", q, err)
	}
	q, err = ParseDateRangeQuery("/root", "", "  ")
	if err != nil || !q.Start.IsZero() || !q.End.IsZero() {
		t.Fatalf("unbounded range: %+v %v", q, err)
	}
	for _, dates := range [][2]string{{"2026-11-24", "2026-11-23"}, {"2026-2-1", ""}, {"", "2026-02-29"}, {"", "2026-11-24 12:30"}} {
		if _, err := ParseDateRangeQuery("/root", dates[0], dates[1]); err == nil {
			t.Errorf("accepted invalid range %v", dates)
		}
	}
}
