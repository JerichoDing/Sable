// Package todorow implements the Beautiful UI Planning Todo Row component:
// completion checkbox, priority color indicator, due pill with overdue Danger
// semantics, group/external-source badges, and inline quick actions.
package todorow

import (
	"github.com/egoist/mygo/ui"

	"sable/internal/components"
	"sable/internal/theme"
)

// Priority indicates visual urgency of a task.
type Priority string

const (
	PriorityNone   Priority = ""
	PriorityLow    Priority = "low"
	PriorityMedium Priority = "medium"
	PriorityHigh   Priority = "high"
)

// Model holds pure display data for a single Todo row.
type Model struct {
	ID            string
	Title         string
	NotePreview   string
	Completed     bool
	Priority      Priority
	DueLabel      string
	Overdue       bool
	GroupName     string
	ExternalBadge string // e.g. "Apple Reminders"
	Selected      bool
	Focus         bool
	Busy          bool
	Disabled      bool
}

// Props binds display data and interactions.
type Props struct {
	Model          Model
	Sound          *components.AudioService
	OnToggle       func(id string, completed bool)
	OnSelect       func(id string)
	OnRunWithAgent func(id string)
	OnDelete       func(id string)
	DeletePopover  func(ui.Element)
}

// View renders a Beautiful UI Todo row.
func View(c *ui.Context, props Props) ui.Element {
	p := theme.PaletteFor(c.Theme())
	m := props.Model
	key := "todorow-" + m.ID

	card := ui.Row(c.Key(key)).FillWidth().AlignItems(ui.Center).Gap(theme.Space2).
		Padding(theme.Space2, theme.Space3).Radius(theme.RadiusControl)

	bg := p.Card
	border := p.LineSoft
	if m.Selected {
		bg = p.AccentTint
		border = p.AccentBorder
	}
	card.Background(bg).Border(theme.BorderHairline, border)

	card.Children(func() {
		// Priority bar.
		if dotColor, ok := priorityColor(m.Priority, p); ok {
			ui.Box(c.Key(key+"-pri")).Size(theme.Space1, theme.Space4).Radius(theme.RadiusPill).Background(dotColor)
		}

		// Completion checkbox.
		checked := m.Completed
		components.Checkbox(c, &checked, components.CheckboxOptions{
			Key:      key + "-chk",
			Label:    "完成任务 " + m.Title,
			IconOnly: true,
			Disabled: m.Disabled || m.Busy,
			Sound:    props.Sound,
			OnChange: func(next bool) {
				if props.OnToggle != nil {
					props.OnToggle(m.ID, next)
				}
			},
		})

		// Main clickable content area.
		body := ui.ButtonBase(c.Key(key+"-select")).Label(m.Title).Grow(1).Basis(0).MinWidth(0).FillWidth().
			Padding(theme.SpaceHalf, theme.Space1).Radius(theme.RadiusControl).
			AccessSelected(m.Selected).Disabled(m.Disabled).Background(ui.Transparent)
		body.Expanded(m.Selected)
		if m.Focus {
			body.Focus().ScrollIntoView()
		}
		if !m.Selected && body.Hovered() {
			body.Background(p.Hover)
		}
		body.Children(func() {
			ui.Column(c.Key(key + "-col")).FillWidth().Gap(theme.SpaceHalf).Children(func() {
				titleColor := p.Text
				if m.Completed {
					titleColor = p.Muted
				}
				ui.Text(c, m.Title).FontSize(theme.FontBody).FontWeight(theme.WeightMedium).TextColor(titleColor)
				if m.NotePreview != "" {
					ui.Text(c, m.NotePreview).FontSize(theme.FontCaption).TextColor(p.Muted)
				}
				if m.DueLabel != "" || m.GroupName != "" || m.ExternalBadge != "" {
					ui.Row(c.Key(key + "-meta")).Wrap().Gap(theme.Space1).AlignItems(ui.Center).Children(func() {
						if m.DueLabel != "" {
							variant := components.BadgeNeutral
							if m.Overdue && !m.Completed {
								variant = components.BadgeDanger
							}
							components.Badge(c, components.BadgeOptions{
								Text:    m.DueLabel,
								Variant: variant,
								Pill:    true,
							})
						}
						if m.GroupName != "" {
							components.Badge(c, components.BadgeOptions{
								Text:    m.GroupName,
								Variant: components.BadgeNeutral,
								Pill:    true,
							})
						}
						if m.ExternalBadge != "" {
							components.Badge(c, components.BadgeOptions{
								Text:    m.ExternalBadge,
								Variant: components.BadgeAccent,
								Pill:    true,
							})
						}
					})
				}
			})
		})
		if body.Clicked() && !m.Disabled && props.OnSelect != nil {
			components.EmitAudio(props.Sound, components.EventPress)
			props.OnSelect(m.ID)
		}

		// Quick actions.
		if props.OnRunWithAgent != nil {
			components.Button(c, components.ButtonOptions{
				Key:       key + "-agent",
				Label:     "交给 Agent",
				AriaLabel: "用 Agent 完成 " + m.Title,
				Variant:   components.VariantSoft,
				Size:      components.SizeCompact,
				Disabled:  m.Disabled || m.Busy,
				Sound:     props.Sound,
				OnClick:   func() { props.OnRunWithAgent(m.ID) },
			})
		}
		if props.OnDelete != nil {
			anchor := components.Button(c, components.ButtonOptions{
				Key:       key + "-del",
				Label:     "删除",
				AriaLabel: "删除任务 " + m.Title,
				Variant:   components.VariantGhost,
				Size:      components.SizeCompact,
				Disabled:  m.Disabled || m.Busy,
				Sound:     props.Sound,
				OnClick:   func() { props.OnDelete(m.ID) },
			})
			if props.DeletePopover != nil {
				props.DeletePopover(anchor)
			}
		}
	})
	return card
}

func priorityColor(pri Priority, p theme.Palette) (ui.Color, bool) {
	switch pri {
	case PriorityHigh:
		return p.Danger, true
	case PriorityMedium:
		return p.Warning, true
	case PriorityLow:
		return p.Accent, true
	default:
		return ui.Color{}, false
	}
}
