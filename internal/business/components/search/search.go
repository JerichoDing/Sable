// Package search implements the Beautiful UI Search business component:
// IME-protected search field, grouped results, empty/loading/error states,
// keyboard Up/Down/Enter/Escape navigation, and an async query epoch tracker
// so stale results never overwrite newer searches.
package search

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"sable/internal/components"
	"sable/internal/icons"
	"sable/internal/theme"
)

// QueryGuard tracks monotonically increasing search epochs so callers can
// discard out-of-order async results cleanly.
type QueryGuard struct {
	epoch uint64
}

// Next advances the search epoch and returns the token for a newly launched query.
func (g *QueryGuard) Next() uint64 {
	g.epoch++
	return g.epoch
}

// Current reports whether token still matches the latest active query.
func (g *QueryGuard) Current(token uint64) bool {
	return token != 0 && token == g.epoch
}

// Cancel invalidates any in-flight query.
func (g *QueryGuard) Cancel() {
	g.epoch++
}

// Item represents one selectable command or search result.
type Item struct {
	ID       string
	Group    string // Optional group header (e.g. "会话", "命令")
	Title    string
	Subtitle string
	Shortcut string
	Icon     *ui.SVG
	Disabled bool
}

// Model holds pure display data for Search.
type Model struct {
	Key         string
	Placeholder string
	AriaLabel   string
	Items       []Item
	Loading     bool
	ErrorText   string
	EmptyTitle  string
	EmptyHint   string
	MaxHeight   float32
	AutoFocus   bool
}

// Props binds controlled query text, active selection index, and callbacks.
type Props struct {
	Model         Model
	Query         *string
	SelectedIndex *int
	Sound         *components.AudioService
	OnQueryChange func(q string)
	OnSelect      func(item Item)
	OnClose       func()
}

// EmptyState renders Beautiful UI's centered empty search feedback block.
func EmptyState(c *ui.Context, title, hint string) ui.Element {
	p := theme.PaletteFor(c.Theme())
	if title == "" {
		title = "没有匹配结果"
	}
	return ui.Column(c.Key("srch-empty")).AlignItems(ui.Center).Justify(ui.Center).Gap(theme.Space2).Children(func() {
		ui.Icon(c, icons.Search).Size(theme.SidebarSearchEmptyIcon, theme.SidebarSearchEmptyIcon).TextColor(p.Muted)
		ui.Text(c, title).FontSize(theme.FontBody).FontWeight(theme.WeightMedium).TextColor(p.Text)
		if hint != "" {
			ui.Text(c, hint).FontSize(theme.FontSecondary).TextColor(p.Muted).Wrap()
		}
	})
}

// View renders the Beautiful UI Search panel and returns the search input element.
func View(c *ui.Context, props Props) ui.Element {
	p := theme.PaletteFor(c.Theme())
	m := props.Model
	ctx := c
	if m.Key != "" {
		ctx = c.Key(m.Key)
	}
	placeholder := m.Placeholder
	if placeholder == "" {
		placeholder = "搜索会话、文件或命令…"
	}
	aria := m.AriaLabel
	if aria == "" {
		aria = "搜索"
	}
	selIdx := 0
	if props.SelectedIndex != nil {
		if *props.SelectedIndex < 0 {
			*props.SelectedIndex = 0
		}
		if len(m.Items) > 0 && *props.SelectedIndex >= len(m.Items) {
			*props.SelectedIndex = len(m.Items) - 1
		}
		selIdx = *props.SelectedIndex
	}

	var editor ui.Element
	panel := ui.Column(ctx).FillWidth().Radius(theme.RadiusWindow).
		Background(p.Card).Border(theme.BorderHairline, p.Hairline).
		Shadow(0, 12, 32, -8, p.PopoverShadow).Clip()

	panel.Children(func() {
		// Top search input bar.
		ui.Row(c.Key("srch-bar")).FillWidth().Height(44).PaddingX(theme.Space3).Gap(theme.Space2).
			AlignItems(ui.Center).BorderWidth(0, 0, theme.BorderHairline, 0).BorderColor(p.LineSoft).Children(func() {
			if m.Loading {
				components.Spinner(c, theme.IconSmall, true, p.AccentInk)
			} else {
				ui.Icon(c, icons.Search).Size(theme.IconSmall, theme.IconSmall).Shrink(0).TextColor(p.Muted)
			}
			if props.Query != nil {
				before := *props.Query
				editor = ui.TextInputBase(c.Key("srch-input"), props.Query).Grow(1).Basis(0).MinWidth(0).
					FontSize(theme.FontBody).TextColor(p.Text).Placeholder(placeholder).Label(aria)
				if m.AutoFocus {
					editor.AutoFocus()
				}
				components.ProtectIMEEscape(editor)
				if editor.Composing() {
					editor.OnTextKey(nil)
				} else {
					editor.OnTextKey(func(k ui.TextKey) bool {
						switch k.Key {
						case ui.KeyDown:
							if len(m.Items) > 0 && props.SelectedIndex != nil {
								*props.SelectedIndex = (*props.SelectedIndex + 1) % len(m.Items)
								components.EmitAudio(props.Sound, components.EventTick)
							}
							return true
						case ui.KeyUp:
							if len(m.Items) > 0 && props.SelectedIndex != nil {
								*props.SelectedIndex = (*props.SelectedIndex - 1 + len(m.Items)) % len(m.Items)
								components.EmitAudio(props.Sound, components.EventTick)
							}
							return true
						case ui.KeyEnter:
							if len(m.Items) > 0 && selIdx >= 0 && selIdx < len(m.Items) && !m.Items[selIdx].Disabled {
								components.EmitAudio(props.Sound, components.EventPress)
								if props.OnSelect != nil {
									props.OnSelect(m.Items[selIdx])
								}
							}
							return true
						case ui.KeyEscape:
							components.EmitAudio(props.Sound, components.EventRelease)
							if props.OnClose != nil {
								props.OnClose()
							}
							return true
						}
						return false
					})
				}
				if *props.Query != before {
					if props.SelectedIndex != nil {
						*props.SelectedIndex = 0
					}
					if props.OnQueryChange != nil {
						props.OnQueryChange(*props.Query)
					}
				}
				if *props.Query != "" {
					clr := ui.ButtonBase(c.Key("srch-clear")).Size(theme.SidebarBotAvatar, theme.SidebarBotAvatar).Center().Radius(theme.RadiusControl).
						Label("清空搜索").Tooltip("清空搜索").KeepFocus()
					cbg := ui.Transparent
					if clr.Pressed() {
						cbg = p.Press
					} else if clr.Hovered() {
						cbg = p.Hover
					}
					clr.Background(components.ColorFade(c, clr, "srch-clr-bg", cbg))
					clr.Children(func() {
						ui.Icon(c, icons.Close).Size(theme.IconXS, theme.IconXS).TextColor(p.Muted)
					})
					if clr.Clicked() {
						*props.Query = ""
						if props.SelectedIndex != nil {
							*props.SelectedIndex = 0
						}
						components.EmitAudio(props.Sound, components.EventRelease)
						editor.Focus()
						if props.OnQueryChange != nil {
							props.OnQueryChange("")
						}
					}
				}
			}
		})

		// Error notice.
		if m.ErrorText != "" {
			ui.Row(c.Key("srch-err")).FillWidth().Padding(theme.Space2, theme.Space3).Gap(theme.Space2).
				Background(p.DangerTint).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icons.AlertCircle).Size(theme.IconSmall, theme.IconSmall).Shrink(0).TextColor(p.Danger)
				ui.Text(c, m.ErrorText).FontSize(theme.FontCaption).TextColor(p.Danger).Wrap()
			})
		}

		// Empty state.
		if len(m.Items) == 0 && !m.Loading {
			emptyTitle := m.EmptyTitle
			if emptyTitle == "" {
				emptyTitle = "没有匹配结果"
			}
			emptyHint := m.EmptyHint
			if emptyHint == "" {
				emptyHint = "尝试更换关键词，或按 Esc 关闭。"
			}
			ui.Column(c.Key("srch-empty")).FillWidth().Padding(theme.Space6, theme.Space4).Gap(theme.Space1).
				AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				ui.Icon(c, icons.Search).Size(theme.IconNav, theme.IconNav).TextColor(p.Muted)
				ui.Text(c, emptyTitle).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).TextColor(p.Text)
				ui.Text(c, emptyHint).FontSize(theme.FontCaption).TextColor(p.Muted).Wrap()
			})
			return
		}

		// Scrollable grouped items.
		maxH := m.MaxHeight
		if maxH <= 0 {
			maxH = 340
		}
		ui.Scroll(c.Key("srch-list")).Scrollbars(false).FillWidth().MaxHeight(maxH).Children(func() {
			ui.Column(c).FillWidth().Padding(theme.Space1 + theme.SpaceHalf).Gap(theme.SpaceHalf).Children(func() {
				lastGroup := ""
				for i, item := range m.Items {
					item := item
					if item.Group != "" && item.Group != lastGroup {
						lastGroup = item.Group
						ui.Box(c.Key("grp-"+item.Group)).FillWidth().Padding(theme.Space1+theme.SpaceHalf, theme.Space2, theme.SpaceHalf, theme.Space2).Children(func() {
							ui.Text(c, item.Group).FontSize(theme.FontCaption).FontWeight(theme.WeightMedium).TextColor(p.Muted)
						})
					}
					active := i == selIdx
					key := item.ID
					if key == "" {
						key = fmt.Sprintf("item-%d", i)
					}
					row := ui.ButtonBase(c.Key(key)).FillWidth().MinHeight(theme.ControlHeightNav).
						Padding(theme.Space1, theme.Space2).Gap(theme.Space2).Radius(theme.RadiusControl).
						AlignItems(ui.Center).Label(item.Title).Checked(active).Disabled(item.Disabled)
					bg := ui.Transparent
					if active {
						bg = p.AccentTint.Over(p.Card)
					} else if !item.Disabled {
						if row.Pressed() {
							bg = p.Press
						} else if row.Hovered() {
							bg = p.Hover
						}
					}
					row.Background(components.ColorFade(c, row, "srow-bg", bg))
					if item.Disabled {
						row.Opacity(0.45)
					}
					row.Children(func() {
						ic := item.Icon
						if ic == nil {
							ic = icons.Search
						}
						icCol := p.Muted
						if active {
							icCol = p.AccentInk
						}
						ui.Icon(c, ic).Size(theme.IconSmall, theme.IconSmall).Shrink(0).TextColor(icCol)
						ui.Column(c).Grow(1).MinWidth(0).Gap(theme.SpaceHalf).Children(func() {
							fg := p.Text
							weight := theme.WeightRegular
							if active {
								fg = p.AccentInk
								weight = theme.WeightMedium
							}
							ui.Text(c, item.Title).FontSize(theme.FontSecondary).FontWeight(weight).
								TextColor(fg).SingleLine().Ellipsis("…").Tooltip(item.Title)
							if item.Subtitle != "" {
								ui.Text(c, item.Subtitle).FontSize(theme.FontCaption).TextColor(p.Muted).
									SingleLine().Ellipsis("…").Tooltip(item.Subtitle)
							}
						})
						if item.Shortcut != "" {
							ui.Text(c, item.Shortcut).FontSize(theme.FontCaption).Font("monospace").
								TextColor(p.Muted).SingleLine().Shrink(0)
						}
					})
					if row.Clicked() && !item.Disabled {
						if props.SelectedIndex != nil {
							*props.SelectedIndex = i
						}
						components.EmitAudio(props.Sound, components.EventPress)
						if props.OnSelect != nil {
							props.OnSelect(item)
						}
					}
				}
			})
		})
	})
	return editor
}
