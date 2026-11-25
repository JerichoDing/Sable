package app

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/components"
	"mygo-pilot/internal/icons"
	"mygo-pilot/internal/services/settings"
	"mygo-pilot/internal/theme"
)

// Typography controls delegate to foundation NumericInput (StepperStyle),
// IconButton and TextInput to keep unified IME protection, hover/press/focus
// tokens and tick sound. Persistence runs before applying; errors keep drafts.
type typographyDraft struct{ body, code, terminal string }

func (a *App) typographyRows(c *ui.Context) {
	p := a.displayPrefs.Normalized()
	a.settingsRow(c, "字号大小", "仅影响会话内容的字号", func() {
		a.fontSizeControl(c, "调整会话字号", p.ContentFontSize, func(size int) { p.ContentFontSize = size; a.setDisplayPreferences(p) })
		components.IconButton(c, components.IconButtonOptions{
			Key:      "font-options",
			Icon:     icons.Dots,
			Label:    "更多字体设置",
			Tooltip:  "更多字体设置",
			Size:     theme.SettingsControlHeight,
			IconSize: theme.IconBody,
			Selected: a.fontOptionsOpen,
			Sound:    a.clickAudioService(),
			OnClick: func() {
				a.fontOptionsOpen = !a.fontOptionsOpen
				if a.fontOptionsOpen {
					a.fontDrafts = typographyDraft{p.FontFamily, p.CodeFontFamily, a.terminalFontFamily}
				}
			},
		})
	})
	if !a.fontOptionsOpen {
		return
	}
	a.fontFamilyRow(c, "正文字体", "用于界面与会话正文。多个字体用逗号分隔，留空使用默认字体", &a.fontDrafts.body, func(value string) { p.FontFamily = value; a.setDisplayPreferences(p) })
	a.fontFamilyRow(c, "代码字体", "用于代码块、行内代码与工具输出。多个字体用逗号分隔，留空使用默认字体", &a.fontDrafts.code, func(value string) { p.CodeFontFamily = value; a.setDisplayPreferences(p) })
	a.settingsRow(c, "代码字号", "用于代码块、行内代码与工具输出", func() {
		a.fontSizeControl(c, "调整代码字号", p.CodeFontSize, func(size int) { p.CodeFontSize = size; a.setDisplayPreferences(p) })
	})
	a.fontFamilyRow(c, "终端字体", "用于侧栏终端。多个字体用逗号分隔，留空使用默认字体", &a.fontDrafts.terminal, func(value string) { a.setTerminalFont(value, a.terminalFontSize) })
	a.settingsRow(c, "终端字号", "用于侧栏终端", func() {
		a.fontSizeControl(c, "调整终端字号", theme.NormalizeUserFont(a.terminalFontSize, theme.TerminalFontDefault), func(size int) { a.setTerminalFont(a.terminalFontFamily, size) })
	})
}

func (a *App) fontSizeControl(c *ui.Context, label string, value int, save func(int)) {
	a.settingsStepper(c, label+"-stepper", label, value, theme.UserFontMin, theme.UserFontMax, 1, theme.SettingsFontNumberWidth, false, save)
	ui.Text(c, "px").FontSize(theme.FontSecondary).TextColor(a.pal.Muted)
}

func (a *App) fontFamilyRow(c *ui.Context, label, hint string, value *string, save func(string)) {
	a.settingsRow(c, label, hint, func() {
		if a.settingsInput(c, value, "设置"+label, "默认", false).Width(theme.SettingsFontInputWidth).Changed() {
			save(strings.TrimSpace(*value))
		}
	})
}
func (a *App) setTerminalFont(family string, size int) {
	size = theme.NormalizeUserFont(size, theme.TerminalFontDefault)
	if !a.saveAppearance(func(s *settings.Settings) { s.TerminalFontFamily = family; s.TerminalFontSize = size }) {
		return
	}
	a.terminalFontFamily, a.terminalFontSize = family, size
	if a.term != nil {
		a.term.SetFont(family, size)
	}
	a.invalidate()
}
