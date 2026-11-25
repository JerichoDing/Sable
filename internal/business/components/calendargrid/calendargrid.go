// Package calendargrid implements the Beautiful UI Calendar Grid component:
// Week view (multi-day lanes with Todo & Automation overlay and slot creation)
// and Month view (7-column day cells with event badges).
package calendargrid

import (
	"fmt"
	"sort"
	"time"

	"github.com/egoist/mygo/ui"

	"sable/internal/components"
	"sable/internal/theme"
)

// Mode selects Week or Month layout.
type Mode int

const (
	ModeWeek Mode = iota
	ModeMonth
)

// EntryKind distinguishes native events, due todos, and scheduled automations.
type EntryKind string

const (
	KindEvent      EntryKind = "event"
	KindTodo       EntryKind = "todo"
	KindAutomation EntryKind = "automation"
)

// Entry represents a single item placed on the calendar.
type Entry struct {
	ID        string
	Title     string
	Start     time.Time
	End       time.Time
	AllDay    bool
	Kind      EntryKind
	ColorIdx  int
	Selected  bool
}

// Model holds pure display data for calendargrid.
type Model struct {
	Key        string
	Mode       Mode
	AnchorDate time.Time // Monday of week or 1st of month
	Entries    []Entry
	Disabled   bool
}

// Props binds interactions.
type Props struct {
	Model          Model
	Sound          *components.AudioService
	OnModeChange   func(Mode)
	OnNavigate     func(nextAnchor time.Time)
	OnSelectEntry  func(entry Entry)
	OnCreateAtSlot func(start, end time.Time)
}

// ComputeLanes assigns non-overlapping lane indices to events within a day.
func ComputeLanes(entries []Entry) map[string]int {
	sorted := append([]Entry(nil), entries...)
	sort.Slice(sorted, func(i, j int) bool {
		if !sorted[i].Start.Equal(sorted[j].Start) {
			return sorted[i].Start.Before(sorted[j].Start)
		}
		return sorted[i].ID < sorted[j].ID
	})
	var laneEnds []time.Time
	lanes := make(map[string]int, len(sorted))
	for _, e := range sorted {
		placed := false
		for lane, end := range laneEnds {
			if !e.Start.Before(end) {
				laneEnds[lane] = e.End
				lanes[e.ID] = lane
				placed = true
				break
			}
		}
		if !placed {
			lanes[e.ID] = len(laneEnds)
			laneEnds = append(laneEnds, e.End)
		}
	}
	return lanes
}

// View renders the Beautiful UI Calendar Grid.
func View(c *ui.Context, props Props) ui.Element {
	p := theme.PaletteFor(c.Theme())
	m := props.Model
	key := m.Key
	if key == "" {
		key = "calgrid"
	}
	anchor := m.AnchorDate
	if anchor.IsZero() {
		anchor = time.Now()
	}

	root := ui.Column(c.Key(key)).FillWidth().Gap(theme.Space2).
		Padding(theme.Space3, theme.Space3).Radius(theme.RadiusCard).
		Background(p.Card).Border(theme.BorderHairline, p.Hairline)

	root.Children(func() {
		// Toolbar: Prev / Today / Next + Week/Month switcher.
		ui.Row(c.Key(key+"-bar")).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
			ui.Row(c.Key(key+"-nav")).Gap(theme.Space1).AlignItems(ui.Center).Children(func() {
				components.Button(c, components.ButtonOptions{
					Key:       key + "-prev",
					Label:     "上一期",
					AriaLabel: "上一周期",
					Variant:   components.VariantNeutral,
					Size:      components.SizeCompact,
					Disabled:  m.Disabled,
					Sound:     props.Sound,
					OnClick: func() {
						if props.OnNavigate != nil {
							if m.Mode == ModeMonth {
								props.OnNavigate(anchor.AddDate(0, -1, 0))
							} else {
								props.OnNavigate(anchor.AddDate(0, 0, -7))
							}
						}
					},
				})
				components.Button(c, components.ButtonOptions{
					Key:       key + "-next",
					Label:     "下一期",
					AriaLabel: "下一周期",
					Variant:   components.VariantNeutral,
					Size:      components.SizeCompact,
					Disabled:  m.Disabled,
					Sound:     props.Sound,
					OnClick: func() {
						if props.OnNavigate != nil {
							if m.Mode == ModeMonth {
								props.OnNavigate(anchor.AddDate(0, 1, 0))
							} else {
								props.OnNavigate(anchor.AddDate(0, 0, 7))
							}
						}
					},
				})
				ui.Text(c, anchor.Format("2006年01月")).FontSize(theme.FontSecondary).FontWeight(theme.WeightLabel).TextColor(p.Text)
			})

			selectedMode := int(m.Mode)
			if components.Segmented(c, &selectedMode, components.SegmentedOptions{
				Key:      key + "-mode",
				Labels:   []string{"周视图", "月视图"},
				Disabled: m.Disabled,
				Sound:    props.Sound,
			}) && props.OnModeChange != nil {
				props.OnModeChange(Mode(selectedMode))
			}
		})

		if m.Mode == ModeWeek {
			renderWeek(c, key, anchor, m, p, props)
		} else {
			renderMonth(c, key, anchor, m, p, props)
		}
	})
	return root
}

func renderWeek(c *ui.Context, key string, anchor time.Time, m Model, p theme.Palette, props Props) {
	offset := (int(anchor.Weekday()) + 6) % 7
	weekStart := time.Date(anchor.Year(), anchor.Month(), anchor.Day()-offset, 0, 0, 0, 0, anchor.Location())
	ui.Row(c.Key(key+"-week")).FillWidth().Gap(theme.Space1).Children(func() {
		for d := 0; d < 7; d++ {
			day := weekStart.AddDate(0, 0, d)
			var dayEntries []Entry
			for _, e := range m.Entries {
				if sameDay(e.Start, day) {
					dayEntries = append(dayEntries, e)
				}
			}
			colKey := fmt.Sprintf("%s-wd-%d", key, d)
			ui.Column(c.Key(colKey)).Grow(1).Basis(0).MinWidth(0).Gap(theme.Space1).
				Padding(theme.Space2, theme.Space1).Radius(theme.RadiusControl).
				Background(p.Inset).Border(theme.BorderHairline, p.LineSoft).Children(func() {
				ui.Row(c.Key(colKey+"-hdr")).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
					ui.Text(c, day.Format("01/02")).FontSize(theme.FontCaption).FontWeight(theme.WeightMedium).TextColor(p.Text)
					if props.OnCreateAtSlot != nil {
						components.Button(c, components.ButtonOptions{
							Key:       colKey + "-add",
							Label:     "+",
							AriaLabel: "在 " + day.Format("2006-01-02") + " 新建日程",
							Variant:   components.VariantGhost,
							Size:      components.SizeCompact,
							Disabled:  m.Disabled,
							Sound:     props.Sound,
							OnClick: func() {
								start := time.Date(day.Year(), day.Month(), day.Day(), 9, 0, 0, 0, day.Location())
								props.OnCreateAtSlot(start, start.Add(time.Hour))
							},
						})
					}
				})
				for _, e := range dayEntries {
					renderEntryChip(c, colKey+"-e-"+e.ID, e, m.Disabled, p, props)
				}
			})
		}
	})
}

func renderMonth(c *ui.Context, key string, anchor time.Time, m Model, p theme.Palette, props Props) {
	first := time.Date(anchor.Year(), anchor.Month(), 1, 0, 0, 0, 0, anchor.Location())
	offset := (int(first.Weekday()) + 6) % 7
	days := first.AddDate(0, 1, -1).Day()
	rows := (offset + days + 6) / 7
	for r := 0; r < rows; r++ {
		ui.Row(c.Key(fmt.Sprintf("%s-mr-%d", key, r))).FillWidth().Gap(theme.Space1).Children(func() {
			for col := 0; col < 7; col++ {
				dayNum := r*7 + col - offset + 1
				cellKey := fmt.Sprintf("%s-mc-%d-%d", key, r, col)
				if dayNum < 1 || dayNum > days {
					ui.Box(c.Key(cellKey)).Grow(1).Basis(0).MinWidth(0).MinHeight(theme.Space6)
					continue
				}
				day := time.Date(first.Year(), first.Month(), dayNum, 0, 0, 0, 0, first.Location())
				ui.Column(c.Key(cellKey)).Grow(1).Basis(0).MinWidth(0).Gap(theme.SpaceHalf).
					Padding(theme.Space1, theme.Space1).Radius(theme.RadiusControl).
					Background(p.Inset).Border(theme.BorderHairline, p.LineSoft).Children(func() {
					ui.Text(c, fmt.Sprintf("%d", dayNum)).FontSize(theme.FontCaption).TextColor(p.Muted)
					for _, e := range m.Entries {
						if sameDay(e.Start, day) {
							renderEntryChip(c, cellKey+"-e-"+e.ID, e, m.Disabled, p, props)
						}
					}
				})
			}
		})
	}
}

func renderEntryChip(c *ui.Context, key string, e Entry, disabled bool, p theme.Palette, props Props) {
	variant := components.VariantSoft
	if e.Selected {
		variant = components.VariantPrimary
	}
	label := e.Title
	if !e.AllDay && !e.Start.IsZero() {
		label = e.Start.Format("15:04") + " " + e.Title
	}
	components.Button(c, components.ButtonOptions{
		Key:       key,
		Label:     label,
		AriaLabel: e.Title,
		Variant:   variant,
		Size:      components.SizeCompact,
		FullWidth: true,
		Selected:  e.Selected,
		Disabled:  disabled,
		Sound:     props.Sound,
		OnClick: func() {
			if props.OnSelectEntry != nil {
				props.OnSelectEntry(e)
			}
		},
	})
}

func sameDay(a, b time.Time) bool {
	return a.Year() == b.Year() && a.Month() == b.Month() && a.Day() == b.Day()
}
