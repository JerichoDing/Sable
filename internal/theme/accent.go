package theme

import (
	"math"
	"strings"

	"github.com/egoist/mygo/ui"
)

// AccentPreset defines a curated light/dark accent pair. Presets persist their
// light hex; custom user hex colors remain identical across appearances.
type AccentPreset struct{ Label, Light, Dark string }

var AccentPresets = [...]AccentPreset{
	{"品牌红", "#cf313a", "#e4464e"},
	{"品红", "#b83569", "#c74579"},
	{"玫红", "#ec2f6b", "#ff5a7a"},
	{"蓝紫", "#4d6bfe", "#6a84ff"},
	{"炭黑", "#181a1f", "#f3f4f7"},
	{"石墨", "#2d2f36", "#d6d8e0"},
	{"天蓝", "#0a84b8", "#38d9d9"},
	{"橘色", "#d95600", "#ff8a2e"},
	{"钴蓝", "#1d4ed8", "#6085ff"},
}

// UseAccent synchronizes a MyGo native ui.Theme's accent, hover, press, focus
// and selection colors with Palette p.
func UseAccent(t *ui.Theme, p Palette) {
	t.Accent, t.AccentText = p.Accent, p.OnAccent
	t.AccentHover, t.AccentPressed = p.AccentHover, p.Accent
	t.Focus = p.FocusRing
	// Canvas-backed MyGo controls (including the terminal) resolve their private
	// overlay bars from the theme. An explicit transparent color avoids fallback.
	invisible := ui.Color{R: 1}
	t.Scrollbar = invisible
	t.ScrollbarStyle = ui.ScrollbarStyle{Track: invisible, Thumb: invisible, Hover: invisible, Active: invisible, TrackWidth: math.SmallestNonzeroFloat32, ThumbWidth: math.SmallestNonzeroFloat32}
	t.Selection = p.Accent.Alpha(0.28)
}

// Swatch metrics for accent color pickers.
const (
	AccentSwatchSize     float32 = 22
	AccentSwatchGap      float32 = 6
	AccentSelectedBorder float32 = 2
)

func NormalizeAccent(value string) (string, bool) {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		return "", true
	}
	if len(value) != 7 || value[0] != '#' {
		return "", false
	}
	for _, c := range value[1:] {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return "", false
		}
	}
	return value, true
}

func accentColor(value string, dark bool) ui.Color {
	if dark {
		for _, preset := range AccentPresets {
			if value == preset.Light {
				return ui.Hex(preset.Dark)
			}
		}
	}
	return ui.Hex(value)
}

func applyAccent(p *Palette, color ui.Color) {
	p.Accent, p.WhaleBody = color, color
	// Choose the more legible ink (WCAG luminance); hover moves away from the
	// ink, keeping AA contrast even for very dark/light custom accent colors.
	l := colorLuminance(color)
	black, white := ui.Hex("#000000"), ui.Hex("#ffffff")
	p.OnAccent = black
	away := white
	if 1.05/(l+0.05) > (l+0.05)/0.05 {
		p.OnAccent, away = white, black
	}
	p.AccentHover = color.Mix(away, 0.12)
	// Preserve readable AccentInk & FocusRing for any custom or preset accent.
	p.AccentInk = readableAccentInk(color, p)
	if p.Dark {
		p.AccentTint = color.Alpha(0.16)
		p.AccentBorder = color.Alpha(0.35)
		p.ChartLine = p.AccentInk
		p.ChartFill = color.Alpha(0.16)
	} else {
		p.AccentTint = color.Alpha(0.11)
		p.AccentBorder = color.Alpha(0.32)
		p.ChartLine = color
		p.ChartFill = color.Alpha(0.12)
	}
}

func readableAccentInk(color ui.Color, p *Palette) ui.Color {
	surfaces := []ui.Color{p.Bg, p.Card, p.Press.Over(p.Sidebar), p.Press.Over(p.Canvas), p.Press.Over(p.Surface)}
	target := ui.Hex("#000000")
	if p.Dark {
		target = ui.Hex("#ffffff")
	}
	passes := func(cand ui.Color) bool {
		for _, bg := range surfaces {
			if contrastRatio(cand, bg) < 4.5 {
				return false
			}
		}
		return true
	}
	if passes(color) {
		return color
	}
	for step := 1; step <= 20; step++ {
		cand := color.Mix(target, float32(step)*0.05)
		if passes(cand) {
			return cand
		}
	}
	return p.Text
}

func contrastRatio(fg, bg ui.Color) float64 {
	a, b := colorLuminance(fg.Over(bg)), colorLuminance(bg)
	return (max(a, b) + 0.05) / (min(a, b) + 0.05)
}

var linearSRGB = func() (values [256]float64) {
	for i := range values {
		x := float64(i) / 255
		if x <= 0.04045 {
			values[i] = x / 12.92
		} else {
			values[i] = math.Pow((x+0.055)/1.055, 2.4)
		}
	}
	return
}()

func colorLuminance(c ui.Color) float64 {
	return 0.2126*linearSRGB[c.R] + 0.7152*linearSRGB[c.G] + 0.0722*linearSRGB[c.B]
}

func DefaultAccentGradient(p Palette) ui.LinearGradient {
	return ui.LinearGradient{Angle: 135, Stops: []ui.GradientStop{
		{Color: p.Card, At: 0}, {Color: p.Card, At: .46}, {Color: p.ComposerBorderActive, At: .46},
		{Color: p.ComposerBorderActive, At: .54}, {Color: p.Card, At: .54}, {Color: p.Card, At: 1},
	}}
}
