// Package datetimepicker implements the Beautiful UI Date/Time Picker for
// planning items: quick presets (Today / Tomorrow / Next Monday / Clear),
// a mini calendar month grid, and an optional time-of-day toggle (default 23:59).
package datetimepicker

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"

	"sable/internal/components"
	"sable/internal/theme"
)

// Model holds the controlled picker state.
type Model struct {
	Key      string
	Value    *time.Time // nil means no due date
	Month    time.Time  // visible calendar month (defaults to Value or Now)
	Now      time.Time  // injected clock for deterministic tests
	HasTime  bool
	Hour     int
	Minute   int
	Disabled bool
}

// Props binds the model and selection callbacks.
type Props struct {
	Model         Model
	Sound         *components.AudioService
	OnChange      func(*time.Time)
	OnMonthChange func(time.Time)
	OnToggleTime  func(bool)
}

// NextMonday returns the upcoming Monday at 23:59 relative to now.
func NextMonday(now time.Time) time.Time {
	wd := int(now.Weekday())
	days := (8 - wd) % 7
	if days == 0 {
		days = 7
	}
	d := now.AddDate(0, 0, days)
	return time.Date(d.Year(), d.Month(), d.Day(), 23, 59, 0, 0, now.Location())
}

// View renders the Beautiful UI Date/Time Picker.
func View(c *ui.Context, props Props) ui.Element {
	p := theme.PaletteFor(c.Theme())
	m := props.Model
	key := m.Key
	if key == "" {
		key = "dtpicker"
	}
	now := m.Now
	if now.IsZero() {
		now = time.Now()
	}
	month := m.Month
	if month.IsZero() {
		if m.Value != nil {
			month = *m.Value
		} else {
			month = now
		}
	}
	hour, minute := m.Hour, m.Minute
	if !m.HasTime {
		hour, minute = 23, 59
	}

	root := ui.Column(c.Key(key)).FillWidth().Gap(theme.Space2).
		Padding(theme.Space3, theme.Space3).Radius(theme.RadiusCard).
		Background(p.Card).Border(theme.BorderHairline, p.Hairline)

	root.Children(func() {
		// Quick presets row.
		ui.Row(c.Key(key + "-presets")).FillWidth().Wrap().Gap(theme.Space1).Children(func() {
			today := time.Date(now.Year(), now.Month(), now.Day(), hour, minute, 0, 0, now.Location())
			tomorrow := today.AddDate(0, 0, 1)
			nextMon := NextMonday(now)
			presets := []struct {
				id    string
				label string
				val   *time.Time
			}{
				{"today", "今天", &today},
				{"tomorrow", "明天", &tomorrow},
				{"nextmon", "下周一", &nextMon},
				{"clear", "无日期", nil},
			}
			for _, pr := range presets {
				pr := pr
				components.Button(c, components.ButtonOptions{
					Key:      key + "-p-" + pr.id,
					Label:    pr.label,
					Variant:  components.VariantSoft,
					Size:     components.SizeCompact,
					Disabled: m.Disabled,
					Sound:    props.Sound,
					OnClick: func() {
						if props.OnChange != nil {
							props.OnChange(pr.val)
						}
					},
				})
			}
		})

		// Month navigation header.
		firstOfMonth := time.Date(month.Year(), month.Month(), 1, 0, 0, 0, 0, now.Location())
		ui.Row(c.Key(key + "-mhdr")).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
			components.Button(c, components.ButtonOptions{
				Key:       key + "-prev",
				Label:     "‹",
				AriaLabel: "上个月",
				Variant:   components.VariantGhost,
				Size:      components.SizeCompact,
				Disabled:  m.Disabled,
				Sound:     props.Sound,
				OnClick: func() {
					if props.OnMonthChange != nil {
						props.OnMonthChange(firstOfMonth.AddDate(0, -1, 0))
					}
				},
			})
			ui.Text(c, firstOfMonth.Format("2006年01月")).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).TextColor(p.Text)
			components.Button(c, components.ButtonOptions{
				Key:       key + "-next",
				Label:     "›",
				AriaLabel: "下个月",
				Variant:   components.VariantGhost,
				Size:      components.SizeCompact,
				Disabled:  m.Disabled,
				Sound:     props.Sound,
				OnClick: func() {
					if props.OnMonthChange != nil {
						props.OnMonthChange(firstOfMonth.AddDate(0, 1, 0))
					}
				},
			})
		})

		// Weekday header + mini grid.
		weekdays := []string{"一", "二", "三", "四", "五", "六", "日"}
		ui.Row(c.Key(key + "-wd")).FillWidth().Justify(ui.SpaceBetween).Children(func() {
			for _, w := range weekdays {
				ui.Text(c, w).FontSize(theme.FontCaption).TextColor(p.Muted).Grow(1).Basis(0).MinWidth(0)
			}
		})

		// Compute Monday-based offset (0..6).
		offset := (int(firstOfMonth.Weekday()) + 6) % 7
		daysInMonth := firstOfMonth.AddDate(0, 1, -1).Day()
		totalCells := offset + daysInMonth
		rows := (totalCells + 6) / 7
		for r := 0; r < rows; r++ {
			ui.Row(c.Key(fmt.Sprintf("%s-r-%d", key, r))).FillWidth().Gap(theme.SpaceHalf).Children(func() {
				for col := 0; col < 7; col++ {
					dayNum := r*7 + col - offset + 1
					if dayNum < 1 || dayNum > daysInMonth {
						ui.Box(c.Key(fmt.Sprintf("%s-empty-%d-%d", key, r, col))).Grow(1).Basis(0).MinWidth(0).Height(theme.Space6)
						continue
					}
					d := time.Date(firstOfMonth.Year(), firstOfMonth.Month(), dayNum, hour, minute, 0, 0, now.Location())
					selected := m.Value != nil && sameDay(*m.Value, d)
					variant := components.VariantGhost
					if selected {
						variant = components.VariantPrimary
					}
					components.Button(c, components.ButtonOptions{
						Key:       fmt.Sprintf("%s-d-%d", key, dayNum),
						Label:     fmt.Sprintf("%d", dayNum),
						AriaLabel: d.Format("2006-01-02"),
						Variant:   variant,
						Size:      components.SizeCompact,
						Selected:  selected,
						Disabled:  m.Disabled,
						Sound:     props.Sound,
						OnClick: func() {
							if props.OnChange != nil {
								v := d
								props.OnChange(&v)
							}
						},
					}).Grow(1).Basis(0).MinWidth(0)
				}
			})
		}

		// Optional explicit time toggle.
		if props.OnToggleTime != nil {
			ui.Row(c.Key(key + "-time-row")).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
				label := "默认当天 23:59"
				if m.HasTime {
					label = fmt.Sprintf("时间 %02d:%02d", hour, minute)
				}
				ui.Text(c, label).FontSize(theme.FontCaption).TextColor(p.Muted)
				hasTime := m.HasTime
				components.Switch(c, &hasTime, components.SwitchOptions{
					Key:      key + "-time-sw",
					Label:    "指定具体时间",
					Disabled: m.Disabled,
					Sound:    props.Sound,
					OnChange: func(on bool) {
						if props.OnToggleTime != nil {
							props.OnToggleTime(on)
						}
					},
				})
			})
		}
	})
	return root
}

func sameDay(a, b time.Time) bool {
	return a.Year() == b.Year() && a.Month() == b.Month() && a.Day() == b.Day()
}
