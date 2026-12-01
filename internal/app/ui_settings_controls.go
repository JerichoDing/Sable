package app

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"sable/internal/assets"
	"sable/internal/components"
	"sable/internal/services/settings"
	"sable/internal/theme"
)

type settingsFeedback struct {
	message string
	failed  bool
}

func (a *App) setSettingsFeedback(key, message string, failed bool) {
	if a.settingsFeedback == nil {
		a.settingsFeedback = make(map[string]settingsFeedback)
	}
	a.settingsFeedback[key] = settingsFeedback{message, failed}
	a.invalidate()
}

func (a *App) settingsFeedbackNote(c *ui.Context, key string) {
	f := a.settingsFeedback[key]
	if f.message == "" {
		return
	}
	color := a.pal.Muted
	if f.failed {
		color = a.pal.Danger
	}
	a.settingsNote(c, f.message, color).Label("settings-feedback-" + key)
}

// Read failures must never turn an edit into an overwrite of unrelated settings.
// Callers apply runtime changes only after this transaction has succeeded.
func (a *App) persistSettings(change func(*settings.Settings)) error {
	if a.settingsStore == nil {
		return nil
	}
	s, err := a.settingsStore.Load()
	if err != nil {
		return fmt.Errorf("读取设置失败：%w", err)
	}
	change(&s)
	if err := a.settingsStore.Save(s); err != nil {
		return fmt.Errorf("保存设置失败：%w", err)
	}
	return nil
}

type settingsActionKind uint8

const (
	settingsNeutral settingsActionKind = iota
	settingsQuiet
	settingsPrimary
	settingsDanger
)

// Settings controls use 13/400 text and compact geometry; only section headings
// carry 600. State matrix: default semantic surface, hover ColorFade, press
// Snappy scale, native focus ring, disabled truly inert. Primary actions alone
// use Accent; destructive actions use readable Danger ink on a neutral surface.
func (a *App) settingsAction(c *ui.Context, key, title string, kind settingsActionKind, disabled bool) ui.Element {
	return a.settingsActionStyle(c, key, title, kind, disabled, false)
}

// DS compact form actions are borderless 28-DIP pills with 12-DIP text.
// They retain the shared hover/press, native focus and disabled behavior.
func (a *App) settingsSoftAction(c *ui.Context, key, title string, kind settingsActionKind, disabled bool) ui.Element {
	return a.settingsActionStyle(c, key, title, kind, disabled, true)
}

// Older controls used kebab-case widget IDs as accessible names. Preserve
// domain-specific names supplied by callers, including dynamic model names.
func (a *App) needsSettingsLabel(key string) bool {
	return a.renderingSettingsDialog && strings.Contains(key, "-") && key[0] >= 'a' && key[0] <= 'z'
}

func (a *App) settingsActionStyle(c *ui.Context, key, title string, kind settingsActionKind, disabled, soft bool) ui.Element {
	aria := key
	if a.needsSettingsLabel(key) {
		aria = title
	}
	variant := components.VariantNeutral
	if soft {
		variant = components.VariantSoft
	}
	switch kind {
	case settingsQuiet:
		variant = components.VariantGhost
	case settingsPrimary:
		variant = components.VariantPrimary
	case settingsDanger:
		variant = components.VariantDanger
	}
	b := components.Button(c, components.ButtonOptions{
		Key:         key,
		Label:       title,
		AriaLabel:   aria,
		Description: title,
		Variant:     variant,
		Size:        components.SizeCompact,
		Disabled:    disabled,
		Silent:      key == "试听点击音效",
		Sound:       a.clickAudioService(),
	}).PaddingX(theme.Space3)
	return b
}

// Animate the final composed surface in both directions. Overwriting the idle
// color after AnimateColor used to turn hover-out into an abrupt jump.
func (a *App) settingsControlFeedback(c *ui.Context, el ui.Element, base ui.Color, selected, disabled bool) {
	bg := base
	if !disabled && el.Hovered() {
		bg = a.pal.Hover.Over(base)
		if base == a.pal.Accent {
			bg = a.pal.AccentHover
		}
	}
	// Text switches palette immediately. Do not tween a light surface behind
	// dark-theme text (or vice versa); hover still animates within each theme.
	el.Background(components.ColorFade(c, el, "settings-bg", bg))
	if selected || (!disabled && el.Pressed()) {
		if base == a.pal.Accent {
			el.Background(base)
		} else {
			el.Background(a.pal.Press.Over(base))
		}
	}
	if !c.Preferences().ReduceMotion {
		pose := ui.Pose{}
		if !disabled && el.Pressed() {
			pose.Scale = theme.PressScalePill
		}
		el.AnimatePose(pose, ui.Snappy)
	}
}

// Inputs delegate to foundation components.TextInput to share Card/Hairline
// tokens, IME Escape protection, focus halo and hover fade without wrapping
// elements that need direct flex sizing.
func (a *App) settingsInput(c *ui.Context, value *string, label, placeholder string, disabled bool) ui.Element {
	aria := label
	if a.needsSettingsLabel(label) && placeholder != "" {
		aria = placeholder
	}
	return components.TextInput(c, value, components.TextFieldOptions{
		Key:         label,
		Label:       aria,
		Placeholder: placeholder,
		Disabled:    disabled,
	})
}

func (a *App) settingsInputFeedback(c *ui.Context, input ui.Element, disabled bool) {
	components.StyleInputSurface(c, input, disabled)
}

// settingsSwitch delegates to foundation components.Switch with shared click audio.
func (a *App) settingsSwitch(c *ui.Context, checked *bool, label string, disabled bool) ui.Element {
	return components.Switch(c, checked, components.SwitchOptions{
		Label:    label,
		Disabled: disabled,
		Sound:    a.clickAudioService(),
	})
}

// settingsSlider delegates to foundation components.Slider with step ticks and click audio.
func (a *App) settingsSlider(c *ui.Context, value *float64, minVal, maxVal, step float64, label string, disabled bool) ui.Element {
	return components.Slider(c, value, components.SliderOptions{
		Label:     label,
		Min:       minVal,
		Max:       maxVal,
		Step:      step,
		Width:     theme.SettingsSliderWidth,
		ShowTicks: true,
		Disabled:  disabled,
		Sound:     a.clickAudioService(),
	})
}

// settingsStepper delegates to foundation components.NumericInput in StepperStyle.
func (a *App) settingsStepper(c *ui.Context, key, label string, value int, minVal, maxVal, step int, width float32, disabled bool, save func(int)) ui.Element {
	cur := float64(value)
	return components.NumericInput(c, &cur, components.NumericOptions{
		Key:          key,
		Aria:         label,
		IncLabel:     "增大" + label,
		DecLabel:     "减小" + label,
		Width:        width,
		Height:       theme.SettingsControlHeight,
		StepperStyle: true,
		Min:          float64(minVal),
		Max:          float64(maxVal),
		Step:         float64(step),
		Disabled:     disabled,
		Sound:        a.clickAudioService(),
		OnChange: func(v float64) {
			n := int(v)
			if n >= minVal && n <= maxVal && n != value {
				save(n)
			}
		},
	})
}

// settingsTextArea delegates to foundation components.TextArea with IME protection.
func (a *App) settingsTextArea(c *ui.Context, key string, value *string, label, placeholder string, height float32, readOnly, disabled bool) ui.Element {
	return components.TextArea(c, value, components.TextFieldOptions{
		Key:         key,
		Label:       label,
		Placeholder: placeholder,
		Height:      height,
		ReadOnly:    readOnly,
		Disabled:    disabled,
	})
}

func (a *App) settingsField(c *ui.Context, value *string, label, title, placeholder string, password bool) ui.Element {
	var input ui.Element
	ui.Column(c.Key("field-" + label)).FillWidth().MinWidth(0).Gap(theme.Space1).Children(func() {
		ui.Text(c, title).FontSize(theme.FontSecondary).FontWeight(theme.WeightRegular).TextColor(a.pal.Muted)
		input = a.settingsInput(c, value, label, placeholder, a.channelSaving)
		if a.needsSettingsLabel(label) {
			input.Label(title)
		}
		if password {
			input.Password()
		}
	})
	return input
}

func (a *App) settingsNote(c *ui.Context, text string, color ui.Color) ui.Element {
	return ui.Text(c, text).FontSize(theme.FontCaption).FontWeight(theme.WeightRegular).
		FixedLineHeight(theme.MenuLineHeight).TextColor(color).Wrap().FillWidth().MinWidth(0)
}

// Errors in fixed headers must not grow with backend diagnostic length. The
// complete text stays selectable, scrollable and available to assistive tools;
// keyboard focus uses the native ring, and the enclosing route owns Escape.
func (a *App) settingsError(c *ui.Context, key, message string) {
	ui.Scroll(c.Key(key).Key(message)).Label(key).FillWidth().MinWidth(0).MaxHeight(theme.InlineErrorMaxHeight).Shrink(0).Focusable().Children(func() {
		a.settingsNote(c, message, a.pal.Danger).Selectable()
	})
}

func (a *App) modelIdentity(c *ui.Context, id, provider, name, subtitle string) {
	if name == "" {
		name = id
	}
	assets.Model(c, id, provider, theme.SettingsLogoSize)
	ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(theme.SpaceHalf).Children(func() {
		ui.Text(c, name).FontSize(theme.FontSecondary).FontWeight(theme.WeightRegular).
			TextColor(a.pal.Text).SingleLine().Ellipsis("…").Tooltip(name)
		if subtitle != "" && subtitle != name {
			ui.Text(c, subtitle).FontSize(theme.FontCaption).FontWeight(theme.WeightRegular).
				TextColor(a.pal.Muted).SingleLine().Ellipsis("…").Tooltip(subtitle)
		}
	})
}

// Settings adds trigger clearance to the shared, already animated surface.
func (a *App) settingsMenuSurface(c *ui.Context, panel ui.Element) {
	popoverSurface(c, panel, -theme.Space1).Margin(theme.Space1, 0, 0, 0)
}

// DS segmented control: a 34-DIP neutral track and equal regular-weight items.
func (a *App) settingsSegment(c *ui.Context, selected *int, labels ...string) bool {
	return a.settingsSegmentSized(c, selected, false, labels...)
}

// segmentMotion delegates to components.SegmentMotion so settings forms and
// foundation Segmented share the exact same EaseOut sliding-thumb engine.
type segmentMotion struct {
	components.SegmentMotion
}

func (m *segmentMotion) position(target float32, now time.Time, reduced bool) (float32, bool) {
	return m.Position(target, now, reduced)
}

func (a *App) settingsSegmentSized(c *ui.Context, selected *int, fill bool, labels ...string) bool {
	return a.settingsSegmentWithMotion(c, selected, fill, nil, labels...)
}

// settingsSegmentWithMotion delegates to foundation components.Segmented in
// BarStyle mode, unifying thumb paint, ReduceMotion, and EventTick audio.
func (a *App) settingsSegmentWithMotion(c *ui.Context, selected *int, fill bool, motion *segmentMotion, labels ...string) bool {
	opts := components.SegmentedOptions{
		Labels:    labels,
		FillWidth: fill,
		Height:    theme.SettingsSegmentHeight,
		BarStyle:  true,
		Sound:     a.clickAudioService(),
	}
	if !fill {
		opts.Width = theme.SettingsSegmentWidth
	}
	if motion != nil {
		opts.Motion = &motion.SegmentMotion
	}
	return components.Segmented(c, selected, opts)
}

// Shared row card keeps a single rim and one divider between inset fields.
func (a *App) settingsCardRows(c *ui.Context, content func()) {
	ui.Column(c).FillWidth().Background(a.pal.Card).Border(theme.BorderHairline, a.pal.Hairline).Radius(theme.RadiusCard).
		Shadow(0, 2, 6, -1, a.pal.ShadowFar).Clip().Children(func() {
		grouped, rows := a.settingsGrouped, a.settingsGroupRows
		a.settingsGrouped, a.settingsGroupRows = true, 0
		content()
		a.settingsGrouped, a.settingsGroupRows = grouped, rows
	})
}
