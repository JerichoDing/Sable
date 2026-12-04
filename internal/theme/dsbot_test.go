package theme

import (
	"fmt"
	"math"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestDSBotThemeDefaultPalette(t *testing.T) {
	for _, tc := range []struct {
		dark                       bool
		bg, sidebar, text, surface string
		popover                    string
		accent                     ui.Color
	}{
		{false, "#f4f3ef", "#eeede9", "#181a1f", "#f4f5f7", "#ffffff", ui.Hex("#cf313a")},
		{true, "#16171a", "#1b1c20", "#f3f4f7", "#24252b", "#25262c", ui.Hex("#cf313a")},
	} {
		t.Run(fmt.Sprint(tc.dark), func(t *testing.T) {
			p := PaletteFor(&ui.Theme{Dark: tc.dark})
			for _, c := range []struct {
				name string
				got  ui.Color
				want string
			}{
				{"background", p.Bg, tc.bg}, {"sidebar", p.Sidebar, tc.sidebar},
				{"text", p.Text, tc.text}, {"surface", p.Surface, tc.surface},
				{"popover", p.PopoverFill, tc.popover},
				{"primarySource", p.PrimarySource, BrandPrimaryHex},
				{"secondarySource", p.SecondarySource, BrandSecondaryHex},
			} {
				if c.got != ui.Hex(c.want) {
					t.Errorf("%s = %+v, want %s", c.name, c.got, c.want)
				}
			}
			if p.Accent != tc.accent {
				t.Errorf("accent = %+v, want %+v", p.Accent, tc.accent)
			}
			if p.Dark != tc.dark {
				t.Errorf("Dark = %v", p.Dark)
			}
		})
	}
	if WindowBackground != "light-dark(#f4f3ef, #16171a)" {
		t.Errorf("window background not synchronized: %s", WindowBackground)
	}
}

func TestDSBotThemeSemanticSurfaces(t *testing.T) {
	for _, dark := range []bool{false, true} {
		p := PaletteFor(&ui.Theme{Dark: dark})
		card, user, onUser := "#ffffff", "#181a1f", "#ffffff"
		if dark {
			card, user, onUser = "#23242a", "#f3f4f7", "#16171a"
		}
		if p.Card != ui.Hex(card) || p.UserBubble != ui.Hex(user) || p.OnUserBubble != ui.Hex(onUser) || p.AssistantBubble != p.Surface {
			t.Errorf("dark=%v semantic surfaces do not match reference", dark)
		}
		if dsbotContrast(p.OnUserBubble, p.UserBubble) < 4.5 {
			t.Fatal("user bubble text is not readable")
		}
		// Danger must never alias Primary or Secondary brand colors.
		if p.Danger == p.Accent || p.Danger == p.Secondary || p.Danger == p.SecondarySource || p.Warning == p.Accent || p.Danger == p.Warning {
			t.Fatal("feedback colors alias brand or each other")
		}
		for _, base := range []ui.Color{p.Bg, p.Sidebar, p.Canvas, p.Card, p.AssistantBubble} {
			for _, bg := range []ui.Color{base, p.Hover.Over(base), p.Press.Over(base)} {
				for name, fg := range map[string]ui.Color{
					"text":         p.Text,
					"muted":        p.Muted,
					"accentInk":    p.AccentInk,
					"secondaryInk": p.SecondaryInk,
					"danger":       p.Danger,
					"warning":      p.Warning,
					"success":      p.Success,
				} {
					if ratio := dsbotContrast(fg, bg); ratio < 4.5 {
						t.Errorf("dark=%v %s contrast %.2f < 4.5 on %+v", dark, name, ratio, bg)
					}
				}
			}
		}
		// Focus indicator and non-text interactive fills meet WCAG 3:1.
		if ratio := dsbotContrast(p.FocusRing, p.Bg); ratio < 3.0 {
			t.Errorf("dark=%v focus ring contrast %.2f < 3.0", dark, ratio)
		}
		if ratio := dsbotContrast(p.OnSecondary, p.Secondary); ratio < 4.5 {
			t.Errorf("dark=%v onSecondary contrast %.2f < 4.5", dark, ratio)
		}
		if ratio := dsbotContrast(p.OnSecondary, p.SecondaryHover); ratio < 4.5 {
			t.Errorf("dark=%v onSecondary hover contrast %.2f < 4.5", dark, ratio)
		}
		if ratio := dsbotContrast(p.DiffAddText, p.DiffAddBg.Over(p.CodeBg)); ratio < 4.5 {
			t.Errorf("dark=%v diffAddText contrast %.2f < 4.5", dark, ratio)
		}
		if ratio := dsbotContrast(p.DiffDelText, p.DiffDelBg.Over(p.CodeBg)); ratio < 4.5 {
			t.Errorf("dark=%v diffDelText contrast %.2f < 4.5", dark, ratio)
		}
		if ratio := dsbotContrast(p.TooltipText, p.TooltipBg); ratio < 4.5 {
			t.Errorf("dark=%v tooltip contrast %.2f < 4.5", dark, ratio)
		}
		if p.Faint == p.Muted {
			t.Fatal("decorative/disabled Faint must remain distinct from readable Muted")
		}
	}
}

func dsbotContrast(fg, bg ui.Color) float64 {
	luminance := func(c ui.Color) float64 {
		linear := func(v uint8) float64 {
			x := float64(v) / 255
			if x <= 0.04045 {
				return x / 12.92
			}
			return math.Pow((x+0.055)/1.055, 2.4)
		}
		return 0.2126*linear(c.R) + 0.7152*linear(c.G) + 0.0722*linear(c.B)
	}
	a, b := luminance(fg.Over(bg)), luminance(bg)
	return (max(a, b) + 0.05) / (min(a, b) + 0.05)
}

func TestDSBotThemeReadableSecondaryAndAccent(t *testing.T) {
	for _, dark := range []bool{false, true} {
		p := PaletteFor(&ui.Theme{Dark: dark})
		for _, base := range []ui.Color{p.Bg, p.Sidebar, p.Surface} {
			for _, bg := range []ui.Color{base, p.Hover.Over(base), p.Press.Over(base)} {
				if ratio := dsbotContrast(p.Muted, bg); ratio < 4.5 {
					t.Errorf("dark=%v muted contrast %.2f < 4.5 on %+v", dark, ratio, bg)
				}
			}
		}
		for _, fill := range []ui.Color{p.Accent, p.AccentHover} {
			if ratio := dsbotContrast(p.OnAccent, fill); ratio < 4.5 {
				t.Errorf("dark=%v accent foreground contrast %.2f < 4.5", dark, ratio)
			}
		}
	}
}
