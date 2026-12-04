// Package list provides Beautiful UI ListRow, Disclosure and ScrollArea
// primitives with stable keys, non-color selected indicators, keyboard focus
// and empty states.
package list

import (
	"github.com/egoist/mygo/ui"
	"sable/internal/components/audio"
	"sable/internal/components/motion"
	"sable/internal/icons"
	"sable/internal/theme"
)

// StyleActionRow paints one surface for adjacent, independently focusable buttons.
// Only the controls handle input; the surrounding row must not capture clicks.
func StyleActionRow(c *ui.Context, surface ui.Element, active bool, primary ui.Element, trailing ...ui.Element) {
	p := theme.PaletteFor(c.Theme())
	hover := surface.Hovered() || primary.FocusVisible()
	pressed := primary.Pressed()
	for _, button := range trailing {
		hover = hover || button.FocusVisible()
		pressed = pressed || button.Pressed()
	}
	bg := ui.Transparent
	switch {
	case active && hover:
		bg = p.HoverStrong
	case active || pressed:
		bg = p.Press
	case hover:
		bg = p.Hover
	}
	surface.Radius(theme.RadiusInput).Background(motion.ColorFade(c, primary, "row-bg", bg))
}

// RowOptions configures ListRow.
type RowOptions struct {
	Key       string
	Title     string
	Subtitle  string
	AriaLabel string
	Tooltip   string
	Icon      *ui.SVG
	Selected  bool
	Disabled  bool
	Compact   bool
	Indent    float32
	Leading   func()
	Trailing  func()
	Sound     *audio.Service
	OnClick   func()
}

// ListRow renders an interactive or static row with stable keying, hover/press/
// focus/selected/disabled states, and single-line title truncation.
func ListRow(c *ui.Context, opts RowOptions) ui.Element {
	p := theme.PaletteFor(c.Theme())
	ctx := c
	if opts.Key != "" {
		ctx = c.Key(opts.Key)
	}
	aria := opts.AriaLabel
	if aria == "" {
		aria = opts.Title
	}
	tip := opts.Tooltip
	if tip == "" {
		tip = opts.Title
	}
	minH := theme.ControlHeightNav
	if opts.Compact {
		minH = theme.ControlHeightRow
	}

	row := ui.ButtonBase(ctx).FillWidth().MinHeight(minH).
		Padding(theme.Space1+theme.SpaceHalf, theme.Space2+theme.SpaceHalf).
		Gap(theme.Space2).Radius(theme.RadiusControl).
		AlignItems(ui.Center).Justify(ui.Start).
		Label(aria).Tooltip(tip).Checked(opts.Selected).Disabled(opts.Disabled)
	if opts.Indent > 0 {
		row.Padding(theme.Space1+theme.SpaceHalf, theme.Space2+theme.SpaceHalf, theme.Space1+theme.SpaceHalf, theme.Space2+theme.SpaceHalf+opts.Indent)
	}

	bg := ui.Transparent
	if opts.Selected {
		bg = p.AccentTint.Over(p.Bg)
	} else if !opts.Disabled {
		if row.Pressed() {
			bg = p.Press
		} else if row.Hovered() {
			bg = p.Hover
		}
	}
	if opts.Selected {
		row.Background(bg)
	} else {
		row.Background(motion.ColorFade(c, row, "row-bg", bg))
	}
	if opts.Disabled {
		row.Opacity(0.45)
	}

	row.Children(func() {
		if opts.Leading != nil {
			opts.Leading()
		} else if opts.Icon != nil {
			iconCol := p.Muted
			if opts.Selected {
				iconCol = p.AccentInk
			}
			ui.Icon(c, opts.Icon).Size(theme.IconBody, theme.IconBody).Shrink(0).TextColor(iconCol)
		}
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(theme.SpaceHalf).Children(func() {
			fg := p.Text
			weight := theme.WeightRegular
			if opts.Selected {
				fg = p.AccentInk
				weight = theme.WeightMedium
			}
			ui.Text(c, opts.Title).FontSize(theme.FontSecondary).FontWeight(weight).
				TextColor(fg).SingleLine().Ellipsis("…")
			if opts.Subtitle != "" {
				ui.Text(c, opts.Subtitle).FontSize(theme.FontCaption).TextColor(p.Muted).
					SingleLine().Ellipsis("…")
			}
		})
		if opts.Trailing != nil {
			ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(theme.Space1).Children(opts.Trailing)
		}
		if opts.Selected && opts.Trailing == nil {
			// Non-color selection indicator paired with Checked semantics.
			ui.Box(c).Width(3).Height(14).Radius(theme.RadiusPill).Shrink(0).Background(p.Accent)
		}
	})
	if row.Clicked() && !opts.Disabled {
		audio.Emit(opts.Sound, audio.EventPress)
		if opts.OnClick != nil {
			opts.OnClick()
		}
	}
	return row
}

// DisclosureOptions configures Disclosure.
type DisclosureOptions struct {
	Key       string
	Title     string
	Meta      string
	AriaLabel string
	Leading   func()
	Trailing  func()
	Disabled  bool
	Sound     *audio.Service
	OnToggle  func(expanded bool)
}

// Disclosure renders a controlled collapsible header + optional body block with
// RoleDisclosure, aria-expanded state, and rotating chevron.
func Disclosure(c *ui.Context, expanded *bool, opts DisclosureOptions, body func()) ui.Element {
	p := theme.PaletteFor(c.Theme())
	ctx := c
	if opts.Key != "" {
		ctx = c.Key(opts.Key)
	}
	aria := opts.AriaLabel
	if aria == "" {
		aria = opts.Title
	}
	wrap := ui.Column(ctx).FillWidth().Gap(theme.Space1)
	wrap.Children(func() {
		btn := ui.ButtonBase(c.Key("disc-btn")).Role(ui.RoleDisclosure).Expanded(*expanded).
			Label(aria).Disabled(opts.Disabled).FillWidth().MinWidth(0).
			MinHeight(theme.ControlHeightRow).Padding(theme.Space1, theme.Space1+theme.SpaceHalf).
			Gap(theme.Space1 + theme.SpaceHalf).Radius(theme.RadiusControl).
			AlignItems(ui.Center).Justify(ui.Start)
		bg := ui.Transparent
		if !opts.Disabled {
			if btn.Pressed() {
				bg = p.Press
			} else if btn.Hovered() {
				bg = p.Hover
			}
		}
		btn.Background(motion.ColorFade(c, btn, "disc-bg", bg))
		if opts.Disabled {
			btn.Opacity(0.5)
		}
		btn.Children(func() {
			chev := ui.Icon(c, icons.ChevronRight).Size(theme.IconXS, theme.IconXS).Shrink(0).TextColor(p.Muted)
			angle := float32(0)
			if *expanded {
				angle = 90
			}
			chev.Rotate(angle)
			if opts.Leading != nil {
				opts.Leading()
			}
			ui.Text(c, opts.Title).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).
				TextColor(p.Text).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
			if opts.Meta != "" {
				ui.Text(c, opts.Meta).FontSize(theme.FontCaption).TextColor(p.Muted).SingleLine().Shrink(0)
			}
			if opts.Trailing != nil {
				ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(theme.Space1).Children(opts.Trailing)
			}
		})
		if btn.Clicked() && !opts.Disabled {
			*expanded = !*expanded
			if *expanded {
				audio.Emit(opts.Sound, audio.EventPress)
			} else {
				audio.Emit(opts.Sound, audio.EventRelease)
			}
			if opts.OnToggle != nil {
				opts.OnToggle(*expanded)
			}
		}
		if *expanded && body != nil {
			ui.Column(c.Key("disc-body")).FillWidth().Padding(0, 0, 0, theme.Space4).Gap(theme.Space1).Children(body)
		}
	})
	return wrap
}

// ScrollOptions configures ScrollArea.
type ScrollOptions struct {
	Key        string
	Label      string
	MaxHeight  float32
	Empty      bool
	EmptyTitle string
	EmptyHint  string
	EmptyIcon  *ui.SVG
}

// ScrollArea renders a bounded scrollable container or an honest empty state.
func ScrollArea(c *ui.Context, state *ui.ScrollState, opts ScrollOptions, content func()) ui.Element {
	p := theme.PaletteFor(c.Theme())
	ctx := c
	if opts.Key != "" {
		ctx = c.Key(opts.Key)
	}
	if opts.Empty {
		box := ui.Column(ctx).FillWidth().Padding(theme.Space5).Gap(theme.Space1).
			AlignItems(ui.Center).Justify(ui.Center)
		if opts.Label != "" {
			box.Label(opts.Label)
		}
		box.Children(func() {
			if opts.EmptyIcon != nil {
				ui.Icon(c, opts.EmptyIcon).Size(theme.IconNav+theme.Space2, theme.IconNav+theme.Space2).TextColor(p.Muted)
			}
			if opts.EmptyTitle != "" {
				ui.Text(c, opts.EmptyTitle).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).TextColor(p.Text)
			}
			if opts.EmptyHint != "" {
				ui.Text(c, opts.EmptyHint).FontSize(theme.FontCaption).TextColor(p.Muted).Wrap()
			}
		})
		return box
	}
	sc := ui.Scroll(ctx).Scrollbars(false).FillWidth().MinHeight(0)
	if state != nil {
		sc.TrackScroll(state)
	}
	if opts.Label != "" {
		sc.Label(opts.Label)
	}
	if opts.MaxHeight > 0 {
		sc.MaxHeight(opts.MaxHeight)
	}
	if content != nil {
		sc.Children(content)
	}
	return sc
}
