// Package approval implements the Beautiful UI Approval Card business component.
// It explicitly separates KindAuthorization (tool/command execution permission)
// from KindQuestion (AskUser interactive Q&A) so authorization guardrails are
// never visually confused with ordinary questions.
package approval

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/theme"
)

// Kind explicitly distinguishes execution authorization from interactive Q&A.
type Kind int

const (
	KindAuthorization Kind = iota // Dangerous or gated tool execution approval
	KindQuestion                  // AskUser single/multi-choice question
)

// Option represents a selectable choice inside Approval Card.
type Option struct {
	ID          string
	Label       string
	Description string
	Disabled    bool
}

// DetailLine renders one read-only key/value preview item (e.g. command/path).
type DetailLine struct {
	Label string
	Value string
	Mono  bool
}

// Model holds pure display state for Approval Card.
type Model struct {
	Key              string
	Kind             Kind
	Badge            string // Optional header badge (e.g. "权限确认" / "待回答")
	Title            string
	Summary          string
	Details          []DetailLine
	DetailsMaxHeight float32 // Optional max height for scrolling long Details while keeping footer pinned
	DetailsLabel     string  // Optional accessible label for the Details scroll area
	Options          []Option
	MultiSelect      bool
	AllowCustom      bool
	CustomHint       string
	StepIndex        int // 0-based; StepTotal > 1 displays "1 / N" step pager
	StepTotal        int
	SelectedIDs      map[string]bool
	Busy             bool // Prevents duplicate submission while resolving
	ErrorText        string
	ConfirmLabel     string
	ConfirmAriaLabel string // Optional accessible label override for confirm button
	RejectLabel      string
	RejectAriaLabel  string // Optional accessible label override for reject button
	SkipLabel        string
	CanConfirm       bool // Caller-controlled guard (e.g. required selection met)
}

// Props binds model, controlled custom draft text, optional custom body slot, and callbacks.
type Props struct {
	Model          Model
	CustomText     *string
	BodySlot       func() // Optional caller-provided structured content (e.g. multi-question AskUser list)
	Sound          *components.AudioService
	OnToggleOption func(id string)
	OnStepChange   func(nextIndex int)
	OnConfirm      func()
	OnReject       func()
	OnSkip         func()
}

// View renders the Beautiful UI Approval Card.
func View(c *ui.Context, props Props) ui.Element {
	p := theme.PaletteFor(c.Theme())
	m := props.Model
	ctx := c
	if m.Key != "" {
		ctx = c.Key(m.Key)
	}

	badge := m.Badge
	badgeVariant := components.BadgeAccent
	if badge == "" {
		if m.Kind == KindAuthorization {
			badge = "执行授权"
			badgeVariant = components.BadgeWarning
		} else {
			badge = "需要确认"
			badgeVariant = components.BadgeAccent
		}
	} else if m.Kind == KindAuthorization {
		badgeVariant = components.BadgeWarning
	}

	card := components.Box(ctx, components.SurfaceOptions{
		Tone:      components.SurfaceToneCard,
		Elevation: components.ElevationCard,
		Radius:    theme.RadiusCard,
		Clip:      true,
		Label:     m.Title,
	}, func() {
		// Top bar (.primitive-card-bar): kind badge + title/step pager.
		components.CardHeader(c, components.CardHeaderOptions{
			Key:   "ap-hdr",
			Title: m.Title,
			Leading: func() {
				ic := icons.Info
				if m.Kind == KindAuthorization {
					ic = icons.Lock
				}
				components.Badge(c, components.BadgeOptions{Text: badge, Icon: ic, Variant: badgeVariant, Pill: true})
			},
			Trailing: func() {
				if m.StepTotal > 1 {
					ui.Row(c.Key("ap-pager")).AlignItems(ui.Center).Gap(theme.Space1).Children(func() {
						components.IconButton(c, components.IconButtonOptions{
							Key: "ap-prev", Icon: icons.ChevronLeft, Label: "上一步",
							Size: theme.ControlHeightSegmented, IconSize: theme.CompactGlyph, Bordered: true,
							Disabled: m.Busy || m.StepIndex <= 0, Sound: props.Sound,
							OnClick: func() {
								if props.OnStepChange != nil && m.StepIndex > 0 {
									props.OnStepChange(m.StepIndex - 1)
								}
							},
						})
						ui.Text(c, fmt.Sprintf("%d / %d", m.StepIndex+1, m.StepTotal)).
							FontSize(theme.FontCaption).Font("monospace").TextColor(p.Muted).SingleLine()
						components.IconButton(c, components.IconButtonOptions{
							Key: "ap-next", Icon: icons.ChevronRight, Label: "下一步",
							Size: theme.ControlHeightSegmented, IconSize: theme.CompactGlyph, Bordered: true,
							Disabled: m.Busy || m.StepIndex >= m.StepTotal-1, Sound: props.Sound,
							OnClick: func() {
								if props.OnStepChange != nil && m.StepIndex < m.StepTotal-1 {
									props.OnStepChange(m.StepIndex + 1)
								}
							},
						})
					})
				}
			},
		})

		// Padded body (.primitive-card-pad)
		ui.Column(c.Key("ap-body")).FillWidth().Padding(theme.Space3).Gap(theme.Space3).Children(func() {
			if m.Summary != "" {
				ui.Text(c, m.Summary).FontSize(theme.FontSecondary).TextColor(p.Muted).Wrap()
			}

			// Structured read-only details (e.g., command, working directory, tool args).
			if len(m.Details) > 0 {
				renderDetails := func() {
					for i, d := range m.Details {
						ui.Column(c.Key(fmt.Sprintf("det-%d", i))).FillWidth().Gap(theme.SpaceHalf).Children(func() {
							if d.Label != "" {
								ui.Text(c, d.Label).FontSize(theme.FontCaption).FontWeight(theme.WeightMedium).TextColor(p.Muted)
							}
							t := ui.Text(c, d.Value).FontSize(theme.FontCaption).TextColor(p.Text).Wrap().Selectable()
							if d.Mono {
								t.Font("monospace")
							}
						})
					}
				}
				if m.DetailsMaxHeight > 0 {
					sc := ui.Scroll(c.Key("ap-details-scroll")).Scrollbars(false).FillWidth().MaxHeight(m.DetailsMaxHeight).
						Radius(theme.RadiusControl).Background(p.Inset).Border(theme.BorderHairline, p.Hairline)
					if m.DetailsLabel != "" {
						sc.Label(m.DetailsLabel)
					}
					sc.Children(func() {
						ui.Column(c).FillWidth().Padding(theme.Space3).Gap(theme.Space2).Children(renderDetails)
					})
				} else {
					components.Inset(c, "ap-details", renderDetails)
				}
			}

			// Optional caller-provided custom body (e.g. multi-question AskUser stack).
			if props.BodySlot != nil {
				props.BodySlot()
			}

			// Options list (Beautiful UI Module 548 gliding radio/checkbox rows).
			if len(m.Options) > 0 {
				var track components.GlideTrack
				optsCol := ui.Column(c.Key("ap-options")).FillWidth().Gap(theme.Space1)
				track.Install(c, optsCol, p.Hover, theme.RadiusControl)
				optsCol.Children(func() {
					for i, opt := range m.Options {
						opt := opt
						selected := m.SelectedIDs != nil && m.SelectedIDs[opt.ID]
						dis := m.Busy || opt.Disabled
						role := ui.RoleRadio
						if m.MultiSelect {
							role = ui.RoleCheckBox
						}
						row := ui.ButtonBase(c.Key("opt-"+opt.ID)).Role(role).
							FillWidth().Padding(theme.Space2, theme.Space2+theme.SpaceHalf).
							Gap(theme.Space2).Radius(theme.RadiusControl).AlignItems(ui.Center).
							Label(opt.Label).Checked(selected).Disabled(dis)
						track.ObserveRow(row, i, !dis && (row.Hovered() || row.FocusVisible()))
						border := p.Hairline
						if selected {
							row.Background(p.AccentTint.Over(p.Card)).Shadow(0, 1, 2, 0, p.ShadowFar)
							border = p.Accent
						} else if !dis && row.Pressed() {
							row.Background(p.Press.Over(p.Card))
							border = p.LineStrong
						}
						if row.FocusVisible() && !dis {
							border = p.FocusRing
						}
						row.Border(theme.BorderHairline, border)
						if dis {
							row.Opacity(0.5)
						}
						row.Children(func() {
							// Distinct geometric indicator: square for multi-select, circle for single-select.
							rad := theme.RadiusPill
							if m.MultiSelect {
								rad = theme.Space1
							}
							ind := ui.Box(c).Size(theme.IconBody, theme.IconBody).Shrink(0).Center().
								Radius(rad).Border(1.5, p.LineStrong).Background(p.Card)
							if selected {
								ind.BorderColor(p.Accent).Background(p.Accent).Children(func() {
									if m.MultiSelect {
										ui.Icon(c, icons.Check).Size(theme.IconXS, theme.IconXS).TextColor(p.OnAccent)
									} else {
										ui.Box(c).Size(theme.PulseDotSize, theme.PulseDotSize).Radius(theme.RadiusPill).Background(p.OnAccent)
									}
								})
							}
							ui.Column(c).Grow(1).MinWidth(0).Gap(theme.SpaceHalf).Children(func() {
								fg := p.Text
								if selected {
									fg = p.AccentInk
								}
								ui.Text(c, opt.Label).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).TextColor(fg).Wrap()
								if opt.Description != "" {
									ui.Text(c, opt.Description).FontSize(theme.FontCaption).TextColor(p.Muted).Wrap()
								}
							})
							ui.Text(c, fmt.Sprintf("%d", i+1)).FontSize(theme.FontCaption).Font("monospace").
								TextColor(p.Muted).SingleLine().Shrink(0)
						})
						if row.Clicked() && !dis && props.OnToggleOption != nil {
							components.EmitAudio(props.Sound, components.EventTick)
							props.OnToggleOption(opt.ID)
						}
					}
				})
			}

			// Optional custom answer input ("Something else…" row).
			if m.AllowCustom && props.CustomText != nil {
				hint := m.CustomHint
				if hint == "" {
					hint = "输入其他回复…"
				}
				components.TextField(c, props.CustomText, components.TextFieldOptions{
					Key:         "ap-custom",
					Label:       "自定义回复",
					Placeholder: hint,
					Disabled:    m.Busy,
				})
			}

			if m.ErrorText != "" {
				ui.Text(c, m.ErrorText).FontSize(theme.FontCaption).TextColor(p.Danger).Wrap()
			}
		})

		// Footer actions (.primitive-card-footer recessed bar).
		components.CardFooter(c, "ap-footer", func() {
			ui.Row(c).AlignItems(ui.Center).Gap(theme.Space1 + theme.SpaceHalf).Children(func() {
				if props.OnReject != nil {
					lbl := m.RejectLabel
					if lbl == "" {
						if m.Kind == KindAuthorization {
							lbl = "拒绝"
						} else {
							lbl = "取消"
						}
					}
					variant := components.VariantGhost
					if m.Kind == KindAuthorization {
						variant = components.VariantDanger
					}
					rejBtn := components.Button(c, components.ButtonOptions{
						Key: "ap-reject", Label: lbl, Variant: variant,
						Size: components.SizeCompact, Disabled: m.Busy, Sound: props.Sound, OnClick: props.OnReject,
					})
					if m.RejectAriaLabel != "" {
						rejBtn.Label(m.RejectAriaLabel)
					}
				}
				if props.OnSkip != nil {
					lbl := m.SkipLabel
					if lbl == "" {
						lbl = "跳过"
					}
					components.Button(c, components.ButtonOptions{
						Key: "ap-skip", Label: lbl, Variant: components.VariantGhost,
						Size: components.SizeCompact, Disabled: m.Busy, Sound: props.Sound, OnClick: props.OnSkip,
					})
				}
			})

			ui.Spacer(c)

			if props.OnConfirm != nil {
				lbl := m.ConfirmLabel
				if lbl == "" {
					if m.Kind == KindAuthorization {
						lbl = "允许执行"
					} else {
						lbl = "继续"
					}
				}
				confBtn := components.Button(c, components.ButtonOptions{
					Key:      "ap-confirm",
					Label:    lbl,
					Variant:  components.VariantPrimary,
					Size:     components.SizeCompact,
					Busy:     m.Busy,
					Disabled: !m.CanConfirm,
					Sound:    props.Sound,
					OnClick:  props.OnConfirm,
				})
				if m.ConfirmAriaLabel != "" {
					confBtn.Label(m.ConfirmAriaLabel)
				}
			}
		})
	})
	return card
}
