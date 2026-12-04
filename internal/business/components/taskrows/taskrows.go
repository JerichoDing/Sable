// Package taskrows implements the Beautiful UI Task Rows (List) business
// component: stable-keyed hierarchical task rows with real status/progress,
// expandable sub-steps, and retry/cancel/detail actions.
package taskrows

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/theme"
)

// Status describes a real task execution state.
type Status int

const (
	StatusRunning Status = iota
	StatusDone
	StatusFailed
	StatusWaiting
	StatusCancelled
)

// Step represents a nested child step inside a TaskRow.
type Step struct {
	ID     string
	Title  string
	Status Status
	Meta   string
}

// Row describes a single top-level task item with a stable ID.
type Row struct {
	ID          string
	Title       string
	Subtitle    string
	Meta        string
	Status      Status
	HasProgress bool
	Progress    float32 // 0..1 when HasProgress is true
	ErrorText   string
	Steps       []Step
	ActionLabel string
	CanRetry    bool
	CanCancel   bool
}

// Model holds pure display data for Task Rows (List).
type Model struct {
	Key        string
	Title      string
	Rows       []Row
	EmptyTitle string
	EmptyHint  string
}

// Props binds the model, controlled expansion map, and callbacks.
type Props struct {
	Model       Model
	ExpandedIDs map[string]bool // Keyed by stable Row.ID so reorders never scramble state
	Sound       *components.AudioService
	OnToggle    func(id string, expanded bool)
	OnSelect    func(row Row)
	OnAction    func(row Row)
	OnRetry     func(row Row)
	OnCancel    func(row Row)
}

// View renders the Beautiful UI Task Rows (List) component.
func View(c *ui.Context, props Props) ui.Element {
	p := theme.PaletteFor(c.Theme())
	m := props.Model
	ctx := c
	if m.Key != "" {
		ctx = c.Key(m.Key)
	}

	root := ui.Column(ctx).FillWidth().Radius(theme.RadiusCard).
		Background(p.Card).Border(theme.BorderHairline, p.Hairline).Clip()
	root.Children(func() {
		if m.Title != "" {
			ui.Row(c.Key("tr-hdr")).FillWidth().Padding(theme.Space2+theme.SpaceHalf, theme.Space3).
				AlignItems(ui.Center).Justify(ui.SpaceBetween).
				BorderWidth(0, 0, theme.BorderHairline, 0).BorderColor(p.LineSoft).Children(func() {
				ui.Text(c, m.Title).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).TextColor(p.Text)
				components.Badge(c, components.BadgeOptions{Text: fmt.Sprintf("%d", len(m.Rows)), Variant: components.BadgeNeutral, Pill: true})
			})
		}

		if len(m.Rows) == 0 {
			emptyTitle := m.EmptyTitle
			if emptyTitle == "" {
				emptyTitle = "暂无任务"
			}
			ui.Column(c.Key("tr-empty")).FillWidth().Padding(theme.Space5).Gap(theme.Space1).
				AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				ui.Icon(c, icons.TaskList).Size(theme.IconNav, theme.IconNav).TextColor(p.Muted)
				ui.Text(c, emptyTitle).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).TextColor(p.Text)
				if m.EmptyHint != "" {
					ui.Text(c, m.EmptyHint).FontSize(theme.FontCaption).TextColor(p.Muted).Wrap()
				}
			})
			return
		}

		for i, row := range m.Rows {
			row := row
			rowID := row.ID
			if rowID == "" {
				rowID = fmt.Sprintf("row-%d", i)
			}
			expanded := props.ExpandedIDs != nil && props.ExpandedIDs[rowID]
			hasBody := len(row.Steps) > 0 || row.ErrorText != ""

			itemWrap := ui.Column(c.Key("tr-" + rowID)).FillWidth()
			if i > 0 {
				itemWrap.BorderWidth(theme.BorderHairline, 0, 0, 0).BorderColor(p.LineSoft)
			}
			itemWrap.Children(func() {
				headerRow := ui.Row(c.Key("row-hdr")).FillWidth().MinHeight(44).
					Padding(theme.Space1, theme.Space3).Gap(theme.Space2).AlignItems(ui.Center)
				headerRow.Children(func() {
					btn := ui.ButtonBase(c.Key("btn")).Grow(1).Basis(0).MinWidth(0).MinHeight(theme.ControlHeightPill).
						Padding(theme.Space1, theme.Space1).Gap(theme.Space2 + theme.SpaceHalf).
						Radius(theme.RadiusControl).AlignItems(ui.Center).Label(row.Title)
					if hasBody {
						btn.Role(ui.RoleDisclosure).Expanded(expanded)
					}
					bg := ui.Transparent
					if btn.Pressed() {
						bg = p.Press
					} else if btn.Hovered() {
						bg = p.Hover
					}
					btn.Background(components.ColorFade(c, btn, "tr-bg", bg))
					btn.Children(func() {
						renderTaskGlyph(c, row.Status, p)
						ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(theme.SpaceHalf).Children(func() {
							ui.Text(c, row.Title).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).
								TextColor(p.Text).SingleLine().Ellipsis("…").Tooltip(row.Title)
							if row.Subtitle != "" {
								ui.Text(c, row.Subtitle).FontSize(theme.FontCaption).TextColor(p.Muted).
									SingleLine().Ellipsis("…").Tooltip(row.Subtitle)
							}
						})
						if row.HasProgress && row.Status == StatusRunning {
							ui.Box(c).Width(72).Shrink(0).Children(func() {
								components.Progress(c, components.ProgressOptions{
									Key: "p-" + rowID, Value: row.Progress, Determinate: false, Label: row.Title,
								})
							})
						}
						if row.Meta != "" {
							ui.Text(c, row.Meta).FontSize(theme.FontCaption).Font("monospace").
								TextColor(p.Muted).SingleLine().Shrink(0)
						}
						renderStatusBadge(c, row.Status)
						if hasBody {
							chev := ui.Icon(c, icons.ChevronRight).Size(theme.IconXS, theme.IconXS).Shrink(0).TextColor(p.Muted)
							angle := float32(0)
							if expanded {
								angle = 90
							}
							chev.Rotate(angle)
						}
					})
					if btn.Clicked() {
						if hasBody {
							next := !expanded
							if props.ExpandedIDs != nil {
								props.ExpandedIDs[rowID] = next
							}
							if next {
								components.EmitAudio(props.Sound, components.EventPress)
							} else {
								components.EmitAudio(props.Sound, components.EventRelease)
							}
							if props.OnToggle != nil {
								props.OnToggle(rowID, next)
							}
						} else {
							components.EmitAudio(props.Sound, components.EventPress)
						}
						if props.OnSelect != nil {
							props.OnSelect(row)
						}
					}
					if row.ActionLabel != "" && props.OnAction != nil {
						components.Button(c, components.ButtonOptions{Key: "action-" + rowID, Label: row.ActionLabel, AriaLabel: row.ActionLabel + " · " + row.Title, Size: components.SizeCompact, Variant: components.VariantNeutral, Sound: props.Sound, OnClick: func() { props.OnAction(row) }})
					}
					if row.Status == StatusFailed && row.CanRetry && props.OnRetry != nil {
						components.Button(c, components.ButtonOptions{
							Key: "retry-" + rowID, Label: "重试", Variant: components.VariantNeutral,
							Size: components.SizeCompact, Sound: props.Sound,
							OnClick: func() { props.OnRetry(row) },
						})
					}
					if row.Status == StatusRunning && row.CanCancel && props.OnCancel != nil {
						components.Button(c, components.ButtonOptions{
							Key: "cancel-" + rowID, Label: "取消", Variant: components.VariantGhost,
							Size: components.SizeCompact, Sound: props.Sound,
							OnClick: func() { props.OnCancel(row) },
						})
					}
				})

				if expanded && hasBody {
					ui.Column(c.Key("body")).FillWidth().
						Padding(theme.Space1, theme.Space3, theme.Space3, theme.Space6).
						Gap(theme.Space1 + theme.SpaceHalf).Background(p.Inset).Children(func() {
						if row.ErrorText != "" {
							ui.Text(c, row.ErrorText).FontSize(theme.FontCaption).TextColor(p.Danger).Wrap()
						}
						for j, st := range row.Steps {
							sk := st.ID
							if sk == "" {
								sk = fmt.Sprintf("s-%d", j)
							}
							ui.Row(c.Key(sk)).FillWidth().Gap(theme.Space2).AlignItems(ui.Center).Children(func() {
								renderTaskGlyph(c, st.Status, p)
								ui.Text(c, st.Title).FontSize(theme.FontCaption).TextColor(p.Text).
									Grow(1).MinWidth(0).SingleLine().Ellipsis("…").Tooltip(st.Title)
								if st.Meta != "" {
									ui.Text(c, st.Meta).FontSize(theme.FontCaption).Font("monospace").
										TextColor(p.Muted).SingleLine().Shrink(0)
								}
							})
						}
					})
				}
			})
		}
	})
	return root
}

func renderTaskGlyph(c *ui.Context, st Status, p theme.Palette) {
	switch st {
	case StatusRunning:
		components.Spinner(c, theme.IconSmall, true, p.AccentInk)
	case StatusDone:
		ui.Icon(c, icons.CheckCircle).Size(theme.IconSmall, theme.IconSmall).Shrink(0).TextColor(p.Success)
	case StatusFailed:
		ui.Icon(c, icons.AlertCircle).Size(theme.IconSmall, theme.IconSmall).Shrink(0).TextColor(p.Danger)
	case StatusCancelled:
		ui.Icon(c, icons.Stop).Size(theme.IconSmall, theme.IconSmall).Shrink(0).TextColor(p.Muted)
	default:
		ui.Icon(c, icons.Clock).Size(theme.IconSmall, theme.IconSmall).Shrink(0).TextColor(p.Warning)
	}
}

func renderStatusBadge(c *ui.Context, st Status) {
	switch st {
	case StatusRunning:
		components.Badge(c, components.BadgeOptions{Text: "运行中", Variant: components.BadgeAccent, Pill: true})
	case StatusDone:
		components.Badge(c, components.BadgeOptions{Text: "已完成", Variant: components.BadgeSuccess, Pill: true})
	case StatusFailed:
		components.Badge(c, components.BadgeOptions{Text: "失败", Variant: components.BadgeDanger, Pill: true})
	case StatusCancelled:
		components.Badge(c, components.BadgeOptions{Text: "已取消", Variant: components.BadgeNeutral, Pill: true})
	default:
		components.Badge(c, components.BadgeOptions{Text: "等待中", Variant: components.BadgeWarning, Pill: true})
	}
}
