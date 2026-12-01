// Package selection provides Beautiful UI Tabs, Segmented, Switch, Checkbox and
// RadioGroup primitives with accurate ARIA roles, keyboard control, focus
// indicators, disabled states, ReduceMotion support and semantic tick sounds.
package selection

import (
	"time"

	"github.com/egoist/mygo/ui"
	"sable/internal/components/audio"
	"sable/internal/components/motion"
	"sable/internal/icons"
	"sable/internal/theme"
)

// TabItem describes a single tab in Tabs.
type TabItem struct {
	ID       string
	Label    string
	Count    string
	Disabled bool
}

// TabsOptions configures Tabs.
type TabsOptions struct {
	Key      string
	Items    []TabItem
	ActiveID string
	Sound    *audio.Service
	OnChange func(id string)
}

// Tabs renders compact Beautiful UI pill/chip tabs with role=tab semantics.
func Tabs(c *ui.Context, opts TabsOptions) ui.Element {
	p := theme.PaletteFor(c.Theme())
	ctx := c
	if opts.Key != "" {
		ctx = c.Key(opts.Key)
	}
	row := ui.Row(ctx).AlignSelf(ui.Start).Gap(theme.Space1).AlignItems(ui.Center).Padding(theme.SpaceHalf).
		Radius(theme.RadiusControl).Background(p.Field).Border(theme.BorderHairline, p.LineSoft)
	row.Children(func() {
		for _, item := range opts.Items {
			item := item
			selected := item.ID == opts.ActiveID
			btn := ui.ButtonBase(c.Key("tab-" + item.ID)).Role(ui.RoleTab).
				Height(theme.SettingsActionHeight - theme.Space1).PaddingX(theme.Space2 + theme.SpaceHalf).
				Gap(theme.Space1).Radius(theme.RadiusChip).AlignItems(ui.Center).
				Label(item.Label).Checked(selected).Disabled(item.Disabled)
			if selected {
				tabBorder := p.LineStrong
				if p.Dark {
					tabBorder = p.Hairline
				}
				if btn.FocusVisible() && !item.Disabled {
					tabBorder = p.FocusRing
				}
				btn.Background(p.Card).Border(theme.BorderHairline, tabBorder).Shadow(0, 1, 2, 0, p.ShadowFar)
			} else {
				bg := ui.Transparent
				if !item.Disabled {
					if btn.Pressed() {
						bg = p.Press
					} else if btn.Hovered() {
						bg = p.Hover
					}
				}
				btn.Background(motion.ColorFade(c, btn, "tab-bg", bg))
				if btn.FocusVisible() && !item.Disabled {
					btn.Border(theme.BorderHairline, p.FocusRing)
				}
			}
			if item.Disabled {
				btn.Opacity(0.45)
			}
			btn.Children(func() {
				fg := p.Muted
				weight := theme.WeightRegular
				if selected {
					fg = p.Text
					weight = theme.WeightMedium
				}
				ui.Text(c, item.Label).FontSize(theme.FontCaption).FontWeight(weight).TextColor(fg).SingleLine()
				if item.Count != "" {
					ui.Text(c, item.Count).FontSize(theme.FontCaption).TextColor(p.Muted).SingleLine()
				}
			})
			if btn.Clicked() && !item.Disabled && !selected {
				audio.Emit(opts.Sound, audio.EventTick)
				if opts.OnChange != nil {
					opts.OnChange(item.ID)
				}
			}
		}
	})
	return row
}

// SegmentedOptions configures Segmented.
type SegmentedOptions struct {
	Key        string
	Labels     []string
	AriaLabels []string // Optional per-segment accessible labels; defaults to Labels
	FillWidth  bool     // Stretch to fill parent width with equal-width segments
	Width      float32  // Optional explicit track width with equal-width segments
	Height     float32  // Optional track height; defaults to ControlHeightSegmented + Space1 (28)
	BarStyle   bool     // Use rounded-rectangle bar geometry (RadiusInput/RadiusSmall + FontSecondary) instead of pill
	Motion     *SegmentMotion
	Disabled   bool
	Sound      *audio.Service
	OnChange   func(index int)
}

// SegmentMotion tracks the sliding thumb across frames with deterministic
// EaseOut duration (theme.MotionBase) and smooth mid-flight retargeting.
type SegmentMotion struct {
	initialized  bool
	from, target float32
	started      time.Time
}

// Position advances the sliding thumb toward target and reports whether
// another animation frame is needed. Snaps immediately under ReduceMotion.
func (m *SegmentMotion) Position(target float32, now time.Time, reduced bool) (float32, bool) {
	if !m.initialized || reduced {
		m.initialized, m.from, m.target, m.started = true, target, target, now
		return target, false
	}
	at := func() (float32, bool) {
		if m.from == m.target {
			return m.target, false
		}
		progress := float32(now.Sub(m.started)) / float32(theme.MotionBase)
		if progress >= 1 {
			return m.target, false
		}
		progress = max(float32(0), progress)
		return m.from + (m.target-m.from)*ui.EaseOut(progress), true
	}
	current, moving := at()
	if target != m.target {
		m.from, m.target, m.started = current, target, now
		return current, true
	}
	return current, moving
}

// Segmented renders a Beautiful UI sliding-thumb segmented control.
func Segmented(c *ui.Context, selected *int, opts SegmentedOptions) bool {
	p := theme.PaletteFor(c.Theme())
	ctx := c
	if opts.Key != "" {
		ctx = c.Key(opts.Key)
	}
	n := len(opts.Labels)
	if n == 0 {
		return false
	}
	const inset = theme.SpaceHalf
	const trackPad = inset + theme.BorderHairline
	height := opts.Height
	if height <= 0 {
		height = theme.ControlHeightSegmented + theme.Space1
	}
	fontSize := theme.FontCaption
	trackRad := theme.RadiusPill
	if opts.BarStyle {
		fontSize = theme.FontSecondary
		trackRad = theme.RadiusInput
	}
	fixedFlex := opts.FillWidth || opts.Width > 0
	autoSegW := float32(0)
	if !fixedFlex {
		for _, l := range opts.Labels {
			w, _ := c.MeasureText(0, ui.Span{Text: l, Size: fontSize})
			autoSegW = max(autoSegW, w+22)
		}
	}

	before := *selected
	parts := ui.SegmentedBase(ctx, selected, n)
	m := opts.Motion
	if m == nil {
		m = ui.Local(parts.Track, "seg-m", func() SegmentMotion { return SegmentMotion{} })
	}
	reduced := c.Preferences().ReduceMotion
	dark := p.Dark

	if opts.FillWidth {
		parts.Track.FillWidth()
	} else if opts.Width > 0 {
		parts.Track.Width(opts.Width)
	} else {
		parts.Track.Width(float32(n)*autoSegW + 2*trackPad)
	}
	parts.Track.Height(height).Padding(inset).Radius(trackRad).
		Background(p.Field).Border(theme.BorderHairline, p.LineSoft).
		Disabled(opts.Disabled).Draw(func(painter *ui.Painter, r ui.Rect) {
		if *selected < 0 || *selected >= n {
			return
		}
		at, moving := m.Position(float32(*selected), painter.Now(), reduced)
		if moving {
			painter.AnimationFrame()
		}
		segW := autoSegW
		if fixedFlex {
			segW = (r.W - 2*trackPad) / float32(n)
		}
		rad := (r.H - 2*trackPad) / 2
		if opts.BarStyle {
			rad = theme.RadiusSmall
		}
		if moving {
			// Immediately mark destination on the click frame while the thumb glides.
			dest := ui.Rect{
				X: r.X + trackPad + float32(*selected)*segW,
				Y: r.Y + trackPad,
				W: segW,
				H: r.H - 2*trackPad,
			}
			painter.Fill(dest, p.Hover, rad)
			painter.Stroke(dest, p.LineStrong, rad, theme.BorderHairline)
		}
		thumb := ui.Rect{
			X: r.X + trackPad + at*segW,
			Y: r.Y + trackPad,
			W: segW,
			H: r.H - 2*trackPad,
		}
		painter.Shadow(thumb, rad, 0, 1, 2, 0, p.ShadowFar)
		painter.Fill(thumb, p.SegmentThumb, rad)
		thumbBorder := p.LineStrong
		if dark {
			thumbBorder = p.Hairline
		}
		painter.Stroke(thumb, thumbBorder, rad, theme.BorderHairline)
	})
	if opts.Disabled {
		parts.Track.Opacity(0.5)
	}
	segRad := theme.RadiusPill
	if opts.BarStyle {
		segRad = theme.RadiusSmall
	}
	parts.Track.Children(func() {
		for i, label := range opts.Labels {
			active := *selected == i
			aria := label
			if i < len(opts.AriaLabels) && opts.AriaLabels[i] != "" {
				aria = opts.AriaLabels[i]
			}
			seg := parts.Segment(i).FillHeight().Center().Radius(segRad).
				Label(aria).Disabled(opts.Disabled)
			if fixedFlex {
				seg.Grow(1).Basis(0).MinWidth(0)
			} else {
				seg.Width(autoSegW)
			}
			fg := p.Muted
			weight := theme.WeightRegular
			if active {
				fg = p.Text
				weight = theme.WeightMedium
			} else if !opts.Disabled && seg.Hovered() {
				fg = p.Text
			}
			seg.Children(func() {
				ui.Text(c, label).FontSize(fontSize).FontWeight(weight).TextColor(fg).SingleLine().Ellipsis("…")
			})
		}
	})
	if *selected != before {
		audio.Emit(opts.Sound, audio.EventTick)
		if opts.OnChange != nil {
			opts.OnChange(*selected)
		}
		return true
	}
	return false
}

// SwitchOptions configures Switch.
type SwitchOptions struct {
	Key      string
	Label    string
	Disabled bool
	Sound    *audio.Service
	OnChange func(bool)
}

// Switch renders an accessible Beautiful UI toggle switch with primary brand
// accent, smooth thumb glide (respecting ReduceMotion), focus indicator and
// semantic tick audio.
func Switch(c *ui.Context, checked *bool, opts SwitchOptions) ui.Element {
	p := theme.PaletteFor(c.Theme())
	ctx := c
	if opts.Key != "" {
		ctx = c.Key(opts.Key)
	}
	const trackW = float32(38)
	const trackH = float32(22)
	const inset = float32(2)
	const thumbD = trackH - 2*inset
	el := ui.SwitchBase(ctx, checked).Size(trackW, trackH).Shrink(0).Radius(theme.RadiusPill).
		Label(opts.Label).Disabled(opts.Disabled)
	if opts.Disabled {
		el.Opacity(0.45)
	}
	target := float32(0)
	if *checked {
		target = 1
	}
	reduced := c.Preferences().ReduceMotion
	m := ui.Local(el, "sw-m", func() SegmentMotion { return SegmentMotion{} })
	hovered := el.Hovered() && !opts.Disabled
	focused := el.FocusVisible() && !opts.Disabled
	el.Draw(func(painter *ui.Painter, r ui.Rect) {
		pos, moving := m.Position(target, painter.Now(), reduced)
		if moving {
			painter.AnimationFrame()
		}
		trackOff := p.SegmentTrack.Over(p.Card)
		if hovered && !*checked {
			trackOff = p.Hover.Over(trackOff)
		}
		trackOn := p.Accent
		if hovered && *checked {
			trackOn = p.AccentHover
		}
		trackBg := trackOff.Mix(trackOn, pos)
		rad := r.H / 2
		painter.Fill(r, trackBg, rad)
		borderCol := p.LineStrong
		if *checked {
			borderCol = trackOn
		}
		if focused {
			borderCol = p.FocusRing
		}
		painter.Stroke(r, borderCol, rad, theme.BorderHairline)
		travel := r.W - 2*inset - thumbD
		thumb := ui.Rect{
			X: r.X + inset + pos*travel,
			Y: r.Y + inset,
			W: thumbD,
			H: thumbD,
		}
		if !p.Dark {
			painter.Shadow(thumb, thumbD/2, 0, 1, 2, 0, p.ShadowFar)
		}
		painter.Fill(thumb, p.SegmentThumb, thumbD/2)
	})
	if el.Changed() && !opts.Disabled {
		audio.Emit(opts.Sound, audio.EventTick)
		if opts.OnChange != nil {
			opts.OnChange(*checked)
		}
	}
	return el
}

// CheckboxOptions configures Checkbox (multi-select semantic control).
type CheckboxOptions struct {
	Key      string
	Label    string
	Subtitle string
	IconOnly bool // retain the accessible label while omitting visible text
	Disabled bool
	Sound    *audio.Service
	OnChange func(bool)
}

// Checkbox renders a themed multi-select checkbox with non-color check mark,
// focus ring, disabled state and single-line truncation + full tooltip.
func Checkbox(c *ui.Context, checked *bool, opts CheckboxOptions) ui.Element {
	p := theme.PaletteFor(c.Theme())
	ctx := c
	if opts.Key != "" {
		ctx = c.Key(opts.Key)
	}
	row := ui.CheckboxBase(ctx, checked).Label(opts.Label).Tooltip(opts.Label).
		MinHeight(theme.ControlHeightRow).Padding(theme.Space1, theme.Space2).
		Gap(theme.Space2).AlignItems(ui.Center).Radius(theme.RadiusControl).
		Disabled(opts.Disabled)
	bg := ui.Transparent
	if !opts.Disabled {
		if row.Pressed() {
			bg = p.Press
		} else if row.Hovered() {
			bg = p.Hover
		}
	}
	row.Background(motion.ColorFade(c, row, "chk-bg", bg))
	if opts.Disabled {
		row.Opacity(0.5)
	}
	row.Children(func() {
		box := ui.Box(c).Size(theme.IconBody, theme.IconBody).Shrink(0).Radius(theme.RadiusChip-2).
			Background(p.Card).Border(theme.BorderHairline, p.LineStrong)
		if (row.Hovered() || row.Focused()) && !opts.Disabled {
			box.BorderColor(p.FocusRing)
		}
		if *checked {
			box.Background(p.Accent).BorderColor(p.Accent).Center().Children(func() {
				ui.Icon(c, icons.Check).Size(theme.IconXS, theme.IconXS).TextColor(p.OnAccent)
			})
		}
		if !opts.IconOnly {
			ui.Column(c).Grow(1).MinWidth(0).Gap(theme.SpaceHalf).Children(func() {
				ui.Text(c, opts.Label).FontSize(theme.FontSecondary).TextColor(p.Text).SingleLine().Ellipsis("…")
				if opts.Subtitle != "" {
					ui.Text(c, opts.Subtitle).FontSize(theme.FontCaption).TextColor(p.Muted).Wrap()
				}
			})
		}
	})
	if row.Changed() && !opts.Disabled {
		audio.Emit(opts.Sound, audio.EventTick)
		if opts.OnChange != nil {
			opts.OnChange(*checked)
		}
	}
	return row
}

// RadioStyle selects the visual presentation of RadioGroup.
type RadioStyle int

const (
	RadioStyleCard RadioStyle = iota // Elevated bordered option cards with AccentTint active state
	RadioStyleRow                    // Compact Beautiful UI ApprovalCard rows with GlideTrack hover and 16x16 ring indicator
)

// RadioOption describes one mutually exclusive choice in RadioGroup.
type RadioOption struct {
	Value       string
	Label       string
	Description string
	Badge       string  // Optional trailing badge or shortcut index
	Icon        *ui.SVG // Optional leading icon (used in Card and Tile styles)
	Disabled    bool
}

// RadioGroupOptions configures RadioGroup (strictly single-select).
type RadioGroupOptions struct {
	Key      string
	Options  []RadioOption
	Style    RadioStyle
	Disabled bool
	Sound    *audio.Service
	OnChange func(string)
}

// RadioGroup renders mutually exclusive circular radio choices (never confused
// with multi-select Checkbox). Supports both Card Radio (RadioStyleCard) and
// Beautiful UI's compact gliding Row Radio (RadioStyleRow).
func RadioGroup(c *ui.Context, value *string, opts RadioGroupOptions) ui.Element {
	p := theme.PaletteFor(c.Theme())
	ctx := c
	if opts.Key != "" {
		ctx = c.Key(opts.Key)
	}
	if opts.Style == RadioStyleRow {
		var track motion.GlideTrack
		col := ui.Column(ctx).FillWidth().Gap(theme.Space1)
		track.Install(c, col, p.Hover, theme.RadiusControl)
		col.Children(func() {
			for i, opt := range opts.Options {
				opt := opt
				selected := *value == opt.Value
				dis := opts.Disabled || opt.Disabled
				row := ui.ButtonBase(c.Key("radio-row-"+opt.Value)).Role(ui.RoleRadio).
					FillWidth().MinHeight(30).Padding(theme.Space1+2, theme.Space2).
					Gap(theme.Space2).Radius(theme.RadiusControl).AlignItems(ui.Center).
					Label(opt.Label).Checked(selected).Disabled(dis)
				track.ObserveRow(row, i, !dis && (row.Hovered() || row.FocusVisible()))
				if dis {
					row.Opacity(0.5)
				}
				row.Children(func() {
					// Beautiful UI Module 548 16x16 circular radio indicator:
					// unselected = 1.5px LineStrong ring; selected = solid Accent/Text fill + 6x6 center dot
					ringBorder := p.LineStrong
					if (row.Hovered() || row.FocusVisible()) && !dis {
						ringBorder = p.FocusRing
					}
					dot := ui.Box(c).Size(theme.IconBody, theme.IconBody).Shrink(0).Center().
						Radius(theme.RadiusPill).Border(1.5, ringBorder).Background(p.Card)
					if selected {
						dot.BorderColor(p.Accent).Background(p.Accent).Children(func() {
							ui.Box(c).Size(theme.PulseDotSize, theme.PulseDotSize).Radius(theme.RadiusPill).Background(p.OnAccent)
						})
					}
					ui.Column(c).Grow(1).MinWidth(0).Gap(theme.SpaceHalf).Children(func() {
						fg := p.Muted
						weight := theme.WeightRegular
						if selected {
							fg = p.Text
							weight = theme.WeightMedium
						} else if row.Hovered() && !dis {
							fg = p.Text
						}
						ui.Text(c, opt.Label).FontSize(theme.FontSecondary).FontWeight(weight).TextColor(fg).Wrap()
						if opt.Description != "" {
							ui.Text(c, opt.Description).FontSize(theme.FontCaption).TextColor(p.Muted).Wrap()
						}
					})
					if opt.Badge != "" {
						ui.Text(c, opt.Badge).FontSize(theme.FontCaption).Font("monospace").
							TextColor(p.Muted).SingleLine().Shrink(0)
					}
				})
				if row.Clicked() && !dis && !selected {
					*value = opt.Value
					audio.Emit(opts.Sound, audio.EventTick)
					if opts.OnChange != nil {
						opts.OnChange(opt.Value)
					}
				}
			}
		})
		return col
	}

	col := ui.Column(ctx).FillWidth().Gap(theme.Space1 + theme.SpaceHalf)
	col.Children(func() {
		for _, opt := range opts.Options {
			opt := opt
			selected := *value == opt.Value
			dis := opts.Disabled || opt.Disabled
			row := ui.ButtonBase(c.Key("radio-"+opt.Value)).Role(ui.RoleRadio).
				FillWidth().Padding(theme.Space2+2, theme.Space3).
				Gap(theme.Space2 + 2).Radius(theme.RadiusControl).AlignItems(ui.Center).
				Label(opt.Label).Checked(selected).Disabled(dis)
			bg := p.Card
			border := p.Hairline
			if selected {
				bg = p.AccentTint.Over(p.Card)
				border = p.Accent
				row.Shadow(0, 1, 2, 0, p.ShadowFar)
			} else if !dis {
				if row.Pressed() {
					bg = p.Press.Over(p.Card)
					border = p.LineStrong
				} else if row.Hovered() {
					bg = p.Hover.Over(p.Card)
					border = p.LineStrong
				}
			}
			if row.FocusVisible() && !dis {
				border = p.FocusRing
			}
			if selected {
				row.Background(bg)
			} else {
				row.Background(motion.ColorFade(c, row, "radio-bg", bg))
			}
			row.Border(theme.BorderHairline, border)
			if dis {
				row.Opacity(0.5)
			}
			row.Children(func() {
				dot := ui.Box(c).Size(theme.IconBody, theme.IconBody).Shrink(0).Center().
					Radius(theme.RadiusPill).Border(1.5, p.LineStrong).Background(p.Card)
				if selected {
					dot.BorderColor(p.Accent).Background(p.Accent).Children(func() {
						ui.Box(c).Size(theme.PulseDotSize, theme.PulseDotSize).Radius(theme.RadiusPill).Background(p.OnAccent)
					})
				}
				if opt.Icon != nil {
					icCol := p.Muted
					if selected {
						icCol = p.AccentInk
					}
					ui.Icon(c, opt.Icon).Size(theme.IconBody, theme.IconBody).Shrink(0).TextColor(icCol)
				}
				ui.Column(c).Grow(1).MinWidth(0).Gap(theme.SpaceHalf).Children(func() {
					fg := p.Text
					if selected {
						fg = p.AccentInk
					}
					ui.Row(c).AlignItems(ui.Center).Gap(theme.Space1 + theme.SpaceHalf).Children(func() {
						ui.Text(c, opt.Label).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).TextColor(fg).Wrap()
						if opt.Badge != "" {
							ui.Box(c).Padding(1, theme.Space1+1).Radius(theme.RadiusChip-1).
								Background(p.Field).Border(theme.BorderHairline, p.LineSoft).Children(func() {
								ui.Text(c, opt.Badge).FontSize(theme.SidebarRoleFont).FontWeight(theme.WeightMedium).
									TextColor(p.Muted).SingleLine()
							})
						}
					})
					if opt.Description != "" {
						ui.Text(c, opt.Description).FontSize(theme.FontCaption).TextColor(p.Muted).Wrap()
					}
				})
			})
			if row.Clicked() && !dis && !selected {
				*value = opt.Value
				audio.Emit(opts.Sound, audio.EventTick)
				if opts.OnChange != nil {
					opts.OnChange(opt.Value)
				}
			}
		}
	})
	return col
}

// RadioTilesOptions configures RadioTiles (compact equal-width icon/label radio
// grid matching Beautiful UI FineTuneCard's layout mode selector).
type RadioTilesOptions struct {
	Key      string
	Options  []RadioOption
	Disabled bool
	Sound    *audio.Service
	OnChange func(string)
}

// RadioTiles renders a compact recessed Field track of equal-width radio tiles
// where the active tile floats with Card surface, --shadow-btn elevation, and
// AccentInk foreground.
func RadioTiles(c *ui.Context, value *string, opts RadioTilesOptions) ui.Element {
	p := theme.PaletteFor(c.Theme())
	ctx := c
	if opts.Key != "" {
		ctx = c.Key(opts.Key)
	}
	track := ui.Row(ctx).FillWidth().Padding(theme.SpaceHalf).Gap(theme.SpaceHalf).
		Radius(theme.RadiusControl).Background(p.Field).
		Border(theme.BorderHairline, p.LineSoft)
	if opts.Disabled {
		track.Opacity(0.5)
	}
	track.Children(func() {
		for _, opt := range opts.Options {
			opt := opt
			selected := *value == opt.Value
			dis := opts.Disabled || opt.Disabled
			tile := ui.ButtonBase(c.Key("rt-" + opt.Value)).Role(ui.RoleRadio).
				Grow(1).Basis(0).MinWidth(0).Height(theme.SettingsActionHeight).PaddingX(theme.Space2).
				Gap(theme.Space1 + 1).Radius(theme.RadiusChip).
				AlignItems(ui.Center).Justify(ui.Center).
				Label(opt.Label).Checked(selected).Disabled(dis)
			if selected {
				borderCol := p.LineStrong
				if p.Dark {
					borderCol = p.Hairline
				}
				if tile.FocusVisible() && !dis {
					borderCol = p.FocusRing
				}
				tile.Background(p.Card).Border(theme.BorderHairline, borderCol).
					Shadow(0, 1, 2, 0, p.ShadowFar)
			} else {
				tileBg := ui.Transparent
				if !dis {
					if tile.Pressed() {
						tileBg = p.Press
					} else if tile.Hovered() {
						tileBg = p.Hover
					}
				}
				tile.Background(motion.ColorFade(c, tile, "rt-bg", tileBg))
				if tile.FocusVisible() && !dis {
					tile.Border(theme.BorderHairline, p.FocusRing)
				}
			}
			fg := p.Muted
			weight := theme.WeightRegular
			if selected {
				fg = p.AccentInk
				weight = theme.WeightMedium
			}
			tile.Children(func() {
				if opt.Icon != nil {
					ui.Icon(c, opt.Icon).Size(theme.IconSmall, theme.IconSmall).Shrink(0).TextColor(fg)
				}
				if opt.Label != "" {
					ui.Text(c, opt.Label).FontSize(theme.FontCaption).FontWeight(weight).
						TextColor(fg).SingleLine().Ellipsis("…")
				}
			})
			if tile.Clicked() && !dis && !selected {
				*value = opt.Value
				audio.Emit(opts.Sound, audio.EventTick)
				if opts.OnChange != nil {
					opts.OnChange(opt.Value)
				}
			}
		}
	})
	return track
}
