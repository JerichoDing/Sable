package theme

import (
	"github.com/egoist/mygo/ui"
	"strings"
	"time"
)

// DS Bot inks.js at 8e0013e0: character paint is independent of UI accent.
type CharacterColor struct{ ID, Label, Light, Dark string }

var CharacterColors = [...]CharacterColor{
	{"black", "黑色", "#000000", "#ffffff"},
	{"brown", "棕色", "#9a6b44", "#7c5332"},
	{"red", "红色", "#ff3e51", "#e02135"},
	{"orange", "橙色", "#ff6b1a", "#ff5e00"},
	{"yellow", "黄色", "#ffb020", "#f59e0b"},
	{"green", "绿色", "#10b981", "#059669"},
	{"cyan", "青色", "#06b6d4", "#0891b2"},
	{"blue", "蓝色", "#2563eb", "#3b82f6"},
	{"violet", "紫色", "#8b5cf6", "#7c3aed"},
	{"magenta", "洋红", "#f43f85", "#e11d74"},
	{"gray", "灰色", "#8a8f98", "#6e737b"},
	{"aurora", "极光", "#00b8d4", "#2ee6e0"},
	{"deepseek", "蓝紫", "#4d6bfe", "#6a84ff"},
	{"charcoal", "炭黑", "#141416", "#f1f2f4"},
	{"graphite", "石墨", "#2d2d2d", "#d6d6da"},
	{"rose", "玫红", "#ec2f6b", "#ff5a7a"},
	{"sky", "天蓝", "#0aa8d6", "#2ee6e0"},
	{"tangerine", "橘色", "#ff6900", "#ff8a2e"},
	{"cobalt", "钴蓝", "#082dff", "#5c78ff"},
}

type CharacterPaint struct {
	Color    ui.Color
	Gradient bool
	Stops    [3]ui.Color
}

func NormalizeCharacterColor(value string) (string, bool) {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		return "", true
	}
	for _, c := range CharacterColors {
		if value == c.ID {
			return value, true
		}
	}
	return NormalizeAccent(value)
}

// CharacterPaint resolves only from a palette, so views never introduce colors.
// Empty inherits the existing whale/accent paint; a stored preset uses its own
// exact light/dark pair, and a custom hex stays literal across theme changes.
func (p Palette) CharacterPaint(value string) CharacterPaint {
	result := CharacterPaint{Color: p.WhaleBody}
	value, ok := NormalizeCharacterColor(value)
	if !ok || value == "" {
		return result
	}
	for i, c := range CharacterColors {
		if value == c.ID {
			result.Color = p.CharacterInks[i]
			if value == "aurora" {
				result.Gradient = true
				result.Stops = p.CharacterGradient
			}
			return result
		}
	}
	result.Color = ui.Hex(value)
	return result
}

func populateCharacterColors(p *Palette) {
	for i, c := range CharacterColors {
		hex := c.Light
		if p.Dark {
			hex = c.Dark
		}
		p.CharacterInks[i] = ui.Hex(hex)
	}
	p.CharacterGradient = [3]ui.Color{ui.Hex("#a4ffb0"), ui.Hex("#00f0e4"), ui.Hex("#2e9ef7")}
}

const (
	CharacterSelectionWidth float32 = 2
	CharacterPickerColumns          = 5
	CharacterColorColumns           = 6
	CharacterPickerWidth    float32 = 340
	CharacterChoiceSize     float32 = 44
	CharacterPreviewSize    float32 = 96
	CharacterGradientMiddle         = .42
)

// DS Bot's geometric characters share the whale state machine but use their
// own working poses (styles.js bt-wiggle / bt-squash at the fixed reference).
var CharacterWorkingWiggle = WhaleTrack{1400 * time.Millisecond, WhaleEaseInOut, []WhaleKeyframe{
	{0, WhalePose{SX: 1, SY: 1}}, {.25, WhalePose{Rotate: -12, SX: 1.04, SY: 1.04}},
	{.75, WhalePose{Rotate: 12, SX: 1.04, SY: 1.04}}, {1, WhalePose{SX: 1, SY: 1}},
}}
var CharacterWorkingSquash = WhaleTrack{1200 * time.Millisecond, WhaleEaseInOut, []WhaleKeyframe{
	{0, WhalePose{SX: 1, SY: 1}}, {.3, WhalePose{SX: 1.08, SY: .9}},
	{.55, WhalePose{Y: -.04, SX: .94, SY: 1.08}}, {.8, WhalePose{SX: 1.02, SY: .98}}, {1, WhalePose{SX: 1, SY: 1}},
}}
