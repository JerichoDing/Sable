package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"sable/internal/term"
)

const desktopRegressionWidth, desktopRegressionHeight = 880, 580

func TestUIPageContentStartsInMainPaneAtMinimumWindow(t *testing.T) {
	pages := []struct {
		nav, marker string
	}{
		{"chat", "聊天欢迎区"},
		{"files", "选择左侧文件预览"},
		{"agent", "Skills"},
		{"memory", "新建记忆"},
		{"planning", "清单"},
		// Anchor to the editable control, not a descriptive subtitle that can
		// change without affecting the main-pane layout contract.
		{"vault", "vault-refresh"},
		{"review", "review-load"},
		// The channel page now shares the settings model form; its old subtitle
		// was removed. Keep checking the visible page heading's main-pane bounds.
		{"channels", "渠道页面标题"},
		{"terminal", "term-tab-0"},
	}
	for _, page := range pages {
		for _, dark := range []bool{false, true} {
			t.Run(page.nav+map[bool]string{false: "/light", true: "/dark"}[dark], func(t *testing.T) {
				a := newDialogTestApp()
				a.nav = page.nav
				a.term = term.NewPage(t.TempDir())
				tt := ui.NewTester(a.view, desktopRegressionWidth, desktopRegressionHeight)
				tt.SetVibrancy(false)
				tt.SetDark(dark)
				tt.Frame()
				r, ok := tt.Find(page.marker)
				if !ok || r.W <= 0 || r.H <= 0 || r.X < sidebarWidth || r.X+r.W > desktopRegressionWidth || r.Y+r.H > desktopRegressionHeight {
					t.Fatalf("%s marker is clipped or still in sidebar: %+v found=%v", page.marker, r, ok)
				}
				a.term.Close()
			})
		}
	}
}
