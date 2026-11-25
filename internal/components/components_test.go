package components_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/components"
)

// The facade passes through native interaction, not just the rendered label.
func TestFacadeControlledCheckboxAndMenu(t *testing.T) {
	var selected, locked bool
	var toggles, submits int
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			components.Checkbox(c, &selected, components.CheckboxOptions{Key: "switch", Label: "Include draft", Disabled: locked, OnChange: func(bool) { toggles++ }})
			components.MenuItem(c, components.MenuItemOptions{Label: "Apply selection", Disabled: !selected, OnClick: func() { submits++; locked = true }})
		})
	}, 320, 180)
	tt.Frame()
	_ = tt.Click("Apply selection")
	if submits != 0 {
		t.Fatal("disabled action ran")
	}
	if err := tt.Click("Include draft"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Apply selection"); err != nil {
		t.Fatal(err)
	}
	_ = tt.Click("Include draft")
	if !selected || toggles != 1 || submits != 1 {
		t.Fatalf("selected=%v toggles=%d submits=%d", selected, toggles, submits)
	}
}
