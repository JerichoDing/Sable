// Package sidebarnav implements the Beautiful UI Sidebar Nav business
// component: workspace switcher, collapse toggle, search trigger, collapsible
// navigation sections, smooth hover highlight (Respecting ReduceMotion),
// full-width and narrow icon-rail modes.
package sidebarnav

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/components"
	"mygo-pilot/internal/icons"
	"mygo-pilot/internal/theme"
)

// NavItem describes one row in Sidebar Nav.
type NavItem struct {
	ID       string
	Label    string
	Subtitle string
	Badge    string
	Icon     *ui.SVG
	Running  bool
	Private  bool
	Disabled bool
}

// Section groups collapsible NavItems.
type Section struct {
	ID       string
	Title    string
	Items    []NavItem
	Action   string // Optional header action label (e.g. "新建")
	ActionID string
}

// Model holds pure display data for Sidebar Nav.
type Model struct {
	Key           string
	WorkspaceName string
	WorkspaceHint string
	ActiveID      string
	Collapsed     bool // When true, renders the 56-DIP icon rail
	Width         float32
	TopInset      float32 // Titlebar / macOS traffic-light clearance
	SearchLabel   string
	Sections      []Section
	PrimaryAction string // Optional primary button (e.g. "新建对话")
	FooterLabel   string // Optional footer button (e.g. "设置")
}

// Props binds controlled section collapse map and callbacks.
type Props struct {
	Model             Model
	CollapsedSections map[string]bool
	Scroll            *ui.ScrollState
	Sound             *components.AudioService
	OnSwitchWorkspace func()
	OnToggleCollapse  func()
	OnSearch          func()
	OnPrimaryAction   func()
	OnSectionAction   func(actionID string)
	OnSelect          func(item NavItem)
	OnFooterClick     func()
}

// RowOptions configures a standalone Beautiful UI navigation row so host
// sidebars with custom sections can share identical hover motion, accent active
// indicator, keyboard focus ring, and click-sound behavior.
type RowOptions struct {
	Key           string
	Icon          *ui.SVG
	Label         string
	Selected      bool
	SelectedLabel string // Optional accessible label for non-color active indicator
	Disabled      bool
	Sound         *components.AudioService
	OnClick       func()
}

// NavRow renders a single Beautiful UI Sidebar Nav item row and returns it.
func NavRow(c *ui.Context, opts RowOptions) ui.Element {
	p := theme.PaletteFor(c.Theme())
	ctx := c
	if opts.Key != "" {
		ctx = c.Key(opts.Key)
	}
	b := ui.ButtonBase(ctx).FillWidth().Height(theme.ControlHeightNav).
		PaddingX(theme.Space3).Gap(theme.Space2).Radius(theme.RadiusInput).
		AlignItems(ui.Center).Justify(ui.Start).FocusRing(false).
		Label(opts.Label).Checked(opts.Selected).Disabled(opts.Disabled).Shrink(0)
	bg := ui.Transparent
	if !opts.Disabled && (b.Hovered() || b.FocusVisible()) {
		bg = p.Hover
	}
	b.Background(components.ColorFade(c, b, "nav-row-bg", bg))
	if opts.Selected {
		b.Background(p.AccentTint.Over(p.Sidebar))
	} else if !opts.Disabled && b.Pressed() {
		b.Background(p.Press)
	}
	if b.FocusVisible() {
		b.Border(theme.BorderHairline, p.FocusRing)
	}
	if opts.Disabled {
		b.Opacity(0.45)
	}
	iconColor := p.Muted
	labelColor := p.Text
	if opts.Selected {
		iconColor = p.AccentInk
		labelColor = p.AccentInk
	}
	b.Children(func() {
		if opts.Icon != nil {
			ui.Icon(c, opts.Icon).Size(theme.IconNav, theme.IconNav).Shrink(0).TextColor(iconColor)
		}
		ui.Text(c, opts.Label).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).TextColor(labelColor).
			Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
		if opts.Selected {
			// 非颜色的选中指示：贴在行内左缘、垂直居中（不占内容流，避免右侧悬空竖条）。
			mark := ui.Box(c).Absolute().Left(theme.SpaceHalf).Top((theme.ControlHeightNav - theme.IconSmall) / 2).
				Width(3).Height(theme.IconSmall).Radius(theme.RadiusPill).Background(p.Accent)
			if opts.SelectedLabel != "" {
				mark.Label(opts.SelectedLabel)
			}
		}
	})
	if b.Clicked() && !opts.Disabled {
		components.EmitAudio(opts.Sound, components.EventPage)
		if opts.OnClick != nil {
			opts.OnClick()
		}
	}
	return b
}

// View renders Beautiful UI Sidebar Nav in either full or narrow rail layout.
func View(c *ui.Context, props Props) ui.Element {
	p := theme.PaletteFor(c.Theme())
	m := props.Model
	ctx := c
	if m.Key != "" {
		ctx = c.Key(m.Key)
	}
	if m.Collapsed {
		return renderRail(c, ctx, props, p)
	}
	w := m.Width
	if w <= 0 {
		w = theme.SidebarWidth
	}
	topPad := m.TopInset
	if topPad <= 0 {
		topPad = theme.Space3
	}

	root := ui.Column(ctx).Width(w).FillHeight().Shrink(0).
		Background(p.Sidebar).BorderWidth(0, theme.BorderHairline, 0, 0).BorderColor(p.LineSoft)
	root.Children(func() {
		// Workspace switcher & collapse toggle header.
		ui.Row(c.Key("sb-top")).FillWidth().Padding(topPad, theme.Space2+theme.SpaceHalf, theme.Space2, theme.Space2+theme.SpaceHalf).
			Gap(theme.Space1 + theme.SpaceHalf).AlignItems(ui.Center).Children(func() {
			wsBtn := ui.ButtonBase(c.Key("sb-ws")).Grow(1).Basis(0).MinWidth(0).Height(theme.ControlHeightNav).
				PaddingX(theme.Space2).Gap(theme.Space2).Radius(theme.RadiusControl).
				AlignItems(ui.Center).Label("切换工作区: " + m.WorkspaceName)
			wsBg := ui.Transparent
			if wsBtn.Pressed() {
				wsBg = p.Press
			} else if wsBtn.Hovered() {
				wsBg = p.Hover
			}
			wsBtn.Background(components.ColorFade(c, wsBtn, "ws-bg", wsBg))
			wsBtn.Children(func() {
				ui.Box(c).Size(theme.SidebarBotAvatar, theme.SidebarBotAvatar).Radius(theme.RadiusChip).Shrink(0).Center().Background(p.Accent).Children(func() {
					ui.Icon(c, icons.Sparkles).Size(theme.IconXS, theme.IconXS).TextColor(p.OnAccentIcon)
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(theme.SpaceHalf).Children(func() {
					name := m.WorkspaceName
					if name == "" {
						name = "Sable"
					}
					ui.Text(c, name).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).
						TextColor(p.Text).SingleLine().Ellipsis("…").Tooltip(name)
					if m.WorkspaceHint != "" {
						ui.Text(c, m.WorkspaceHint).FontSize(theme.FontCaption).TextColor(p.Muted).SingleLine().Ellipsis("…").Tooltip(m.WorkspaceHint)
					}
				})
				if props.OnSwitchWorkspace != nil {
					ui.Icon(c, icons.UpDown).Size(theme.IconXS, theme.IconXS).Shrink(0).TextColor(p.Muted)
				}
			})
			if wsBtn.Clicked() && props.OnSwitchWorkspace != nil {
				components.EmitAudio(props.Sound, components.EventPress)
				props.OnSwitchWorkspace()
			}
			if props.OnToggleCollapse != nil {
				components.IconButton(c, components.IconButtonOptions{
					Key: "sb-collapse", Icon: icons.Sidebar, Label: "收起侧栏", Tooltip: "收起侧栏",
					Size: theme.ComposerActionSize, Sound: props.Sound, OnClick: props.OnToggleCollapse,
				})
			}
		})

		// Search & Primary Action row.
		if props.OnSearch != nil || (m.PrimaryAction != "" && props.OnPrimaryAction != nil) {
			ui.Column(c.Key("sb-actions")).FillWidth().Padding(0, theme.Space2+theme.SpaceHalf, theme.Space2, theme.Space2+theme.SpaceHalf).
				Gap(theme.Space1 + theme.SpaceHalf).Children(func() {
				if props.OnSearch != nil {
					sl := m.SearchLabel
					if sl == "" {
						sl = "搜索… ⌘K"
					}
					sb := ui.ButtonBase(c.Key("sb-search")).FillWidth().Height(theme.ControlHeightNav).
						PaddingX(theme.Space2).Gap(theme.Space2).Radius(theme.RadiusControl).
						Border(theme.BorderHairline, p.LineSoft).
						AlignItems(ui.Center).Label("打开搜索")
					sbg := p.Field
					if sb.Pressed() {
						sbg = p.Press.Over(p.Field)
						sb.BorderColor(p.LineStrong)
					} else if sb.Hovered() {
						sbg = p.Hover.Over(p.Field)
						sb.BorderColor(p.LineStrong)
					}
					sb.Background(components.ColorFade(c, sb, "sb-search-bg", sbg))
					sb.Children(func() {
						ui.Icon(c, icons.Search).Size(theme.IconXS, theme.IconXS).Shrink(0).TextColor(p.Muted)
						ui.Text(c, sl).FontSize(theme.FontCaption).TextColor(p.Muted).SingleLine().Ellipsis("…")
					})
					if sb.Clicked() {
						components.EmitAudio(props.Sound, components.EventPress)
						props.OnSearch()
					}
				}
				if m.PrimaryAction != "" && props.OnPrimaryAction != nil {
					components.Button(c, components.ButtonOptions{
						Key: "sb-primary", Label: m.PrimaryAction, Icon: icons.Plus,
						Variant: components.VariantPrimary, Size: components.SizeCompact, FullWidth: true,
						Sound: props.Sound, OnClick: props.OnPrimaryAction,
					})
				}
			})
		}

		// Scrollable collapsible sections.
		sc := ui.Scroll(c.Key("sb-scroll")).FillWidth().Grow(1).Basis(0).MinHeight(0)
		if props.Scroll != nil {
			sc.TrackScroll(props.Scroll)
		}
		sc.Children(func() {
			ui.Column(c).FillWidth().Padding(theme.Space1, theme.Space2+theme.SpaceHalf).Gap(theme.Space2).Children(func() {
				for si, sec := range m.Sections {
					sec := sec
					sid := sec.ID
					if sid == "" {
						sid = fmt.Sprintf("sec-%d", si)
					}
					secCollapsed := props.CollapsedSections != nil && props.CollapsedSections[sid]
					ui.Column(c.Key("sec-" + sid)).FillWidth().Gap(theme.SpaceHalf).Children(func() {
						if sec.Title != "" {
							ui.Row(c.Key("hdr")).FillWidth().Height(theme.ControlHeightSegmented).PaddingX(theme.Space1).
								AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
								tog := ui.ButtonBase(c.Key("tog")).Role(ui.RoleDisclosure).Expanded(!secCollapsed).
									Gap(theme.Space1).AlignItems(ui.Center).Radius(theme.RadiusChip).
									Padding(theme.SpaceHalf, theme.Space1).Label(sec.Title)
								tbg := ui.Transparent
								if tog.Pressed() {
									tbg = p.Press
								} else if tog.Hovered() {
									tbg = p.Hover
								}
								tog.Background(components.ColorFade(c, tog, "sb-sec-bg", tbg))
								tog.Children(func() {
									chevIcon := ui.Icon(c.Key("chev"), icons.ChevronRight).Size(theme.IconXS, theme.IconXS).TextColor(p.Muted)
									angle := float32(90)
									if secCollapsed {
										angle = 0
									}
									chevIcon.Rotate(components.Rotation(c, chevIcon, "sb-sec-chev", angle))
									ui.Text(c, sec.Title).FontSize(theme.FontCaption).FontWeight(theme.WeightMedium).
										TextColor(p.Muted).SingleLine()
								})
								if tog.Clicked() {
									if props.CollapsedSections != nil {
										props.CollapsedSections[sid] = !secCollapsed
									}
									if secCollapsed {
										components.EmitAudio(props.Sound, components.EventPress)
									} else {
										components.EmitAudio(props.Sound, components.EventRelease)
									}
								}
								if sec.Action != "" && props.OnSectionAction != nil {
									components.IconButton(c, components.IconButtonOptions{
										Key: "act-" + sid, Icon: icons.Plus, Label: sec.Action, Tooltip: sec.Action,
										Size: theme.SidebarBotAvatar, Sound: props.Sound,
										OnClick: func() { props.OnSectionAction(sec.ActionID) },
									})
								}
							})
						}
						if secCollapsed {
							return
						}
						for ii, item := range sec.Items {
							item := item
							iid := item.ID
							if iid == "" {
								iid = fmt.Sprintf("item-%d-%d", si, ii)
							}
							selected := item.ID == m.ActiveID
							row := ui.ButtonBase(c.Key("nav-" + iid)).FillWidth().Height(theme.ControlHeightNav).
								PaddingX(theme.Space2).Gap(theme.Space2).Radius(theme.RadiusControl).
								AlignItems(ui.Center).Label(item.Label).Checked(selected).Disabled(item.Disabled)
							bg := ui.Transparent
							if selected {
								bg = p.AccentTint.Over(p.Sidebar)
							} else if !item.Disabled {
								if row.Pressed() {
									bg = p.Press
								} else if row.Hovered() {
									bg = p.Hover
								}
							}
							if selected {
								row.Background(bg)
							} else {
								row.Background(components.ColorFade(c, row, "nav-bg", bg))
							}
							if item.Disabled {
								row.Opacity(0.45)
							}
							row.Children(func() {
								if item.Icon != nil {
									icCol := p.Muted
									if selected {
										icCol = p.AccentInk
									}
									ui.Icon(c, item.Icon).Size(theme.IconSmall, theme.IconSmall).Shrink(0).TextColor(icCol)
								}
								fg := p.Text
								weight := theme.WeightRegular
								if selected {
									fg = p.AccentInk
									weight = theme.WeightMedium
								}
								ui.Text(c, item.Label).FontSize(theme.FontSecondary).FontWeight(weight).
									TextColor(fg).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").Tooltip(item.Label)
								if item.Private {
									ui.Icon(c, icons.Lock).Size(theme.IconXS, theme.IconXS).Shrink(0).TextColor(p.Muted)
								}
								if item.Running {
									ui.Box(c).Size(theme.PulseDotSize, theme.PulseDotSize).Radius(theme.RadiusPill).Shrink(0).Background(p.Accent)
								}
								if item.Badge != "" {
									components.Badge(c, components.BadgeOptions{Text: item.Badge, Variant: components.BadgeNeutral, Pill: true})
								}
								if selected {
									ui.Box(c).Width(3).Height(theme.IconSmall).Radius(theme.RadiusPill).Shrink(0).Background(p.Accent)
								}
							})
							if row.Clicked() && !item.Disabled && props.OnSelect != nil {
								components.EmitAudio(props.Sound, components.EventPage)
								props.OnSelect(item)
							}
						}
					})
				}
			})
		})

		// Footer settings / profile button.
		if m.FooterLabel != "" && props.OnFooterClick != nil {
			ui.Box(c.Key("sb-foot")).FillWidth().Padding(theme.Space2, theme.Space2+theme.SpaceHalf).
				BorderWidth(theme.BorderHairline, 0, 0, 0).BorderColor(p.LineSoft).Children(func() {
				btn := ui.ButtonBase(c.Key("sb-foot-btn")).FillWidth().Height(theme.ControlHeightNav).
					PaddingX(theme.Space2).Gap(theme.Space2).Radius(theme.RadiusControl).
					AlignItems(ui.Center).Label(m.FooterLabel)
				fbg := ui.Transparent
				if btn.Pressed() {
					fbg = p.Press
				} else if btn.Hovered() {
					fbg = p.Hover
				}
				btn.Background(components.ColorFade(c, btn, "sb-foot-bg", fbg))
				btn.Children(func() {
					ui.Icon(c, icons.Gear).Size(theme.IconSmall, theme.IconSmall).Shrink(0).TextColor(p.Muted)
					ui.Text(c, m.FooterLabel).FontSize(theme.FontSecondary).TextColor(p.Text).SingleLine().Ellipsis("…")
				})
				if btn.Clicked() {
					components.EmitAudio(props.Sound, components.EventPress)
					props.OnFooterClick()
				}
			})
		}
	})
	return root
}

func renderRail(c *ui.Context, ctx *ui.Context, props Props, p theme.Palette) ui.Element {
	m := props.Model
	topPad := m.TopInset
	if topPad <= 0 {
		topPad = theme.Space3
	}
	rail := ui.Column(ctx).Width(theme.SidebarRailWidth).FillHeight().Shrink(0).
		Padding(topPad, theme.Space2, theme.Space2, theme.Space2).Gap(theme.Space1+theme.SpaceHalf).
		AlignItems(ui.Center).Background(p.Sidebar).
		BorderWidth(0, theme.BorderHairline, 0, 0).BorderColor(p.LineSoft)
	rail.Children(func() {
		if props.OnToggleCollapse != nil {
			components.IconButton(c, components.IconButtonOptions{
				Key: "rail-expand", Icon: icons.Sidebar, Label: "展开侧栏", Tooltip: "展开侧栏",
				Size: theme.ControlHeightNav, Sound: props.Sound, OnClick: props.OnToggleCollapse,
			})
		}
		if props.OnSearch != nil {
			components.IconButton(c, components.IconButtonOptions{
				Key: "rail-search", Icon: icons.Search, Label: "搜索", Tooltip: "搜索 ⌘K",
				Size: theme.ControlHeightNav, Sound: props.Sound, OnClick: props.OnSearch,
			})
		}
		for _, sec := range m.Sections {
			for _, item := range sec.Items {
				item := item
				if item.Icon == nil {
					continue
				}
				components.IconButton(c, components.IconButtonOptions{
					Key: "rail-" + item.ID, Icon: item.Icon, Label: item.Label, Tooltip: item.Label,
					Size: theme.ControlHeightNav, Selected: item.ID == m.ActiveID, Disabled: item.Disabled,
					Sound: props.Sound,
					OnClick: func() {
						if props.OnSelect != nil {
							props.OnSelect(item)
						}
					},
				})
			}
		}
		ui.Spacer(c)
		if m.FooterLabel != "" && props.OnFooterClick != nil {
			components.IconButton(c, components.IconButtonOptions{
				Key: "rail-foot", Icon: icons.Gear, Label: m.FooterLabel, Tooltip: m.FooterLabel,
				Size: theme.ControlHeightNav, Sound: props.Sound, OnClick: props.OnFooterClick,
			})
		}
	})
	return rail
}
