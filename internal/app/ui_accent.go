package app

import (
	"fmt"

	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/components"
	"mygo-pilot/internal/services/settings"
	"mygo-pilot/internal/theme"
)

// Swatches use a selected ink outline; the theme default is a slashed neutral
// circle, distinct from the blue preset. Native buttons retain focus/press and
// the native ColorPicker retains editing, keyboard and nested Escape handling.
func (a *App) accentRow(c *ui.Context) {
	var anchor ui.Element
	a.settingsRow(c, "强调色", "标记、徽章与控件的强调颜色", func() {
		ui.Row(c).Gap(theme.AccentSwatchGap).AlignItems(ui.Center).Children(func() {
			choices := append([]theme.AccentPreset{{Label: "跟随主题"}}, theme.AccentPresets[:]...)
			for _, choice := range choices {
				p := theme.PaletteFor(c.Theme(), choice.Light)
				selected := a.accent == choice.Light
				b := ui.ButtonBase(c.Key("accent-"+choice.Label)).Size(theme.AccentSwatchSize, theme.AccentSwatchSize).
					Radius(theme.RadiusPill).Center().Label("强调色：" + choice.Label).Tooltip(choice.Label).Checked(selected)
				fill := p.Accent
				if choice.Light == "" {
					fill = a.pal.Card
				}
				if b.Hovered() {
					fill = a.pal.Hover.Over(fill)
				}
				b.Background(fill).Border(theme.BorderHairline, a.pal.ComposerBorderActive)
				if selected {
					b.Border(theme.AccentSelectedBorder, a.pal.Text)
				}

				if choice.Light == "" {
					b.LinearGradient(theme.DefaultAccentGradient(a.pal))
				}

				if !c.Preferences().ReduceMotion {
					pose := ui.Pose{}
					if b.Pressed() {
						pose.Scale = theme.PressScalePill
					}
					b.AnimatePose(pose, ui.Snappy)
				}
				if b.Clicked() {
					components.EmitAudio(a.clickAudioService(), components.EventTick)
					a.setAccent(choice.Light)
				}
			}
			customSelected := a.accent != ""
			for _, preset := range theme.AccentPresets {
				if a.accent == preset.Light {
					customSelected = false
				}
			}
			stops := make([]ui.GradientStop, len(a.pal.AccentSpectrum))
			for i, color := range a.pal.AccentSpectrum {
				stops[i] = ui.GradientStop{Color: color, At: float32(i) / float32(len(stops)-1)}
			}
			anchor = ui.ButtonBase(c.Key("accent-custom")).Label("自定义强调色").Tooltip("自定义强调色").Checked(customSelected).
				Size(theme.AccentSwatchSize, theme.AccentSwatchSize).Radius(theme.RadiusPill).ConicGradient(ui.ConicGradient{Stops: stops}).
				Border(theme.BorderHairline, a.pal.ComposerBorderActive)
			if customSelected {
				anchor.Border(theme.AccentSelectedBorder, a.pal.Text)
			}
			if anchor.Clicked() {
				a.accentPickerOpen = !a.accentPickerOpen
			}
		})
	})
	ui.PopoverBase(c.Key("accent-picker"), anchor, &a.accentPickerOpen, func(panel ui.Element) {
		a.settingsMenuSurface(c, panel)
		panel.Padding(theme.Space3)
		custom := a.pal.Accent
		if ui.ColorPicker(c, &custom).Changed() {
			a.setAccent(fmt.Sprintf("#%02x%02x%02x", custom.R, custom.G, custom.B))
		}
		if panel.OverlayShortcut(0, ui.KeyEscape) {
			a.accentPickerOpen = false
			anchor.Focus()
		}
		if !a.accentPickerOpen && panel.FocusWithin() {
			anchor.Focus()
		}
	})
}

func (a *App) setAccent(value string) {
	value, valid := theme.NormalizeAccent(value)
	if !valid {
		a.appearanceError = "强调色应为 #RRGGBB 格式"
		a.invalidate()
		return
	}
	if !a.saveAppearance(func(s *settings.Settings) { s.Accent = value }) {
		return
	}
	a.accent = value
	a.invalidate()
}
