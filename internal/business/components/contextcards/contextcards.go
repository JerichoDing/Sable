// Package contextcards implements the Beautiful UI Context Cards business
// component: displays retrieved knowledge/memory/file snippets with source
// badges, honest missing-source labels, expand/collapse, copy, and authorized
// open actions.
package contextcards

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/components"
	"mygo-pilot/internal/icons"
	"mygo-pilot/internal/theme"
)

// CardItem represents a single retrieved context snippet.
type CardItem struct {
	ID         string
	Title      string
	Excerpt    string
	FullText   string // Optional expanded body; falls back to Excerpt
	SourceType string // e.g. "MD", "PDF", "GO", "MEMORY"
	Location   string // File path, URI or memory layer; empty renders honest "来源未知"
	Meta       string // Optional word count / timestamp
	CanOpen    bool   // True only when caller authorizes opening this source
}

// Model holds pure presentation data for Context Cards.
type Model struct {
	Key        string
	Header     string // e.g. "全部片段"
	TotalCount int    // Defaults to len(Items) when <= 0
	Items      []CardItem
	EmptyTitle string
	EmptyHint  string
}

// Props binds model, controlled expansion map, and callbacks.
type Props struct {
	Model       Model
	ExpandedIDs map[string]bool
	Sound       *components.AudioService
	OnToggle    func(id string, expanded bool)
	OnCopy      func(item CardItem)
	OnOpen      func(item CardItem)
}

// View renders the Beautiful UI Context Cards list.
func View(c *ui.Context, props Props) ui.Element {
	p := theme.PaletteFor(c.Theme())
	m := props.Model
	ctx := c
	if m.Key != "" {
		ctx = c.Key(m.Key)
	}
	header := m.Header
	if header == "" {
		header = "上下文片段"
	}
	total := m.TotalCount
	if total <= 0 {
		total = len(m.Items)
	}

	root := ui.Column(ctx).FillWidth().Gap(theme.Space2)
	root.Children(func() {
		ui.Row(c.Key("ctx-hdr")).FillWidth().AlignItems(ui.Center).Gap(theme.Space2).Children(func() {
			ui.Text(c, header).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).TextColor(p.Text)
			components.Badge(c, components.BadgeOptions{
				Text:    fmt.Sprintf("%d", total),
				Variant: components.BadgeNeutral,
				Pill:    true,
			})
		})

		if len(m.Items) == 0 {
			emptyTitle := m.EmptyTitle
			if emptyTitle == "" {
				emptyTitle = "暂无上下文片段"
			}
			ui.Column(c.Key("ctx-empty")).FillWidth().Padding(theme.Space4).Gap(theme.Space1).
				Radius(theme.RadiusCard).Background(p.Inset).Border(theme.BorderHairline, p.LineSoft).
				AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icons.Memory).Size(theme.IconNav, theme.IconNav).TextColor(p.Muted)
				ui.Text(c, emptyTitle).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).TextColor(p.Text)
				if m.EmptyHint != "" {
					ui.Text(c, m.EmptyHint).FontSize(theme.FontCaption).TextColor(p.Muted).Wrap()
				}
			})
			return
		}

		for i, item := range m.Items {
			item := item
			id := item.ID
			if id == "" {
				id = fmt.Sprintf("ctx-%d", i)
			}
			expanded := props.ExpandedIDs != nil && props.ExpandedIDs[id]
			card := ui.Column(c.Key("card-"+id)).FillWidth().Padding(theme.Space3).Gap(theme.Space1+theme.SpaceHalf).
				Radius(theme.RadiusCard).Background(p.Card).Border(theme.BorderHairline, p.Hairline)
			copyFB := ui.Local(card, "ctx-copy-fb", func() components.CopyFeedback { return components.CopyFeedback{} })
			card.Children(func() {
				ui.Row(c.Key("top")).FillWidth().AlignItems(ui.Center).Gap(theme.Space2).Children(func() {
					ui.Text(c, item.Title).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).
						TextColor(p.Text).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").Tooltip(item.Title)
					if item.Meta != "" {
						ui.Text(c, item.Meta).FontSize(theme.FontCaption).TextColor(p.Muted).SingleLine().Shrink(0)
					}
					if item.SourceType != "" {
						components.Badge(c, components.BadgeOptions{
							Text:    strings.ToUpper(item.SourceType),
							Variant: components.BadgeNeutral,
						})
					}
				})

				bodyText := item.Excerpt
				if expanded && strings.TrimSpace(item.FullText) != "" {
					bodyText = item.FullText
				}
				if bodyText != "" {
					t := ui.Text(c, bodyText).FontSize(theme.FontCaption).LineHeight(1.45).TextColor(p.Muted).Wrap()
					if expanded {
						t.Selectable()
					}
				}

				ui.Row(c.Key("foot")).FillWidth().Wrap().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(theme.Space2).Children(func() {
					loc := strings.TrimSpace(item.Location)
					locCol := p.Muted
					if loc == "" {
						loc = "来源未知"
						locCol = p.Warning
					}
					ui.Row(c).Grow(1).MinWidth(100).AlignItems(ui.Center).Gap(theme.Space1).Children(func() {
						ui.Icon(c, icons.File).Size(theme.IconXS, theme.IconXS).Shrink(0).TextColor(locCol)
						ui.Text(c, loc).FontSize(theme.FontCaption).TextColor(locCol).SingleLine().Ellipsis("…").Tooltip(loc)
					})

					ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(theme.Space1).Children(func() {
						if strings.TrimSpace(item.FullText) != "" && item.FullText != item.Excerpt {
							lbl := "展开"
							if expanded {
								lbl = "收起"
							}
							components.Button(c, components.ButtonOptions{
								Key: "exp-" + id, Label: lbl, Variant: components.VariantGhost, Size: components.SizeCompact,
								Sound: props.Sound,
								OnClick: func() {
									next := !expanded
									if props.ExpandedIDs != nil {
										props.ExpandedIDs[id] = next
									}
									if props.OnToggle != nil {
										props.OnToggle(id, next)
									}
								},
							})
						}
						copied := copyFB.ActiveIn(c)
						copyIcon := icons.Copy
						copyLabel := "复制片段"
						if copied {
							copyIcon = icons.Check
							copyLabel = "已复制"
						}
						components.IconButton(c, components.IconButtonOptions{
							Key: "copy-" + id, Icon: copyIcon, Label: copyLabel, Tooltip: copyLabel,
							Size: theme.ComposerActionSize, Selected: copied, Sound: props.Sound,
							OnClick: func() {
								raw := item.FullText
								if raw == "" {
									raw = item.Excerpt
								}
								if props.OnCopy != nil {
									props.OnCopy(item)
								} else {
									c.Services().WriteClipboard(raw)
								}
								copyFB.Mark(c)
							},
						})
						if item.CanOpen && props.OnOpen != nil {
							components.IconButton(c, components.IconButtonOptions{
								Key: "open-" + id, Icon: icons.External, Label: "打开来源 " + item.Title, Tooltip: "打开来源",
								Size: theme.ComposerActionSize, Sound: props.Sound,
								OnClick: func() { props.OnOpen(item) },
							})
						}
					})
				})
			})
		}
	})
	return root
}
