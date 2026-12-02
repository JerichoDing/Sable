package app

import (
	"image/color"
	"testing"

	"github.com/egoist/mygo/ui"
	"sable/internal/chat"
	"sable/internal/theme"
)

func rgbAt(img interface{ At(int, int) color.Color }, x, y int) color.RGBA {
	r, g, b, a := img.At(x, y).RGBA()
	return color.RGBA{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), uint8(a >> 8)}
}

func TestUIChromeBackgroundLayersAndMainBounds(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(map[bool]string{false: "light", true: "dark"}[dark], func(t *testing.T) {
			p := theme.PaletteFor(&ui.Theme{Dark: dark})
			wantSidebar := color.RGBA{R: p.Sidebar.R, G: p.Sidebar.G, B: p.Sidebar.B, A: p.Sidebar.A}
			wantMain := color.RGBA{R: p.Bg.R, G: p.Bg.G, B: p.Bg.B, A: p.Bg.A}
			a := newDialogTestApp()
			tt := ui.NewTester(a.view, desktopRegressionWidth, desktopRegressionHeight)
			tt.SetVibrancy(false)
			tt.SetDark(dark)
			tt.Frame()
			img := tt.Image()
			if got := rgbAt(img, 20, 220); got != wantSidebar {
				t.Fatalf("sidebar background = %+v, want %+v", got, wantSidebar)
			}
			main, ok := tt.Find("chat-main")
			if !ok {
				t.Fatal("missing chat pane")
			}
			// The gutter stays exposed even when the centered welcome header moves on resize.
			if got := rgbAt(img, int(main.X+theme.Space2), int(main.Y+main.H/2)); got != wantMain {
				t.Fatalf("main background = %+v, want %+v", got, wantMain)
			}
			if wantSidebar == wantMain {
				t.Fatalf("sidebar and main background collapsed to same color: %+v", wantMain)
			}
			if r, ok := tt.Find("消息输入"); !ok || r.X < sidebarWidth || r.X+r.W > desktopRegressionWidth || r.Y+r.H > desktopRegressionHeight {
				t.Fatalf("composer is outside main viewport: %+v found=%v", r, ok)
			}
		})
	}
}

func TestUIAttachedActionAccentHover(t *testing.T) {
	oldDraft := attachedDirDraft
	t.Cleanup(func() { attachedDirDraft = oldDraft })
	attachedDirDraft = t.TempDir()
	for _, dark := range []bool{false, true} {
		a := &App{}
		tt := foundationTester(a, 568, 200, a.attachedDirsRows)
		tt.SetDark(dark)
		tt.Frame()
		r := foundationRect(t, tt, "添加授权目录")
		tt.Move(r.X+r.W/2, r.Y+r.H/2)
		tt.Advance(theme.ColorFade)
		tt.Frame()
		got := rgbAt(tt.Image(), int(r.X+r.W/2), int(r.Y+3))
		want := a.pal.AccentHover
		if got.R != want.R || got.G != want.G || got.B != want.B {
			t.Errorf("dark=%v attachment action hover=%+v, want %+v", dark, got, want)
		}
	}
}

func TestUIChromeSemanticTheme(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := newDialogTestApp()
		var got ui.Theme
		tt := ui.NewTester(func(c *ui.Context) {
			a.view(c)
			got = *c.Theme()
		}, desktopRegressionWidth, desktopRegressionHeight)
		tt.SetDark(dark)
		tt.Frame()
		p := theme.PaletteFor(&got)
		for name, pair := range map[string][2]ui.Color{
			"accent": {got.Accent, p.Accent}, "accent text": {got.AccentText, p.OnAccent},
			"hover": {got.AccentHover, p.AccentHover}, "pressed": {got.AccentPressed, p.Accent},
			"danger": {got.Danger, p.Danger}, "warning": {got.Warning, p.Warning},
			"success": {got.Success, p.Success}, "focus": {got.Focus, p.FocusRing},
		} {
			if pair[0] != pair[1] {
				t.Errorf("dark=%v native %s = %+v, want %+v", dark, name, pair[0], pair[1])
			}
		}
	}
}

func TestUIChatAvatarAndInputPositions(t *testing.T) {
	ch := chat.New("")
	ch.SetModels(nil)
	tt := ui.NewTester(ch.View, desktopRegressionWidth-sidebarWidth, desktopRegressionHeight)
	tt.Frame()
	if r, ok := tt.Find("模型 选择模型"); !ok || r.H <= 0 || r.Y+r.H > desktopRegressionHeight {
		t.Fatalf("model selector has invalid composer position: %+v found=%v", r, ok)
	}
	if r, ok := tt.Find("消息输入"); !ok || r.Y+r.H > desktopRegressionHeight {
		t.Fatalf("input has invalid position: %+v found=%v", r, ok)
	}
}
