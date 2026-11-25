package app

import (
	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/assets"
	"mygo-pilot/internal/components"
	"mygo-pilot/internal/icons"
	"mygo-pilot/internal/theme"
)

const customProviderChoice = "custom-model-entry"

// providerSelect delegates to foundation components.Select while supplying
// brand artwork for the trigger and each vendor/subscription option.
func (a *App) providerSelect(c *ui.Context, selected *string) ui.Element {
	disabled := a.channelSaving || a.subscription.busy
	options := make([]components.SelectOption, 0, len(a.subscriptions)+len(a.channelPresets)+1)
	addOpt := func(id, name, brand, baseURL string) {
		options = append(options, components.SelectOption{
			Value: id,
			Label: name,
			Leading: func() {
				assets.Provider(c, brand, baseURL, theme.IconBody)
			},
		})
	}
	for _, p := range a.subscriptions {
		addOpt(p.ID, p.Name, p.ID, "")
	}
	for _, p := range a.channelPresets {
		addOpt(p.ID, p.Name, p.ID, p.BaseURL)
	}
	addOpt(customProviderChoice, "自定义模型", "", "")

	brand, baseURL := *selected, ""
	for _, p := range a.channelPresets {
		if p.ID == *selected {
			brand, baseURL = p.ID, p.BaseURL
			break
		}
	}
	return components.Select(c, selected, components.SelectOptions{
		Key:          "provider-select",
		Label:        "选择模型厂商",
		DisplayValue: a.providerDraft.selection,
		Leading: func() {
			assets.Provider(c, brand, baseURL, theme.IconBody)
		},
		Options:   options,
		FillWidth: true,
		Height:    theme.SettingsControlHeight,
		MenuLabel: "模型厂商列表",
		Disabled:  disabled,
		Sound:     a.clickAudioService(),
	})
}

var iconProviderChevron = icons.ChevronDown
