// Package recommendation implements the Beautiful UI Recommendation Card
// business component: primary recommendation, optional caller-supplied
// confidence text (never fabricated), expandable alternatives selector, and
// accept/dismiss callbacks across Ready, Busy, Empty and Error states.
package recommendation

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/components"
	"mygo-pilot/internal/icons"
	"mygo-pilot/internal/theme"
)

// Status represents the recommendation lifecycle.
type Status int

const (
	StatusReady Status = iota
	StatusBusy
	StatusDone
	StatusEmpty
	StatusError
)

// Option describes one recommendation or alternative candidate.
type Option struct {
	ID         string
	Title      string
	Summary    string
	Confidence string // Optional caller-provided confidence label; empty hides badge
	Badge      string // Optional category/tag
	Entity     string // Optional entity chip name (Module 5623 EntityChip)
	ValuePill  string // Optional metric value pill (Module 5623 ValuePill)
	Signal     int    // Optional 1..3 confidence bars (Module 5623 SignalMeter)
}

func resolveSignal(opt Option) int {
	if opt.Signal > 0 {
		return opt.Signal
	}
	return 0
}

// Model holds pure presentation data for Recommendation Card.
type Model struct {
	Key          string
	Header       string
	Status       Status
	Primary      Option
	Alternatives []Option
	AcceptLabel  string
	DismissLabel string
	ErrorText    string
	EmptyHint    string
	DoneText     string
}

// Props binds the model, controlled alternatives drawer state, and callbacks.
type Props struct {
	Model       Model
	ShowAlts    *bool
	Sound       *components.AudioService
	OnSelectAlt func(opt Option)
	OnAccept    func(opt Option)
	OnDismiss   func()
	OnRetry     func()
}

// View renders the Beautiful UI Recommendation Card.
func View(c *ui.Context, props Props) ui.Element {
	p := theme.PaletteFor(c.Theme())
	m := props.Model
	ctx := c
	if m.Key != "" {
		ctx = c.Key(m.Key)
	}
	header := m.Header
	if header == "" {
		header = "推荐方案"
	}

	card := components.Box(ctx, components.SurfaceOptions{
		Tone:      components.SurfaceToneCard,
		Elevation: components.ElevationCard,
		Radius:    theme.RadiusCard,
		Clip:      true,
		Label:     header,
	}, func() {
		// Padded body (.primitive-card-pad)
		ui.Column(c.Key("rec-pad")).FillWidth().Padding(theme.Space3).Gap(theme.Space2 + theme.SpaceHalf).Children(func() {
			ui.Row(c.Key("rec-hdr")).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(theme.Space2).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(theme.Space1 + theme.SpaceHalf).Children(func() {
					ui.Icon(c, icons.Lightbulb).Size(theme.IconSmall, theme.IconSmall).Shrink(0).TextColor(p.AccentInk)
					ui.Text(c, header).FontSize(theme.FontCaption).FontWeight(theme.WeightMedium).TextColor(p.Muted)
				})
				if m.Status == StatusReady && m.Primary.Confidence != "" {
					components.Badge(c, components.BadgeOptions{
						Text:    m.Primary.Confidence,
						Variant: components.BadgeSecondary,
						Pill:    true,
					})
				} else if m.Status == StatusDone {
					components.Badge(c, components.BadgeOptions{
						Text:    "已应用",
						Icon:    icons.Check,
						Variant: components.BadgeSuccess,
						Pill:    true,
					})
				}
			})

			switch m.Status {
			case StatusEmpty:
				hint := m.EmptyHint
				if hint == "" {
					hint = "当前没有可用的结构化建议。"
				}
				ui.Text(c, hint).FontSize(theme.FontSecondary).TextColor(p.Muted).Wrap()
				return
			case StatusError:
				msg := m.ErrorText
				if msg == "" {
					msg = "加载建议失败"
				}
				ui.Row(c).FillWidth().Padding(theme.Space2).Gap(theme.Space2).Radius(theme.RadiusChip).
					Background(p.DangerTint).Border(theme.BorderHairline, p.DangerBorder).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, icons.AlertCircle).Size(theme.IconSmall, theme.IconSmall).Shrink(0).TextColor(p.Danger)
					ui.Text(c, msg).FontSize(theme.FontSecondary).TextColor(p.Danger).Wrap().Grow(1).MinWidth(0)
					if props.OnRetry != nil {
						components.Button(c, components.ButtonOptions{
							Key: "rec-retry", Label: "重试", Variant: components.VariantNeutral,
							Size: components.SizeCompact, Sound: props.Sound, OnClick: props.OnRetry,
						})
					}
				})
				return
			}

			// Primary recommendation content with optional EntityChip & ValuePill.
			ui.Column(c.Key("rec-main")).FillWidth().Gap(theme.Space1 + theme.SpaceHalf).Children(func() {
				ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(theme.Space1 + theme.SpaceHalf).Children(func() {
					ui.Text(c, m.Primary.Title).FontSize(theme.FontBody).FontWeight(theme.WeightMedium).
						TextColor(p.Text).Wrap()
					if m.Primary.Entity != "" {
						components.EntityChip(c, components.EntityChipOptions{
							Name:    m.Primary.Entity,
							Variant: components.BadgeAccent,
						})
					}
					if m.Primary.ValuePill != "" {
						components.ValuePill(c, m.Primary.ValuePill, components.BadgeSuccess)
					}
					if m.Primary.Badge != "" {
						components.Badge(c, components.BadgeOptions{Text: m.Primary.Badge, Variant: components.BadgeNeutral})
					}
				})
				if m.Primary.Summary != "" {
					ui.Text(c, m.Primary.Summary).FontSize(theme.FontSecondary).TextColor(p.Muted).LineHeight(1.45).Wrap()
				}
				if m.Status == StatusDone && m.DoneText != "" {
					ui.Text(c, m.DoneText).FontSize(theme.FontCaption).TextColor(p.Success).Wrap()
				}
			})
		})

		// Expandable alternatives list (Module 5623 border-t border-line drawer with SignalMeter).
		showAlts := props.ShowAlts != nil && *props.ShowAlts
		if len(m.Alternatives) > 0 && m.Status != StatusDone && showAlts {
			ui.Column(c.Key("rec-alts")).FillWidth().Gap(theme.Space1).
				Padding(theme.Space2, theme.Space2+theme.SpaceHalf).
				Background(p.Card).
				BorderWidth(theme.BorderHairline, 0, 0, 0).BorderColor(p.Hairline).Children(func() {
				ui.Text(c, "其他备选方案").FontSize(theme.SidebarChipFont).FontWeight(theme.WeightMedium).
					TextColor(p.Muted).Padding(0, theme.Space1, theme.SpaceHalf, theme.Space1)
				for i, alt := range m.Alternatives {
					alt := alt
					key := alt.ID
					if key == "" {
						key = fmt.Sprintf("alt-%d", i)
					}
					btn := ui.ButtonBase(c.Key(key)).FillWidth().MinHeight(theme.ControlHeightNav).
						Padding(theme.Space1+theme.SpaceHalf, theme.Space2).Gap(theme.Space2).
						Radius(theme.RadiusControl).AlignItems(ui.Center).Label("选择备选: " + alt.Title).
						Disabled(m.Status == StatusBusy)
					bg := ui.Transparent
					if m.Status != StatusBusy {
						if btn.Pressed() {
							bg = p.Press
						} else if btn.Hovered() {
							bg = p.Hover
						}
					}
					btn.Background(components.ColorFade(c, btn, "rec-alt-bg", bg))
					if m.Status == StatusBusy {
						btn.Opacity(0.45)
					}
					btn.Children(func() {
						if altSig := resolveSignal(alt); altSig > 0 {
							components.SignalMeter(c, components.SignalMeterOptions{
								Level: altSig,
								Max:   3,
							})
						}
						ui.Column(c).Grow(1).MinWidth(0).Gap(theme.SpaceHalf).Children(func() {
							ui.Text(c, alt.Title).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).
								TextColor(p.Text).SingleLine().Ellipsis("…").Tooltip(alt.Title)
							if alt.Summary != "" {
								ui.Text(c, alt.Summary).FontSize(theme.FontCaption).TextColor(p.Muted).
									SingleLine().Ellipsis("…").Tooltip(alt.Summary)
							}
						})
						if alt.Confidence != "" {
							components.Badge(c, components.BadgeOptions{Text: alt.Confidence, Variant: components.BadgeNeutral})
						}
					})
					if btn.Clicked() && m.Status != StatusBusy && props.OnSelectAlt != nil {
						components.EmitAudio(props.Sound, components.EventTick)
						props.OnSelectAlt(alt)
					}
				}
			})
		}

		// Footer actions (.primitive-card-footer with SignalMeter confidence indicator on the left).
		if m.Status != StatusDone && m.Status != StatusEmpty && m.Status != StatusError {
			components.CardFooter(c, "rec-footer", func() {
				ui.Row(c).AlignItems(ui.Center).Gap(theme.Space2).Children(func() {
					sig := resolveSignal(m.Primary)
					if sig > 0 {
						components.SignalMeter(c, components.SignalMeterOptions{
							Key:   "rec-sig",
							Level: sig,
							Max:   3,
						})
					}
					if len(m.Alternatives) > 0 && props.ShowAlts != nil {
						lbl := fmt.Sprintf("备选方案 (%d)", len(m.Alternatives))
						ic := icons.ChevronRight
						if showAlts {
							ic = icons.ChevronDown
						}
						components.Button(c, components.ButtonOptions{
							Key: "rec-toggle-alts", Label: lbl, Icon: ic, Variant: components.VariantSoft,
							Size: components.SizeCompact, Disabled: m.Status == StatusBusy, Sound: props.Sound,
							OnClick: func() { *props.ShowAlts = !*props.ShowAlts },
						})
					}
				})
				ui.Spacer(c)
				ui.Row(c).AlignItems(ui.Center).Gap(theme.Space1 + theme.SpaceHalf).Children(func() {
					if props.OnDismiss != nil {
						dl := m.DismissLabel
						if dl == "" {
							dl = "忽略"
						}
						components.Button(c, components.ButtonOptions{
							Key: "rec-dismiss", Label: dl, Variant: components.VariantGhost,
							Size: components.SizeCompact, Disabled: m.Status == StatusBusy,
							Sound: props.Sound, OnClick: props.OnDismiss,
						})
					}
					if props.OnAccept != nil {
						al := m.AcceptLabel
						if al == "" {
							al = "采纳建议"
						}
						components.Button(c, components.ButtonOptions{
							Key: "rec-accept", Label: al, Variant: components.VariantPrimary,
							Size: components.SizeCompact, Busy: m.Status == StatusBusy,
							Sound: props.Sound, OnClick: func() { props.OnAccept(m.Primary) },
						})
					}
				})
			})
		}
	})
	return card
}
