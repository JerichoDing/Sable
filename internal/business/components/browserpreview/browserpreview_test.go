package browserpreview

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"sable/internal/theme"
)

func TestBrowserPreviewDockAndClose(t *testing.T) {
	var opened bool
	var closed bool

	m := Model{
		Title:     "Example Docs",
		URL:       "https://example.com/docs",
		Active:    true,
		QuietMode: true,
	}

	tester := ui.NewTester(func(c *ui.Context) {
		View(c, Props{
			Model:      m,
			OnOpenDock: func() { opened = true },
			OnClose:    func() { closed = true },
		})
	}, 1024, 768)
	tester.Frame()

	if err := tester.Click("展开右侧浏览器面板"); err != nil {
		t.Fatalf("%s: %v", "failed to click expand dock", err)
	}
	if !opened {
		t.Fatal("expected opened=true")
	}

	if err := tester.Click("隐藏浏览器预览"); err != nil {
		t.Fatalf("%s: %v", "failed to click close", err)
	}
	if !closed {
		t.Fatal("expected closed=true")
	}
}

func TestFloatingPreviewDragBoundsAndControls(t *testing.T) {
	var dock, hide int
	var sidebar float32 = 180
	model := Model{Key: "tab", Title: "项目文档", URL: "https://example.com/"}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Row(c).Fill().Children(func() {
			ui.Box(c).Width(sidebar)
			ui.Box(c).Grow(1).FillHeight().Children(func() {
				View(c, Props{Model: model, OnOpenDock: func() { dock++ }, OnClose: func() { hide++ }})
			})
		})
	}, 900, 650)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true, TextScale: 1})
	bounds := func(label string) ui.Rect {
		t.Helper()
		tt.Frame()
		r, ok := tt.Find(label)
		if !ok || r.W <= 0 || r.H <= 0 {
			t.Fatalf("missing %s: %+v", label, r)
		}
		return r
	}
	drag := func(dx, dy float32) {
		r := bounds("拖动浏览器预览")
		x, y := r.X+r.W/2, r.Y+r.H/2
		tt.Press(x, y)
		tt.Move(x+dx, y+dy)
		tt.Release(x+dx, y+dy)
		tt.Frame()
	}
	original := bounds("浏览器浮动预览")
	if original.X+original.W != 900-theme.Space3 || original.Y != theme.ChatHeaderHeight+theme.Space2 {
		t.Fatalf("not anchored below header on right: %+v", original)
	}
	drag(-130, 100)
	model.Title = "刷新后的预览"
	moved := bounds("浏览器浮动预览")
	if moved.X != original.X-130 || moved.Y != original.Y+100 || dock+hide != 0 {
		t.Fatalf("drag: before=%+v after=%+v dock=%d hide=%d", original, moved, dock, hide)
	}
	for _, label := range []string{"打开浏览器面板", "展开右侧浏览器面板", "隐藏浏览器预览"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	if dock != 2 || hide != 1 {
		t.Fatalf("after dragging: dock=%d hide=%d", dock, hide)
	}
	drag(-850, 650)
	edge := bounds("浏览器浮动预览")
	if edge.X != sidebar+theme.Space3 || edge.Y+edge.H != 650-theme.Space3 {
		t.Fatalf("escaped pane: %+v", edge)
	}
	sidebar = 50
	tt.SetSize(350, 360)
	tt.Frame()
	edge = bounds("浏览器浮动预览")
	if edge.X < sidebar || edge.X+edge.W > 350 || edge.Y+edge.H > 360 {
		t.Fatalf("escaped resized pane: %+v", edge)
	}
}
