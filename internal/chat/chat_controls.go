package chat

import (
	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/components"
	"mygo-pilot/internal/icons"
	"mygo-pilot/internal/theme"
)

var (
	iconChatResend    = icons.Refresh
	iconChatArrow     = icons.ArrowRight
	iconChatDirectory = icons.Sidebar
	iconChatChanges   = icons.Branch
	iconChatMore      = icons.Dots
	iconChatPlus      = icons.Plus
	iconChatClose     = icons.Close
	iconChatCheck     = icons.Check
)

// Shared native chat action: default Card/hairline, hover Hover, press Press
// plus scale, selected Press + Checked, focus native ring, disabled inert.
// Tooltips and accessible names remain available for icon-only controls.
func (ch *Chat) iconAction(c *ui.Context, key, label string, icon *ui.SVG, selected, disabled bool, confirmation ...bool) ui.Element {
	return ch.iconActionOn(c, key, label, icon, selected, disabled, ch.pal.Card, confirmation...)
}

// iconActionOn keeps the animation's resting color in sync with its surface.
func (ch *Chat) iconActionOn(c *ui.Context, key, label string, icon *ui.SVG, selected, disabled bool, surface ui.Color, confirmation ...bool) ui.Element {
	return iconActionWithPalette(c, ch.pal, key, label, icon, selected, disabled, surface, confirmation...)
}

// iconActionWithPalette also supports panels rendered independently of Chat.
func iconActionWithPalette(c *ui.Context, p theme.Palette, key, label string, icon *ui.SVG, selected, disabled bool, surface ui.Color, confirmation ...bool) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Size(theme.ControlHeightPill, theme.ControlHeightPill).Shrink(0).
		Radius(theme.RadiusComposer).Border(theme.BorderHairline, p.Hairline).Label(label).Tooltip(label).Checked(selected).Disabled(disabled).Center()
	bg := surface
	if !disabled && b.Hovered() {
		bg = p.Hover.Over(surface)
	}
	if selected || (!disabled && b.Pressed()) {
		bg = p.Press.Over(surface)
	}
	b.Background(components.ColorFade(c, b, "bg", bg))
	if !c.Preferences().ReduceMotion {
		pose := ui.Pose{}
		if !disabled && b.Pressed() {
			pose.Scale = theme.PressScalePill
		}
		b.AnimatePose(pose, ui.Snappy)
	}
	fg := p.Text
	if disabled {
		fg = p.Muted
	}
	b.Children(func() {
		if len(confirmation) > 0 && confirmation[0] {
			glyph := ui.Icon(c.Key("confirmation"), icon).Size(theme.IconBody, theme.IconBody).TextColor(p.Success)
			components.IconEntrance(c, glyph)
		} else {
			ui.Icon(c.Key("default"), icon).Size(theme.IconBody, theme.IconBody).TextColor(fg)
		}
	})
	return b
}

// compactAction is a reusable secondary action for dense chat toolbars.
// Default Card/hairline, hover ColorFade, press Press+scale, native focus,
// disabled inert; it has no selected state.
func (ch *Chat) compactAction(c *ui.Context, key, label, text string, disabled bool) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Label(label).MinHeight(theme.ControlHeightRow).
		PaddingX(theme.Space3).Shrink(0).Radius(theme.RadiusInput).
		Border(theme.BorderHairline, ch.pal.Hairline).Center().Disabled(disabled)
	bg := ch.pal.Card
	if !disabled && b.Hovered() {
		bg = ch.pal.Hover
	}
	if !disabled && b.Pressed() {
		bg = ch.pal.Press
	}
	b.Background(components.ColorFade(c, b, "bg", bg))
	if !c.Preferences().ReduceMotion {
		pose := ui.Pose{}
		if !disabled && b.Pressed() {
			pose.Scale = theme.PressScalePill
		}
		b.AnimatePose(pose, ui.Snappy)
	}
	fg := ch.pal.Text
	if disabled {
		fg = ch.pal.Muted
	}
	b.Children(func() {
		ui.Text(c, text).FontSize(theme.FontSecondary).TextColor(fg).SingleLine()
	})
	return b
}

// textAction renders the same compact control across independent chat panels.
// States: default, hover, pressed, keyboard focus, selected, disabled; primary
// uses the accent surface while list rows expand to their available width.
func textAction(c *ui.Context, p theme.Palette, label, title string, selected, disabled, primary, fill bool) ui.Element {
	b := ui.ButtonBase(c).Label(label).MinHeight(theme.ControlHeightRow).
		PaddingX(theme.Space3).Radius(theme.RadiusInput).AlignItems(ui.Center).
		Border(theme.BorderHairline, p.Hairline).Disabled(disabled)
	if fill {
		b.FillWidth().Justify(ui.Start)
	} else {
		b.Shrink(0).Justify(ui.Center)
	}
	bg, fg := p.Card, p.Text
	if primary {
		bg, fg = p.Accent, p.OnAccent
	} else if selected {
		bg = p.Press
	}
	if !disabled && b.Hovered() {
		if primary {
			bg = p.AccentHover
		} else {
			bg = p.Hover
		}
	}
	if !disabled && b.Pressed() {
		if primary {
			bg = p.AccentHover
		} else {
			bg = p.Press
		}
	}
	if disabled {
		fg = p.Muted
		if primary {
			bg = p.Hover
		}
	}
	b.Background(components.ColorFade(c, b, "text-bg", bg))
	if !c.Preferences().ReduceMotion {
		pose := ui.Pose{}
		if !disabled && b.Pressed() {
			pose.Scale = theme.PressScalePill
		}
		b.AnimatePose(pose, ui.Snappy)
	}
	b.Children(func() {
		text := ui.Text(c, title).FontSize(theme.FontSecondary).TextColor(fg).MinWidth(0).SingleLine().Ellipsis("…").Tooltip(title)
		if selected {
			text.FontWeight(theme.WeightLabel)
		}
	})
	return b
}
