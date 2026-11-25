// Package insight implements the Beautiful UI Insight Cards business component:
// paginated summary cards with large tabular metrics, optional delta badge,
// optional real trend chart (strictly omitted unless caller supplies real
// Series points — never fabricates curves from totals), keyboard point
// inspection with dark tooltip, and follow-up actions.
package insight

import (
	"fmt"
	"math"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/components"
	"mygo-pilot/internal/icons"
	"mygo-pilot/internal/theme"
)

// DataPoint represents one verified observation on a trend chart.
type DataPoint struct {
	Label string
	Value float64
	Unit  string
}

// Card represents a single page inside Insight Cards.
type Card struct {
	ID            string
	Title         string
	Metric        string // Primary formatted metric (e.g. "$12.40" or "1.42M tokens")
	Delta         string // Optional delta badge (e.g. "+14%" or "-8%")
	DeltaPositive bool
	Summary       string
	Series        []DataPoint // Optional real time series; len < 2 omits chart cleanly
	FollowUpLabel string
}

// Model holds pure display data for Insight Cards.
type Model struct {
	Key        string
	Header     string // e.g. "用量洞察"
	Cards      []Card
	ErrorText  string
	EmptyTitle string
	EmptyHint  string
}

// Props binds controlled page index, active chart point index, and callbacks.
type Props struct {
	Model         Model
	PageIndex     *int
	SelectedPoint *int // Optional keyboard-inspectable data point index
	Sound         *components.AudioService
	OnPageChange  func(index int)
	OnFollowUp    func(card Card)
	OnRetry       func()
}

// View renders the Beautiful UI Insight Cards component.
func View(c *ui.Context, props Props) ui.Element {
	p := theme.PaletteFor(c.Theme())
	m := props.Model
	ctx := c
	if m.Key != "" {
		ctx = c.Key(m.Key)
	}
	header := m.Header
	if header == "" {
		header = "洞察分析"
	}

	cardEl := components.Box(ctx, components.SurfaceOptions{
		Tone:      components.SurfaceToneCard,
		Elevation: components.ElevationCard,
		Padding:   theme.Space4,
		Gap:       theme.Space3,
		Label:     header,
	}, func() {
		if m.ErrorText != "" {
			ui.Row(c.Key("ins-err")).FillWidth().Padding(theme.Space2).Gap(theme.Space2).
				Radius(theme.RadiusChip).Background(p.DangerTint).Border(theme.BorderHairline, p.DangerBorder).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icons.AlertCircle).Size(theme.IconSmall, theme.IconSmall).Shrink(0).TextColor(p.Danger)
				ui.Text(c, m.ErrorText).FontSize(theme.FontSecondary).TextColor(p.Danger).Wrap().Grow(1).MinWidth(0)
				if props.OnRetry != nil {
					components.Button(c, components.ButtonOptions{
						Key: "ins-retry", Label: "重试", Variant: components.VariantNeutral,
						Size: components.SizeCompact, Sound: props.Sound, OnClick: props.OnRetry,
					})
				}
			})
			return
		}

		if len(m.Cards) == 0 {
			emptyTitle := m.EmptyTitle
			if emptyTitle == "" {
				emptyTitle = "暂无洞察数据"
			}
			ui.Column(c.Key("ins-empty")).FillWidth().Padding(theme.Space4).Gap(theme.Space1).
				AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icons.Gauge).Size(theme.IconNav, theme.IconNav).TextColor(p.Muted)
				ui.Text(c, emptyTitle).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).TextColor(p.Text)
				if m.EmptyHint != "" {
					ui.Text(c, m.EmptyHint).FontSize(theme.FontCaption).TextColor(p.Muted).Wrap()
				}
			})
			return
		}

		page := 0
		if props.PageIndex != nil {
			if *props.PageIndex < 0 {
				*props.PageIndex = 0
			}
			if *props.PageIndex >= len(m.Cards) {
				*props.PageIndex = len(m.Cards) - 1
			}
			page = *props.PageIndex
		}
		cur := m.Cards[page]

		// Header row with pagination controls.
		ui.Row(c.Key("ins-hdr")).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(theme.Space2).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(theme.Space1 + theme.SpaceHalf).Children(func() {
				ui.Text(c, header).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).TextColor(p.Text)
				components.Badge(c, components.BadgeOptions{
					Text:    fmt.Sprintf("%d / %d", page+1, len(m.Cards)),
					Variant: components.BadgeNeutral,
					Pill:    true,
				})
			})
			if len(m.Cards) > 1 {
				ui.Row(c.Key("ins-pager")).AlignItems(ui.Center).Gap(theme.Space1).Children(func() {
					components.IconButton(c, components.IconButtonOptions{
						Key: "ins-prev", Icon: icons.ChevronLeft, Label: "上一条洞察",
						Size: theme.ComposerActionSize, Bordered: true, Disabled: page <= 0,
						Sound: props.Sound,
						OnClick: func() {
							next := page - 1
							if props.PageIndex != nil {
								*props.PageIndex = next
							}
							if props.SelectedPoint != nil {
								*props.SelectedPoint = 0
							}
							if props.OnPageChange != nil {
								props.OnPageChange(next)
							}
						},
					})
					components.IconButton(c, components.IconButtonOptions{
						Key: "ins-next", Icon: icons.ChevronRight, Label: "下一条洞察",
						Size: theme.ComposerActionSize, Bordered: true, Disabled: page >= len(m.Cards)-1,
						Sound: props.Sound,
						OnClick: func() {
							next := page + 1
							if props.PageIndex != nil {
								*props.PageIndex = next
							}
							if props.SelectedPoint != nil {
								*props.SelectedPoint = 0
							}
							if props.OnPageChange != nil {
								props.OnPageChange(next)
							}
						},
					})
				})
			}
		})

		// Primary metric & summary.
		ui.Column(c.Key("ins-metric")).FillWidth().Gap(theme.Space1).Children(func() {
			ui.Text(c, cur.Title).FontSize(theme.FontCaption).FontWeight(theme.WeightMedium).TextColor(p.Muted).Wrap()
			ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(theme.Space2).Children(func() {
				ui.Text(c, cur.Metric).FontSize(theme.FontDisplay).FontWeight(theme.WeightBold).
					TextColor(p.Text).SingleLine().Ellipsis("…").Tooltip(cur.Metric)
				if cur.Delta != "" {
					v := components.BadgeDanger
					if cur.DeltaPositive {
						v = components.BadgeSuccess
					}
					components.Badge(c, components.BadgeOptions{Text: cur.Delta, Variant: v, Pill: true})
				}
			})
			if cur.Summary != "" {
				ui.Text(c, cur.Summary).FontSize(theme.FontSecondary).TextColor(p.Muted).LineHeight(1.45).Wrap()
			}
		})

		// Real data chart (ONLY rendered when at least 2 real data points exist).
		if len(cur.Series) >= 2 {
			renderSeriesChart(c, cur.Series, props.SelectedPoint, props.Sound, p)
		}

		// Optional follow-up trigger.
		if cur.FollowUpLabel != "" && props.OnFollowUp != nil {
			ui.Row(c.Key("ins-foot")).FillWidth().Justify(ui.End).Children(func() {
				components.Button(c, components.ButtonOptions{
					Key: "ins-followup", Label: cur.FollowUpLabel, Icon: icons.ArrowRight,
					Variant: components.VariantGhost, Size: components.SizeCompact,
					Sound: props.Sound, OnClick: func() { props.OnFollowUp(cur) },
				})
			})
		}
	})
	return cardEl
}

func renderSeriesChart(c *ui.Context, series []DataPoint, selPtr *int, sound *components.AudioService, p theme.Palette) {
	sel := len(series) - 1
	if selPtr != nil {
		if *selPtr < 0 || *selPtr >= len(series) {
			*selPtr = len(series) - 1
		}
		sel = *selPtr
	}
	activePt := series[sel]

	ui.Column(c.Key("ins-chart-wrap")).FillWidth().Gap(theme.Space1 + theme.SpaceHalf).Children(func() {
		// Keyboard-accessible data point inspection controls + dark tooltip readout.
		ui.Row(c.Key("ins-inspect")).FillWidth().Wrap().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(theme.Space2).Children(func() {
			detail := formatPointValue(activePt)
			components.TooltipBox(c, activePt.Label, detail)
			if selPtr != nil {
				ui.Row(c).AlignItems(ui.Center).Gap(theme.Space1).Children(func() {
					components.IconButton(c, components.IconButtonOptions{
						Key: "pt-prev", Icon: icons.ChevronLeft, Label: "前一个数据点",
						Size: theme.ComposerActionSize, Disabled: sel <= 0, Sound: sound,
						OnClick: func() { *selPtr = sel - 1 },
					})
					components.IconButton(c, components.IconButtonOptions{
						Key: "pt-next", Icon: icons.ChevronRight, Label: "后一个数据点",
						Size: theme.ComposerActionSize, Disabled: sel >= len(series)-1, Sound: sound,
						OnClick: func() { *selPtr = sel + 1 },
					})
				})
			}
		})

		// Painted real series bars + connected polyline markers.
		ui.Box(c.Key("ins-chart")).FillWidth().Height(112).Radius(theme.RadiusControl).
			Background(p.Inset).Border(theme.BorderHairline, p.LineSoft).Padding(theme.Space2).Label("趋势图").
			Draw(func(painter *ui.Painter, r ui.Rect) {
				minV, maxV := series[0].Value, series[0].Value
				for _, pt := range series[1:] {
					if pt.Value < minV {
						minV = pt.Value
					}
					if pt.Value > maxV {
						maxV = pt.Value
					}
				}
				if minV > 0 {
					minV = 0
				}
				span := maxV - minV
				if span <= 0 {
					span = 1
				}
				pad := theme.SidebarNavPadX
				plotX := r.X + pad
				plotY := r.Y + pad
				plotW := max(float32(1), r.W-2*pad)
				plotH := max(float32(1), r.H-2*pad)

				// Horizontal gridlines.
				for g := 0; g < 3; g++ {
					gy := plotY + plotH*float32(g)/2
					painter.Fill(ui.Rect{X: plotX, Y: gy, W: plotW, H: theme.BorderHairline}, p.ChartGrid, 0)
				}

				n := len(series)
				slotW := plotW / float32(n)
				barW := max(theme.Space1, min(theme.Space5, slotW*0.56))
				for i, pt := range series {
					norm := float32((pt.Value - minV) / span)
					barH := max(float32(3), norm*plotH)
					cx := plotX + slotW*(float32(i)+0.5)
					barRect := ui.Rect{
						X: cx - barW/2,
						Y: plotY + plotH - barH,
						W: barW,
						H: barH,
					}
					col := p.ChartFill.Over(p.Inset)
					if i == sel {
						col = p.ChartLine
					}
					painter.Fill(barRect, col, 3)
					// Highlight cap dot on the inspected point.
					if i == sel {
						painter.Fill(ui.Rect{X: cx - 3.5, Y: barRect.Y - 3.5, W: 7, H: 7}, p.ChartLine, 3.5)
						painter.Stroke(ui.Rect{X: cx - 3.5, Y: barRect.Y - 3.5, W: 7, H: 7}, p.Card, 3.5, 1.5)
					}
				}
			})
	})
}

func formatPointValue(pt DataPoint) string {
	val := fmt.Sprintf("%.1f", pt.Value)
	if math.Abs(pt.Value-math.Round(pt.Value)) < 1e-6 {
		val = fmt.Sprintf("%d", int64(math.Round(pt.Value)))
	}
	if pt.Unit != "" {
		return val + " " + pt.Unit
	}
	return val
}
