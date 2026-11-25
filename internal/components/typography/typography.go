// Package typography provides theme-bound Text, Icon, Badge, Chip, StatusTag,
// Kbd, AvatarStack and SectionHeader primitives aligned with Beautiful UI
// (https://beautiful-ui-five.vercel.app/). Faint is strictly prohibited as body
// text; readable tones always meet WCAG AA.
package typography

import (
	"fmt"
	"math"

	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/components/audio"
	"mygo-pilot/internal/components/motion"
	"mygo-pilot/internal/icons"
	"mygo-pilot/internal/theme"
)

// Role selects a typography scale step from internal/theme.
type Role int

const (
	RoleBody Role = iota
	RoleSecondary
	RoleCaption
	RoleTitle
	RoleSection
	RoleDisplay
	RoleHeading
	RoleMono
)

// Tone selects a readable semantic foreground color.
type Tone int

const (
	ToneDefault Tone = iota
	ToneMuted
	ToneAccent
	ToneSecondary
	ToneSuccess
	ToneWarning
	ToneDanger
	ToneOnAccent
	ToneOnSecondary
)

// Ink resolves a WCAG-AA readable ink color for tone.
func Ink(p theme.Palette, tone Tone) ui.Color {
	switch tone {
	case ToneMuted:
		return p.Muted
	case ToneAccent:
		return p.AccentInk
	case ToneSecondary:
		return p.SecondaryInk
	case ToneSuccess:
		return p.Success
	case ToneWarning:
		return p.Warning
	case ToneDanger:
		return p.Danger
	case ToneOnAccent:
		return p.OnAccent
	case ToneOnSecondary:
		return p.OnSecondary
	default:
		return p.Text
	}
}

// Text renders a styled text element bound to theme typography tokens.
func Text(c *ui.Context, value string, role Role, tone Tone) ui.Element {
	p := theme.PaletteFor(c.Theme())
	el := ui.Text(c, value).TextColor(Ink(p, tone))
	switch role {
	case RoleCaption:
		el.FontSize(theme.FontCaption).FontWeight(theme.WeightRegular)
	case RoleSecondary:
		el.FontSize(theme.FontSecondary).FontWeight(theme.WeightRegular)
	case RoleTitle:
		el.FontSize(theme.FontTitle).FontWeight(theme.WeightLabel)
	case RoleSection:
		el.FontSize(theme.FontSection).FontWeight(theme.WeightLabel)
	case RoleDisplay:
		el.FontSize(theme.FontDisplay).FontWeight(theme.WeightBold).LetterSpacing(-0.4)
	case RoleHeading:
		el.FontSize(theme.FontHeading).FontWeight(theme.WeightBold).LetterSpacing(-0.6)
	case RoleMono:
		el.FontSize(theme.FontCaption).FontWeight(theme.WeightRegular).Font("monospace")
	default:
		el.FontSize(theme.FontBody).FontWeight(theme.WeightRegular)
	}
	return el
}

// Icon renders a monochrome SVG glyph tinted with a semantic tone.
func Icon(c *ui.Context, svg *ui.SVG, size float32, tone Tone) ui.Element {
	p := theme.PaletteFor(c.Theme())
	if size <= 0 {
		size = theme.IconBody
	}
	return ui.Icon(c, svg).Size(size, size).Shrink(0).TextColor(Ink(p, tone))
}

// BadgeVariant selects the semantic pill style for Badge, Chip, and StatusTag.
type BadgeVariant int

const (
	BadgeNeutral BadgeVariant = iota
	BadgeAccent
	BadgeSecondary
	BadgeSuccess
	BadgeWarning
	BadgeDanger
)

func badgeColors(p theme.Palette, v BadgeVariant) (bg, fg, border ui.Color) {
	switch v {
	case BadgeAccent:
		return p.AccentTint.Over(p.Card), p.AccentInk, p.AccentBorder
	case BadgeSecondary:
		return p.SecondaryTint.Over(p.Card), p.SecondaryInk, p.SecondaryBorder
	case BadgeSuccess:
		return p.SuccessTint.Over(p.Card), p.Success, p.SuccessBorder
	case BadgeWarning:
		return p.WarningTint.Over(p.Card), p.Warning, p.WarningBorder
	case BadgeDanger:
		return p.DangerTint.Over(p.Card), p.Danger, p.DangerBorder
	default:
		return p.Field, p.Muted, p.Hairline
	}
}

func badgeDotColor(p theme.Palette, v BadgeVariant) ui.Color {
	switch v {
	case BadgeAccent:
		return p.PrimarySource
	case BadgeSecondary:
		return p.SecondarySource
	case BadgeSuccess:
		return p.DiffAddBar
	case BadgeWarning:
		return p.Warning
	case BadgeDanger:
		return p.DiffDelBar
	default:
		return p.Muted
	}
}

// BadgeOptions configures a compact non-interactive status or count badge.
type BadgeOptions struct {
	Key     string
	Text    string
	Variant BadgeVariant
	Icon    *ui.SVG
	Tooltip string
	Pill    bool // true = RadiusPill, false = RadiusChip
}

// Badge renders a compact status/count tag with single-line ellipsis and full
// tooltip/accessible label for long text.
func Badge(c *ui.Context, opts BadgeOptions) ui.Element {
	p := theme.PaletteFor(c.Theme())
	bg, fg, border := badgeColors(p, opts.Variant)
	ctx := c
	if opts.Key != "" {
		ctx = c.Key(opts.Key)
	}
	radius := theme.RadiusChip
	if opts.Pill {
		radius = theme.RadiusPill
	}
	tip := opts.Tooltip
	if tip == "" {
		tip = opts.Text
	}
	row := ui.Row(ctx).AlignItems(ui.Center).Gap(theme.Space1).Shrink(0).
		Padding(theme.SpaceHalf, theme.Space2).Radius(radius).
		Background(bg).Border(theme.BorderHairline, border).Tooltip(tip).Label(opts.Text)
	row.Children(func() {
		if opts.Icon != nil {
			ui.Icon(c, opts.Icon).Size(theme.IconXS, theme.IconXS).Shrink(0).TextColor(fg)
		}
		ui.Text(c, opts.Text).FontSize(theme.FontCaption).FontWeight(theme.WeightMedium).
			TextColor(fg).SingleLine().Ellipsis("…").MinWidth(0)
	})
	return row
}

// StatusTagOptions configures StatusTag (matching Beautiful UI's .filter-status-* and .records-tag).
type StatusTagOptions struct {
	Key     string
	Label   string
	Variant BadgeVariant
	Pulse   bool // Animates the leading status dot with .records-pulse (respecting ReduceMotion)
	Tooltip string
}

// StatusTag renders Beautiful UI's tinted status pill/tag (24 DIP height, 8 DIP
// RadiusControl, tinted surface & 32% border, 7 DIP leading status dot + 12px medium text).
func StatusTag(c *ui.Context, opts StatusTagOptions) ui.Element {
	p := theme.PaletteFor(c.Theme())
	bg, fg, border := badgeColors(p, opts.Variant)
	dotCol := badgeDotColor(p, opts.Variant)
	ctx := c
	if opts.Key != "" {
		ctx = c.Key(opts.Key)
	}
	tip := opts.Tooltip
	if tip == "" {
		tip = opts.Label
	}
	reduced := c.Preferences().ReduceMotion
	row := ui.Row(ctx).Height(theme.ControlHeightSegmented).PaddingX(theme.Space2).
		Gap(theme.Space1 + theme.SpaceHalf).AlignItems(ui.Center).Shrink(0).
		Radius(theme.RadiusControl).Background(bg).Border(theme.BorderHairline, border).
		Tooltip(tip).Label(opts.Label)
	row.Children(func() {
		const dotSize = float32(7)
		ui.Box(c).Size(dotSize, dotSize).Shrink(0).Draw(func(painter *ui.Painter, r ui.Rect) {
			alpha := float32(1)
			scale := float32(1)
			if opts.Pulse && !reduced {
				// Matches @keyframes records-pulse (1.1s ease-in-out infinite: opacity 0.35..1, scale 0.8..1)
				phase := float64(painter.Now().UnixMilli()%1100) / 1100.0
				wave := float32(0.5 + 0.5*math.Sin(phase*2*math.Pi))
				alpha = 0.38 + 0.62*wave
				scale = 0.82 + 0.18*wave
				painter.AnimationFrameRate(30)
			}
			d := dotSize * scale
			cx, cy := r.X+r.W/2, r.Y+r.H/2
			painter.Fill(ui.Rect{X: cx - d/2, Y: cy - d/2, W: d, H: d}, dotCol.Alpha(alpha), d/2)
		})
		ui.Text(c, opts.Label).FontSize(theme.FontCaption).FontWeight(theme.WeightMedium).
			TextColor(fg).SingleLine().Ellipsis("…").MinWidth(0)
	})
	return row
}

// Kbd renders one or more tactile keyboard shortcut keycaps (e.g. "⌘K", "ESC", "↵")
// styled after Beautiful UI's search/command keycaps.
func Kbd(c *ui.Context, keys ...string) ui.Element {
	p := theme.PaletteFor(c.Theme())
	row := ui.Row(c).AlignItems(ui.Center).Gap(theme.SpaceHalf).Shrink(0)
	row.Children(func() {
		for _, k := range keys {
			if k == "" {
				continue
			}
			ui.Box(c).Height(theme.IdentityBadgeHeight).MinWidth(theme.IdentityBadgeHeight).
				PaddingX(theme.Space1 + 1).Center().Shrink(0).
				Radius(theme.RadiusChip - 1).Background(p.Inset).
				Border(theme.BorderHairline, p.LineStrong).
				Shadow(0, 1, 0, 0, p.ShadowFar).Children(func() {
				ui.Text(c, k).FontSize(theme.SidebarChipFont).FontWeight(theme.WeightMedium).
					Font("monospace").TextColor(p.Muted).SingleLine()
			})
		}
	})
	return row
}

// AvatarItem describes a single badge in AvatarStack (.source-avatar).
type AvatarItem struct {
	Label   string // 1-2 character monogram or short source name
	Variant BadgeVariant
}

// AvatarStackOptions configures AvatarStack (matching Beautiful UI's overlapping
// source-avatar cluster + "10 sources" caption in Streaming Text / Thinking).
type AvatarStackOptions struct {
	Key     string
	Items   []AvatarItem
	Summary string // Optional trailing caption e.g. "10 sources"
	Sound   *audio.Service
	OnClick func()
}

// AvatarStack renders an overlapping cluster of rounded-square source/member
// badges with a 1.5 DIP surface cutout ring and optional summary caption.
func AvatarStack(c *ui.Context, opts AvatarStackOptions) ui.Element {
	p := theme.PaletteFor(c.Theme())
	ctx := c
	if opts.Key != "" {
		ctx = c.Key(opts.Key)
	}
	const badgeSize = float32(18)
	const stepX = float32(13)
	n := len(opts.Items)
	clusterW := float32(0)
	if n > 0 {
		clusterW = badgeSize + float32(n-1)*stepX
	}

	content := func() {
		if n > 0 {
			ui.Box(c).Size(clusterW, badgeSize).Shrink(0).Children(func() {
				for i, item := range opts.Items {
					i, item := i, item
					bg, fg, _ := badgeColors(p, item.Variant)
					glyph := item.Label
					if r := []rune(glyph); len(r) > 1 {
						glyph = string(r[:1])
					}
					ui.Box(c.Key(fmt.Sprintf("av-%d", i))).
						Absolute().Left(float32(i)*stepX).Top(0).
						Size(badgeSize, badgeSize).Center().
						Radius(theme.RadiusChip - 1).Background(bg).
						Border(1.5, p.Card).Children(func() {
						ui.Text(c, glyph).FontSize(theme.SidebarRoleFont).FontWeight(theme.WeightBold).
							TextColor(fg).SingleLine()
					})
				}
			})
		}
		if opts.Summary != "" {
			ui.Text(c, opts.Summary).FontSize(theme.FontCaption).FontWeight(theme.WeightMedium).
				TextColor(p.Muted).SingleLine()
		}
	}

	if opts.OnClick != nil {
		lbl := opts.Summary
		if lbl == "" {
			lbl = "查看来源"
		}
		btn := ui.ButtonBase(ctx).Height(theme.SettingsActionHeight - 2).
			Padding(theme.SpaceHalf, theme.Space2).Gap(theme.Space1 + theme.SpaceHalf).
			Radius(theme.RadiusControl).AlignItems(ui.Center).Shrink(0).Label(lbl)
		bg := ui.Transparent
		if btn.Pressed() {
			bg = p.Press
		} else if btn.Hovered() {
			bg = p.Hover
		}
		btn.Background(motion.ColorFade(c, btn, "av-stack-bg", bg))
		btn.Children(content)
		if btn.Clicked() {
			audio.Emit(opts.Sound, audio.EventPress)
			opts.OnClick()
		}
		return btn
	}

	row := ui.Row(ctx).AlignItems(ui.Center).Gap(theme.Space1 + theme.SpaceHalf).Shrink(0)
	row.Children(content)
	return row
}

// SectionHeader renders Beautiful UI's signature numbered section header:
// monospace tabular index ("01", "02") + 13px semibold title + 12.5px muted description.
func SectionHeader(c *ui.Context, index, title, subtitle string) ui.Element {
	p := theme.PaletteFor(c.Theme())
	row := ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(theme.Space2)
	row.Children(func() {
		if index != "" {
			ui.Text(c, index).FontSize(theme.SidebarChipFont).FontWeight(theme.WeightMedium).
				Font("monospace").TextColor(p.Muted).SingleLine().Shrink(0)
		}
		ui.Text(c, title).FontSize(theme.FontSecondary).FontWeight(theme.WeightLabel).
			TextColor(p.Text).SingleLine().Shrink(0)
		if subtitle != "" {
			ui.Text(c, subtitle).FontSize(theme.FontCaption).TextColor(p.Muted).
				SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
		}
	})
	return row
}

// EntityChipOptions configures EntityChip (matching Beautiful UI Module 5623
// EntityChip: rounded-full bg-field py-px pl-[3px] pr-1.5 shadow-hairline with
// a 16x16 colored monogram circle + 12px font-medium text-ink).
type EntityChipOptions struct {
	Key      string
	Name     string
	Monogram string
	Variant  BadgeVariant
}

// EntityChip renders Beautiful UI's inline entity mention pill with a 16x16
// circular monogram badge and 12px medium name.
func EntityChip(c *ui.Context, opts EntityChipOptions) ui.Element {
	p := theme.PaletteFor(c.Theme())
	ctx := c
	if opts.Key != "" {
		ctx = c.Key(opts.Key)
	}
	variant := opts.Variant
	if variant == BadgeNeutral {
		variant = BadgeSecondary
	}
	dotBg, dotFg, _ := badgeColors(p, variant)
	mono := opts.Monogram
	if mono == "" && opts.Name != "" {
		if r := []rune(opts.Name); len(r) > 0 {
			mono = string(r[:1])
		}
	}
	pill := ui.Row(ctx).Height(22).Padding(2, theme.Space2, 2, 3).
		Gap(theme.Space1).Radius(theme.RadiusPill).AlignItems(ui.Center).Shrink(0).
		Background(p.Field).Border(theme.BorderHairline, p.Hairline).Label(opts.Name)
	pill.Children(func() {
		ui.Box(c).Size(theme.IconBody, theme.IconBody).Radius(theme.RadiusPill).Center().Shrink(0).
			Background(dotBg).Children(func() {
			ui.Text(c, mono).FontSize(theme.SidebarRoleFont).FontWeight(theme.WeightBold).
				TextColor(dotFg).SingleLine()
		})
		ui.Text(c, opts.Name).FontSize(theme.FontCaption).FontWeight(theme.WeightMedium).
			TextColor(p.Text).SingleLine().Ellipsis("…")
	})
	return pill
}

// ValuePill renders Beautiful UI's inline semantic metric/value capsule
// (Module 5623 ValuePill: rounded-full px-1.5 text-[12px] font-medium with 28%
// semantic ring border, e.g. "7 days", "+23%", "5.2:1").
func ValuePill(c *ui.Context, text string, variant BadgeVariant) ui.Element {
	p := theme.PaletteFor(c.Theme())
	bg, fg, border := badgeColors(p, variant)
	return ui.Row(c).Height(20).PaddingX(theme.Space1 + 2).Radius(theme.RadiusPill).
		AlignItems(ui.Center).Shrink(0).Background(bg).Border(theme.BorderHairline, border).
		Label(text).Children(func() {
		ui.Text(c, text).FontSize(theme.FontCaption).FontWeight(theme.WeightMedium).
			TextColor(fg).SingleLine()
	})
}

// ChipOptions configures an interactive or removable chip.
type ChipOptions struct {
	Key       string
	Label     string
	Count     string
	Variant   BadgeVariant
	Icon      *ui.SVG
	Selected  bool
	Disabled  bool
	Removable bool
	Sound     *audio.Service
	OnClick   func()
	OnRemove  func()
}

// Chip renders a compact interactive pill/chip supporting hover, press, focus,
// selected, disabled, and optional remove action.
func Chip(c *ui.Context, opts ChipOptions) ui.Element {
	p := theme.PaletteFor(c.Theme())
	bg, fg, border := badgeColors(p, opts.Variant)
	if opts.Selected {
		bg = p.AccentTint.Over(p.Card)
		fg = p.AccentInk
		border = p.Accent
	}
	ctx := c
	if opts.Key != "" {
		ctx = c.Key(opts.Key)
	}
	if opts.OnClick == nil && !opts.Removable {
		return Badge(c, BadgeOptions{Key: opts.Key, Text: opts.Label, Variant: opts.Variant, Icon: opts.Icon, Pill: true})
	}
	row := ui.Row(ctx).AlignItems(ui.Center).Gap(theme.Space1).Radius(theme.RadiusPill).
		Background(bg).Border(theme.BorderHairline, border).Padding(theme.SpaceHalf, theme.Space2)
	if opts.Disabled {
		row.Opacity(0.5)
	}
	row.Children(func() {
		if opts.OnClick != nil {
			btn := ui.ButtonBase(c.Key("chip-act")).AlignItems(ui.Center).Gap(theme.Space1).
				Label(opts.Label).Tooltip(opts.Label).Checked(opts.Selected).Disabled(opts.Disabled).
				Radius(theme.RadiusPill).Padding(0, theme.SpaceHalf)
			hoverBg := ui.Transparent
			if btn.Hovered() && !opts.Disabled {
				hoverBg = p.Hover
			}
			if btn.Pressed() && !opts.Disabled {
				hoverBg = p.Press
			}
			btn.Background(motion.ColorFade(c, btn, "chip-bg", hoverBg))
			btn.Children(func() {
				if opts.Icon != nil {
					ui.Icon(c, opts.Icon).Size(theme.IconXS, theme.IconXS).Shrink(0).TextColor(fg)
				}
				ui.Text(c, opts.Label).FontSize(theme.FontCaption).FontWeight(theme.WeightMedium).
					TextColor(fg).SingleLine().Ellipsis("…").MinWidth(0)
				if opts.Count != "" {
					ui.Text(c, opts.Count).FontSize(theme.FontCaption).TextColor(p.Muted).SingleLine()
				}
			})
			if btn.Clicked() && !opts.Disabled {
				audio.Emit(opts.Sound, audio.EventTick)
				opts.OnClick()
			}
		} else {
			if opts.Icon != nil {
				ui.Icon(c, opts.Icon).Size(theme.IconXS, theme.IconXS).Shrink(0).TextColor(fg)
			}
			ui.Text(c, opts.Label).FontSize(theme.FontCaption).FontWeight(theme.WeightMedium).
				TextColor(fg).SingleLine().Ellipsis("…").MinWidth(0)
			if opts.Count != "" {
				ui.Text(c, opts.Count).FontSize(theme.FontCaption).TextColor(p.Muted).SingleLine()
			}
		}
		if opts.Removable {
			rm := ui.ButtonBase(c.Key("chip-rm")).Size(theme.IconBody, theme.IconBody).Center().
				Radius(theme.RadiusPill).Label("移除 " + opts.Label).Disabled(opts.Disabled)
			if rm.Hovered() && !opts.Disabled {
				rm.Background(p.Hover)
			}
			rm.Children(func() {
				ui.Icon(c, icons.Close).Size(theme.IconXS, theme.IconXS).TextColor(fg)
			})
			if rm.Clicked() && !opts.Disabled && opts.OnRemove != nil {
				audio.Emit(opts.Sound, audio.EventRelease)
				opts.OnRemove()
			}
		}
	})
	return row
}
