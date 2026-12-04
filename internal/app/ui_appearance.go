package app

import (
	"fmt"
	"github.com/egoist/mygo/ui"
	"sable/internal/chat"
	"sable/internal/services/settings"
	"sable/internal/theme"
)

func (a *App) messageStyleRow(c *ui.Context) {
	a.settingsRow(c, "消息布局", "", func() {
		selected := 1
		if a.messageStyle == "bubble" {
			selected = 0
		}
		if segmented(c.Key("message-style"), &selected, "气泡", "平铺") {
			style := "bubble"
			if selected == 1 {
				style = "flat"
			}
			a.setMessageStyle(style)
		}
	})
}

func (a *App) setMessageStyle(style string) {
	if style != "bubble" {
		style = "flat"
	}
	if !a.saveAppearance(func(s *settings.Settings) { s.MessageStyle = style }) {
		return
	}
	a.messageStyle = style
	if a.chat != nil {
		a.chat.SetMessageStyle(style)
	}
	for _, ch := range a.openChats() {
		if ch != nil && ch != a.chat {
			ch.SetMessageStyle(style)
		}
	}
}

// Native switches/sliders retain hover/press/focus/disabled feedback. Persistence
// succeeds before live chats change; failure keeps the last applied values.
func (a *App) messagePreferencesRows(c *ui.Context) {
	p := a.displayPrefs.Normalized()
	a.messageWidthRow(c, "气泡宽度", p.BubbleWidth, func(value int) { p.BubbleWidth = value; a.setDisplayPreferences(p) })
	if a.messageStyle != "bubble" {
		a.messageWidthRow(c, "正文宽度", p.FlatWidth, func(value int) { p.FlatWidth = value; a.setDisplayPreferences(p) })
	}
	a.settingsRow(c, "显示工具调用", "", func() {
		value := !p.HideToolCalls
		if a.settingsSwitch(c, &value, "切换工具调用显示", false).Changed() {
			p.HideToolCalls = !value
			a.setDisplayPreferences(p)
		}
	})
	a.settingsRow(c, "显示思考过程", "", func() {
		value := p.ShowThinking
		if a.settingsSwitch(c, &value, "切换思考显示", false).Changed() {
			p.ShowThinking = value
			a.setDisplayPreferences(p)
		}
	})
}

func (a *App) messageWidthRow(c *ui.Context, label string, value int, save func(int)) {
	a.settingsRow(c, label, "", func() {
		selected := float64(value)
		if a.settingsSlider(c, &selected, theme.MessageWidthMin, theme.MessageWidthMax, theme.MessageWidthStep, "调整"+label, false).Changed() {
			save(int(selected))
		}
		ui.Text(c, fmt.Sprintf("%d%%", int(selected))).FontSize(theme.FontCaption).TextColor(a.pal.Muted).Label(label + "百分比")
	})
}

func (a *App) inputPreferenceRow(c *ui.Context) {
	a.settingsRow(c, enterPreference, "", func() {
		p := a.displayPrefs.Normalized()
		value := !p.EnterInsertsNewline
		if a.focusSetting(enterPreference, a.settingsSwitch(c, &value, "切换 Enter 发送", false)).Changed() {
			p.EnterInsertsNewline = !value
			a.setDisplayPreferences(p)
		}
	})
}

func (a *App) setDisplayPreferences(p chat.DisplayPreferences) {
	p = p.Normalized()
	if !a.saveAppearance(func(s *settings.Settings) {
		s.HideToolCalls = p.HideToolCalls
		s.ShowThinking = p.ShowThinking
		s.EnterInsertsNewline = p.EnterInsertsNewline
		s.BubbleWidth = p.BubbleWidth
		s.FlatWidth = p.FlatWidth
		s.ContentFontSize, s.CodeFontSize = p.ContentFontSize, p.CodeFontSize
		s.FontFamily, s.CodeFontFamily = p.FontFamily, p.CodeFontFamily
	}) {
		return
	}
	a.displayPrefs = p
	if a.chat != nil {
		a.chat.SetDisplayPreferences(p)
	}
	for _, ch := range a.openChats() {
		if ch != nil && ch != a.chat {
			ch.SetDisplayPreferences(p)
		}
	}
	a.invalidate()
}

// AppKit segmented appearance switcher matching mygo-music (System / Light / Dark).
func (a *App) appearanceRow(c *ui.Context) {
	ui.Row(c.Key("appearance-previews")).FillWidth().Gap(theme.Space2).Children(func() {
		for _, item := range []struct{ id, label string }{{"light", "浅色"}, {"dark", "深色"}, {"system", "跟随系统"}} {
			selected := a.appearance == item.id || item.id == "system" && a.appearance == ""
			button := ui.ButtonBase(c.Key(item.id)).Grow(1).Basis(0).MinWidth(0).Padding(theme.Space2).Radius(theme.RadiusControl).Label(item.label).Checked(selected)
			line := a.pal.Hairline
			if selected {
				line = a.pal.Accent
			}
			if button.FocusVisible() {
				line = a.pal.FocusRing
			}
			button.Border(theme.BorderHairline, line).Background(a.pal.Card).Children(func() {
				preview := func(p theme.Palette) {
					ui.Column(c).Grow(1).MinWidth(0).Height(theme.ControlHeightRow).Padding(theme.Space1).Radius(theme.RadiusControl).Gap(theme.Space1).Background(p.Sidebar).Children(func() {
						ui.Box(c).FillWidth().Height(theme.Space1).Radius(theme.RadiusControl).Background(p.Card)
						ui.Box(c).WidthPercent(50).Height(theme.Space1).Radius(theme.RadiusControl).Background(p.LineStrong)
					})
				}
				ui.Column(c).FillWidth().Gap(theme.Space1).Children(func() {
					ui.Row(c).FillWidth().Children(func() {
						if item.id != "dark" {
							preview(theme.PaletteFor(ui.LightTheme(), a.accent, a.colorTheme))
						}
						if item.id != "light" {
							preview(theme.PaletteFor(ui.DarkTheme(), a.accent, a.colorTheme))
						}
					})
					ui.Text(c, item.label).FontSize(theme.FontCaption).TextColor(a.pal.Text)
				})
			})
			if button.Clicked() {
				a.setAppearance(item.id)
			}
		}
	})
}

func (a *App) setAppearance(value string) {
	if value != "dark" && value != "light" {
		value = "system"
	}
	if !a.saveAppearance(func(s *settings.Settings) { s.Appearance = value }) {
		return
	}
	a.appearance = value
	a.invalidate()
}

func (a *App) saveAppearance(change func(*settings.Settings)) bool {
	a.appearanceError = ""
	if err := a.persistSettings(change); err != nil {
		a.appearanceError = err.Error()
		a.invalidate()
		return false
	}
	return true
}

func (a *App) colorThemeRow(c *ui.Context) {
	a.settingsRow(c, "主题", "界面与会话的配色", func() {
		selected := "默认"
		names := make([]string, len(theme.ColorThemes))
		for i, choice := range theme.ColorThemes {
			names[i] = choice.Name
			if choice.ID == a.colorTheme {
				selected = choice.Name
			}
		}
		if a.settingsSelect(c.Key("color-theme"), "选择配色主题", &selected, names, theme.CapabilitySelectWidth, theme.SettingsControlHeight, false) {
			for _, choice := range theme.ColorThemes {
				if choice.Name == selected {
					if a.saveAppearance(func(s *settings.Settings) { s.ColorTheme = choice.ID }) {
						a.colorTheme = choice.ID
						a.invalidate()
					}
					break
				}
			}
		}
	})
}
