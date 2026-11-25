package theme

import (
	"github.com/egoist/mygo/ui"
	"testing"
)

func TestColorThemesKeepNativeInheritanceAndAccentOverride(t *testing.T) {
	for _, choice := range ColorThemes {
		for _, dark := range []bool{false, true} {
			native := *ui.LightTheme()
			if dark {
				native = *ui.DarkTheme()
			}
			for _, accent := range []string{"", "#ff0000"} {
				p := PaletteFor(&native, accent, choice.ID)
				native.Background, native.Text, native.Accent, native.AccentText = p.Bg, p.Text, p.Accent, p.OnAccent
				if got := PaletteFor(&native); got != p {
					t.Fatalf("theme %s dark=%v failed to inherit", choice.ID, dark)
				}
				for _, pair := range [][2]ui.Color{
					{p.Text, p.Bg}, {p.Text, p.Card}, {p.Text, p.Sidebar}, {p.Text, p.Surface},
					{p.Muted, p.Bg}, {p.Muted, p.Card}, {p.Muted, p.Hover.Over(p.Card)}, {p.Muted, p.Press.Over(p.Surface)},
					{p.AccentInk, p.Bg}, {p.AccentInk, p.Press.Over(p.Surface)},
					{p.OnAccent, p.Accent}, {p.OnAccent, p.AccentHover}, {p.OnUserBubble, p.UserBubble},
				} {
					if ratio := dsbotContrast(pair[0], pair[1]); ratio < 4.5 {
						t.Fatalf("theme %s dark=%v accent=%q has unreadable pair contrast %.2f < 4.5", choice.ID, dark, accent, ratio)
					}
				}
				if ratio := dsbotContrast(p.FocusRing, p.Bg); ratio < 3.0 {
					t.Fatalf("theme %s dark=%v accent=%q focus ring contrast %.2f < 3.0", choice.ID, dark, accent, ratio)
				}
			}
		}
	}
	if NormalizeColorTheme("missing") != "deepseek" {
		t.Fatal("unknown theme did not fall back")
	}
}
