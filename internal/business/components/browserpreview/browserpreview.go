// Package browserpreview implements the Beautiful UI quiet-mode floating
// browser thumbnail card: live preview bitmap, active URL/title status badge,
// click-to-dock action, and emergency close/stop controls.
package browserpreview

import (
	"github.com/egoist/mygo/ui"

	"sable/internal/components"
	"sable/internal/theme"
)

// Model holds pure display data for the floating quiet-mode browser preview.
type Model struct {
	Key         string
	Title       string
	URL         string
	Active      bool
	QuietMode   bool
	Loading     bool
	Thumbnail   *ui.Bitmap
	StatusLabel string
	Disabled    bool
}

// Props binds interactions for docking, focusing, refreshing, and closing.
type Props struct {
	Model      Model
	Sound      *components.AudioService
	OnOpenDock func()
	OnRefresh  func()
	OnClose    func()
}

// View renders the Beautiful UI Browser Preview card.
func View(c *ui.Context, props Props) ui.Element {
	key := props.Model.Key
	if key == "" {
		key = "browserpreview"
	}

	// Anchor to the chat pane, below its header. The pane can be narrower
	// than the window when the navigation sidebar is open.
	stage := ui.Box(c.Key(key + "-stage")).Absolute().Top(theme.ChatHeaderHeight + theme.Space2).
		Right(theme.Space3).Bottom(theme.Space3).Left(theme.Space3)
	stage.Children(func() {
		card := ui.Column(c.Key(key)).Absolute().Top(0).Right(0).
			Width(theme.BrowserPreviewWidth).MaxWidthPercent(100).Label("浏览器浮动预览")
		area, size := stage.Bounds(), card.Bounds()
		dx := max(0, area.W-size.W)
		card.Draggable(nil, ui.DraggableOptions{
			Bounds: &ui.Rect{X: -dx, W: dx, H: max(0, area.H-size.H)}, Rigid: true,
		}).Cursor(ui.CursorGrab)
		if card.Dragging() {
			card.Cursor(ui.CursorGrabbing)
		}
		if size.W == 0 {
			c.Invalidate()
		}
		previewCard(c, props, card)
	})
	return stage
}

func previewCard(c *ui.Context, props Props, root ui.Element) {
	p := theme.PaletteFor(c.Theme())
	m, key := props.Model, props.Model.Key
	root.Gap(theme.Space2).
		Padding(theme.Space2, theme.Space3).Radius(theme.RadiusCard).
		Background(p.Card).Border(theme.BorderHairline, p.Hairline).Clip()

	root.Children(func() {
		// Header with breathing status dot + title + controls.
		ui.Row(c.Key(key + "-hdr")).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(theme.Space2).Children(func() {
			ui.Row(c.Key(key + "-status")).AlignItems(ui.Center).Gap(theme.Space1 + theme.SpaceHalf).Grow(1).Basis(0).MinWidth(0).Label("拖动浏览器预览").Children(func() {
				components.StatusPulseDot(c, components.StatusPulseOptions{
					Color: p.Accent,
					Live:  m.Active || m.Loading,
				})
				title := m.Title
				if title == "" {
					title = "受管浏览器（安静模式）"
				}
				ui.Text(c, title).FontSize(theme.FontSecondary).FontWeight(theme.WeightMedium).TextColor(p.Text).MinWidth(0).SingleLine().Ellipsis("…")
			})
			ui.Row(c.Key(key + "-acts")).AlignItems(ui.Center).Gap(theme.Space1).Children(func() {
				if props.OnOpenDock != nil {
					components.Button(c, components.ButtonOptions{
						Key:       key + "-dock",
						Label:     "展开面板",
						AriaLabel: "展开右侧浏览器面板",
						Variant:   components.VariantPrimary,
						Size:      components.SizeCompact,
						Disabled:  m.Disabled,
						Sound:     props.Sound,
						OnClick:   props.OnOpenDock,
					})
				}
				if props.OnClose != nil {
					components.Button(c, components.ButtonOptions{
						Key:       key + "-close",
						Label:     "隐藏",
						AriaLabel: "隐藏浏览器预览",
						Variant:   components.VariantGhost,
						Size:      components.SizeCompact,
						Disabled:  m.Disabled,
						Sound:     props.Sound,
						OnClick:   props.OnClose,
					})
				}
			})
		})

		// Preview image frame (clickable to expand into dock).
		previewBtn := ui.ButtonBase(c.Key(key+"-thumb")).Label("打开浏览器面板").FillWidth().
			Radius(theme.RadiusControl).Background(p.Inset).Border(theme.BorderHairline, p.LineSoft).
			Padding(theme.Space1, theme.Space1).Disabled(m.Disabled)
		previewBtn.Children(func() {
			if m.Thumbnail != nil {
				ui.Image(c, m.Thumbnail).FillWidth().Height(theme.Space6 * 4).Radius(theme.RadiusControl)
			} else {
				ui.Column(c.Key(key + "-empty")).FillWidth().Height(theme.Space6 * 3).Center().Gap(theme.Space1).Children(func() {
					status := m.StatusLabel
					if status == "" {
						if m.Loading {
							status = "正在加载页面…"
						} else {
							status = "安静模式运行中，点击展开交互"
						}
					}
					ui.Text(c, status).FontSize(theme.FontCaption).TextColor(p.Muted)
				})
			}
		})
		if previewBtn.Clicked() && !m.Disabled && props.OnOpenDock != nil {
			components.EmitAudio(props.Sound, components.EventPress)
			props.OnOpenDock()
		}

		if m.URL != "" {
			ui.Row(c.Key(key + "-url-row")).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(theme.Space2).Children(func() {
				ui.Text(c, m.URL).FontSize(theme.FontCaption).TextColor(p.Muted).Grow(1).Basis(0).MinWidth(0).SingleLine().Ellipsis("…")
				if m.QuietMode {
					components.Badge(c, components.BadgeOptions{Text: "安静模式", Variant: components.BadgeAccent, Pill: true})
				}
			})
		}
	})
}
