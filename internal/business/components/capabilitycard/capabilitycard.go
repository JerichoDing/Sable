// Package capabilitycard implements the Beautiful UI unified Capability Card
// for MCP servers, Skills, and CLI integrations: status pulse dot, last test
// result, tool/usage counts, update badge, enable switch, and action buttons.
package capabilitycard

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"sable/internal/components"
	"sable/internal/theme"
)

// Kind identifies which capability domain the card represents.
type Kind string

const (
	KindMCP   Kind = "mcp"
	KindSkill Kind = "skill"
	KindCLI   Kind = "cli"
)

// Status represents the runtime health of a capability.
type Status string

const (
	StatusOK       Status = "ok"
	StatusError    Status = "error"
	StatusDisabled Status = "disabled"
	StatusNeedsAuth Status = "needs_auth"
)

// Model holds pure display data for capabilitycard.
type Model struct {
	ID              string
	Kind            Kind
	Name            string
	Description     string
	ScopeLabel      string // e.g. "全局" / "项目" / "内置"
	Status          Status
	StatusMessage   string
	Enabled         bool
	CanToggle       bool
	CoreProtected   bool
	ToolCount       int
	UsageCount      int
	HasUpdate       bool
	Busy            bool
	Disabled        bool
}

// Props binds interactive callbacks.
type Props struct {
	Model      Model
	Sound      *components.AudioService
	OnToggle   func(id string, enabled bool)
	OnTest     func(id string)
	OnEdit     func(id string)
	OnUpdate   func(id string)
	OnPromote  func(id string) // Promote personal MCP/Skill into team library
	OnDelete   func(id string)
}

// View renders the Beautiful UI unified Capability Card.
func View(c *ui.Context, props Props) ui.Element {
	p := theme.PaletteFor(c.Theme())
	m := props.Model
	key := "capcard-" + string(m.Kind) + "-" + m.ID

	card := ui.Column(c.Key(key)).FillWidth().Gap(theme.Space2).
		Padding(theme.Space3, theme.Space3).Radius(theme.RadiusCard).
		Background(p.Card).Border(theme.BorderHairline, p.Hairline)

	card.Children(func() {
		// Top row: pulse dot + title + badges + enable switch.
		ui.Row(c.Key(key+"-top")).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(theme.Space2).Children(func() {
			ui.Row(c.Key(key+"-hdr")).AlignItems(ui.Center).Gap(theme.Space2).Grow(1).Basis(0).MinWidth(0).Children(func() {
				dotColor := p.Muted
				active := false
				switch m.Status {
				case StatusOK:
					dotColor = p.Success
					active = true
				case StatusError:
					dotColor = p.Danger
				case StatusNeedsAuth:
					dotColor = p.Warning
				}
				components.StatusPulseDot(c, components.StatusPulseOptions{Color: dotColor, Live: active})
				ui.Text(c, m.Name).FontSize(theme.FontBody).FontWeight(theme.WeightLabel).TextColor(p.Text)
				if m.ScopeLabel != "" {
					components.Badge(c, components.BadgeOptions{Text: m.ScopeLabel, Variant: components.BadgeNeutral, Pill: true})
				}
				if m.HasUpdate {
					components.Badge(c, components.BadgeOptions{Text: "有更新", Variant: components.BadgeAccent, Pill: true})
				}
				if m.CoreProtected {
					components.Badge(c, components.BadgeOptions{Text: "核心", Variant: components.BadgeSecondary, Pill: true})
				}
			})

			if m.CanToggle && props.OnToggle != nil {
				en := m.Enabled
				components.Switch(c, &en, components.SwitchOptions{
					Key:       key + "-sw",
					Label: "启用 " + m.Name,
					Disabled:  m.Disabled || m.Busy || m.CoreProtected,
					Sound:     props.Sound,
					OnChange: func(next bool) {
						props.OnToggle(m.ID, next)
					},
				})
			}
		})

		if m.Description != "" {
			ui.Text(c, m.Description).FontSize(theme.FontSecondary).TextColor(p.Muted)
		}

		// Telemetry / test result meta line.
		if m.StatusMessage != "" || m.ToolCount > 0 || m.UsageCount > 0 {
			ui.Row(c.Key(key+"-meta")).FillWidth().Wrap().Gap(theme.Space1).AlignItems(ui.Center).Children(func() {
				if m.ToolCount > 0 {
					components.Badge(c, components.BadgeOptions{
						Text:    fmt.Sprintf("%d 工具", m.ToolCount),
						Variant: components.BadgeNeutral,
						Pill:    true,
					})
				}
				if m.UsageCount > 0 {
					components.Badge(c, components.BadgeOptions{
						Text:    fmt.Sprintf("已使用 %d 次", m.UsageCount),
						Variant: components.BadgeNeutral,
						Pill:    true,
					})
				}
				if m.StatusMessage != "" {
					color := p.Muted
					if m.Status == StatusError {
						color = p.Danger
					} else if m.Status == StatusNeedsAuth {
						color = p.Warning
					}
					ui.Text(c, m.StatusMessage).FontSize(theme.FontCaption).TextColor(color)
				}
			})
		}

		// Action buttons.
		ui.Row(c.Key(key+"-acts")).FillWidth().Wrap().Gap(theme.Space1).Children(func() {
			if props.OnTest != nil {
				components.Button(c, components.ButtonOptions{
					Key:       key + "-test",
					Label:     "试连",
					AriaLabel: "测试连接 " + m.Name,
					Variant:   components.VariantSoft,
					Size:      components.SizeCompact,
					Busy:      m.Busy,
					Disabled:  m.Disabled || m.Busy,
					Sound:     props.Sound,
					OnClick:   func() { props.OnTest(m.ID) },
				})
			}
			if props.OnEdit != nil {
				components.Button(c, components.ButtonOptions{
					Key:       key + "-edit",
					Label:     "编辑",
					AriaLabel: "编辑 " + m.Name,
					Variant:   components.VariantNeutral,
					Size:      components.SizeCompact,
					Disabled:  m.Disabled,
					Sound:     props.Sound,
					OnClick:   func() { props.OnEdit(m.ID) },
				})
			}
			if m.HasUpdate && props.OnUpdate != nil {
				components.Button(c, components.ButtonOptions{
					Key:       key + "-update",
					Label:     "更新",
					AriaLabel: "从源更新 " + m.Name,
					Variant:   components.VariantPrimary,
					Size:      components.SizeCompact,
					Disabled:  m.Disabled || m.Busy,
					Sound:     props.Sound,
					OnClick:   func() { props.OnUpdate(m.ID) },
				})
			}
			if props.OnPromote != nil {
				components.Button(c, components.ButtonOptions{
					Key:       key + "-promote",
					Label:     "复制到团队",
					AriaLabel: "复制 " + m.Name + " 到团队能力库",
					Variant:   components.VariantGhost,
					Size:      components.SizeCompact,
					Disabled:  m.Disabled,
					Sound:     props.Sound,
					OnClick:   func() { props.OnPromote(m.ID) },
				})
			}
			if props.OnDelete != nil && !m.CoreProtected {
				components.Button(c, components.ButtonOptions{
					Key:       key + "-del",
					Label:     "删除",
					AriaLabel: "删除 " + m.Name,
					Variant:   components.VariantGhost,
					Size:      components.SizeCompact,
					Disabled:  m.Disabled || m.Busy,
					Sound:     props.Sound,
					OnClick:   func() { props.OnDelete(m.ID) },
				})
			}
		})
	})
	return card
}
