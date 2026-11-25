package chat

import (
	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/components"
	"mygo-pilot/internal/icons"
	"mygo-pilot/internal/theme"
)

// The add menu opens above its trigger. The detail menu overrides only the
// attachment and origin, not the shared surface or its entrance.
func (ch *Chat) composerAddMenuSurface(c *ui.Context, panel, button ui.Element, offset float32) {
	components.StylePopoverPanel(c, panel, offset).AttachTo(button, ui.AnchorTopStart, ui.AnchorBottomStart).
		Margin(0, 0, theme.Space2, 0).Label("添加菜单").Role(ui.RoleMenu).
		Width(theme.ComposerAddMenuWidth).Padding(theme.MenuPadding).Gap(theme.SpaceHalf).TransformOrigin(0, 1)
}

// States: default left-aligned ink; hover neutral fill; press fill + scale;
// native keyboard focus ring; disabled inert. These actions have no selected
// state. Pointer-open does not paint a synthetic selected first row.
func (ch *Chat) composerAddMenuRow(c *ui.Context, label, title string, icon *ui.SVG, disabled bool) ui.Element {
	row := ui.ButtonBase(c.Key("add-" + label)).Label(label).Role(ui.RoleMenuItem).
		FillWidth().Height(theme.MenuRowHeight).PaddingX(theme.Space2).Gap(theme.Space1).
		Radius(theme.RadiusSmall).AlignItems(ui.Center).Justify(ui.Start).Disabled(disabled)
	bg := ui.Transparent
	if !disabled && row.Hovered() {
		bg = ch.pal.Hover
	}
	if !disabled && row.Pressed() {
		bg = ch.pal.Press
	}
	row.Background(components.ColorFade(c, row, "menu-hover", bg))
	if !c.Preferences().ReduceMotion {
		pose := ui.Pose{}
		if !disabled && row.Pressed() {
			pose.Scale = theme.PressScalePill
		}
		row.AnimatePose(pose, ui.Snappy)
	}
	row.Children(func() {
		// DS gives the 16-DIP icon one DIP on each side.
		ui.Box(c).Width(theme.IconBody + theme.SpaceHalf).Height(theme.IconBody).Center().Shrink(0).Children(func() {
			ui.Icon(c, icon).Label("菜单图标 "+label).Size(theme.IconBody, theme.IconBody).TextColor(ch.pal.Text)
		})
		ui.Text(c, title).FontSize(theme.FontSecondary).
			FontWeight(theme.WeightRegular).FixedLineHeight(theme.MenuLineHeight).
			TextColor(ch.pal.Text).SingleLine().Ellipsis("…").MinWidth(0).Grow(1)
	})
	return row
}

// Shared monochrome icons; identical shapes in attachment chips and menus.
var (
	iconComposerFile    = icons.Paperclip
	iconComposerImage   = icons.Image
	iconComposerMention = icons.Mention
	iconComposerPaste   = icons.Paste
)
