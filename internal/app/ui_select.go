package app

import (
	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/components"
)

// Shared text select delegates directly to foundation components.Select
// (native ui.SelectBase keyboard navigation, dismissal, focus return, and sound).
func (a *App) settingsSelect(c *ui.Context, label string, selected *string, labels []string, width, height float32, disabled bool) bool {
	opts := make([]components.SelectOption, len(labels))
	for i, l := range labels {
		opts[i] = components.SelectOption{Value: l, Label: l}
	}
	trigger := components.Select(c, selected, components.SelectOptions{
		Label:        label,
		DisplayValue: *selected,
		Options:      opts,
		Width:        width,
		FillWidth:    width <= 0,
		Height:       height,
		Disabled:     disabled,
		Sound:        a.clickAudioService(),
	})
	return trigger.Changed()
}
