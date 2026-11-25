package theme

import (
	"github.com/egoist/mygo/ui"
	"testing"
)

func TestCharacterPaintIndependentOfAccent(t *testing.T) {
	light := PaletteFor(ui.LightTheme(), "#123456")
	dark := PaletteFor(ui.DarkTheme(), "#123456")
	if light.CharacterPaint("green").Color != ui.Hex("#10b981") || dark.CharacterPaint("green").Color != ui.Hex("#059669") {
		t.Fatal("source green pair not preserved")
	}
	if light.CharacterPaint("").Color != light.WhaleBody || light.CharacterPaint("not-a-color").Color != light.WhaleBody {
		t.Fatal("default/invalid fallback lost inherited paint")
	}
	if dark.CharacterPaint("#aabbcc").Color != ui.Hex("#aabbcc") {
		t.Fatal("custom hex remapped in dark mode")
	}
	if !light.CharacterPaint("aurora").Gradient || light.CharacterPaint("red").Gradient {
		t.Fatal("gradient classification wrong")
	}
	if light.Accent != ui.Hex("#123456") {
		t.Fatal("avatar changed UI accent")
	}
}
