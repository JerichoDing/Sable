// Package planningnav implements the Beautiful UI Planning sidebar navigation:
// smart filters (All / Today / Next 7 Days / Completed), color-coded groups
// with counts and inline add/delete, and tag filter chips.
package planningnav

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"sable/internal/components"
	"sable/internal/theme"
)

// SmartFilter selects one of the built-in planning buckets.
type SmartFilter string

const (
	FilterAll       SmartFilter = "all"
	FilterToday     SmartFilter = "today"
	FilterWeek      SmartFilter = "week"
	FilterCompleted SmartFilter = "completed"
)

// GroupItem describes a color-coded user planning group.
type GroupItem struct {
	ID       string
	Name     string
	ColorIdx int // index into theme.Palette.AccentSpectrum
	Count    int
}

// TagItem describes a selectable planning tag chip.
type TagItem struct {
	ID    string
	Name  string
	Count int
}

// Counts holds item counts for smart filters.
type Counts struct {
	All       int
	Today     int
	Week      int
	Completed int
}

// Model holds pure display data for planningnav.
type Model struct {
	Key             string
	ActiveFilter    SmartFilter
	SelectedGroupID string
	SelectedTagID   string
	Counts          Counts
	Groups          []GroupItem
	Tags            []TagItem
	AddingGroup     bool
	NewGroupName    string
	Disabled        bool
}

// Props binds model and callbacks.
type Props struct {
	Model           Model
	Sound           *components.AudioService
	OnSelectFilter  func(SmartFilter)
	OnSelectGroup   func(id string)
	OnSelectTag     func(id string)
	OnStartAddGroup func()
	OnNewGroupName  func(string)
	OnCommitGroup   func(name string)
	OnCancelGroup   func()
	OnDeleteGroup   func(id string)
}

// View renders the Beautiful UI Planning Navigation rail.
func View(c *ui.Context, props Props) ui.Element {
	p := theme.PaletteFor(c.Theme())
	m := props.Model
	ctx := c
	if m.Key != "" {
		ctx = c.Key(m.Key)
	}

	root := ui.Column(ctx).FillWidth().Gap(theme.Space3).Padding(theme.Space3, theme.Space2)
	root.Children(func() {
		// Smart filter section.
		filters := []struct {
			id    SmartFilter
			label string
			count int
		}{
			{FilterAll, "全部", m.Counts.All},
			{FilterToday, "今天", m.Counts.Today},
			{FilterWeek, "未来 7 天", m.Counts.Week},
			{FilterCompleted, "已完成", m.Counts.Completed},
		}
		ui.Column(c.Key("pnav-smart")).FillWidth().Gap(theme.SpaceHalf).Children(func() {
			for _, f := range filters {
				selected := m.SelectedGroupID == "" && m.SelectedTagID == "" && m.ActiveFilter == f.id
				renderNavRow(c, "pnav-f-"+string(f.id), f.label, f.count, selected, m.Disabled, ui.Color{}, p, props.Sound, func() {
					if props.OnSelectFilter != nil {
						props.OnSelectFilter(f.id)
					}
				}, nil)
			}
		})

		components.Divider(c, false)

		// Groups section header + inline create.
		ui.Row(c.Key("pnav-grp-hdr")).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).
			Padding(0, theme.Space2).Children(func() {
			ui.Text(c, "清单分组").FontSize(theme.FontCaption).FontWeight(theme.WeightMedium).TextColor(p.Muted)
			if props.OnStartAddGroup != nil {
				components.Button(c, components.ButtonOptions{
					Key:       "pnav-add-grp",
					Label:     "新建",
					AriaLabel: "新建分组",
					Variant:   components.VariantGhost,
					Size:      components.SizeCompact,
					Disabled:  m.Disabled,
					Sound:     props.Sound,
					OnClick:   props.OnStartAddGroup,
				})
			}
		})

		if m.AddingGroup {
			draft := m.NewGroupName
			ui.Column(c.Key("pnav-new-grp")).FillWidth().Gap(theme.Space1).Padding(0, theme.Space1).Children(func() {
				components.TextInput(c, &draft, components.TextFieldOptions{
					Key:         "pnav-new-grp-input",
					Placeholder: "分组名称",
					Label:   "分组名称",
					Disabled:    m.Disabled,
					OnChange: func(v string) {
						if props.OnNewGroupName != nil {
							props.OnNewGroupName(v)
						}
					},
					OnSubmit: func(v string) {
						if trimmed := strings.TrimSpace(v); trimmed != "" && props.OnCommitGroup != nil {
							props.OnCommitGroup(trimmed)
						}
					},
				})
				ui.Row(c.Key("pnav-new-grp-acts")).FillWidth().Gap(theme.Space1).Justify(ui.End).Children(func() {
					components.Button(c, components.ButtonOptions{
						Key:      "pnav-new-grp-cancel",
						Label:    "取消",
						Variant:  components.VariantGhost,
						Size:     components.SizeCompact,
						Disabled: m.Disabled,
						Sound:    props.Sound,
						OnClick: func() {
							if props.OnCancelGroup != nil {
								props.OnCancelGroup()
							}
						},
					})
					components.Button(c, components.ButtonOptions{
						Key:      "pnav-new-grp-save",
						Label:    "创建",
						Variant:  components.VariantPrimary,
						Size:     components.SizeCompact,
						Disabled: m.Disabled || strings.TrimSpace(draft) == "",
						Sound:    props.Sound,
						OnClick: func() {
							if trimmed := strings.TrimSpace(draft); trimmed != "" && props.OnCommitGroup != nil {
								props.OnCommitGroup(trimmed)
							}
						},
					})
				})
			})
		}

		ui.Column(c.Key("pnav-groups")).FillWidth().Gap(theme.SpaceHalf).Children(func() {
			if len(m.Groups) == 0 {
				ui.Text(c, "暂无分组").FontSize(theme.FontCaption).TextColor(p.Muted).Padding(theme.Space1, theme.Space2)
			}
			for _, g := range m.Groups {
				g := g
				dot := p.AccentSpectrum[g.ColorIdx%len(p.AccentSpectrum)]
				selected := m.SelectedGroupID == g.ID
				var onDel func()
				if props.OnDeleteGroup != nil {
					onDel = func() { props.OnDeleteGroup(g.ID) }
				}
				renderNavRow(c, "pnav-g-"+g.ID, g.Name, g.Count, selected, m.Disabled, dot, p, props.Sound, func() {
					if props.OnSelectGroup != nil {
						props.OnSelectGroup(g.ID)
					}
				}, onDel)
			}
		})

		if len(m.Tags) > 0 {
			components.Divider(c, false)
			ui.Text(c, "标签").FontSize(theme.FontCaption).FontWeight(theme.WeightMedium).TextColor(p.Muted).Padding(0, theme.Space2)
			ui.Row(c.Key("pnav-tags")).FillWidth().Wrap().Gap(theme.Space1).Padding(0, theme.Space1).Children(func() {
				for _, t := range m.Tags {
					t := t
					selected := m.SelectedTagID == t.ID
					variant := components.VariantNeutral
					if selected {
						variant = components.VariantPrimary
					}
					label := "#" + t.Name
					if t.Count > 0 {
						label = fmt.Sprintf("#%s %d", t.Name, t.Count)
					}
					components.Button(c, components.ButtonOptions{
						Key:       "pnav-tag-" + t.ID,
						Label:     label,
						AriaLabel: "标签 " + t.Name,
						Variant:   variant,
						Size:      components.SizeCompact,
						Selected:  selected,
						Disabled:  m.Disabled,
						Sound:     props.Sound,
						OnClick: func() {
							if props.OnSelectTag != nil {
								if selected {
									props.OnSelectTag("")
								} else {
									props.OnSelectTag(t.ID)
								}
							}
						},
					})
				}
			})
		}
	})
	return root
}

func renderNavRow(
	c *ui.Context,
	key, label string,
	count int,
	selected, disabled bool,
	dot ui.Color,
	p theme.Palette,
	sound *components.AudioService,
	onClick, onDelete func(),
) {
	row := ui.Row(c.Key(key + "-wrap")).FillWidth().AlignItems(ui.Center).Gap(theme.Space1)
	row.Children(func() {
		btn := ui.ButtonBase(c.Key(key)).Label(label).FillWidth().Grow(1).Basis(0).MinWidth(0).
			Padding(theme.Space1+theme.SpaceHalf, theme.Space2).Radius(theme.RadiusControl).
			AlignItems(ui.Center).Justify(ui.SpaceBetween).Selected(selected).Disabled(disabled)
		bg := ui.Color{}
		textColor := p.Text
		if selected {
			bg = p.AccentTint
			textColor = p.AccentInk
		} else if btn.Hovered() {
			bg = p.Hover
		}
		if bg != (ui.Color{}) {
			btn.Background(components.ColorFade(c, btn, key+"-bg", bg))
		}
		btn.Children(func() {
			ui.Row(c.Key(key+"-left")).AlignItems(ui.Center).Gap(theme.Space2).Children(func() {
				if dot != (ui.Color{}) {
					ui.Box(c.Key(key+"-dot")).Size(theme.Space2, theme.Space2).Radius(theme.RadiusPill).Background(dot)
				}
				ui.Text(c, label).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).TextColor(textColor)
			})
			if count > 0 {
				components.Badge(c, components.BadgeOptions{
					Text:    fmt.Sprintf("%d", count),
					Variant: components.BadgeNeutral,
					Pill:    true,
				})
			}
		})
		if btn.Clicked() && !disabled && onClick != nil {
			components.EmitAudio(sound, components.EventPress)
			onClick()
		}
		if onDelete != nil && !disabled {
			components.Button(c, components.ButtonOptions{
				Key:       key + "-del",
				Label:     "×",
				AriaLabel: "删除分组 " + label,
				Variant:   components.VariantGhost,
				Size:      components.SizeCompact,
				Sound:     sound,
				OnClick:   onDelete,
			})
		}
	})
}
