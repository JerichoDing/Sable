// Package overlay provides Beautiful UI Popover, DropdownButton, FilterMenu,
// Menu (MenuItem, MenuSection, MenuDivider, MenuRadioItem, MenuCheckboxItem),
// Dialog, Modal (with ModalHeader & ModalFooter), ConfirmDialog and TooltipBox
// primitives with anchor placement, viewport clamping, Escape close semantics
// and focus management.
package overlay

import (
	"github.com/egoist/mygo/ui"

	"sable/internal/components/audio"
	"sable/internal/components/button"
	"sable/internal/components/motion"
	"sable/internal/components/surface"
	"sable/internal/components/typography"
	"sable/internal/icons"
	"sable/internal/theme"
)

// PopoverOptions configures Popover.
type PopoverOptions struct {
	Key     string
	Width   float32
	Padding float32 // Optional override; defaults to theme.PopoverPadding
	Label   string
}

// StylePopoverPanel applies the shared Beautiful UI overlay surface and its
// elevation, in place. The native owner keeps its anchor, focus, sizing,
// keyboard/IME handlers and dismissal.
func StylePopoverPanel(c *ui.Context, panel ui.Element) ui.Element {
	p := theme.PaletteFor(c.Theme())

	panel.Padding(theme.PopoverPadding).Gap(theme.StackDividerGap).Radius(theme.RadiusPopover).Background(p.PopoverFill)
	return surface.ApplyElevation(panel, p, surface.ElevationOverlay)
}

// Popover renders an anchored Beautiful UI overlay panel (--shadow-overlay)
// with backdrop/Escape dismissal managed by MyGo's PopoverBase.
func Popover(c *ui.Context, anchor ui.Element, open *bool, opts PopoverOptions, body func(panel ui.Element)) {
	ctx := c
	if opts.Key != "" {
		ctx = c.Key(opts.Key)
	}
	ui.PopoverBase(ctx, anchor, open, func(panel ui.Element) {
		StylePopoverPanel(c, panel)
		if opts.Padding > 0 {
			panel.Padding(opts.Padding)
		}
		if opts.Width > 0 {
			panel.Width(opts.Width)
		}
		if opts.Label != "" {
			panel.Label(opts.Label)
		}
		if body != nil {
			body(panel)
		}
		// An editor may already have consumed Escape (e.g. during IME).
		// Restore the trigger only on keyboard dismissal, never on an outside press.
		if panel.FocusWithin() && panel.OverlayShortcut(0, ui.KeyEscape) {
			*open = false
			anchor.Focus()
		}
	})
}

// DropdownButtonOptions configures DropdownButton (matching Beautiful UI's
// .records-select-button + .records-filter-dot trigger with anchored Popover).
type DropdownButtonOptions struct {
	Key       string
	Label     string
	AriaLabel string
	Icon      *ui.SVG
	Badge     string // Optional trailing count or current value badge
	ActiveDot bool   // Renders the 5x5 .records-filter-dot accent indicator
	Compact   bool   // 26 DIP height (.primitive-card-footer inset trigger) vs 32 DIP default
	Disabled  bool
	MenuWidth float32
	MenuLabel string
	Sound     *audio.Service
}

// DropdownButton renders a Beautiful UI popover trigger button with rotating
// chevron, optional active filter dot, and an attached Popover menu surface.
func DropdownButton(c *ui.Context, open *bool, opts DropdownButtonOptions, menuBody func(panel ui.Element)) ui.Element {
	p := theme.PaletteFor(c.Theme())
	ctx := c
	if opts.Key != "" {
		ctx = c.Key(opts.Key)
	}
	aria := opts.AriaLabel
	if aria == "" {
		aria = opts.Label
	}
	h := theme.SettingsControlHeight
	rad := theme.RadiusControl
	if opts.Compact {
		h = 26
		rad = theme.RadiusChip
	}
	borderCol := p.LineStrong
	if p.Dark || opts.Compact {
		borderCol = p.Hairline
	}
	if *open {
		borderCol = p.Accent
	}
	btn := ui.ButtonBase(ctx).Role(ui.RolePopUpButton).Expanded(*open).
		Height(h).PaddingX(theme.Space2 + theme.SpaceHalf).Gap(theme.Space1 + theme.SpaceHalf).
		Radius(rad).AlignItems(ui.Center).Justify(ui.SpaceBetween).
		Label(aria).Disabled(opts.Disabled)

	bg := p.Card
	if opts.Compact {
		bg = p.Inset
	}
	if !opts.Disabled {
		if btn.Pressed() || *open {
			bg = p.Press.Over(bg)
		} else if btn.Hovered() {
			bg = p.Hover.Over(bg)
		}
	}
	if btn.FocusVisible() && !opts.Disabled {
		borderCol = p.FocusRing
	}
	btn.Background(motion.ColorFade(c, btn, "dd-bg", bg)).
		Border(theme.BorderHairline, borderCol)
	if !opts.Compact && !opts.Disabled {
		btn.Shadow(0, 1, 2, 0, p.ShadowFar)
	}
	if opts.Disabled {
		btn.Opacity(0.45)
	}
	btn.Children(func() {
		if opts.Icon != nil {
			ui.Icon(c, opts.Icon).Size(theme.IconSmall, theme.IconSmall).Shrink(0).TextColor(p.Muted)
		}
		ui.Text(c, opts.Label).FontSize(theme.FontCaption).FontWeight(theme.WeightMedium).
			TextColor(p.Text).SingleLine().Ellipsis("…")
		if opts.ActiveDot {
			ui.Box(c).Size(5, 5).Radius(theme.RadiusPill).Shrink(0).Background(p.Accent)
		}
		if opts.Badge != "" {
			ui.Box(c).Padding(1, theme.Space1).Radius(theme.RadiusChip).Background(p.Field).Shrink(0).Children(func() {
				ui.Text(c, opts.Badge).FontSize(theme.SidebarRoleFont).Font("monospace").TextColor(p.Muted).SingleLine()
			})
		}
		chev := ui.Icon(c, icons.ChevronDown).Size(theme.IconXS, theme.IconXS).Shrink(0).TextColor(p.Muted)
		angle := float32(0)
		if *open {
			angle = 180
		}
		chev.Rotate(angle)
	})
	if btn.Clicked() && !opts.Disabled {
		*open = !*open
		audio.Emit(opts.Sound, audio.EventPress)
	}
	menuW := opts.MenuWidth
	if menuW <= 0 {
		menuW = 196
	}
	menuLbl := opts.MenuLabel
	if menuLbl == "" {
		menuLbl = aria + "菜单"
	}
	Popover(c, btn, open, PopoverOptions{
		Key:   opts.Key + "-popover",
		Width: menuW,
		Label: menuLbl,
	}, func(panel ui.Element) {
		panel.Role(ui.RoleMenu).FocusGroup(ui.Vertical)
		if menuBody != nil {
			menuBody(panel)
		}
		if !*open && panel.FocusWithin() {
			btn.Focus()
		}
	})
	return btn
}

// MenuSection renders Beautiful UI's .records-filter-label uppercase section
// heading inside a Popover or Menu (10.5px, letter-spacing 0.04em, Muted ink).
func MenuSection(c *ui.Context, title string) ui.Element {
	p := theme.PaletteFor(c.Theme())
	return ui.Box(c).FillWidth().Shrink(0).Padding(theme.Space1, theme.Space2).Children(func() {
		ui.Text(c, title).Role(ui.RoleHeading).Level(2).Label(title).FontSize(theme.SidebarChipFont).FontWeight(theme.WeightMedium).
			LetterSpacing(0.4).TextColor(p.Muted).SingleLine().Ellipsis("…")
	})
}

// MenuDivider renders a 1-DIP horizontal divider inside a Popover or Menu.
func MenuDivider(c *ui.Context) ui.Element {
	p := theme.PaletteFor(c.Theme())
	return ui.Box(c).FillWidth().Height(theme.BorderHairline).
		Margin(theme.Space1, theme.Space1).Shrink(0).Background(p.PopoverEdge)
}

// MenuItemOptions configures a single Menu row.
type MenuItemOptions struct {
	Key      string
	Label    string
	Subtitle string
	Shortcut string
	Badge    string
	Icon     *ui.SVG
	DotColor ui.Color // Optional leading colored status dot (.records-tag-dot)
	Danger   bool
	Disabled bool
	Selected bool
	Sound    *audio.Service
	OnClick  func()
}

// MenuItem renders a compact interactive row inside a Popover or Menu.
func MenuItem(c *ui.Context, opts MenuItemOptions) ui.Element {
	p := theme.PaletteFor(c.Theme())
	ctx := c
	if opts.Key != "" {
		ctx = c.Key(opts.Key)
	}
	b := ui.ButtonBase(ctx).Role(ui.RoleMenuItem).Label(opts.Label).
		FillWidth().MinHeight(theme.ControlHeightMenuItem).Padding(theme.Space1, theme.Space2).
		Gap(theme.MenuItemGap).Radius(theme.MenuItemRadius).
		AlignItems(ui.Center).Justify(ui.Start).
		Checked(opts.Selected).Disabled(opts.Disabled)
	if opts.Selected {
		b.Background(p.AccentTint.Over(p.PopoverFill))
	} else if !opts.Disabled {
		if b.Pressed() {
			b.Background(p.Press)
		} else if b.Hovered() || b.FocusVisible() {
			b.Background(p.Hover)
		}
	}
	if opts.Disabled {
		b.Opacity(0.45)
	}
	fg := p.Text
	iconFg := p.Muted
	if opts.Danger {
		fg, iconFg = p.Danger, p.Danger
	} else if opts.Selected {
		fg, iconFg = p.AccentInk, p.AccentInk
	}
	b.Children(func() {
		if opts.DotColor.A > 0 {
			ui.Box(c).Size(7, 7).Radius(theme.RadiusPill).Shrink(0).Background(opts.DotColor)
		} else if opts.Icon != nil {
			ui.Icon(c, opts.Icon).Size(theme.IconMenu, theme.IconMenu).Shrink(0).TextColor(iconFg)
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			ui.Text(c, opts.Label).FontSize(theme.FontSecondary).TextColor(fg).SingleLine().Ellipsis("…")
			if opts.Subtitle != "" {
				ui.Text(c, opts.Subtitle).FontSize(theme.FontCaption).TextColor(p.Muted).SingleLine().Ellipsis("…")
			}
		})
		if opts.Badge != "" {
			ui.Text(c, opts.Badge).FontSize(theme.FontCaption).Font("monospace").TextColor(p.Muted).Shrink(0)
		}
		if opts.Shortcut != "" {
			typography.Kbd(c, opts.Shortcut)
		}
		if opts.Selected {
			ui.Icon(c, icons.Check).Size(theme.IconXS, theme.IconXS).Shrink(0).TextColor(p.AccentInk)
		}
	})
	if b.Clicked() && !opts.Disabled {
		ev := audio.EventPress
		if opts.Danger {
			ev = audio.EventRelease
		}
		audio.Emit(opts.Sound, ev)
		if opts.OnClick != nil {
			opts.OnClick()
		}
	}
	return b
}

// MenuChoiceItem renders a checkable radio or multi-select filter row inside a
// Popover menu (matching Beautiful UI's .records-filter-menu rows with .records-menu-check).
func MenuChoiceItem(c *ui.Context, key, label string, selected, multi bool, dotColor ui.Color, sound *audio.Service, onClick func()) ui.Element {
	p := theme.PaletteFor(c.Theme())
	ctx := c
	if key != "" {
		ctx = c.Key(key)
	}
	role := ui.RoleMenuItemRadio
	if multi {
		role = ui.RoleMenuItemCheckBox
	}
	b := ui.ButtonBase(ctx).Role(role).Label(label).Checked(selected).
		FillWidth().Height(theme.ControlHeightRow).PaddingX(theme.Space2).Gap(theme.Space2).
		Radius(theme.MenuItemRadius).AlignItems(ui.Center).Justify(ui.Start)
	if b.Pressed() {
		b.Background(p.Press)
	} else if b.Hovered() || b.FocusVisible() {
		b.Background(p.Hover)
	} else if selected {
		b.Background(p.Field)
	}
	b.Children(func() {
		// 14x14 check / indicator slot (.records-menu-check)
		ind := ui.Box(c).Size(theme.IconSmall, theme.IconSmall).Shrink(0).Center()
		if multi {
			ind.Radius(theme.Space1).Border(theme.BorderHairline, p.LineStrong).Background(p.Card)
			if selected {
				ind.Background(p.Accent).BorderColor(p.Accent).Children(func() {
					// 10 DIP inner checkmark leaves 2 DIP breathing room inside the 14 DIP menu check box.
					ui.Icon(c, icons.Check).Size(10, 10).TextColor(p.OnAccent)
				})
			}
		} else if selected {
			ind.Children(func() {
				ui.Icon(c, icons.Check).Size(theme.IconXS, theme.IconXS).TextColor(p.AccentInk)
			})
		}
		if dotColor.A > 0 {
			ui.Box(c).Size(7, 7).Radius(theme.RadiusPill).Shrink(0).Background(dotColor)
		}
		fg := p.Text
		weight := theme.WeightRegular
		if selected {
			fg = p.AccentInk
			weight = theme.WeightMedium
		}
		ui.Text(c, label).FontSize(theme.FontCaption).FontWeight(weight).TextColor(fg).
			Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
	})
	if b.Clicked() {
		audio.Emit(sound, audio.EventTick)
		if onClick != nil {
			onClick()
		}
	}
	return b
}

// DialogOptions configures Dialog.
type DialogOptions struct {
	Key     string
	Label   string
	Width   float32
	Padding float32
	OnClose func() // Invoked when dismissed via backdrop click or Escape
}

// Dialog renders a centered modal overlay bounded cleanly inside the viewport.
func Dialog(c *ui.Context, open *bool, opts DialogOptions, body func()) {
	p := theme.PaletteFor(c.Theme())
	ctx := c
	if opts.Key != "" {
		ctx = c.Key(opts.Key)
	}
	wasOpen := *open
	w, h := c.Size()
	topSafe := max(theme.ModalTopInset, c.TitleBar().Height+theme.Space3)
	width := opts.Width
	if width <= 0 {
		width = 520
	}
	pad := opts.Padding
	if pad <= 0 {
		pad = theme.Space5
	}
	ui.DialogBase(ctx, open, func(backdrop, panel ui.Element) {
		backdrop.Background(p.SettingsScrim).Padding(topSafe, theme.Space6, theme.Space6, theme.Space6)

		panel.Width(min(width, w-2*theme.Space6)).MaxHeight(h-topSafe-theme.Space6).
			Padding(pad).Gap(theme.Space3).Radius(theme.RadiusWindow).
			Background(p.Card).Border(theme.PopoverBorderWidth, p.PopoverEdge).
			Shadow(0, 16, 40, -8, p.SettingsShadow)
		if opts.Label != "" {
			panel.Label(opts.Label)
		}
		if body != nil {
			body()
		}
	})
	if wasOpen && !*open && opts.OnClose != nil {
		opts.OnClose()
	}
}

// ModalOptions configures Beautiful UI's structured Modal window (matching the
// Code Viewer modal & Email modal on beautiful-ui-five.vercel.app:
// rounded-window 14px, .primitive-card-bar header with close button, body area,
// and optional .primitive-card-footer action bar).
type ModalOptions struct {
	Key          string
	Title        string
	Subtitle     string // Optional secondary or monospace path subtitle
	MonoSub      bool   // Renders Subtitle in monospace (e.g. "components/Modal.tsx")
	Badge        string
	BadgeTone    typography.BadgeVariant
	Width        float32
	HideClose    bool
	HeaderRight  func()
	Footer       func()
	Sound        *audio.Service
	OnClose      func()
	OnSave       func()
	SaveLabel    string
	SaveDisabled bool
	OnEdit       func()
}

// ModalActions keeps the same icon-only actions in the top-right corner of
// centered dialogs. Labels remain available to assistive technology.
type ModalActionsOptions struct {
	OnSave, OnEdit, OnClose func()
	SaveLabel               string
	CloseLabel              string
	SaveDisabled, Disabled  bool
	FocusSave               bool
	FocusClose              bool
	Sound                   *audio.Service
}

func ModalActions(c *ui.Context, opts ModalActionsOptions) {
	ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(theme.Space1).Children(func() {
		if opts.OnSave != nil {
			label := opts.SaveLabel
			if label == "" {
				label = "保存"
			}
			save := button.IconButton(c, button.IconButtonOptions{Key: "modal-save", Icon: icons.Check, Label: label, Tooltip: label, Disabled: opts.Disabled || opts.SaveDisabled, Sound: opts.Sound, OnClick: opts.OnSave})
			if opts.FocusSave && !opts.Disabled && !opts.SaveDisabled {
				save.Focus().ScrollIntoView()
			}
		}
		if opts.OnEdit != nil {
			button.IconButton(c, button.IconButtonOptions{Key: "modal-edit", Icon: icons.Edit, Label: "编辑", Tooltip: "编辑", Disabled: opts.Disabled, Sound: opts.Sound, OnClick: opts.OnEdit})
		}
		if opts.OnClose != nil {
			label := opts.CloseLabel
			if label == "" {
				label = "关闭弹窗"
			}
			close := button.IconButton(c, button.IconButtonOptions{Key: "modal-close", Icon: icons.Close, Label: label, Tooltip: "关闭", Disabled: opts.Disabled, Sound: opts.Sound, OnClick: opts.OnClose})
			if opts.FocusClose && !opts.Disabled {
				close.Focus().ScrollIntoView()
			}
		}
	})
}

// Modal renders a structured Beautiful UI modal window with a top .primitive-card-bar,
// close IconButton, padded body container, and optional .primitive-card-footer.
func Modal(c *ui.Context, open *bool, opts ModalOptions, body func()) {
	p := theme.PaletteFor(c.Theme())
	ctx := c
	if opts.Key != "" {
		ctx = c.Key(opts.Key)
	}
	wasOpen := *open
	w, h := c.Size()
	topSafe := max(theme.ModalTopInset, c.TitleBar().Height+theme.Space3)
	width := opts.Width
	if width <= 0 {
		width = 480
	}
	ui.DialogBase(ctx, open, func(backdrop, panel ui.Element) {
		backdrop.Background(p.SettingsScrim).Padding(topSafe, theme.Space6, theme.Space6, theme.Space6)

		panel.Width(min(width, w-2*theme.Space6)).MaxHeight(h-topSafe-theme.Space6).
			Radius(theme.RadiusWindow).Clip().
			Background(p.Card).Border(theme.PopoverBorderWidth, p.PopoverEdge).
			Shadow(0, 16, 40, -8, p.SettingsShadow)
		if opts.Title != "" {
			panel.Label(opts.Title)
		}

		// Top bar (.primitive-card-bar)
		if opts.Title != "" || opts.Subtitle != "" || !opts.HideClose || opts.HeaderRight != nil || opts.OnSave != nil || opts.OnEdit != nil {
			ui.Row(c.Key("modal-hdr")).FillWidth().
				Padding(theme.Space2+theme.SpaceHalf, theme.Space3).
				Gap(theme.Space2).AlignItems(ui.Center).Justify(ui.SpaceBetween).
				BorderWidth(0, 0, theme.BorderHairline, 0).BorderColor(p.Hairline).Children(func() {
				ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(theme.SpaceHalf).Children(func() {
					ui.Row(c).AlignItems(ui.Center).Gap(theme.Space2).Children(func() {
						if opts.Title != "" {
							ui.Text(c, opts.Title).FontSize(theme.FontSecondary).FontWeight(theme.WeightLabel).
								TextColor(p.Text).SingleLine().Ellipsis("…")
						}
						if opts.Badge != "" {
							typography.Badge(c, typography.BadgeOptions{
								Text:    opts.Badge,
								Variant: opts.BadgeTone,
								Pill:    true,
							})
						}
					})
					if opts.Subtitle != "" {
						sub := ui.Text(c, opts.Subtitle).FontSize(theme.FontCaption).TextColor(p.Muted).
							SingleLine().Ellipsis("…")
						if opts.MonoSub {
							sub.Font("monospace")
						}
					}
				})
				ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(theme.Space1 + theme.SpaceHalf).Children(func() {
					if opts.HeaderRight != nil {
						opts.HeaderRight()
					}
					var close func()
					if !opts.HideClose {
						close = func() { *open = false }
					}
					ModalActions(c, ModalActionsOptions{OnSave: opts.OnSave, SaveLabel: opts.SaveLabel, SaveDisabled: opts.SaveDisabled, OnEdit: opts.OnEdit, OnClose: close, Sound: opts.Sound})
				})
			})
		}

		// Body (.primitive-card-pad)
		if body != nil {
			ui.Column(c.Key("modal-body")).FillWidth().Padding(theme.Space4).Gap(theme.Space3).Children(body)
		}

		// Optional recessed footer (.primitive-card-footer)
		if opts.Footer != nil {
			surface.CardFooter(c, "modal-footer", opts.Footer)
		}
	})
	if wasOpen && !*open && opts.OnClose != nil {
		opts.OnClose()
	}
}

// ConfirmDialogOptions configures ConfirmDialog.
type ConfirmDialogOptions struct {
	Key          string
	Title        string
	Summary      string
	Detail       string // Optional monospace or inset read-only detail block
	Badge        string
	Danger       bool // Styles confirm action as destructive
	Busy         bool // Prevents duplicate submission
	ConfirmLabel string
	CancelLabel  string
	Width        float32
	Sound        *audio.Service
	OnConfirm    func()
	OnCancel     func()
}

// ConfirmDialog renders a ready-to-use confirmation modal built on Modal,
// surface.Inset and button.Button.
func ConfirmDialog(c *ui.Context, open *bool, opts ConfirmDialogOptions) {
	p := theme.PaletteFor(c.Theme())
	badgeTone := typography.BadgeAccent
	if opts.Danger {
		badgeTone = typography.BadgeDanger
	}
	confirmLbl := opts.ConfirmLabel
	if confirmLbl == "" {
		if opts.Danger {
			confirmLbl = "确认删除"
		} else {
			confirmLbl = "确认"
		}
	}
	cancelLbl := opts.CancelLabel
	if cancelLbl == "" {
		cancelLbl = "取消"
	}
	width := opts.Width
	if width <= 0 {
		width = 440
	}
	Modal(c, open, ModalOptions{
		Key:       opts.Key,
		Title:     opts.Title,
		Badge:     opts.Badge,
		BadgeTone: badgeTone,
		Width:     width,
		Sound:     opts.Sound,
		OnClose:   opts.OnCancel,
		Footer: func() {
			ui.Spacer(c)
			button.Button(c, button.Options{
				Key:      "confirm-cancel",
				Label:    cancelLbl,
				Variant:  button.VariantGhost,
				Size:     button.SizeCompact,
				Disabled: opts.Busy,
				Sound:    opts.Sound,
				OnClick: func() {
					*open = false
					if opts.OnCancel != nil {
						opts.OnCancel()
					}
				},
			})
			variant := button.VariantPrimary
			if opts.Danger {
				variant = button.VariantDanger
			}
			button.Button(c, button.Options{
				Key:     "confirm-ok",
				Label:   confirmLbl,
				Variant: variant,
				Size:    button.SizeCompact,
				Busy:    opts.Busy,
				Sound:   opts.Sound,
				OnClick: func() {
					if opts.OnConfirm != nil {
						opts.OnConfirm()
					}
				},
			})
		},
	}, func() {
		if opts.Summary != "" {
			ui.Text(c, opts.Summary).FontSize(theme.FontSecondary).TextColor(p.Muted).LineHeight(1.45).Wrap()
		}
		if opts.Detail != "" {
			surface.Inset(c, "confirm-detail", func() {
				ui.Text(c, opts.Detail).FontSize(theme.FontCaption).Font("monospace").
					TextColor(p.Text).Wrap().Selectable()
			})
		}
	})
}

// TooltipBox renders a themed dark floating tooltip surface for custom inline
// or chart callouts (matching Beautiful UI's --tooltip-bg / --tooltip-fg).
func TooltipBox(c *ui.Context, title, detail string) ui.Element {
	p := theme.PaletteFor(c.Theme())
	box := ui.Column(c).Padding(theme.Space1+theme.SpaceHalf, theme.Space2+theme.SpaceHalf).
		Gap(theme.SpaceHalf).Radius(theme.RadiusChip).
		Background(p.TooltipBg).Border(theme.BorderHairline, p.TooltipBorder).
		Shadow(0, 6, 16, -4, p.PopoverShadow)
	box.Children(func() {
		if title != "" {
			ui.Text(c, title).FontSize(theme.FontCaption).FontWeight(theme.WeightMedium).TextColor(p.TooltipText).SingleLine()
		}
		if detail != "" {
			ui.Text(c, detail).FontSize(theme.FontCaption).TextColor(p.TooltipMuted).SingleLine()
		}
	})
	return box
}
