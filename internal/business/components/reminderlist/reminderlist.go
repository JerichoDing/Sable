// Package reminderlist implements the Beautiful UI Planning Reminder List:
// relative offset presets (On Time / -5m / -15m / -30m / -1h / -1d) and
// per-reminder Snooze, Acknowledge, and Delete actions.
package reminderlist

import (
	"github.com/egoist/mygo/ui"

	"sable/internal/components"
	"sable/internal/theme"
)

// Preset identifies a standard relative reminder offset in minutes.
type Preset struct {
	ID            string
	Label         string
	OffsetMinutes int
}

// DefaultPresets returns the 6 standard relative reminder presets.
func DefaultPresets() []Preset {
	return []Preset{
		{ID: "ontime", Label: "准时", OffsetMinutes: 0},
		{ID: "5m", Label: "提前 5 分钟", OffsetMinutes: 5},
		{ID: "15m", Label: "提前 15 分钟", OffsetMinutes: 15},
		{ID: "30m", Label: "提前 30 分钟", OffsetMinutes: 30},
		{ID: "1h", Label: "提前 1 小时", OffsetMinutes: 60},
		{ID: "1d", Label: "提前 1 天", OffsetMinutes: 1440},
	}
}

// Item describes one scheduled or fired reminder.
type Item struct {
	ID           string
	Title        string
	TimeLabel    string
	Status       string // "pending" | "fired" | "snoozed" | "acked"
	Acknowledged bool
}

// Model holds display state for reminderlist.
type Model struct {
	Key      string
	Title    string
	Items    []Item
	Disabled bool
}

// Props binds callbacks for adding presets, snoozing, acking, and removing.
type Props struct {
	Model       Model
	Sound       *components.AudioService
	OnAddPreset func(offsetMinutes int)
	OnSnooze    func(id string, minutes int)
	OnAck       func(id string)
	OnDelete    func(id string)
}

// View renders the Beautiful UI Reminder List component.
func View(c *ui.Context, props Props) ui.Element {
	p := theme.PaletteFor(c.Theme())
	m := props.Model
	key := m.Key
	if key == "" {
		key = "remlist"
	}

	root := ui.Column(c.Key(key)).FillWidth().Gap(theme.Space2).
		Padding(theme.Space3, theme.Space3).Radius(theme.RadiusCard).
		Background(p.Card).Border(theme.BorderHairline, p.Hairline)

	root.Children(func() {
		title := m.Title
		if title == "" {
			title = "提醒"
		}
		ui.Text(c, title).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).TextColor(p.Text)

		// Preset quick-add chips.
		if props.OnAddPreset != nil {
			ui.Row(c.Key(key+"-presets")).FillWidth().Wrap().Gap(theme.Space1).Children(func() {
				for _, pr := range DefaultPresets() {
					pr := pr
					components.Button(c, components.ButtonOptions{
						Key:       key + "-add-" + pr.ID,
						Label:     "+ " + pr.Label,
						AriaLabel: "添加提醒 " + pr.Label,
						Variant:   components.VariantSoft,
						Size:      components.SizeCompact,
						Disabled:  m.Disabled,
						Sound:     props.Sound,
						OnClick:   func() { props.OnAddPreset(pr.OffsetMinutes) },
					})
				}
			})
		}

		// Scheduled items.
		if len(m.Items) == 0 {
			ui.Text(c, "暂无提醒").FontSize(theme.FontCaption).TextColor(p.Muted)
			return
		}
		ui.Column(c.Key(key+"-items")).FillWidth().Gap(theme.Space1).Children(func() {
			for _, it := range m.Items {
				it := it
				rowKey := key + "-it-" + it.ID
				ui.Row(c.Key(rowKey)).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).
					Padding(theme.Space1+theme.SpaceHalf, theme.Space2).Radius(theme.RadiusControl).
					Background(p.Inset).Children(func() {
					ui.Column(c.Key(rowKey+"-info")).Gap(theme.SpaceHalf).Grow(1).Basis(0).MinWidth(0).Children(func() {
						label := it.TimeLabel
						if it.Title != "" {
							label = it.Title + " · " + it.TimeLabel
						}
						ui.Text(c, label).FontSize(theme.FontSecondary).TextColor(p.Text)
						if it.Status != "" {
							variant := components.BadgeNeutral
							if it.Status == "fired" {
								variant = components.BadgeWarning
							}
							components.Badge(c, components.BadgeOptions{
								Text:    it.Status,
								Variant: variant,
								Pill:    true,
							})
						}
					})
					ui.Row(c.Key(rowKey+"-acts")).Gap(theme.Space1).AlignItems(ui.Center).Children(func() {
						if props.OnSnooze != nil && !it.Acknowledged {
							components.Button(c, components.ButtonOptions{
								Key:       rowKey + "-snooze",
								Label:     "稍后 10m",
								AriaLabel: "推迟提醒 " + it.ID,
								Variant:   components.VariantNeutral,
								Size:      components.SizeCompact,
								Disabled:  m.Disabled,
								Sound:     props.Sound,
								OnClick:   func() { props.OnSnooze(it.ID, 10) },
							})
						}
						if props.OnAck != nil && !it.Acknowledged {
							components.Button(c, components.ButtonOptions{
								Key:       rowKey + "-ack",
								Label:     "知道了",
								AriaLabel: "确认提醒 " + it.ID,
								Variant:   components.VariantPrimary,
								Size:      components.SizeCompact,
								Disabled:  m.Disabled,
								Sound:     props.Sound,
								OnClick:   func() { props.OnAck(it.ID) },
							})
						}
						if props.OnDelete != nil {
							components.Button(c, components.ButtonOptions{
								Key:       rowKey + "-del",
								Label:     "删除",
								AriaLabel: "删除提醒 " + it.ID,
								Variant:   components.VariantGhost,
								Size:      components.SizeCompact,
								Disabled:  m.Disabled,
								Sound:     props.Sound,
								OnClick:   func() { props.OnDelete(it.ID) },
							})
						}
					})
				})
			}
		})
	})
	return root
}
