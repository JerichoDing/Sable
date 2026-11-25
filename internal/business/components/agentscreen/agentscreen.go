// Package agentscreen implements the Beautiful UI Agent Screen business
// component covering both required modes: ModeWorking and ModeLoading, plus
// honest Unauthorized/Empty/Error states.
//
// This component strictly displays real caller-provided frames or status and
// never fabricates live streams, recording indicators or teaching features.
package agentscreen

import (
	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/components"
	"mygo-pilot/internal/icons"
	"mygo-pilot/internal/theme"
)

// Mode selects Working vs Loading presentation.
type Mode int

const (
	ModeWorking Mode = iota
	ModeLoading
)

// String returns the mode name.
func (m Mode) String() string {
	if m == ModeLoading {
		return "Loading"
	}
	return "Working"
}

// Availability distinguishes real authorized frames from unavailable states.
type Availability int

const (
	Available Availability = iota
	Unauthorized
	Empty
	Failed
)

// Model holds pure display data for Agent Screen.
type Model struct {
	Key          string
	Mode         Mode
	Availability Availability
	Title        string // e.g. "托管浏览器" or "桌面预览"
	StatusText   string // e.g. "https://example.com" or "正在初始化画面…"
	OpenLabel    string // Defaults to "打开"
	Height       float32
	ErrorText    string
}

// Props binds the model, optional real screen content slot, and callbacks.
type Props struct {
	Model      Model
	ScreenSlot func() // Caller-provided real image/frame/browser surface when Available & ModeWorking
	Sound      *components.AudioService
	OnOpen     func()
	OnRefresh  func()
}

// View renders the Beautiful UI Agent Screen card.
func View(c *ui.Context, props Props) ui.Element {
	p := theme.PaletteFor(c.Theme())
	m := props.Model
	ctx := c
	if m.Key != "" {
		ctx = c.Key(m.Key)
	}
	title := m.Title
	if title == "" {
		title = "Agent 屏幕"
	}
	openLbl := m.OpenLabel
	if openLbl == "" {
		openLbl = "打开"
	}
	h := m.Height
	if h <= 0 {
		h = 210
	}

	card := ui.Column(ctx).FillWidth().Radius(theme.RadiusWindow).
		Background(p.Card).Border(theme.BorderHairline, p.Hairline).
		Shadow(0, 4, 16, -6, p.PopoverShadow).Clip()

	card.Children(func() {
		// Top window chrome strip.
		ui.Row(c.Key("as-hdr")).FillWidth().Height(theme.ControlHeightNav).PaddingX(theme.Space3).Gap(theme.Space2).
			AlignItems(ui.Center).Justify(ui.SpaceBetween).Background(p.Canvas).
			BorderWidth(0, 0, theme.BorderHairline, 0).BorderColor(p.LineSoft).Children(func() {
			ui.Row(c).Grow(1).MinWidth(0).AlignItems(ui.Center).Gap(theme.Space1 + theme.SpaceHalf).Children(func() {
				ui.Icon(c, icons.Monitor).Size(theme.IconXS, theme.IconXS).Shrink(0).TextColor(p.Muted)
				ui.Text(c, title).FontSize(theme.FontCaption).FontWeight(theme.WeightMedium).
					TextColor(p.Text).SingleLine().Ellipsis("…").Tooltip(title)
				if m.StatusText != "" {
					ui.Text(c, m.StatusText).FontSize(theme.FontCaption).TextColor(p.Muted).
						SingleLine().Ellipsis("…").Tooltip(m.StatusText).Grow(1).MinWidth(0)
				}
			})
			ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(theme.Space1).Children(func() {
				renderStatusPill(c, m)
				if props.OnRefresh != nil && m.Availability != Unauthorized {
					components.IconButton(c, components.IconButtonOptions{
						Key: "as-refresh", Icon: icons.Refresh, Label: "刷新画面", Tooltip: "刷新画面",
						Size: theme.SidebarBotAvatar, Sound: props.Sound, OnClick: props.OnRefresh,
					})
				}
			})
		})

		// Viewport body (16:10-style bounded frame).
		stage := ui.Box(c.Key("as-stage")).FillWidth().Height(h).Background(p.Inset).Clip()
		stage.Children(func() {
			if m.Mode == ModeLoading {
				renderLoadingStage(c, m, p)
				return
			}
			switch m.Availability {
			case Unauthorized:
				renderStatusNotice(c, icons.Lock, "未获得屏幕访问权限", "请先在系统设置中授予屏幕录制/辅助功能权限，再查看实时画面。", p)
				return
			case Failed:
				msg := m.ErrorText
				if msg == "" {
					msg = "无法读取当前画面"
				}
				renderStatusNotice(c, icons.AlertCircle, "画面不可用", msg, p)
				return
			case Empty:
				renderStatusNotice(c, icons.Monitor, "当前无活动画面", "尚未捕获到屏幕或浏览器快照。", p)
				return
			}

			// ModeWorking + Available: real caller content + accessible Open pill.
			ui.Column(c).Fill().Children(func() {
				ui.Box(c).FillWidth().Grow(1).Basis(0).MinHeight(0).Clip().Children(func() {
					if props.ScreenSlot != nil {
						props.ScreenSlot()
					} else {
						renderStatusNotice(c, icons.Monitor, title, m.StatusText, p)
					}
				})
				if props.OnOpen != nil {
					ui.Row(c.Key("as-open-bar")).FillWidth().Padding(theme.Space2, theme.Space3).
						Justify(ui.End).AlignItems(ui.Center).
						Background(p.Card).BorderWidth(theme.BorderHairline, 0, 0, 0).BorderColor(p.LineSoft).Children(func() {
						components.Button(c, components.ButtonOptions{
							Key: "as-open", Label: openLbl, Icon: icons.External,
							Variant: components.VariantPrimary, Size: components.SizePill,
							Sound: props.Sound, OnClick: props.OnOpen,
						})
					})
				}
			})
		})
	})
	return card
}

func renderStatusPill(c *ui.Context, m Model) {
	if m.Mode == ModeLoading {
		components.Badge(c, components.BadgeOptions{Text: "加载中", Variant: components.BadgeAccent, Pill: true})
		return
	}
	switch m.Availability {
	case Unauthorized:
		components.Badge(c, components.BadgeOptions{Text: "未授权", Icon: icons.Lock, Variant: components.BadgeWarning, Pill: true})
	case Failed:
		components.Badge(c, components.BadgeOptions{Text: "错误", Icon: icons.AlertCircle, Variant: components.BadgeDanger, Pill: true})
	case Empty:
		components.Badge(c, components.BadgeOptions{Text: "空闲", Variant: components.BadgeNeutral, Pill: true})
	default:
		components.Badge(c, components.BadgeOptions{Text: "运行中", Variant: components.BadgeSuccess, Pill: true})
	}
}

func renderLoadingStage(c *ui.Context, m Model, p theme.Palette) {
	ui.Column(c).Fill().Padding(theme.Space4).Gap(theme.Space3).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
		components.PixelLoader(c.Key("as-px"), components.PixelLoaderOptions{
			Variant: components.PixelDrive,
			Active:  true,
			Color:   p.AccentInk,
			Label:   "画面加载中",
		})
		hint := m.StatusText
		if hint == "" {
			hint = "正在连接并准备画面…"
		}
		ui.Text(c, hint).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).TextColor(p.Text)
		ui.Column(c).FillWidth().MaxWidth(220).Gap(theme.Space1 + theme.SpaceHalf).Children(func() {
			components.Skeleton(c, 220, 10, theme.RadiusChip)
			components.Skeleton(c, 160, 10, theme.RadiusChip)
		})
	})
}

func renderStatusNotice(c *ui.Context, ic *ui.SVG, heading, detail string, p theme.Palette) {
	ui.Column(c).Fill().Padding(theme.Space4).Gap(theme.Space1 + theme.SpaceHalf).
		AlignItems(ui.Center).Justify(ui.Center).Children(func() {
		ui.Icon(c, ic).Size(theme.IconNav+theme.Space1, theme.IconNav+theme.Space1).TextColor(p.Muted)
		ui.Text(c, heading).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).TextColor(p.Text)
		if detail != "" {
			ui.Text(c, detail).FontSize(theme.FontCaption).TextColor(p.Muted).Wrap()
		}
	})
}
