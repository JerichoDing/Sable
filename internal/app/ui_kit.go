package app

import (
	"github.com/egoist/mygo/ui"

	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/theme"
)

// UI kit：共享基础控件（internal/theme 是全部 token 的唯一出处）。
// 视觉与交互统一对齐 Beautiful UI 原生组件体系，基础能力委托至 internal/components。

// During IME composition, Escape belongs to the focused editor, before the
// enclosing form/drawer's OverlayShortcut.
func protectIMEEscape(el ui.Element) {
	components.ProtectIMEEscape(el)
}

// popoverSurface styles the native owner's panel without replacing its anchor.
func popoverSurface(c *ui.Context, panel ui.Element) ui.Element {
	return components.StylePopoverPanel(c, panel)
}

func (a *App) menuItem(c *ui.Context, key string, icon *ui.SVG, label string) ui.Element {
	return components.MenuItem(c, components.MenuItemOptions{
		Key: key, Icon: icon, Label: label, Sound: a.clickAudioService(),
	})
}

func edgeShown(c *ui.Context, el ui.Element, under bool) float32 {
	return components.EdgeShown(c, el, under)
}

// equalizerBars delegates to Beautiful UI's foundation EqualizerBars indicator.
func equalizerBars(c *ui.Context, active bool, color ui.Color) {
	components.EqualizerBars(c, active, color)
}

// namedCheckbox keeps one row even with long user-provided names.
func (a *App) namedCheckbox(c *ui.Context, checked *bool, label string) ui.Element {
	return components.Checkbox(c, checked, components.CheckboxOptions{
		Label: label, Sound: a.clickAudioService(),
	}).MinWidth(0).Shrink(1)
}

// iconButton is a borderless button showing an icon, which a soft circle
// marks under the pointer and which gives a little as it is pressed.
func (a *App) iconButton(c *ui.Context, icon *ui.SVG, size float32, color ui.Color, label string) ui.Element {
	b := a.roundButton(c, size, color, label)
	b.Children(func() { ui.Icon(c, icon).Size(size, size).Shrink(0) })
	return b
}

// rowIconButton leaves the fill to its containing action row.
func (a *App) rowIconButton(c *ui.Context, icon *ui.SVG, size, width float32, label string) ui.Element {
	b := ui.ButtonBase(c).Width(width).MinHeight(width).AlignSelf(ui.Stretch).Shrink(0).
		Radius(theme.RadiusInput).Center().Label(label).Tooltip(label)
	b.Children(func() { ui.Icon(c, icon).Size(size, size).TextColor(a.pal.Muted) })
	if b.Clicked() {
		components.EmitAudio(a.clickAudioService(), components.EventPress)
	}
	return b
}

// roundButton is the button of iconButton, without its icon.
func (a *App) roundButton(c *ui.Context, size float32, color ui.Color, label string) ui.Element {
	b := ui.ButtonBase(c).Size(size+theme.IconButtonPad, size+theme.IconButtonPad).Center().Radius(theme.RadiusControl).Label(label).Tooltip(label).TextColor(color)
	bg := ui.Transparent
	if b.Pressed() {
		bg = a.pal.Press
	} else if b.Hovered() {
		bg = a.pal.Hover
	}
	b.Background(components.ColorFade(c, b, "bg", bg))
	if b.Clicked() {
		components.EmitAudio(a.clickAudioService(), components.EventPress)
	}
	return b
}

// pillButton is a rounded capsule button with an optional icon and label.
func (a *App) pillButton(c *ui.Context, icon *ui.SVG, label string, bg, fg ui.Color) ui.Element {
	b := ui.ButtonBase(c).Height(theme.ControlHeightPill).PaddingX(theme.PillPaddingX).Gap(theme.Space2).Radius(theme.RadiusControl).AlignItems(ui.Center).Label(label).TextColor(fg)
	fill := bg
	pal := theme.PaletteFor(c.Theme())
	if b.Hovered() {
		switch {
		case bg == pal.Accent && fg == pal.OnAccent:
			fill = pal.AccentHover
		case bg == pal.Secondary && fg == pal.OnSecondary:
			fill = pal.SecondaryHover
		default:
			fill = pal.Hover.Over(bg)
		}
	}
	b.Background(components.ColorFade(c, b, "bg", fill))
	b.Children(func() {
		if icon != nil {
			ui.Icon(c, icon).Size(theme.IconSmall, theme.IconSmall)
		}
		ui.Text(c, label).FontSize(theme.FontBody).FontWeight(theme.WeightLabel).SingleLine()
	})
	if b.Clicked() {
		ev := components.EventPress
		if bg == pal.Accent {
			ev = components.EventPulse
		}
		components.EmitAudio(a.clickAudioService(), ev)
	}
	return b
}

// segmented delegates to Beautiful UI's foundation Segmented control.
func segmented(c *ui.Context, selected *int, labels ...string) bool {
	height := theme.ControlHeightPill
	if c.Preferences().Pointer == ui.PointerCoarse {
		height = theme.TouchTargetMin
	}
	return components.Segmented(c, selected, components.SegmentedOptions{
		Labels: labels, Height: height,
	})
}

const pagePad = 40

func pageTitleSize(c *ui.Context) float32 {
	w, _ := c.Size()
	if w <= theme.SettingsNarrowBreakpoint {
		return theme.FontDisplay
	}
	return theme.FontPageTitle
}

func (a *App) pageHeading(c *ui.Context, title, sub string) {
	ui.Column(c).FillWidth().Shrink(0).Gap(theme.Space2).Margin(0, 0, theme.Space4, 0).Children(func() {
		ui.Column(c).FillWidth().Gap(theme.Space1).Children(func() {
			if sub != "" {
				ui.Text(c, sub).FontSize(theme.FontCaption).FontWeight(theme.WeightMedium).TextColor(a.pal.Muted).LetterSpacing(0.3)
			}
			ui.Text(c, title).FontSize(pageTitleSize(c)).FontWeight(theme.WeightBold).TextColor(a.pal.Text).LetterSpacing(-0.5)
		})
		components.DashedDivider(c, false)
	})
}

func (a *App) pageSection(c *ui.Context, title string) {
	ui.Text(c, title).FontSize(theme.FontSection).FontWeight(theme.WeightLabel).TextColor(a.pal.Text).LetterSpacing(-0.2).Margin(theme.Space6, 0, theme.Space3, 0)
}

func identityBadge(c *ui.Context, key string, icon *ui.SVG, text string, fg ui.Color) ui.Element {
	return ui.Row(c).Label(key).Height(theme.IdentityBadgeHeight).Shrink(0).
		AlignItems(ui.Center).Gap(theme.SpaceHalf).TextColor(fg).Children(func() {
		ui.Icon(c, icon).Size(theme.IconSmall, theme.IconSmall).Shrink(0)
		ui.Text(c, text).FontSize(theme.FontCaption).SingleLine()
	})
}

func (a *App) namedGhostButton(c *ui.Context, key, label string, disabled bool, fn func()) {
	a.ghostButton(c, key, label, disabled, fn).Label(key)
}

func actionGlyph(label string) *ui.SVG {
	switch label {
	case "新建", "新建任务", "新建日程", "新建笔记", "新建会话":
		return icons.Plus
	case "刷新":
		return icons.Refresh
	case "删除":
		return icons.Trash
	case "编辑", "修改":
		return icons.Edit
	case "对话", "开始对话":
		return iconChat
	default:
		return nil
	}
}

func listRowFeedback(c *ui.Context, row ui.Element, p theme.Palette, selected bool) {
	bg := ui.Transparent
	if row.Hovered() {
		bg = p.Hover
	}
	row.Background(components.ColorFade(c, row, "bg", bg))
	if selected || row.Pressed() {
		row.Background(p.Press)
	}
}

func (a *App) ghostButton(c *ui.Context, key, label string, busy bool, fn func()) ui.Element {
	if icon := actionGlyph(label); icon != nil {
		return components.IconButton(c, components.IconButtonOptions{Key: key, Icon: icon, Label: label, Tooltip: label, Disabled: busy, Sound: a.clickAudioService(), OnClick: fn})
	}
	b := ui.ButtonBase(c.Key(key)).Height(theme.ControlHeightPill).
		PaddingX(theme.Space4).Radius(theme.RadiusInput).
		AlignItems(ui.Center).Label(label).Disabled(busy)
	bg := ui.Transparent
	if !busy && b.Hovered() {
		bg = a.pal.Hover
	}
	if !busy && b.Pressed() {
		bg = a.pal.Press
	}
	b.Background(components.ColorFade(c, b, "bg", bg))
	color := a.pal.Muted
	if busy {
		b.Opacity(0.5)
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(theme.FontSecondary).FontWeight(theme.WeightRegular).
			TextColor(color).SingleLine()
	})
	if !busy && b.Clicked() {
		components.EmitAudio(a.clickAudioService(), components.EventPress)
		fn()
	}
	return b
}
