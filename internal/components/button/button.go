// Package button provides Beautiful UI primary, secondary, neutral, ghost,
// danger and icon-only buttons with full state matrices (default, hover, press,
// focus, selected, disabled, busy), double-submit protection and semantic sound.
package button

import (
	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/components/audio"
	"mygo-pilot/internal/components/motion"
	"mygo-pilot/internal/theme"
)

// Variant defines the semantic visual weight of a button.
type Variant int

const (
	VariantNeutral Variant = iota
	VariantPrimary
	VariantSecondary
	VariantSoft
	VariantGhost
	VariantDanger
)

// Size defines vertical density and corner rounding.
type Size int

const (
	SizeDefault Size = iota // 32 DIP, RadiusControl (8)
	SizeCompact             // 28 DIP, RadiusControl (8)
	SizePill                // 36 DIP, RadiusPill (999)
)

// Options configures Button.
type Options struct {
	Key         string
	Label       string // Visible button caption
	AriaLabel   string // Accessible label; defaults to Label
	Description string // Optional accessible description
	Tooltip     string
	Icon        *ui.SVG
	Variant     Variant
	Size        Size
	Selected    bool
	Disabled    bool
	Busy        bool
	FullWidth   bool
	Silent      bool // Suppresses automatic click sound (e.g. explicit audio audition buttons)
	Sound       *audio.Service
	SoundEvent  audio.Event // Optional override; defaults by Variant
	OnClick     func()
}

func defaultSoundFor(v Variant) audio.Event {
	switch v {
	case VariantPrimary:
		return audio.EventPulse
	case VariantDanger:
		return audio.EventRelease
	default:
		return audio.EventPress
	}
}

// Button renders a Beautiful UI button and returns its underlying ui.Element.
// When Busy or Disabled is true, activation is blocked and no sound plays.
func Button(c *ui.Context, opts Options) ui.Element {
	p := theme.PaletteFor(c.Theme())
	ctx := c
	if opts.Key != "" {
		ctx = c.Key(opts.Key)
	}
	aria := opts.AriaLabel
	if aria == "" {
		aria = opts.Label
	}
	disabled := opts.Disabled || opts.Busy

	height, padX, radius, fontSize := theme.SettingsControlHeight, theme.Space3, theme.RadiusControl, theme.FontSecondary
	switch opts.Size {
	case SizeCompact:
		height, padX, radius, fontSize = theme.SettingsActionHeight, theme.Space2, theme.RadiusControl, theme.FontCaption
	case SizePill:
		height, padX, radius, fontSize = theme.ControlHeightPill, theme.PillPaddingX, theme.RadiusPill, theme.FontBody
	}

	b := ui.ButtonBase(ctx).Height(height).PaddingX(padX).Gap(theme.Space1 + theme.SpaceHalf).
		Radius(radius).AlignItems(ui.Center).Justify(ui.Center).
		Label(aria).Checked(opts.Selected).Disabled(disabled)
	if opts.Description != "" {
		b.Description(opts.Description)
	}
	if opts.FullWidth {
		b.FillWidth()
	} else {
		b.MaxWidthPercent(100).MinWidth(0).Shrink(0)
	}
	if opts.Tooltip != "" {
		b.Tooltip(opts.Tooltip)
	}

	var bg, hoverBg, fg, border ui.Color
	hasBorder := false
	switch opts.Variant {
	case VariantPrimary:
		bg, hoverBg, fg = p.Accent, p.AccentHover, p.OnAccent
	case VariantSecondary:
		bg, hoverBg, fg = p.Secondary, p.SecondaryHover, p.OnSecondary
	case VariantDanger:
		bg, hoverBg, fg = p.DangerTint.Over(p.Card), p.Press.Over(p.DangerTint.Over(p.Card)), p.Danger
		border, hasBorder = p.DangerBorder, true
	case VariantSoft:
		bg, hoverBg, fg = p.Field, p.Hover.Over(p.Field), p.Text
		border, hasBorder = p.LineSoft, true
		if opts.Selected {
			bg, border, fg = p.AccentTint.Over(p.Card), p.AccentBorder, p.AccentInk
		}
	case VariantGhost:
		bg, hoverBg, fg = ui.Transparent, p.Hover, p.Text
		if opts.Selected {
			bg, fg = p.Press, p.AccentInk
		}
	default: // VariantNeutral (--shadow-btn)
		bg, hoverBg, fg = p.Card, p.Hover.Over(p.Card), p.Text
		border = p.LineStrong
		if p.Dark {
			border = p.Hairline
		}
		hasBorder = true
		if opts.Selected {
			bg, border, fg = p.AccentTint.Over(p.Card), p.Accent, p.AccentInk
		}
	}

	fill := bg
	if !disabled {
		if b.Pressed() {
			switch opts.Variant {
			case VariantPrimary, VariantSecondary:
				fill = hoverBg
			case VariantGhost:
				fill = p.Press
			case VariantDanger:
				fill = p.Press.Over(bg)
			default:
				fill = p.Press.Over(p.Card)
			}
		} else if b.Hovered() {
			fill = hoverBg
		}
	}
	if opts.Selected {
		b.Background(fill)
	} else {
		b.Background(motion.ColorFade(c, b, "btn-bg", fill))
	}
	if hasBorder {
		if b.FocusVisible() && !disabled {
			b.Border(theme.BorderHairline, p.FocusRing)
		} else {
			b.Border(theme.BorderHairline, border)
		}
	}
	if (opts.Variant == VariantNeutral || opts.Variant == VariantPrimary || opts.Variant == VariantSecondary) && !disabled {
		b.Shadow(0, 1, 2, 0, p.ShadowFar)
	}
	if disabled {
		b.Opacity(0.5)
	}
	if !c.Preferences().ReduceMotion {
		pose := ui.Pose{}
		if b.Pressed() && !disabled {
			pose.Scale = theme.PressScalePill
		}
		b.AnimatePose(pose, ui.Snappy)
	}

	b.Children(func() {
		if opts.Icon != nil {
			ui.Icon(c, opts.Icon).Size(theme.IconSmall, theme.IconSmall).Shrink(0).TextColor(fg)
		}
		text := opts.Label
		if opts.Busy && text != "" {
			text += "…"
		}
		if text != "" {
			ui.Text(c, text).FontSize(fontSize).FontWeight(theme.WeightMedium).TextColor(fg).SingleLine().MinWidth(0).Ellipsis("…")
		}
	})

	if b.Clicked() && !disabled {
		if !opts.Silent {
			ev := opts.SoundEvent
			if ev == "" {
				ev = defaultSoundFor(opts.Variant)
			}
			audio.Emit(opts.Sound, ev)
		}
		if opts.OnClick != nil {
			opts.OnClick()
		}
	}
	return b
}

// IconButtonOptions configures IconButton.
type IconButtonOptions struct {
	Key        string
	Icon       *ui.SVG
	Label      string // Required accessible name
	Tooltip    string
	Size       float32 // Button box side; defaults to 28
	IconSize   float32 // Glyph side; defaults to 15
	Bordered   bool
	Selected   bool
	Disabled   bool
	Tone       ui.Color // Optional explicit icon color; zero uses p.Muted / p.AccentInk when selected
	Sound      *audio.Service
	SoundEvent audio.Event
	OnClick    func()
}

// IconButton renders a square or circular icon action button.
func IconButton(c *ui.Context, opts IconButtonOptions) ui.Element {
	p := theme.PaletteFor(c.Theme())
	ctx := c
	if opts.Key != "" {
		ctx = c.Key(opts.Key)
	}
	boxSize := opts.Size
	if boxSize <= 0 {
		boxSize = theme.ComposerActionSize
	}
	iconSize := opts.IconSize
	if iconSize <= 0 {
		iconSize = theme.IconMenu
	}
	fg := opts.Tone
	if fg.A == 0 {
		if opts.Selected {
			fg = p.AccentInk
		} else {
			fg = p.Muted
		}
	}
	tip := opts.Tooltip
	if tip == "" {
		tip = opts.Label
	}

	b := ui.ButtonBase(ctx).Size(boxSize, boxSize).Center().Shrink(0).
		Radius(theme.RadiusControl).Label(opts.Label).Tooltip(tip).
		Checked(opts.Selected).Disabled(opts.Disabled)
	bg := ui.Transparent
	if opts.Bordered {
		bg = p.Card
		btnBorder := p.LineStrong
		if p.Dark {
			btnBorder = p.Hairline
		}
		b.Border(theme.BorderHairline, btnBorder).Shadow(0, 1, 2, 0, p.ShadowFar)
	}
	if opts.Selected {
		bg = p.AccentTint.Over(p.Card)
	} else if !opts.Disabled {
		if b.Pressed() {
			bg = p.Press
		} else if b.Hovered() {
			bg = p.Hover
		}
	}
	if opts.Selected {
		b.Background(bg)
	} else {
		b.Background(motion.ColorFade(c, b, "icon-btn-bg", bg))
	}
	if opts.Disabled {
		b.Opacity(0.45)
	}
	if !c.Preferences().ReduceMotion {
		pose := ui.Pose{}
		if b.Pressed() && !opts.Disabled {
			pose.Scale = theme.PressScaleIcon
		}
		b.AnimatePose(pose, ui.Snappy)
	}
	b.Children(func() {
		if opts.Icon != nil {
			ui.Icon(c, opts.Icon).Size(iconSize, iconSize).TextColor(fg)
		}
	})
	if b.Clicked() && !opts.Disabled {
		ev := opts.SoundEvent
		if ev == "" {
			ev = audio.EventPress
		}
		audio.Emit(opts.Sound, ev)
		if opts.OnClick != nil {
			opts.OnClick()
		}
	}
	return b
}
