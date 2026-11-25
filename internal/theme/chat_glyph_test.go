package theme

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestChatSendGlyphRemainsVisibleWithCustomAccent(t *testing.T) {
	for _, base := range []*ui.Theme{ui.LightTheme(), ui.DarkTheme()} {
		for _, accent := range []string{"", "#ffffff", "#000000", "#777777", "#ff6900", "#4d6bfe"} {
			p := PaletteFor(base, accent)
			for _, fill := range []ui.Color{p.Accent, p.AccentHover} {
				if dsbotContrast(p.OnAccentIcon, fill) < 3 {
					t.Fatalf("send glyph disappeared: dark=%v accent=%q", base.Dark, accent)
				}
			}
		}
	}
}
