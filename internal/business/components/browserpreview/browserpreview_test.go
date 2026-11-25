package browserpreview

import (
	"testing"

	"github.com/egoist/mygo/ui"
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
