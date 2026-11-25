// Package form provides Beautiful UI structured Form primitives: Card (with
// .primitive-card-bar header, dirty/status badge and .primitive-card-footer
// action bar), Field (vertical label + required/hint + control + description/error),
// Row (horizontal label/description + trailing control), Grid2 (two-column
// compact inspector grid), and InputWithAction (recessed inset field + primary
// action button matching Beautiful UI's EmailCapture form).
package form

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/components/audio"
	"mygo-pilot/internal/components/button"
	"mygo-pilot/internal/components/input"
	"mygo-pilot/internal/components/surface"
	"mygo-pilot/internal/components/typography"
	"mygo-pilot/internal/icons"
	"mygo-pilot/internal/theme"
)

// CardOptions configures form.Card.
type CardOptions struct {
	Key          string
	Title        string
	Subtitle     string
	StatusLabel  string // Optional status pill (e.g. "Edited" or "Adjusting")
	StatusEdited bool   // Renders green check badge when true, or accent sparkle badge when false
	Dirty        bool
	Busy         bool
	Disabled     bool
	ErrorText    string
	SubmitLabel  string
	CancelLabel  string
	ResetLabel   string
	FooterLeft   func() // Optional leading slot inside .primitive-card-footer
	Sound        *audio.Service
	OnSubmit     func()
	OnCancel     func()
	OnReset      func()
}

// Card renders a Beautiful UI structured form card:
// - Top .primitive-card-bar with Title, optional Subtitle, and live Dirty/Edited status badge
// - Padded form body (.primitive-card-pad)
// - Optional validation ErrorText banner
// - Bottom .primitive-card-footer with FooterLeft slot and Reset / Cancel / Submit buttons
func Card(c *ui.Context, opts CardOptions, body func()) ui.Element {
	p := theme.PaletteFor(c.Theme())
	ctx := c
	if opts.Key != "" {
		ctx = c.Key(opts.Key)
	}
	card := surface.Box(ctx, surface.Options{
		Tone:      surface.ToneCard,
		Elevation: surface.ElevationCard,
		Radius:    theme.RadiusCard,
		Clip:      true,
		Label:     opts.Title,
	}, func() {
		// Header (.primitive-card-bar)
		if opts.Title != "" || opts.Subtitle != "" || opts.StatusLabel != "" || opts.Dirty {
			surface.CardHeader(c, surface.CardHeaderOptions{
				Key:      "form-hdr",
				Title:    opts.Title,
				Subtitle: opts.Subtitle,
				Trailing: func() {
					status := opts.StatusLabel
					edited := opts.StatusEdited || opts.Dirty
					if status == "" && opts.Dirty {
						status = "已修改"
					}
					if status != "" {
						if edited {
							ui.Row(c).AlignItems(ui.Center).Gap(theme.Space1).Children(func() {
								ui.Icon(c, icons.Check).Size(theme.IconXS, theme.IconXS).Shrink(0).TextColor(p.Success)
								ui.Text(c, status).FontSize(theme.FontCaption).FontWeight(theme.WeightMedium).
									TextColor(p.Success).SingleLine()
							})
						} else {
							ui.Row(c).AlignItems(ui.Center).Gap(theme.Space1 + 1).Children(func() {
								ui.Box(c).Size(18, 18).Radius(theme.RadiusChip).Center().
									Background(p.AccentTint.Over(p.Card)).
									Border(theme.BorderHairline, p.AccentBorder).Children(func() {
									ui.Icon(c, icons.Sparkles).Size(10, 10).TextColor(p.AccentInk)
								})
								ui.Text(c, status).FontSize(theme.FontCaption).FontWeight(theme.WeightMedium).
									TextColor(p.AccentInk).SingleLine()
							})
						}
					}
				},
			})
		}

		// Form fields body (.primitive-card-pad)
		ui.Column(c.Key("form-body")).FillWidth().Padding(theme.Space3).Gap(theme.Space3).Children(func() {
			if body != nil {
				body()
			}
			if opts.ErrorText != "" {
				ui.Row(c.Key("form-err")).FillWidth().Padding(theme.Space1+theme.SpaceHalf, theme.Space2).
					Gap(theme.Space1 + theme.SpaceHalf).Radius(theme.RadiusChip).
					Background(p.DangerTint.Over(p.Card)).
					Border(theme.BorderHairline, p.DangerBorder).
					AlignItems(ui.Center).Children(func() {
					ui.Icon(c, icons.AlertCircle).Size(theme.IconXS, theme.IconXS).Shrink(0).TextColor(p.Danger)
					ui.Text(c, opts.ErrorText).FontSize(theme.FontCaption).TextColor(p.Danger).Wrap().Grow(1).MinWidth(0)
				})
			}
		})

		// Footer (.primitive-card-footer)
		hasActions := opts.OnSubmit != nil || opts.OnCancel != nil || opts.OnReset != nil || opts.FooterLeft != nil
		if hasActions {
			surface.CardFooter(c, "form-footer", func() {
				if opts.FooterLeft != nil {
					opts.FooterLeft()
				}
				ui.Spacer(c)
				if opts.OnReset != nil && opts.Dirty {
					resetLbl := opts.ResetLabel
					if resetLbl == "" {
						resetLbl = "重置"
					}
					button.Button(c, button.Options{
						Key:      "form-reset",
						Label:    resetLbl,
						Variant:  button.VariantGhost,
						Size:     button.SizeCompact,
						Disabled: opts.Busy || opts.Disabled,
						Sound:    opts.Sound,
						OnClick:  opts.OnReset,
					})
				}
				if opts.OnCancel != nil {
					cancelLbl := opts.CancelLabel
					if cancelLbl == "" {
						cancelLbl = "取消"
					}
					button.Button(c, button.Options{
						Key:      "form-cancel",
						Label:    cancelLbl,
						Variant:  button.VariantGhost,
						Size:     button.SizeCompact,
						Disabled: opts.Busy,
						Sound:    opts.Sound,
						OnClick:  opts.OnCancel,
					})
				}
				if opts.OnSubmit != nil {
					submitLbl := opts.SubmitLabel
					if submitLbl == "" {
						submitLbl = "保存更改"
					}
					button.Button(c, button.Options{
						Key:      "form-submit",
						Label:    submitLbl,
						Variant:  button.VariantPrimary,
						Size:     button.SizeCompact,
						Busy:     opts.Busy,
						Disabled: opts.Disabled || !opts.Dirty,
						Sound:    opts.Sound,
						OnClick:  opts.OnSubmit,
					})
				}
			})
		}
	})
	return card
}

// FieldOptions configures form.Field (vertical form field wrapper).
type FieldOptions struct {
	Key         string
	Label       string
	Hint        string // Optional trailing monospace or muted hint (e.g. "必填" / "0..100" / "px")
	Description string // Optional helper caption below control
	Error       string // Optional validation error below control
	Required    bool
}

// Field renders a vertical form field with a top label bar (12.5px medium text,
// optional required asterisk and trailing hint), control slot, and helper/error text.
func Field(c *ui.Context, opts FieldOptions, control func()) ui.Element {
	p := theme.PaletteFor(c.Theme())
	ctx := c
	if opts.Key != "" {
		ctx = c.Key(opts.Key)
	}
	col := ui.Column(ctx).FillWidth().Gap(theme.Space1)
	col.Children(func() {
		if opts.Label != "" || opts.Hint != "" {
			ui.Row(c.Key("fld-hdr")).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(theme.Space2).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(3).Children(func() {
					ui.Text(c, opts.Label).FontSize(theme.FontCaption).FontWeight(theme.WeightMedium).
						TextColor(p.Text).SingleLine()
					if opts.Required {
						ui.Text(c, "*").FontSize(theme.FontCaption).FontWeight(theme.WeightBold).
							TextColor(p.AccentInk).SingleLine()
					}
				})
				if opts.Hint != "" {
					ui.Text(c, opts.Hint).FontSize(theme.SidebarChipFont).Font("monospace").
						TextColor(p.Muted).SingleLine()
				}
			})
		}
		if control != nil {
			control()
		}
		if opts.Error != "" {
			ui.Text(c, opts.Error).FontSize(theme.FontCaption).TextColor(p.Danger).Wrap()
		} else if opts.Description != "" {
			ui.Text(c, opts.Description).FontSize(theme.FontCaption).TextColor(p.Muted).Wrap()
		}
	})
	return col
}

// RowOptions configures form.Row (horizontal label + control row).
type RowOptions struct {
	Key         string
	Label       string
	Description string
	Badge       string
	Divider     bool // Draws a bottom 1px LineSoft divider
}

// Row renders a horizontal form row with Label/Description on the left and a
// compact control slot (Switch, Select, Segmented, NumericInput) on the right.
func Row(c *ui.Context, opts RowOptions, control func()) ui.Element {
	p := theme.PaletteFor(c.Theme())
	ctx := c
	if opts.Key != "" {
		ctx = c.Key(opts.Key)
	}
	row := ui.Row(ctx).FillWidth().MinHeight(theme.ControlHeightPill).AlignItems(ui.Center).
		Justify(ui.SpaceBetween).Gap(theme.Space3)
	if opts.Divider {
		row.Padding(0, 0, theme.Space2, 0).
			BorderWidth(0, 0, theme.BorderHairline, 0).BorderColor(p.LineSoft)
	}
	row.Children(func() {
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(theme.SpaceHalf).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(theme.Space1 + theme.SpaceHalf).Children(func() {
				ui.Text(c, opts.Label).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).
					TextColor(p.Text).SingleLine().Ellipsis("…")
				if opts.Badge != "" {
					typography.Badge(c, typography.BadgeOptions{Text: opts.Badge, Variant: typography.BadgeNeutral})
				}
			})
			if opts.Description != "" {
				ui.Text(c, opts.Description).FontSize(theme.FontCaption).TextColor(p.Muted).Wrap()
			}
		})
		if control != nil {
			ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(theme.Space1 + theme.SpaceHalf).Children(control)
		}
	})
	return row
}

// Grid2 arranges pairs of form controls in a responsive 2-column grid matching
// Beautiful UI's FineTuneCard property grid (grid-cols-2 gap-2).
func Grid2(c *ui.Context, key string, cells ...func()) ui.Element {
	ctx := c
	if key != "" {
		ctx = c.Key(key)
	}
	col := ui.Column(ctx).FillWidth().Gap(theme.Space2)
	col.Children(func() {
		for i := 0; i < len(cells); i += 2 {
			i := i
			ui.Row(c.Key(fmt.Sprintf("g2-row-%d", i))).FillWidth().Gap(theme.Space2).AlignItems(ui.Start).Children(func() {
				ui.Box(c).Grow(1).Basis(0).MinWidth(0).Children(cells[i])
				if i+1 < len(cells) {
					ui.Box(c).Grow(1).Basis(0).MinWidth(0).Children(cells[i+1])
				} else {
					ui.Box(c).Grow(1).Basis(0).MinWidth(0)
				}
			})
		}
	})
	return col
}

// InputActionOptions configures InputWithAction (matching Beautiful UI's
// EmailCapture inline form: h-9 rounded-control bg-inset px-3 shadow-hairline
// with leading icon + primary submit button + validation error text).
type InputActionOptions struct {
	Key         string
	Label       string
	Placeholder string
	ActionLabel string
	Icon        *ui.SVG
	TrailingIcon *ui.SVG
	Error       string
	Busy        bool
	Disabled    bool
	CanSubmit   bool // When false (and Value is empty), disables submit button
	Sound       *audio.Service
	OnChange    func(string)
	OnSubmit    func(string)
}

// InputWithAction renders Beautiful UI's inline form input + submit button bar.
func InputWithAction(c *ui.Context, value *string, opts InputActionOptions) ui.Element {
	p := theme.PaletteFor(c.Theme())
	ctx := c
	if opts.Key != "" {
		ctx = c.Key(opts.Key)
	}
	canSubmit := opts.CanSubmit || strings.TrimSpace(*value) != ""
	actionLbl := opts.ActionLabel
	if actionLbl == "" {
		actionLbl = "提交"
	}
	col := ui.Column(ctx).FillWidth().Gap(theme.Space1 + theme.SpaceHalf)
	col.Children(func() {
		ui.Row(c.Key("ia-row")).FillWidth().AlignItems(ui.Center).Gap(theme.Space2).Children(func() {
			var editor ui.Element
			box := ui.Row(c.Key("ia-box")).Grow(1).Basis(0).MinWidth(0).Height(theme.ControlHeightNav).
				PaddingX(theme.Space2 + theme.SpaceHalf).Gap(theme.Space2).
				AlignItems(ui.Center).Radius(theme.RadiusControl).Background(p.Inset)
			if opts.Disabled {
				box.Opacity(0.55)
			}
			box.Children(func() {
				if opts.Icon != nil {
					ui.Icon(c, opts.Icon).Size(theme.IconSmall, theme.IconSmall).Shrink(0).TextColor(p.Muted)
				}
				before := *value
				editor = ui.TextInputBase(c.Key("ia-input"), value).Grow(1).Basis(0).MinWidth(0).
					FontSize(theme.FontSecondary).TextColor(p.Text).
					Placeholder(opts.Placeholder).Label(opts.Label).
					Disabled(opts.Disabled || opts.Busy)
				input.ProtectIMEEscape(editor)
				if *value != before && opts.OnChange != nil {
					opts.OnChange(*value)
				}
				if editor.Submitted() && !editor.Composing() && canSubmit && !opts.Disabled && !opts.Busy && opts.OnSubmit != nil {
					audio.Emit(opts.Sound, audio.EventPulse)
					opts.OnSubmit(*value)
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

			button.Button(c, button.Options{
				Key:      "ia-submit",
				Label:    actionLbl,
				Icon:     opts.TrailingIcon,
				Variant:  button.VariantPrimary,
				Busy:     opts.Busy,
				Disabled: opts.Disabled || !canSubmit,
				Sound:    opts.Sound,
				OnClick: func() {
					if opts.OnSubmit != nil {
						opts.OnSubmit(*value)
					}
				},
			})
		})
		if opts.Error != "" {
			ui.Text(c, opts.Error).FontSize(theme.FontCaption).TextColor(p.Danger).Wrap()
		}
	})
	return col
}
