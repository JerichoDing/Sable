package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/theme"
)

func TestSettingsSelectKeyboardDismissAndDisabled(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := &App{}
		selected, disabled := "First", false
		tt := ui.NewTester(func(c *ui.Context) {
			a.pal = theme.PaletteFor(c.Theme())
			ui.Column(c).Fill().Padding(theme.Space4).Children(func() {
				a.settingsSelect(c.Key("choice"), "选择选项", &selected, []string{"First", "Second", "Third"}, theme.CapabilitySelectWidth, theme.SettingsControlHeight, disabled)
			})
		}, 320, 320)
		tt.SetDark(dark)
		if err := tt.Click("选择选项"); err != nil {
			t.Fatal(err)
		}
		tt.Key(0, ui.KeyDown)
		tt.Key(0, ui.KeyEnter)
		if selected != "Second" || !tt.Focused("选择选项") {
			t.Fatalf("selection or focus lost: %q", selected)
		}
		tt.Key(0, ui.KeyDown)
		tt.Key(0, ui.KeyEnd)
		tt.Key(0, ui.KeyEscape)
		if selected != "Second" || !tt.Focused("选择选项") {
			t.Fatalf("escape changed selection or lost focus: %q", selected)
		}
		disabled = true
		tt.Frame()
		tt.Key(0, ui.KeyDown)
		if _, ok := tt.Find("Third"); ok {
			t.Fatal("disabled select opened")
		}
	}
}
