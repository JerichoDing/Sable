// Package input provides Beautiful UI TextField, TextArea, Slider, NumericInput
// and Select primitives with validation, IME composition Escape protection,
// keyboard stepping, disabled and focus states.
package input

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"sable/internal/components/audio"
	"sable/internal/components/motion"
	"sable/internal/components/overlay"
	"sable/internal/icons"
	"sable/internal/theme"
)

type autoFocusOnceKey struct{}

// AutoFocusOnce gives el keyboard focus only on its first build pass after
// mount. Unlike ui.Element.AutoFocus (which fires on every pass of the frame
// the element was born in, including a same-frame unhoverGone pass), this lets
// one-shot explicit Focus() restoration inside the same view keep ownership.
func AutoFocusOnce(el ui.Element) ui.Element {
	if done := ui.Local(el, autoFocusOnceKey{}, func() bool { return false }); done != nil && !*done {
		*done = true
		el.Focus()
	}
	return el
}

// ProtectIMEEscape reserves Escape for the focused editor during IME
// composition so enclosing overlays do not dismiss prematurely.
func ProtectIMEEscape(el ui.Element) {
	if el.Composing() {
		el.Shortcut(0, ui.KeyEscape)
	}
}

// StyleInputSurface applies Beautiful UI single-surface hover/focus feedback
// (Card fill, Hairline/LineStrong border, FocusRing + AccentTint halo) directly
// to a ui.TextInputBase or ui.TextAreaBase element.
func StyleInputSurface(c *ui.Context, el ui.Element, disabled bool) {
	p := theme.PaletteFor(c.Theme())
	bg := p.Card
	if !disabled && el.Hovered() {
		bg = p.Hover.Over(bg)
		el.BorderColor(p.LineStrong)
	}
	el.Background(motion.ColorFade(c, el, "field-bg", bg))
	if el.Focused() && !disabled {
		el.BorderColor(p.FocusRing).Shadow(0, 0, 0, 2.5, p.AccentTint)
	}
}

// FieldOptions configures TextField, TextInput and TextArea.
type FieldOptions struct {
	Key         string
	Label       string // Accessible label
	Placeholder string
	Error       string // Non-empty switches border to Danger and renders helper text
	Disabled    bool
	ReadOnly    bool
	Password    bool
	AutoFocus   bool
	Height      float32 // Optional fixed height (TextArea defaults to 84 DIP)
	Prefix      func()
	Suffix      func()
	OnChange    func(string)
	OnSubmit    func(string)
}

// TextInput renders a single-element flat Beautiful UI text input without a
// wrapper column, allowing callers in flex rows to chain sizing modifiers
// directly (.Grow, .Basis, .Width, .Label, .Password) while keeping unified
// tokens, IME Escape protection, and hover/focus states.
func TextInput(c *ui.Context, value *string, opts FieldOptions) ui.Element {
	p := theme.PaletteFor(c.Theme())
	ctx := c
	if opts.Key != "" {
		ctx = c.Key(opts.Key)
	}
	h := opts.Height
	if h <= 0 {
		h = theme.SettingsControlHeight
	}
	before := *value
	el := ui.TextInputBase(ctx, value).Label(opts.Label).Placeholder(opts.Placeholder).
		FillWidth().MinWidth(0).Height(h).PaddingX(theme.Space2).
		FontSize(theme.FontSecondary).FontWeight(theme.WeightRegular).TextColor(p.Text).
		Radius(theme.RadiusInput).Border(theme.BorderHairline, p.Hairline).
		Disabled(opts.Disabled).ReadOnly(opts.ReadOnly).FocusRing(true)
	if opts.Password {
		el.Password()
	}
	if opts.AutoFocus {
		AutoFocusOnce(el)
	}
	ProtectIMEEscape(el)
	StyleInputSurface(c, el, opts.Disabled)
	if opts.Error != "" {
		el.BorderColor(p.Danger).Shadow(0, 0, 0, 2, p.DangerTint)
	}
	if *value != before && opts.OnChange != nil {
		opts.OnChange(*value)
	}
	if opts.OnSubmit != nil && el.Submitted() && !el.Composing() && !opts.Disabled {
		opts.OnSubmit(*value)
	}
	return el
}

// TextField renders a single-line input with optional prefix/suffix slots and
// accessible validation error feedback.
func TextField(c *ui.Context, value *string, opts FieldOptions) ui.Element {
	p := theme.PaletteFor(c.Theme())
	ctx := c
	if opts.Key != "" {
		ctx = c.Key(opts.Key)
	}
	var editor ui.Element
	ui.Column(ctx).FillWidth().Gap(theme.Space1).Children(func() {
		box := ui.Row(c.Key("field-box")).FillWidth().Height(theme.SettingsControlHeight).
			PaddingX(theme.Space2).Gap(theme.Space1 + theme.SpaceHalf).
			AlignItems(ui.Center).Radius(theme.RadiusControl).
			Background(p.Field)
		if opts.Disabled {
			box.Opacity(0.55)
		}
		box.Children(func() {
			if opts.Prefix != nil {
				opts.Prefix()
			}
			before := *value
			editor = ui.TextInputBase(c.Key("input"), value).Grow(1).Basis(0).MinWidth(0).
				FontSize(theme.FontSecondary).TextColor(p.Text).
				Placeholder(opts.Placeholder).Label(opts.Label).
				Disabled(opts.Disabled).ReadOnly(opts.ReadOnly)
			if opts.Password {
				editor.Password()
			}
			if opts.AutoFocus {
				AutoFocusOnce(editor)
			}
			ProtectIMEEscape(editor)
			if *value != before && opts.OnChange != nil {
				opts.OnChange(*value)
			}
			if opts.OnSubmit != nil && editor.Submitted() && !editor.Composing() && !opts.Disabled {
				opts.OnSubmit(*value)
			}
			if opts.Suffix != nil {
				opts.Suffix()
			}
		})
		border := p.Hairline
		if opts.Error != "" {
			border = p.Danger
			box.Shadow(0, 0, 0, 2, p.DangerTint)
		} else if editor.Focused() && !opts.Disabled {
			border = p.FocusRing
			box.Shadow(0, 0, 0, 2.5, p.AccentTint)
		} else if box.Hovered() && !opts.Disabled {
			border = p.LineStrong
		}
		box.Border(theme.BorderHairline, border)
		if opts.Error != "" {
			ui.Text(c, opts.Error).FontSize(theme.FontCaption).TextColor(p.Danger).Wrap()
		}
	})
	return editor
}

// TextArea renders a multi-line text input with validation, IME protection,
// selection and paste support.
func TextArea(c *ui.Context, value *string, opts FieldOptions) ui.Element {
	p := theme.PaletteFor(c.Theme())
	ctx := c
	if opts.Key != "" {
		ctx = c.Key(opts.Key)
	}
	height := opts.Height
	if height <= 0 {
		height = theme.CapabilityEditorHeight
	}
	var editor ui.Element
	ui.Column(ctx).FillWidth().Gap(theme.Space1).Children(func() {
		box := ui.Box(c.Key("area-box")).FillWidth().MinHeight(height).
			Padding(theme.Space2).Radius(theme.RadiusControl).Background(p.Field)
		if opts.Disabled {
			box.Opacity(0.55)
		}
		box.Children(func() {
			before := *value
			editor = ui.TextAreaBase(c.Key("textarea"), value).FillWidth().MinHeight(height - 2*theme.Space2).
				FontSize(theme.FontSecondary).TextColor(p.Text).
				Placeholder(opts.Placeholder).Label(opts.Label).
				Disabled(opts.Disabled).ReadOnly(opts.ReadOnly)
			if opts.AutoFocus {
				AutoFocusOnce(editor)
			}
			ProtectIMEEscape(editor)
			if *value != before && opts.OnChange != nil {
				opts.OnChange(*value)
			}
		})
		border := p.Hairline
		if opts.Error != "" {
			border = p.Danger
			box.Shadow(0, 0, 0, 2, p.DangerTint)
		} else if editor.Focused() && !opts.Disabled {
			border = p.FocusRing
			box.Shadow(0, 0, 0, 2.5, p.AccentTint)
		} else if box.Hovered() && !opts.Disabled {
			border = p.LineStrong
		}
		box.Border(theme.BorderHairline, border)
		if opts.Error != "" {
			ui.Text(c, opts.Error).FontSize(theme.FontCaption).TextColor(p.Danger).Wrap()
		}
	})
	return editor
}

// SliderOptions configures Slider.
type SliderOptions struct {
	Key       string
	Label     string
	Min       float64
	Max       float64
	Step      float64
	Width     float32
	ShowTicks bool // Draws discrete step ticks beneath the track
	Disabled  bool
	Sound     *audio.Service
	OnChange  func(float64)
}

// Slider renders a bounded stepped range slider using Beautiful UI theme tokens
// (primary accent fill, crisp thumb, optional step ticks, keyboard stepping and focus ring).
func Slider(c *ui.Context, value *float64, opts SliderOptions) ui.Element {
	p := theme.PaletteFor(c.Theme())
	ctx := c
	if opts.Key != "" {
		ctx = c.Key(opts.Key)
	}
	step := opts.Step
	if step <= 0 {
		step = 1
	}
	w := opts.Width
	if w <= 0 {
		w = theme.SettingsSliderWidth
	}
	const thumbD = float32(16)
	const padX = thumbD / 2
	const h = float32(24)
	el := ui.SliderBase(ctx, value, opts.Min, opts.Max).Step(step).
		Width(w).Height(h).PaddingX(padX).Shrink(0).
		Label(opts.Label).Disabled(opts.Disabled)
	if opts.Disabled {
		el.Opacity(0.45)
	}
	focused := el.FocusVisible() && !opts.Disabled
	hovered := el.Hovered() && !opts.Disabled
	el.Draw(func(painter *ui.Painter, r ui.Rect) {
		frac := float32(0)
		if opts.Max > opts.Min {
			frac = float32((*value - opts.Min) / (opts.Max - opts.Min))
			frac = max(float32(0), min(float32(1), frac))
		}
		trackX := r.X + padX
		trackW := max(float32(1), r.W-2*padX)
		trackY := r.Y + (r.H-4)/2
		if opts.ShowTicks {
			trackY = r.Y + 7
			steps := int(math.Round((opts.Max - opts.Min) / step))
			if steps > 0 && steps <= 24 {
				tickY := trackY + 10
				for i := 0; i <= steps; i++ {
					tx := trackX + trackW*float32(i)/float32(steps)
					painter.Fill(ui.Rect{X: tx - 0.5, Y: tickY, W: 1, H: 3}, p.LineStrong, 0)
				}
			}
		}
		painter.Fill(ui.Rect{X: trackX, Y: trackY, W: trackW, H: 4}, p.SegmentTrack.Over(p.Card), 2)
		fillCol := p.Accent
		if hovered {
			fillCol = p.AccentHover
		}
		if frac > 0 {
			painter.Fill(ui.Rect{X: trackX, Y: trackY, W: max(float32(4), trackW*frac), H: 4}, fillCol, 2)
		}
		cx := trackX + trackW*frac
		thumb := ui.Rect{X: cx - thumbD/2, Y: trackY + 2 - thumbD/2, W: thumbD, H: thumbD}
		if !p.Dark {
			painter.Shadow(thumb, thumbD/2, 0, 1, 3, 0, p.ShadowFar)
		}
		painter.Fill(thumb, p.SegmentThumb, thumbD/2)
		ring := p.LineStrong
		if focused {
			ring = p.FocusRing
		}
		painter.Stroke(thumb, ring, thumbD/2, theme.BorderHairline)
	})
	if el.Changed() && !opts.Disabled {
		audio.Emit(opts.Sound, audio.EventTick)
		if opts.OnChange != nil {
			opts.OnChange(*value)
		}
	}
	return el
}

// NumericOptions configures NumericInput (used in Fine-tune Card and typography).
type NumericOptions struct {
	Key          string
	Label        string // Short prefix label such as "W", "H", "Radius"
	Aria         string // Full accessible label
	Unit         string // Optional suffix such as "px" or "%"
	IncLabel     string // Optional custom accessible label for increment button
	DecLabel     string // Optional custom accessible label for decrement button
	Width        float32
	Height       float32
	StepperStyle bool // Compact vertical up/down chevron stepper (settings typography)
	Min          float64
	Max          float64
	Step         float64
	Disabled     bool
	Sound        *audio.Service
	OnChange     func(float64)
}

// NumericInput renders a compact numeric field with range clamping, decrement/
// increment controls, keyboard Up/Down (Shift×10), and validation feedback.
func NumericInput(c *ui.Context, value *float64, opts NumericOptions) ui.Element {
	p := theme.PaletteFor(c.Theme())
	ctx := c
	if opts.Key != "" {
		ctx = c.Key(opts.Key)
	}
	step := opts.Step
	if step <= 0 {
		step = 1
	}
	aria := opts.Aria
	if aria == "" {
		aria = opts.Label
	}
	incAria := opts.IncLabel
	if incAria == "" {
		incAria = fmt.Sprintf("增加 %s", aria)
	}
	decAria := opts.DecLabel
	if decAria == "" {
		decAria = fmt.Sprintf("减少 %s", aria)
	}
	clamp := func(v float64) float64 {
		if opts.Max > opts.Min {
			v = max(opts.Min, min(opts.Max, v))
		}
		return math.Round(v/step) * step
	}
	format := func(v float64) string {
		if math.Abs(v-math.Round(v)) < 1e-6 {
			return strconv.FormatInt(int64(math.Round(v)), 10)
		}
		return strconv.FormatFloat(v, 'f', 1, 64)
	}

	h := opts.Height
	if h <= 0 {
		if opts.StepperStyle {
			h = theme.SettingsControlHeight
		} else {
			h = theme.SettingsActionHeight
		}
	}
	rad := theme.RadiusChip
	padX := theme.Space2
	fontSize := theme.FontCaption
	if opts.StepperStyle {
		rad = theme.RadiusInput
		padX = 0
		fontSize = theme.FontSecondary
	}
	row := ui.Row(ctx).Height(h).PaddingX(padX).
		Gap(theme.Space1).AlignItems(ui.Center).Radius(rad).
		Background(p.Field).Border(theme.BorderHairline, p.Hairline)
	if opts.StepperStyle {
		row.Gap(0).Shrink(0)
	}
	if opts.Width > 0 {
		row.Width(opts.Width)
	}
	if opts.Disabled {
		row.Opacity(0.5)
	}

	type draftState struct {
		text      string
		lastValue float64
		invalid   bool
	}
	draft := ui.Local(row, "num-draft", func() draftState {
		return draftState{text: format(*value), lastValue: *value}
	})
	if !draft.invalid && draft.lastValue != *value {
		draft.text = format(*value)
		draft.lastValue = *value
	}

	applyDelta := func(delta float64) {
		if opts.Disabled {
			return
		}
		next := clamp(*value + delta)
		if next != *value {
			*value = next
			draft.text = format(next)
			draft.lastValue = next
			draft.invalid = false
			audio.Emit(opts.Sound, audio.EventTick)
			if opts.OnChange != nil {
				opts.OnChange(next)
			}
		}
	}

	var inputEl ui.Element
	row.Children(func() {
		if opts.Label != "" {
			ui.Text(c, opts.Label).FontSize(theme.FontCaption).FontWeight(theme.WeightMedium).
				TextColor(p.Muted).SingleLine().Shrink(0)
		}
		before := draft.text
		inputEl = ui.TextInputBase(c.Key("num-text"), &draft.text).Grow(1).Basis(0).MinWidth(0).
			FontSize(fontSize).TextColor(p.Text).Label(aria).Disabled(opts.Disabled)
		if opts.StepperStyle {
			inputEl.Height(h).PaddingX(theme.Space2).FocusRing(true)
		} else {
			inputEl.MinWidth(32)
		}
		ProtectIMEEscape(inputEl)
		inputEl.OnTextKey(func(k ui.TextKey) bool {
			mult := 1.0
			if k.Mods&ui.Shift != 0 {
				mult = 10.0
			}
			switch k.Key {
			case ui.KeyUp:
				applyDelta(step * mult)
				k.SetText(draft.text)
				return true
			case ui.KeyDown:
				applyDelta(-step * mult)
				k.SetText(draft.text)
				return true
			}
			return false
		})
		if draft.text != before {
			trimmed := strings.TrimSpace(draft.text)
			if parsed, err := strconv.ParseFloat(trimmed, 64); err == nil {
				outOfRange := opts.Max > opts.Min && (parsed < opts.Min || parsed > opts.Max)
				if opts.StepperStyle && outOfRange {
					draft.invalid = true
				} else {
					clamped := clamp(parsed)
					draft.invalid = false
					if clamped != *value {
						*value = clamped
						draft.lastValue = clamped
						if opts.OnChange != nil {
							opts.OnChange(clamped)
						}
					}
				}
			} else {
				draft.invalid = true
			}
		}
		if opts.StepperStyle && !inputEl.Focused() {
			draft.text = format(*value)
			draft.lastValue = *value
			draft.invalid = false
		}
		if opts.Unit != "" && !opts.StepperStyle {
			ui.Text(c, opts.Unit).FontSize(theme.FontCaption).TextColor(p.Muted).SingleLine().Shrink(0)
		}
		if opts.StepperStyle {
			ui.Column(c).Width(theme.IconBody).FillHeight().Children(func() {
				for _, item := range []struct {
					key, lbl string
					delta    float64
					disabled bool
					rotate   float32
				}{
					{"inc", incAria, step, opts.Disabled || (opts.Max > opts.Min && *value >= opts.Max), 180},
					{"dec", decAria, -step, opts.Disabled || (opts.Max > opts.Min && *value <= opts.Min), 0},
				} {
					b := ui.ButtonBase(c.Key(item.key)).Label(item.lbl).Width(theme.IconBody).Height(h / 2).Center().Disabled(item.disabled)
					btnBg := ui.Transparent
					if !item.disabled {
						if b.Pressed() {
							btnBg = p.Press
						} else if b.Hovered() {
							btnBg = p.Hover
						}
					}
					b.Background(motion.ColorFade(c, b, "step-bg", btnBg))
					b.Children(func() {
						ic := ui.Icon(c, icons.ChevronDown).Size(theme.IconSmall, theme.IconSmall).TextColor(p.Muted)
						if item.rotate != 0 {
							ic.Rotate(item.rotate)
						}
					})
					if b.Clicked() {
						applyDelta(item.delta)
					}
				}
			})
		} else {
			// Compact +/- keyboard & pointer steppers for native accessibility.
			dec := ui.ButtonBase(c.Key("dec")).Size(18, 18).Center().Radius(theme.RadiusChip).
				Label(decAria).Disabled(opts.Disabled || (opts.Max > opts.Min && *value <= opts.Min))
			if dec.Hovered() && !opts.Disabled {
				dec.Background(p.Hover)
			}
			dec.Children(func() {
				ui.Icon(c, icons.Minus).Size(theme.IconXS, theme.IconXS).Shrink(0).TextColor(p.Muted)
			})
			if dec.Clicked() {
				applyDelta(-step)
			}
			inc := ui.ButtonBase(c.Key("inc")).Size(18, 18).Center().Radius(theme.RadiusChip).
				Label(incAria).Disabled(opts.Disabled || (opts.Max > opts.Min && *value >= opts.Max))
			if inc.Hovered() && !opts.Disabled {
				inc.Background(p.Hover)
			}
			inc.Children(func() {
				ui.Icon(c, icons.Plus).Size(theme.IconXS, theme.IconXS).Shrink(0).TextColor(p.Muted)
			})
			if inc.Clicked() {
				applyDelta(step)
			}
		}
	})
	if draft.invalid {
		row.Border(theme.BorderHairline, p.Danger)
	} else if inputEl.Focused() && !opts.Disabled {
		row.Border(theme.BorderHairline, p.FocusRing)
	}
	return row
}

// SelectOption represents a single selectable choice in Select.
type SelectOption struct {
	Value    string
	Label    string
	Subtitle string
	Leading  func() // Optional leading glyph/artwork (e.g. provider logo)
	Disabled bool
}

// SelectOptions configures Select.
type SelectOptions struct {
	Key          string
	Label        string
	Placeholder  string
	DisplayValue string // Optional override for displayed value on trigger
	Leading      func() // Optional leading artwork on trigger
	Options      []SelectOption
	Disabled     bool
	Width        float32 // Optional fixed trigger width
	FillWidth    bool    // Stretch trigger to fill available width
	Height       float32 // Optional trigger height; defaults to SettingsControlHeight (32)
	MenuWidth    float32 // Optional fixed popup width; <=0 matches trigger width
	MenuLabel    string  // Optional accessible popup label; defaults to Label + "选项"
	Sound        *audio.Service
	OnChange     func(string)
}

// Select renders a controlled native dropdown selector built on ui.SelectBase
// with full desktop keyboard navigation (ArrowUp/Down/Home/End/Enter/Space/Escape),
// viewport-clamped scrolling, rotating chevron, and accessible value/checked states.
func Select(c *ui.Context, value *string, opts SelectOptions) ui.Element {
	p := theme.PaletteFor(c.Theme())
	ctx := c
	if opts.Key != "" {
		ctx = c.Key(opts.Key)
	}
	display := opts.DisplayValue
	if display == "" {
		display = opts.Placeholder
		for _, opt := range opts.Options {
			if opt.Value == *value {
				display = opt.Label
				break
			}
		}
	}
	if display == "" {
		display = "请选择"
	}

	h := opts.Height
	if h <= 0 {
		h = theme.SettingsControlHeight
	}
	sel := ui.SelectBase(ctx, value)
	trigger := sel.Trigger.Height(h).PaddingX(theme.Space3).
		Gap(theme.Space2).Radius(theme.RadiusControl).AlignItems(ui.Center).
		Label(opts.Label).Value(display).Disabled(opts.Disabled)
	if opts.Width > 0 {
		trigger.Width(opts.Width)
	} else if opts.FillWidth {
		trigger.FillWidth()
	}

	bg := p.Card
	if !opts.Disabled {
		if trigger.Pressed() || sel.Open() {
			bg = p.Press.Over(p.Card)
		} else if trigger.Hovered() {
			bg = p.Hover.Over(p.Card)
		}
	}
	trigger.Background(motion.ColorFade(c, trigger, "sel-bg", bg)).
		Border(theme.BorderHairline, p.Hairline)
	if !opts.Disabled {
		trigger.Shadow(0, 1, 2, 0, p.ShadowFar)
	}
	if trigger.FocusVisible() && !opts.Disabled {
		trigger.Border(theme.BorderHairline, p.FocusRing)
	}
	if opts.Disabled {
		trigger.Opacity(0.5)
	}
	if !c.Preferences().ReduceMotion {
		pose := ui.Pose{}
		if !opts.Disabled && trigger.Pressed() {
			pose.Scale = theme.PressScalePill
		}
		trigger.AnimatePose(pose, ui.Snappy)
	}
	trigger.Children(func() {
		if opts.Leading != nil {
			opts.Leading()
		}
		ui.Text(c, display).FontSize(theme.FontSecondary).TextColor(p.Text).
			Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
		chev := ui.Icon(c, icons.ChevronDown).Size(theme.IconBody, theme.IconBody).Shrink(0).TextColor(p.Muted)
		angle := float32(0)
		if sel.Open() {
			angle = 180
		}
		chev.Rotate(motion.Rotation(c, chev, "sel-chev", angle))
	})

	menuLabel := opts.MenuLabel
	if menuLabel == "" {
		menuLabel = opts.Label + "选项"
	}
	sel.Popup(func(panel ui.Element) {
		overlay.StylePopoverPanel(c, panel, -theme.Space1).Margin(theme.Space1, 0, 0, 0).Label(menuLabel)
		if opts.MenuWidth > 0 {
			panel.Width(opts.MenuWidth)
		} else if w := trigger.Bounds().W; w > 0 {
			panel.MinWidth(w)
		}
		_, vh := c.Size()
		maxH := theme.ProviderMenuMaxHeight
		if vh > 0 {
			maxH = min(maxH, vh/2)
		}
		ui.Scroll(c.Key("sel-opts")).FillWidth().MinHeight(0).MaxHeight(maxH).Gap(theme.SpaceHalf).Children(func() {
			for _, opt := range opts.Options {
				opt := opt
				active := opt.Value == *value
				rowDisabled := opts.Disabled || opt.Disabled
				item := sel.Item(opt.Value).Label(opt.Label).
					FillWidth().MinHeight(theme.MenuRowHeight).Padding(theme.Space1, theme.Space2).
					Gap(theme.Space2).Radius(theme.RadiusSmall).AlignItems(ui.Center).
					Disabled(rowDisabled)
				itemBg := ui.Transparent
				if active {
					itemBg = p.AccentTint.Over(p.PopoverFill)
				} else if !rowDisabled {
					if item.Pressed() {
						itemBg = p.Press
					} else if item.Hovered() || item.Highlighted() {
						itemBg = p.Hover
					}
				}
				if active {
					item.Background(itemBg)
				} else {
					item.Background(motion.ColorFade(c, item, "sel-item-bg", itemBg))
				}
				if rowDisabled {
					item.Opacity(0.45)
				}
				item.Children(func() {
					if opt.Leading != nil {
						opt.Leading()
					}
					ui.Column(c).Grow(1).MinWidth(0).Gap(theme.SpaceHalf).Children(func() {
						fg := p.Text
						if active {
							fg = p.AccentInk
						}
						ui.Text(c, opt.Label).FontSize(theme.FontSecondary).TextColor(fg).SingleLine().Ellipsis("…")
						if opt.Subtitle != "" {
							ui.Text(c, opt.Subtitle).FontSize(theme.FontCaption).TextColor(p.Muted).SingleLine().Ellipsis("…")
						}
					})
					if active {
						ui.Icon(c, icons.Check).Size(theme.IconBody, theme.IconBody).Shrink(0).TextColor(p.AccentInk)
					}
				})
			}
		})
	})

	if trigger.Changed() && !opts.Disabled {
		audio.Emit(opts.Sound, audio.EventTick)
		if opts.OnChange != nil {
			opts.OnChange(*value)
		}
	}
	return trigger
}
