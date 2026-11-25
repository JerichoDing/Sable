package chat

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/theme"
)

func TestNavigationSearchHighlightMotionAndSelection(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		t.Run(map[bool]string{false: "animated", true: "reduced"}[reduced], func(t *testing.T) {
			ch := New("")
			ch.navigationSearchOpen = true
			picked := ""
			ch.NavigationSearchItems = func(string) []NavigationSearchItem {
				return []NavigationSearchItem{
					{ID: "one", Title: "第一项", Run: func() { picked = "one" }},
					{ID: "two", Title: "第二项", Run: func() { picked = "two" }},
				}
			}
			tt := ui.NewTester(func(c *ui.Context) { ch.pal = theme.PaletteFor(c.Theme()); ch.NavigationSearch(c) }, 800, 700)
			tt.SetPreferences(ui.Preferences{ReduceMotion: reduced})
			tt.Frame()
			tt.Advance(theme.MotionBase * 2)
			tt.Frame()
			r, ok := tt.Find("搜索结果 第二项")
			if !ok {
				t.Fatal("second result missing")
			}
			x, y := int(r.X+r.W-theme.Space4), int(r.Y+r.H-theme.Space3)
			before := tt.Image().RGBAAt(x, y)
			tt.Key(0, ui.KeyDown)
			tt.Frame()
			if ch.historySearch.cursor != 1 || !tt.Focused("会话搜索词") {
				t.Fatal("arrow did not immediately select second result")
			}
			tt.Advance(theme.MotionBase / 4)
			tt.Frame()
			mid := tt.Image().RGBAAt(x, y)
			tt.Advance(theme.MotionBase)
			tt.Frame()
			after := tt.Image().RGBAAt(x, y)
			if before == after {
				t.Fatalf("selected result has no visible highlight: %v", after)
			}
			if reduced && mid != after {
				t.Fatalf("reduced-motion highlight changed over time: %v -> %v", mid, after)
			}
			if !reduced && mid == after {
				t.Fatalf("highlight skipped its transition: %v", after)
			}
			tt.Key(0, ui.KeyEnter)
			if picked != "two" {
				t.Fatalf("Enter selected %q, want two", picked)
			}
		})
	}
}

func TestNavigationSearchHighlightFollowsRapidKeysAndScroll(t *testing.T) {
	ch := New("")
	ch.navigationSearchOpen = true
	picked := -1
	ch.NavigationSearchItems = func(string) []NavigationSearchItem {
		items := make([]NavigationSearchItem, 30)
		for i := range items {
			index := i
			items[i] = NavigationSearchItem{ID: fmt.Sprint(i), Title: fmt.Sprint(i), Run: func() { picked = index }}
		}
		return items
	}
	tt := ui.NewTester(func(c *ui.Context) { ch.pal = theme.PaletteFor(c.Theme()); ch.NavigationSearch(c) }, 800, 700)
	tt.Frame()
	tt.Advance(theme.MotionBase * 2)
	for i := 0; i < 18; i++ {
		tt.Key(0, ui.KeyDown)
		tt.Advance(theme.MotionBase / 8)
	}
	tt.Key(0, ui.KeyUp)
	tt.Advance(theme.MotionBase * 2)
	tt.Frame()
	if ch.historySearch.cursor != 17 {
		t.Fatalf("cursor = %d, want 17", ch.historySearch.cursor)
	}
	r, ok := tt.Find("搜索结果 17")
	if !ok || r.Y < 0 || r.Y+r.H > 700 {
		t.Fatalf("selected row was not revealed: %+v, %v", r, ok)
	}
	other, ok := tt.Find("搜索结果 16")
	if !ok {
		t.Fatal("neighbor row missing")
	}
	x := int(r.X + r.W - theme.Space4)
	selected := tt.Image().RGBAAt(x, int(r.Y+r.H/2))
	unselected := tt.Image().RGBAAt(x, int(other.Y+other.H/2))
	if selected == unselected {
		t.Fatalf("highlight did not settle on revealed row: %v", selected)
	}
	tt.Key(0, ui.KeyEnter)
	if picked != 17 {
		t.Fatalf("Enter selected %d, want 17", picked)
	}
}
