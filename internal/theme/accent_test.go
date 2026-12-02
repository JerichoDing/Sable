package theme

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestAccentPresetsAndCustomInheritance(t *testing.T) {
	for _, dark := range []bool{false, true} {
		base := ui.LightTheme()
		if dark {
			base = ui.DarkTheme()
		}
		values := []string{"", "#ffffff", "#000000", "#2563eb", "#3b82f6", "#123456", "#777777"}
		for _, preset := range AccentPresets {
			values = append(values, preset.Light)
			want := preset.Light
			if dark {
				want = preset.Dark
			}
			if got := PaletteFor(base, preset.Light).Accent; got != ui.Hex(want) {
				t.Fatalf("dark=%v preset=%s got=%+v", dark, preset.Label, got)
			}
		}
		for _, value := range values {
			p := PaletteFor(base, value)
			native := *base
			native.Accent, native.AccentText = p.Accent, p.OnAccent
			native.AccentHover, native.AccentPressed = p.AccentHover, p.Accent
			inherited := PaletteFor(&native)
			if inherited != p {
				t.Fatalf("dark=%v preference=%q child palette differs from parent", dark, value)
			}
			for _, fill := range []ui.Color{p.Accent, p.AccentHover} {
				if dsbotContrast(p.OnAccent, fill) < 4.5 {
					t.Fatalf("unreadable ink: dark=%v accent=%q", dark, value)
				}
			}
			if PaletteFor(&native, "") != dsBotPalette(dark) {
				t.Fatal("reset kept a custom accent")
			}
		}
	}
}

func TestAccentValidation(t *testing.T) {
	for _, value := range []string{"red", "#123", "#ffffffff", "#gg0000"} {
		if _, ok := NormalizeAccent(value); ok {
			t.Fatalf("accepted %q", value)
		}
		if PaletteFor(ui.LightTheme(), value) != dsBotPalette(false) {
			t.Fatal("invalid preference changed palette")
		}
	}
	if value, ok := NormalizeAccent(" #AB34F0 "); !ok || value != "#ab34f0" {
		t.Fatal("hex normalization")
	}
}

func TestNativeRectanglesFocusAndScrollbars(t *testing.T) {
	for _, r := range []float32{RadiusChip, RadiusUI, RadiusCard, RadiusControl, RadiusInput, RadiusBubble, RadiusPopover, RadiusWindow, RadiusComposerCompact, SettingsDialogRadius} {
		if r != 8 {
			t.Fatal("rectangular radius", r)
		}
	}
	for _, source := range []*ui.Theme{ui.LightTheme(), ui.DarkTheme()} {
		native := *source
		p := PaletteFor(&native, "#ff55aa")
		UseAccent(&native, p)
		want := ui.Hex("#707070")
		if source.Dark {
			want = ui.Hex("#bdbdbd")
		}
		if native.Focus != want {
			t.Fatal("keyboard focus inherited accent")
		}
		bars := native.ScrollbarStyle
		if bars.Track.A != 0 || bars.Thumb.A != 0 || bars.Hover.A != 0 || bars.Active.A != 0 || bars.TrackWidth >= 0.001 || bars.ThumbWidth >= 0.001 {
			t.Fatalf("native scrollbar occupies space or paints: %+v", bars)
		}
	}
}
